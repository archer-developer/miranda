package authclient

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
)

// login returns a live session token for alex.
func login(t *testing.T, c *Client) string {
	t.Helper()
	sess, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.NoError(t, err)
	return sess.Token
}

// §5.2 row 4: register/begin sends the cookie's token and unwraps
// public_key_options.
func TestBeginRegistration_RelayShape(t *testing.T) {
	s, c := fake(t)
	token := login(t, c)

	options, err := c.BeginRegistration(context.Background(), token)
	require.NoError(t, err)
	require.JSONEq(t, `{"publicKey":{"challenge":"cmVn"}}`, string(options))
	require.JSONEq(t, `{"session_token":"`+token+`"}`, string(s.Requests(http.MethodPost, "/v1/webauthn/register/begin")[0]))
}

// §5.2 row 5: register/finish moves the browser's sibling nickname into
// its own field.
func TestFinishRegistration_RelayShape(t *testing.T) {
	s, c := fake(t)
	token := login(t, c)

	browser := json.RawMessage(`{"id":"cred","response":{"attestationObject":"o"},"nickname":"iPhone"}`)
	info, err := c.FinishRegistration(context.Background(), token, browser, "iPhone")
	require.NoError(t, err)
	require.Equal(t, auth.CredentialInfo{ID: "Y3JlZC0x", Nickname: "iPhone", Transports: "internal", CreatedAt: "2026-12-11T10:00:00Z"}, info)
	require.JSONEq(t,
		`{"session_token":"`+token+`","credential":{"id":"cred","response":{"attestationObject":"o"}},"nickname":"iPhone"}`,
		string(s.Requests(http.MethodPost, "/v1/webauthn/register/finish")[0]))
}

// §5.2 rows 6 and 7: probe-begin sends credential_id (base64url);
// probe-finish drops the browser's sibling credentialId.
func TestProbe_RelayShapes(t *testing.T) {
	s, c := fake(t)
	token := login(t, c)

	options, err := c.BeginProbe(context.Background(), token, []byte{0xfb, 0xff})
	require.NoError(t, err)
	require.JSONEq(t, `{"publicKey":{"challenge":"cHJvYmU"}}`, string(options))
	require.JSONEq(t, `{"session_token":"`+token+`","credential_id":"-_8"}`, string(s.Requests(http.MethodPost, "/v1/webauthn/register/probe-begin")[0]))

	require.NoError(t, c.FinishProbe(context.Background(), token, json.RawMessage(`{"id":"cred","credentialId":"-_8"}`)))
	require.JSONEq(t, `{"session_token":"`+token+`","credential":{"id":"cred"}}`, string(s.Requests(http.MethodPost, "/v1/webauthn/register/probe-finish")[0]))
}

func TestFinishProbe_ErrorsKeepTheirSentinels(t *testing.T) {
	for code, sentinel := range map[string]error{"NO_PRF": auth.ErrNoPRF, "SLOT_FAILED": auth.ErrSlotFailed, "PROBE_FAILED": auth.ErrProbeFailed, "ORIGIN_NOT_ALLOWED": auth.ErrOriginNotAllowed} {
		s, c := fake(t)
		token := login(t, c)
		s.Respond(http.MethodPost, "/v1/webauthn/register/probe-finish", authtest.Response{Status: 409, Body: `{"error":{"code":"` + code + `","message":"m"}}`})
		require.ErrorIs(t, c.FinishProbe(context.Background(), token, json.RawMessage(`{"id":"cred"}`)), sentinel, code)
	}
}

// §5.2 row 8: the list is unwrapped; none is nil (the browser saw null
// before and still does).
func TestListCredentials_RelayShape(t *testing.T) {
	s, c := fake(t)
	token := login(t, c)

	list, err := c.ListCredentials(context.Background(), token)
	require.NoError(t, err)
	require.Nil(t, list)

	s.Respond(http.MethodPost, "/v1/webauthn/credentials/list", authtest.Response{Status: 200,
		Body: `{"credentials":[{"id":"a","nickname":"n","transports":"usb","created_at":"c","last_used_at":"l"}]}`})
	list, err = c.ListCredentials(context.Background(), token)
	require.NoError(t, err)
	require.Equal(t, []auth.CredentialInfo{{ID: "a", Nickname: "n", Transports: "usb", CreatedAt: "c", LastUsedAt: "l"}}, list)
	require.JSONEq(t, `{"session_token":"`+token+`"}`, string(s.Requests(http.MethodPost, "/v1/webauthn/credentials/list")[0]))
}

// §5.2 row 9: the path id becomes credential_id; LAST_KEY_SLOT is
// ErrLastKeySlot.
func TestDeleteCredential_RelayShapeAndLastKeySlot(t *testing.T) {
	s, c := fake(t)
	token := login(t, c)

	require.NoError(t, c.DeleteCredential(context.Background(), token, []byte{0xfb, 0xff}))
	require.JSONEq(t, `{"session_token":"`+token+`","credential_id":"-_8"}`, string(s.Requests(http.MethodPost, "/v1/webauthn/credentials/delete")[0]))

	s.Respond(http.MethodPost, "/v1/webauthn/credentials/delete", authtest.Response{Status: 409, Body: `{"error":{"code":"LAST_KEY_SLOT","message":"m"}}`})
	require.ErrorIs(t, c.DeleteCredential(context.Background(), token, []byte{1}), auth.ErrLastKeySlot)
}

func TestPasskeys_DeadSessionAndDisabled(t *testing.T) {
	s, c := fake(t)
	_, err := c.BeginRegistration(context.Background(), "dead")
	require.ErrorIs(t, err, auth.ErrInvalidSession)

	s.SetWebAuthn(false)
	_, err = c.ListCredentials(context.Background(), login(t, c))
	require.ErrorIs(t, err, auth.ErrWebAuthnDisabled)
}

// A session miranda-auth has ended (a restart, the reaper) but Validate
// still has cached: the first passkey call that hears INVALID_SESSION
// evicts it, so the page guard agrees with the API at once.
func TestPasskeys_InvalidSessionEvictsTheCachedSession(t *testing.T) {
	s, c := fake(t)
	token := login(t, c) // primes the cache
	_, err := c.Validate(context.Background(), token)
	require.NoError(t, err)

	s.Expire(token)
	s.Respond(http.MethodPost, "/v1/webauthn/credentials/list", authtest.Response{Status: 401, Body: `{"error":{"code":"INVALID_SESSION","message":"m"}}`})
	_, err = c.ListCredentials(context.Background(), token)
	require.ErrorIs(t, err, auth.ErrInvalidSession)

	_, err = c.Validate(context.Background(), token)
	require.ErrorIs(t, err, auth.ErrInvalidSession, "not served from the cache")
	require.Equal(t, 1, s.Calls(http.MethodPost, "/v1/sessions/introspect"))
}
