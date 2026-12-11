// Package authlocal implements internal/auth's interfaces in-process, over
// Miranda's own packages: internal/session (sessions), the bcrypt hashes
// from config (passwords), internal/keyring (keys) and internal/webauthn
// (passkeys). It reproduces exactly the behaviour Miranda had before the
// auth seam existed, including where that differs from miranda-auth:
//
//   - Any logout locks the user's key, even while another session of the
//     same user is live (miranda-auth: only the last key-bearing session).
//   - Session expiry never locks a key, and logging out an already-expired
//     session doesn't either (miranda-auth: the reaper locks on expiry).
//   - KeyProvider.Get returns a key whenever it is unlocked, with or
//     without a live session (miranda-auth: requires a live key-bearing
//     session).
//   - Session.KeyBearing means "the user's key is unlocked right now",
//     not "this session unlocked it".
//   - Passkey deletion removes the credential first and its key slot
//     best-effort afterwards, and never refuses with ErrLastKeySlot.
//   - There is no rate limit, no origin allow-list beyond the WebAuthn
//     relying party's own origins, and no transport. The local
//     implementation never returns ErrRateLimited, ErrOriginNotAllowed,
//     ErrBadCredential, ErrInvalidCeremony (an unknown ceremony is
//     ErrInvalidAssertion, as it was a 401 before), ErrUnknownCredential,
//     ErrLastKeySlot, ErrForbidden, ErrUnauthorizedClient, ErrBadRequest,
//     ErrNotFound, ErrKeyLocked from anything but KeyProvider, or
//     ErrUnavailable.
//   - Login and logout are not atomic per user, exactly as before: a
//     password or PRF login unlocks the key and then creates the session,
//     and a logout validates the token, locks the key and then destroys the
//     session, with no lock spanning the steps. A logout racing another
//     login of the same user can therefore lock the key that login just
//     unlocked, and a concurrent Validate→Lock→Destroy can interleave with
//     an unlock→Create. miranda-auth closes both with a per-user lock
//     (extraction plan §4.3); this package keeps today's races.
//
// auth.mode remote uses internal/authclient (miranda-auth over HTTPS)
// instead; Phase 5 deletes this package.
package authlocal

import (
	"context"
	"log/slog"

	"github.com/go-webauthn/webauthn/protocol"

	"github.com/archer-developer/miranda/internal/session"
	"github.com/archer-developer/miranda/internal/users"
	"github.com/archer-developer/miranda/internal/webauthn"
)

// WebAuthn is the subset of *webauthn.Service this package uses. A nil
// WebAuthn means passkeys are disabled (webauthn.enabled: false).
type WebAuthn interface {
	BeginRegistration(ctx context.Context, username, ceremonyKey string) (*protocol.CredentialCreation, error)
	FinishRegistration(ctx context.Context, username, ceremonyKey, nickname string, body []byte) (webauthn.CredentialInfo, error)
	BeginDiscoverableLogin(ctx context.Context) (*protocol.CredentialAssertion, string, error)
	FinishDiscoverableLogin(ctx context.Context, ceremonyID string, body []byte) (username string, credentialID, prfOutput []byte, err error)
	ListCredentials(ctx context.Context, username string) ([]webauthn.CredentialInfo, error)
	DeleteCredential(ctx context.Context, username string, credentialID []byte) error
	BeginKeyProbe(ctx context.Context, username, ceremonyKey string, credentialID []byte) (*protocol.CredentialAssertion, error)
	FinishKeyProbe(ctx context.Context, username, ceremonyKey string, body []byte) (credentialID, prfOutput []byte, err error)
}

// Keyring is the subset of *keyring.Service this package uses. It is
// required: cmd/miranda always has a keyring (it has no config toggle).
type Keyring interface {
	UnlockWithPassword(ctx context.Context, username, password string) error
	UnlockWithPRF(ctx context.Context, username string, credentialID, prfOutput []byte) error
	AddPasskeySlot(ctx context.Context, username string, credentialID, prfOutput []byte) error
	RemoveSlotForCredential(ctx context.Context, username string, credentialID []byte) error
	Lock(username string)
	Get(username string) ([]byte, bool)
}

// Deps are the packages the local implementation wraps.
type Deps struct {
	Users     *users.Registry
	Passwords Passwords
	Sessions  *session.Store
	Keyring   Keyring  // required
	WebAuthn  WebAuthn // nil: passkeys disabled
	Logger    *slog.Logger
}
