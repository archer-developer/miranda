package authtest

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type caller struct {
	t    *testing.T
	s    *Server
	http *http.Client
}

func newCaller(t *testing.T) *caller {
	s := New(t)
	pool := x509.NewCertPool()
	require.True(t, pool.AppendCertsFromPEM(s.CertPEM))
	return &caller{t: t, s: s, http: &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}}
}

// call sends body (may be "") and returns the status and response body.
func (c *caller) call(method, path, body, token string) (int, string) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.s.URL+path, strings.NewReader(body))
	require.NoError(c.t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.http.Do(req)
	require.NoError(c.t, err)
	defer func() { _ = resp.Body.Close() }()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out)
}

func TestServer_ChecksTheClientToken(t *testing.T) {
	c := newCaller(t)
	status, body := c.call(http.MethodGet, "/v1/info", "", "wrong")
	require.Equal(t, http.StatusUnauthorized, status)
	require.Contains(t, body, `"UNAUTHORIZED_CLIENT"`)

	for _, header := range []string{"", "bearer " + c.s.Token} {
		req, err := http.NewRequest(http.MethodGet, c.s.URL+"/v1/info", nil)
		require.NoError(t, err)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		resp, err := c.http.Do(req)
		require.NoError(t, err)
		out, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		require.Equal(t, http.StatusUnauthorized, resp.StatusCode, "header %q", header)
		require.Contains(t, string(out), `"UNAUTHORIZED_CLIENT"`)
	}
}

func TestServer_DecodesStrictly(t *testing.T) {
	c := newCaller(t)
	c.s.AddUser("alex", "Alex", "pw")
	status, body := c.call(http.MethodPost, "/v1/login/password", `{"username":"alex","password":"pw","ceremonyId":"x"}`, c.s.Token)
	require.Equal(t, http.StatusBadRequest, status)
	require.Contains(t, body, `"BAD_REQUEST"`)
	for _, trailing := range []string{`{"username":"alex"}}`, `{"username":"alex"}]`} {
		status, _ = c.call(http.MethodPost, "/v1/login/password", trailing, c.s.Token)
		require.Equal(t, http.StatusBadRequest, status, trailing)
	}
	status, _ = c.call(http.MethodPost, "/v1/webauthn/login/begin", `{}`, c.s.Token)
	require.Equal(t, http.StatusBadRequest, status, "login/begin takes no body")
}

func TestServer_SessionAndKeyLifecycle(t *testing.T) {
	c := newCaller(t)
	c.s.AddUser("alex", "Alex", "pw")

	status, body := c.call(http.MethodPost, "/v1/login/password", `{"username":"alex","password":"pw"}`, c.s.Token)
	require.Equal(t, http.StatusOK, status)
	var login struct {
		SessionToken string `json:"session_token"`
		KeyBearing   bool   `json:"key_bearing"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &login))
	require.True(t, login.KeyBearing)
	require.True(t, c.s.KeyUnlocked("alex"))

	_, body = c.call(http.MethodPost, "/v1/sessions/introspect", `{"session_token":"`+login.SessionToken+`"}`, c.s.Token)
	require.Contains(t, body, `"active":true`)
	status, _ = c.call(http.MethodGet, "/v1/keys/alex", "", c.s.Token)
	require.Equal(t, http.StatusOK, status)

	_, body = c.call(http.MethodPost, "/v1/logout", `{"session_token":"`+login.SessionToken+`"}`, c.s.Token)
	require.JSONEq(t, `{}`, body)
	require.False(t, c.s.KeyUnlocked("alex"), "the last key-bearing session ended")
	status, body = c.call(http.MethodGet, "/v1/keys/alex", "", c.s.Token)
	require.Equal(t, http.StatusConflict, status)
	require.Contains(t, body, `"KEY_LOCKED"`)
	_, body = c.call(http.MethodPost, "/v1/sessions/introspect", `{"session_token":"`+login.SessionToken+`"}`, c.s.Token)
	require.JSONEq(t, `{"active":false}`, body)
}

func TestServer_RespondDownAndWebAuthnSwitch(t *testing.T) {
	c := newCaller(t)
	c.s.Respond(http.MethodGet, "/v1/info", Response{Status: 500, Body: `{"error":{"code":"INTERNAL","message":"m"}}`})
	status, _ := c.call(http.MethodGet, "/v1/info", "", c.s.Token)
	require.Equal(t, 500, status)
	require.Equal(t, 1, c.s.Calls(http.MethodGet, "/v1/info"))

	c.s.SetWebAuthn(false)
	status, body := c.call(http.MethodPost, "/v1/webauthn/login/begin", "", c.s.Token)
	require.Equal(t, http.StatusNotFound, status)
	require.Contains(t, body, `"WEBAUTHN_DISABLED"`)

	c.s.SetDown(true)
	req, err := http.NewRequest(http.MethodGet, c.s.URL+"/v1/info", nil)
	require.NoError(t, err)
	resp, err := c.http.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	require.Error(t, err, "down: the connection closes without an answer")
}

func TestServer_CreatedUserHasNoPassword(t *testing.T) {
	c := newCaller(t)
	token, err := c.s.Create("ghost") // unknown: added without a password
	require.NoError(t, err)
	require.NotEmpty(t, token)

	for _, password := range []string{"", "pw"} {
		status, body := c.call(http.MethodPost, "/v1/login/password", `{"username":"ghost","password":"`+password+`"}`, c.s.Token)
		require.Equal(t, http.StatusUnauthorized, status, "password %q", password)
		require.Contains(t, body, `"INVALID_CREDENTIALS"`)
	}
	status, body := c.call(http.MethodGet, "/v1/keys/ghost", "", c.s.Token)
	require.Equal(t, http.StatusConflict, status)
	require.Contains(t, body, `"KEY_LOCKED"`)
}

func TestServer_CreateRejectsAnEmptyUsername(t *testing.T) {
	s := New(t)
	_, err := s.Create("")
	require.Error(t, err)
}
