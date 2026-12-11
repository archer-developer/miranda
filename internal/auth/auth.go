// Package auth is the seam between Miranda and whatever verifies its users:
// password and passkey login, session validation, passkey management and
// per-user encryption keys. internal/webui, internal/httpapi and
// internal/agent_loop depend only on the interfaces here, never on
// internal/session, internal/keyring or internal/webauthn.
//
// The interfaces are shaped after the miranda-auth HTTP contract (extraction
// plan §4.2): opaque session tokens and ceremony ids, raw JSON for WebAuthn
// options and credentials, key_bearing and expires_at on every session, and
// one sentinel error per contract error code (see errors.go). Two
// implementations exist; config auth.mode picks one:
//   - internal/authlocal (local): in-process, wrapping Miranda's own
//     packages with exactly the behaviour Miranda had before this seam;
//   - internal/authclient (remote): miranda-auth over HTTPS.
//
// Requirement on the remote implementation: its Authenticator and
// SessionValidator are built from one client sharing one introspection
// cache, and Authenticator.Logout evicts the token from that cache. Two
// clients, or two caches, would let a logged-out cookie keep validating
// from the stale cache until the entry expired. authclient meets it by
// construction: one *authclient.Client implements all four interfaces.
//
// Callers pass the browser's WebAuthn JSON through unchanged, Miranda's
// sibling fields (ceremonyId, nickname, credentialId) included. The local
// implementation hands it to internal/webauthn as before; the remote one
// (internal/authclient) strips those fields before sending the credential.
//
// This package imports nothing from Miranda, so both can depend on it.
package auth

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"
)

// CookieName is the name of Miranda's own session cookie, set by
// internal/webui on login and read by internal/webui and internal/httpapi.
// It is Miranda's, not part of the miranda-auth contract (each app names its
// own cookie). Renaming it logs every user out.
const CookieName = "miranda_session"

// User is the identity a session belongs to (contract: user).
type User struct {
	Username string
	FullName string // may be empty
}

// Session is a live login session (contract: the login response and a
// positive introspection).
type Session struct {
	// Token is the opaque session token, the value of Miranda's session
	// cookie. A secret: never log it (LogValue redacts it).
	Token     string
	User      User
	ExpiresAt time.Time
	// KeyBearing reports whether the user's encryption key was unlocked
	// for this session. See the implementation for what it means exactly.
	KeyBearing bool
}

// LogValue keeps the token out of logs when a Session is logged whole.
func (s Session) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("username", s.User.Username),
		slog.Time("expires_at", s.ExpiresAt),
		slog.Bool("key_bearing", s.KeyBearing),
	)
}

// Info describes the auth backend's capabilities (contract: GET /v1/info).
type Info struct {
	// WebAuthnEnabled is false when passkeys are switched off; the web UI
	// then hides the passkey button and section, and its /api/webauthn/*
	// routes answer 404 WEBAUTHN_DISABLED. The web UI asks for Info when
	// it needs it, never once at start-up, so an auth outage at Miranda's
	// start doesn't break the web UI.
	WebAuthnEnabled bool
}

// Ceremony is a started discoverable passkey login (contract:
// {challenge_id, public_key_options}).
type Ceremony struct {
	// ID is the opaque ceremony id the browser echoes back on finish.
	ID string
	// Options is the WebAuthn credential request options JSON object,
	// shaped as navigator.credentials.get() takes it ({"publicKey": ...}).
	Options json.RawMessage
}

// CredentialInfo is a display-safe view of one registered passkey. The JSON
// tags are the shape the browser receives today; do not change them.
type CredentialInfo struct {
	ID         string `json:"id"` // base64url, no padding
	Nickname   string `json:"nickname"`
	Transports string `json:"transports"`
	CreatedAt  string `json:"created_at"`
	LastUsedAt string `json:"last_used_at,omitempty"`
}

// Authenticator logs users in and out.
//
// Every method may return ErrUnavailable when the backend can't be reached.
type Authenticator interface {
	// Info reports the backend's capabilities.
	Info(ctx context.Context) (Info, error)

	// Users lists the users the backend knows (contract: GET /v1/users).
	// Miranda's start-up check compares it with users.yaml and logs a
	// Warn for any Miranda user the backend doesn't know (extraction plan
	// §3); a failure there is a Warn too, never fatal.
	Users(ctx context.Context) ([]User, error)

	// LoginPassword verifies a password and starts a session. Errors:
	// ErrInvalidCredentials (also for an unknown user), ErrRateLimited
	// (a *RateLimitedError carrying the retry delay), ErrInternal.
	LoginPassword(ctx context.Context, username, password string) (Session, error)

	// BeginPasskeyLogin starts a discoverable (usernameless) passkey login.
	// Errors: ErrWebAuthnDisabled.
	BeginPasskeyLogin(ctx context.Context) (Ceremony, error)

	// FinishPasskeyLogin verifies the browser's assertion for ceremonyID
	// and starts a session. credential is the browser's PublicKeyCredential
	// JSON, PRF extension results included; it may still carry Miranda's
	// own sibling field (ceremonyId), which implementations must ignore or
	// strip. Errors: ErrInvalidCeremony, ErrInvalidAssertion,
	// ErrBadCredential, ErrOriginNotAllowed, ErrWebAuthnDisabled,
	// ErrInternal.
	FinishPasskeyLogin(ctx context.Context, ceremonyID string, credential json.RawMessage) (Session, error)

	// Logout ends the session. Idempotent: an unknown or expired token is
	// not an error. Any error means the session may still be live, so the
	// caller keeps the session cookie.
	Logout(ctx context.Context, token string) error
}

// SessionValidator resolves a session token to its live session.
type SessionValidator interface {
	// Validate returns the session for token. ErrInvalidSession means an
	// unknown, expired or logged-out token: the caller treats the request
	// as having no session. Any other error (ErrUnavailable when the
	// backend can't be reached, ErrInternal, ErrRateLimited) means the
	// session's state is unknown: the caller answers 502, never 401 or a
	// login redirect, and never falls back to another credential, so an
	// outage logs nobody out.
	Validate(ctx context.Context, token string) (Session, error)
}

// PasskeyService manages the passkeys of the user a session token belongs
// to. Every method returns ErrInvalidSession for a dead token,
// ErrWebAuthnDisabled when passkeys are off and ErrUnavailable when the
// backend can't be reached. Credential payloads may still carry Miranda's
// own sibling fields (nickname, credentialId); implementations must ignore
// or strip them.
type PasskeyService interface {
	// BeginRegistration returns the credential creation options JSON
	// object ({"publicKey": ...}).
	BeginRegistration(ctx context.Context, token string) (json.RawMessage, error)

	// FinishRegistration verifies and stores a new passkey. Errors:
	// ErrRegistrationFailed, ErrBadCredential, ErrOriginNotAllowed.
	FinishRegistration(ctx context.Context, token string, credential json.RawMessage, nickname string) (CredentialInfo, error)

	// BeginProbe starts the follow-up assertion that captures a
	// just-registered passkey's PRF output. Returns credential request
	// options ({"publicKey": ...}). Errors: ErrUnknownCredential.
	BeginProbe(ctx context.Context, token string, credentialID []byte) (json.RawMessage, error)

	// FinishProbe verifies the probe assertion and wraps the user's key
	// under its PRF output. Errors: ErrProbeFailed, ErrNoPRF, ErrSlotFailed.
	FinishProbe(ctx context.Context, token string, credential json.RawMessage) error

	// ListCredentials returns the user's own passkeys. A user with none
	// gets a nil slice.
	ListCredentials(ctx context.Context, token string) ([]CredentialInfo, error)

	// DeleteCredential removes one of the user's passkeys and its key
	// slot. Owned, foreign and missing ids alike succeed. Errors:
	// ErrLastKeySlot when the passkey holds the user's only key slot.
	DeleteCredential(ctx context.Context, token string, credentialID []byte) error
}

// KeyProvider returns a user's unlocked encryption key for injection into
// a tool call. There is deliberately no cache in front of it: every tool
// call asks again.
type KeyProvider interface {
	// Get returns username's master key: an independent copy the caller
	// may clear. Errors: ErrKeyLocked when the key isn't unlocked (the
	// tool call then proceeds without a key, as before); any other error,
	// ErrUnavailable included, means the outcome is unknown and the tool
	// call must fail instead of running without the key.
	Get(ctx context.Context, username string) ([]byte, error)
}
