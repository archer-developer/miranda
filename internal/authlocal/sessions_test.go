package authlocal

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/session"
)

func TestValidate_LiveSession(t *testing.T) {
	e := newTestEnv(t, nil)
	sess, err := NewAuthenticator(e.deps).LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)
	v := NewSessionValidator(e.deps.Sessions, e.deps.Users, e.keyring)

	got, err := v.Validate(t.Context(), sess.Token)

	require.NoError(t, err)
	require.Equal(t, sess.Token, got.Token)
	require.Equal(t, auth.User{Username: "alex", FullName: "Alex"}, got.User)
	_, storeExpiry, _ := e.deps.Sessions.Lookup(sess.Token)
	require.Equal(t, storeExpiry, got.ExpiresAt)
	require.True(t, got.KeyBearing)

	e.keyring.Lock("alex")
	got, err = v.Validate(t.Context(), sess.Token)
	require.NoError(t, err)
	require.False(t, got.KeyBearing, "KeyBearing is the key's state now, not at login")
}

func TestValidate_DeadTokens(t *testing.T) {
	store := session.NewStore(time.Hour)
	expired := session.NewStore(-time.Second)
	expiredToken, err := expired.Create("alex")
	require.NoError(t, err)

	for _, tc := range []struct {
		store *session.Store
		token string
	}{
		{store, ""},
		{store, "unknown"},
		{expired, expiredToken},
	} {
		_, err := NewSessionValidator(tc.store, nil, nil).Validate(t.Context(), tc.token)
		require.ErrorIs(t, err, auth.ErrInvalidSession)
	}
}

// internal/httpapi accepted a live session for a username the registry
// doesn't know; the validator must too.
func TestValidate_UserMissingFromRegistryIsStillValid(t *testing.T) {
	e := newTestEnv(t, nil)
	token, err := e.deps.Sessions.Create("ghost")
	require.NoError(t, err)

	got, err := NewSessionValidator(e.deps.Sessions, e.deps.Users, e.keyring).Validate(t.Context(), token)

	require.NoError(t, err)
	require.Equal(t, auth.User{Username: "ghost"}, got.User)
}

func TestValidate_WithoutRegistryOrKeyring(t *testing.T) {
	store := session.NewStore(time.Hour)
	token, err := store.Create("alex")
	require.NoError(t, err)

	got, err := NewSessionValidator(store, nil, nil).Validate(t.Context(), token)

	require.NoError(t, err)
	require.Equal(t, auth.User{Username: "alex"}, got.User)
	require.False(t, got.KeyBearing)
}
