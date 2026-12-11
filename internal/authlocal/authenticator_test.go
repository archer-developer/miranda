package authlocal

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/session"
)

func TestInfo_FollowsWebAuthnPresence(t *testing.T) {
	off, err := NewAuthenticator(newTestEnv(t, nil).deps).Info(t.Context())
	require.NoError(t, err)
	require.False(t, off.WebAuthnEnabled)

	on, err := NewAuthenticator(newTestEnv(t, &fakeWebAuthn{}).deps).Info(t.Context())
	require.NoError(t, err)
	require.True(t, on.WebAuthnEnabled)
}

func TestUsers_ListsTheRegistry(t *testing.T) {
	e := newTestEnv(t, nil)

	list, err := NewAuthenticator(e.deps).Users(t.Context())

	require.NoError(t, err)
	require.Equal(t, []auth.User{{Username: "alex", FullName: "Alex"}}, list,
		"the registry's users; ghost has only a password hash, not a registry entry")
}

func TestLoginPassword_ReturnsSessionAndUnlocksKey(t *testing.T) {
	e := newTestEnv(t, nil)
	before := time.Now()

	sess, err := NewAuthenticator(e.deps).LoginPassword(t.Context(), "alex", testPassword)
	after := time.Now()

	require.NoError(t, err)
	require.NotEmpty(t, sess.Token)
	require.Equal(t, auth.User{Username: "alex", FullName: "Alex"}, sess.User)
	require.False(t, sess.ExpiresAt.Before(before.Add(time.Hour)), "the TTL counts from the login, not earlier")
	require.False(t, sess.ExpiresAt.After(after.Add(time.Hour)), "and not from later")
	require.True(t, sess.KeyBearing)
	require.True(t, e.keyUnlocked("alex"))
	username, ok := e.deps.Sessions.Validate(sess.Token)
	require.True(t, ok)
	require.Equal(t, "alex", username)
}

func TestLoginPassword_ExpiresAtNeverAfterTheStoresExpiry(t *testing.T) {
	e := newTestEnv(t, nil)

	sess, err := NewAuthenticator(e.deps).LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)

	_, storeExpiry, ok := e.deps.Sessions.Lookup(sess.Token)
	require.True(t, ok)
	require.False(t, sess.ExpiresAt.After(storeExpiry))
}

func TestLoginPassword_InvalidCredentials(t *testing.T) {
	e := newTestEnv(t, nil)
	a := NewAuthenticator(e.deps)

	for _, tc := range []struct{ username, password string }{
		{"alex", "wrong"},
		{"nobody", testPassword},
		{"ghost", testPassword}, // has a hash but no registry entry
	} {
		sess, err := a.LoginPassword(t.Context(), tc.username, tc.password)
		require.ErrorIs(t, err, auth.ErrInvalidCredentials, tc.username)
		require.Empty(t, sess.Token)
	}
	require.False(t, e.keyUnlocked("alex"))
}

func TestLoginPassword_UnlockFailureStillLogsIn(t *testing.T) {
	e := newTestEnv(t, nil)
	e.deps.Keyring = failingKeyring{Keyring: e.keyring}

	sess, err := NewAuthenticator(e.deps).LoginPassword(t.Context(), "alex", testPassword)

	require.NoError(t, err, "a keyring failure never fails a login")
	require.False(t, sess.KeyBearing)
	require.Contains(t, e.log.String(), "keyring: unlock with password failed")
	require.NotContains(t, e.log.String(), testPassword, "the password is never logged")
	require.NotContains(t, e.log.String(), sess.Token, "the token is never logged")
}

func TestBeginPasskeyLogin(t *testing.T) {
	assertion := &protocol.CredentialAssertion{Response: protocol.PublicKeyCredentialRequestOptions{RelyingPartyID: "rp.example"}}
	fake := &fakeWebAuthn{assertion: assertion, ceremonyID: "ceremony-1"}

	c, err := NewAuthenticator(newTestEnv(t, fake).deps).BeginPasskeyLogin(t.Context())

	require.NoError(t, err)
	require.Equal(t, "ceremony-1", c.ID)
	want, err := json.Marshal(assertion)
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(c.Options))
}

func TestBeginPasskeyLogin_Errors(t *testing.T) {
	_, err := NewAuthenticator(newTestEnv(t, nil).deps).BeginPasskeyLogin(t.Context())
	require.ErrorIs(t, err, auth.ErrWebAuthnDisabled)

	_, err = NewAuthenticator(newTestEnv(t, &fakeWebAuthn{beginLogErr: errBoom}).deps).BeginPasskeyLogin(t.Context())
	require.ErrorIs(t, err, errBoom)
}

func TestFinishPasskeyLogin_IssuesSessionAndUnlocksWithPRF(t *testing.T) {
	fake := &fakeWebAuthn{loginUser: "alex", loginCredID: []byte{1, 2, 3}, loginPRF: bytes.Repeat([]byte{4}, 32)}
	e := newTestEnv(t, fake)
	credential := json.RawMessage(`{"ceremonyId":"ceremony-1","id":"abc"}`)

	sess, err := NewAuthenticator(e.deps).FinishPasskeyLogin(t.Context(), "ceremony-1", credential)

	require.NoError(t, err)
	require.Equal(t, "ceremony-1", fake.gotCeremonyID)
	require.Equal(t, []byte(credential), fake.gotBody, "the browser body reaches webauthn unchanged")
	require.Equal(t, auth.User{Username: "alex", FullName: "Alex"}, sess.User)
	require.True(t, sess.KeyBearing, "PRF output on a first login bootstraps the key")
	require.True(t, e.keyUnlocked("alex"))
}

func TestFinishPasskeyLogin_NoPRFUnlocksNothing(t *testing.T) {
	e := newTestEnv(t, &fakeWebAuthn{loginUser: "alex", loginCredID: []byte{1}})

	sess, err := NewAuthenticator(e.deps).FinishPasskeyLogin(t.Context(), "c", json.RawMessage(`{}`))

	require.NoError(t, err)
	require.False(t, sess.KeyBearing)
}

func TestFinishPasskeyLogin_PRFUnlockFailureStillLogsIn(t *testing.T) {
	e := newTestEnv(t, &fakeWebAuthn{loginUser: "alex", loginCredID: []byte{1}, loginPRF: []byte{2}})
	e.deps.Keyring = failingKeyring{Keyring: e.keyring}

	_, err := NewAuthenticator(e.deps).FinishPasskeyLogin(t.Context(), "c", json.RawMessage(`{}`))

	require.NoError(t, err)
	require.Contains(t, e.log.String(), "keyring: unlock with prf failed")
}

func TestFinishPasskeyLogin_CeremonyFailureKeepsMessage(t *testing.T) {
	inner := errors.New("webauthn: login ceremony expired or not found")
	e := newTestEnv(t, &fakeWebAuthn{loginErr: inner})

	_, err := NewAuthenticator(e.deps).FinishPasskeyLogin(t.Context(), "c", json.RawMessage(`{}`))

	require.ErrorIs(t, err, auth.ErrInvalidAssertion)
	require.Equal(t, inner.Error(), err.Error(), "the 401 body text stays what it was")
}

func TestFinishPasskeyLogin_UnconfiguredUserIsInternal(t *testing.T) {
	e := newTestEnv(t, &fakeWebAuthn{loginUser: "ghost", loginCredID: []byte{1}, loginPRF: []byte{2}})

	_, err := NewAuthenticator(e.deps).FinishPasskeyLogin(t.Context(), "c", json.RawMessage(`{}`))

	require.ErrorIs(t, err, auth.ErrInternal)
	require.False(t, e.keyUnlocked("ghost"), "no unlock for a user the registry doesn't know")
}

func TestFinishPasskeyLogin_Disabled(t *testing.T) {
	_, err := NewAuthenticator(newTestEnv(t, nil).deps).FinishPasskeyLogin(t.Context(), "c", nil)
	require.ErrorIs(t, err, auth.ErrWebAuthnDisabled)
}

func TestLogout_LocksKeyAndDestroysSession(t *testing.T) {
	e := newTestEnv(t, nil)
	a := NewAuthenticator(e.deps)
	sess, err := a.LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)

	require.NoError(t, a.Logout(t.Context(), sess.Token))

	_, ok := e.deps.Sessions.Validate(sess.Token)
	require.False(t, ok)
	require.False(t, e.keyUnlocked("alex"))
	require.NoError(t, a.Logout(t.Context(), sess.Token), "idempotent")
	require.NoError(t, a.Logout(t.Context(), ""), "idempotent")
}

// Edge E1: today's semantics, not miranda-auth's lock-on-last-session.
func TestLogout_LocksKeyEvenWithAnotherSessionLive(t *testing.T) {
	e := newTestEnv(t, nil)
	a := NewAuthenticator(e.deps)
	first, err := a.LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)
	second, err := a.LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)

	require.NoError(t, a.Logout(t.Context(), first.Token))

	_, ok := e.deps.Sessions.Validate(second.Token)
	require.True(t, ok)
	require.False(t, e.keyUnlocked("alex"))
}

// Edge E2: an expired session's logout locks nothing.
func TestLogout_ExpiredSessionLeavesKeyUnlocked(t *testing.T) {
	e := newTestEnv(t, nil)
	e.deps.Sessions = session.NewStore(-time.Second)
	a := NewAuthenticator(e.deps)
	sess, err := a.LoginPassword(t.Context(), "alex", testPassword)
	require.NoError(t, err)

	require.NoError(t, a.Logout(t.Context(), sess.Token))

	require.True(t, e.keyUnlocked("alex"))
}
