package authlocal

import (
	"context"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/session"
	"github.com/archer-developer/miranda/internal/users"
)

// SessionValidator is the local auth.SessionValidator over the in-memory
// session store.
type SessionValidator struct {
	store   *session.Store
	users   *users.Registry
	keyring Keyring
}

var _ auth.SessionValidator = (*SessionValidator)(nil)

// NewSessionValidator builds the local SessionValidator. registry and kr
// are optional: without them Session.User.FullName stays empty and
// Session.KeyBearing false. Pass untyped nil, never a nil pointer, for an
// absent kr.
func NewSessionValidator(store *session.Store, registry *users.Registry, kr Keyring) *SessionValidator {
	return &SessionValidator{store: store, users: registry, keyring: kr}
}

// Validate returns the live session for token, or ErrInvalidSession. A
// session whose user isn't in the registry is still valid here, as it was
// for internal/httpapi; internal/webui rejects it itself.
func (v *SessionValidator) Validate(_ context.Context, token string) (auth.Session, error) {
	username, expiresAt, ok := v.store.Lookup(token)
	if !ok {
		return auth.Session{}, auth.ErrInvalidSession
	}
	u := auth.User{Username: username}
	if v.users != nil {
		if ru, found := v.users.Get(username); found {
			u.FullName = ru.FullName
		}
	}
	return auth.Session{
		Token:      token,
		User:       u,
		ExpiresAt:  expiresAt,
		KeyBearing: keyUnlocked(v.keyring, username),
	}, nil
}
