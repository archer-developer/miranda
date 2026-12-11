package authlocal

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/users"
)

// Authenticator is the local auth.Authenticator.
type Authenticator struct {
	d Deps
}

var _ auth.Authenticator = (*Authenticator)(nil)

// NewAuthenticator builds the local Authenticator. d.Users, d.Sessions and
// d.Keyring are required; d.WebAuthn nil disables passkey login.
func NewAuthenticator(d Deps) *Authenticator {
	return &Authenticator{d: d}
}

// Info reports whether passkeys are enabled. It never fails.
func (a *Authenticator) Info(context.Context) (auth.Info, error) {
	return auth.Info{WebAuthnEnabled: a.d.WebAuthn != nil}, nil
}

// Users lists the registry's users, the only users the local
// implementation can log in. It never fails.
func (a *Authenticator) Users(context.Context) ([]auth.User, error) {
	all := a.d.Users.All()
	list := make([]auth.User, 0, len(all))
	for _, u := range all {
		list = append(list, userOf(u))
	}
	return list, nil
}

// LoginPassword checks the password, unlocks (or on a first login
// bootstraps) the user's key best-effort, then creates the session, in
// that order, exactly as the login handler did before. An unlock failure is
// logged and the login still succeeds, with KeyBearing false.
func (a *Authenticator) LoginPassword(ctx context.Context, username, password string) (auth.Session, error) {
	if !a.d.Passwords.Verify(username, password) {
		return auth.Session{}, auth.ErrInvalidCredentials
	}
	u, ok := a.d.Users.Get(username)
	if !ok {
		return auth.Session{}, auth.ErrInvalidCredentials
	}
	if err := a.d.Keyring.UnlockWithPassword(ctx, u.Username, password); err != nil {
		a.d.logger().Warn("keyring: unlock with password failed", "username", u.Username, "error", err)
	}
	return a.issue(u)
}

// BeginPasskeyLogin starts a discoverable login ceremony.
func (a *Authenticator) BeginPasskeyLogin(ctx context.Context) (auth.Ceremony, error) {
	if a.d.WebAuthn == nil {
		return auth.Ceremony{}, auth.ErrWebAuthnDisabled
	}
	assertion, ceremonyID, err := a.d.WebAuthn.BeginDiscoverableLogin(ctx)
	if err != nil {
		return auth.Ceremony{}, err
	}
	options, err := json.Marshal(assertion)
	if err != nil {
		return auth.Ceremony{}, auth.Wrap(auth.ErrInternal, err)
	}
	return auth.Ceremony{ID: ceremonyID, Options: options}, nil
}

// FinishPasskeyLogin verifies the assertion, resolves the user, unlocks the
// key with the assertion's PRF output best-effort (no PRF output is a
// no-op), then creates the session. Every ceremony failure, an unknown or
// reused ceremony included, is ErrInvalidAssertion with the underlying
// message: the handler answered 401 for all of them before.
func (a *Authenticator) FinishPasskeyLogin(ctx context.Context, ceremonyID string, credential json.RawMessage) (auth.Session, error) {
	if a.d.WebAuthn == nil {
		return auth.Session{}, auth.ErrWebAuthnDisabled
	}
	username, credentialID, prfOutput, err := a.d.WebAuthn.FinishDiscoverableLogin(ctx, ceremonyID, credential)
	if err != nil {
		return auth.Session{}, auth.Wrap(auth.ErrInvalidAssertion, err)
	}
	u, ok := a.d.Users.Get(username)
	if !ok {
		return auth.Session{}, auth.Wrap(auth.ErrInternal, fmt.Errorf("authlocal: passkey user %q is not configured", username))
	}
	if err := a.d.Keyring.UnlockWithPRF(ctx, u.Username, credentialID, prfOutput); err != nil {
		a.d.logger().Warn("keyring: unlock with prf failed", "username", u.Username, "error", err)
	}
	return a.issue(u)
}

// Logout locks the user's key and destroys the session. Today's semantics,
// kept on purpose (see the package doc): any logout locks the key, even with
// another session of the user still live; an expired or unknown token locks
// nothing. Never fails.
func (a *Authenticator) Logout(_ context.Context, token string) error {
	if username, ok := a.d.Sessions.Validate(token); ok {
		a.d.Keyring.Lock(username)
	}
	a.d.Sessions.Destroy(token)
	return nil
}

// issue creates the session, the step shared by both login methods.
// ExpiresAt is taken just before Create, so it is never later than the
// store's own expiry.
func (a *Authenticator) issue(u users.User) (auth.Session, error) {
	now := time.Now()
	token, err := a.d.Sessions.Create(u.Username)
	if err != nil {
		return auth.Session{}, auth.Wrap(auth.ErrInternal, err)
	}
	return auth.Session{
		Token:      token,
		User:       userOf(u),
		ExpiresAt:  now.Add(a.d.Sessions.TTL()),
		KeyBearing: keyUnlocked(a.d.Keyring, u.Username),
	}, nil
}

func userOf(u users.User) auth.User {
	return auth.User{Username: u.Username, FullName: u.FullName}
}

func (d Deps) logger() *slog.Logger {
	if d.Logger == nil {
		return slog.Default()
	}
	return d.Logger
}

// keyUnlocked reports whether username's key is in the keyring cache now.
// kr may be nil (then: false).
func keyUnlocked(kr Keyring, username string) bool {
	if kr == nil {
		return false
	}
	key, ok := kr.Get(username)
	clear(key) // Get returns an independent copy
	return ok
}
