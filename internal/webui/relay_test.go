package webui

// Plan C: every row of the extraction plan's §5.2 relay table, end to end:
// the browser's request into the web UI, the body miranda-auth receives
// (authtest decodes strictly, as miranda-auth does) and what the browser
// gets back.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/users"
)

type relayStack struct {
	h    *Handler
	auth *authtest.Server
}

// newRelayStack is the web UI over authclient over the fake service, with
// one user, alex/"pw", known to both.
func newRelayStack(t *testing.T) *relayStack {
	t.Helper()
	s := authtest.New(t)
	s.AddUser("alex", "Alex", "pw")
	c, err := authclient.New(authclient.Options{URL: s.URL, Token: s.Token, CACertPEM: s.CertPEM})
	require.NoError(t, err)
	registry, err := users.NewRegistry([]config.UserConfig{{Username: "alex", FullName: "Alex", Language: "en"}})
	require.NoError(t, err)
	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil, c, c, c, registry, "ru", "", testLogger())
	require.NoError(t, err)
	return &relayStack{h: h, auth: s}
}

func (r *relayStack) serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec
}

// session logs alex in through the service and returns the token.
func (r *relayStack) session(t *testing.T) string {
	t.Helper()
	token, err := r.auth.Create("alex")
	require.NoError(t, err)
	return token
}

// call sends body with the session cookie token (none when empty).
func (r *relayStack) call(method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	return r.serve(req)
}

// lastBody is the body miranda-auth received last on path.
func (r *relayStack) lastBody(t *testing.T, path string) string {
	t.Helper()
	bodies := r.auth.Requests(http.MethodPost, path)
	require.NotEmpty(t, bodies, path)
	return string(bodies[len(bodies)-1])
}

func TestRelay_PasswordLogin(t *testing.T) {
	r := newRelayStack(t)

	rec := postLoginForm(r.h, "alex", "pw")
	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/", rec.Header().Get("Location"))
	require.JSONEq(t, `{"username":"alex","password":"pw"}`, r.lastBody(t, "/v1/login/password"))
	cookie := setCookie(rec, auth.CookieName)
	require.Regexp(t, `^miranda_session=[A-Za-z0-9_-]{43}; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax$`, cookie)

	rec = postLoginForm(r.h, "alex", "wrong")
	require.Equal(t, "/login?error=1", rec.Header().Get("Location"), "INVALID_CREDENTIALS")

	r.auth.Respond(http.MethodPost, "/v1/login/password", authtest.Response{
		Status: 429, Body: `{"error":{"code":"RATE_LIMITED","message":"m"}}`, Header: map[string]string{"Retry-After": "840"},
	})
	rec = postLoginForm(r.h, "alex", "wrong")
	require.Equal(t, "/login?error=rate_limited&retry=14", rec.Header().Get("Location"))
}

// An oversized username, password or form is a wrong-password answer
// decided in Miranda: miranda-auth would refuse the body (400 BAD_REQUEST
// over its 64 KB limit, which reads as misconfiguration, i.e. an outage),
// and no failure must count against the user's rate limit. A login just
// under the limits still reaches the service.
func TestRelay_PasswordLogin_OversizedNeverReachesTheService(t *testing.T) {
	r := newRelayStack(t)
	cases := map[string]url.Values{
		"username over 256 bytes":  {"username": {strings.Repeat("a", maxLoginUsernameBytes+1)}, "password": {"pw"}},
		"password over 4096 bytes": {"username": {"alex"}, "password": {strings.Repeat("p", maxLoginPasswordBytes+1)}},
		// Both fields within their caps; the body is not.
		"form over 16 KB": {"username": {"alex"}, "password": {"pw"}, "padding": {strings.Repeat("x", maxLoginFormBytes)}},
	}
	for name, form := range cases {
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := r.serve(req)
		require.Equal(t, http.StatusSeeOther, rec.Code, name)
		require.Equal(t, "/login?error=1", rec.Header().Get("Location"), name)
	}
	require.Zero(t, r.auth.Calls(http.MethodPost, "/v1/login/password"), "no oversized login reaches miranda-auth")

	rec := postLoginForm(r.h, strings.Repeat("a", maxLoginUsernameBytes), strings.Repeat("p", maxLoginPasswordBytes))
	require.Equal(t, "/login?error=1", rec.Header().Get("Location"), "an unknown user, answered by the service")
	require.Equal(t, 1, r.auth.Calls(http.MethodPost, "/v1/login/password"), "at the limits the login is sent")
	rec = postLoginForm(r.h, "alex", "pw")
	require.Equal(t, "/", rec.Header().Get("Location"), "a normal login is unaffected")
}

func TestRelay_PasskeyLogin(t *testing.T) {
	r := newRelayStack(t)
	r.auth.SetPasskeyUser("alex")

	begin := r.call(http.MethodPost, "/api/webauthn/login/begin", "", "")
	require.Equal(t, http.StatusOK, begin.Code)
	require.JSONEq(t, `{"ceremonyId":"ceremony-1","publicKey":{"challenge":"Y2hhbGxlbmdl"}}`, begin.Body.String())

	finish := r.call(http.MethodPost, "/api/webauthn/login/finish", "",
		`{"id":"cred","type":"public-key","response":{"clientDataJSON":"e30"},"ceremonyId":"ceremony-1"}`)
	require.Equal(t, http.StatusOK, finish.Code)
	require.JSONEq(t, `{"redirect":"/"}`, finish.Body.String())
	require.NotEmpty(t, setCookie(finish, auth.CookieName))
	require.JSONEq(t, `{"challenge_id":"ceremony-1","credential":{"id":"cred","type":"public-key","response":{"clientDataJSON":"e30"}}}`,
		r.lastBody(t, "/v1/webauthn/login/finish"))

	for code, status := range map[string]int{"ORIGIN_NOT_ALLOWED": 403, "INVALID_CEREMONY": 401, "INVALID_ASSERTION": 401, "BAD_CREDENTIAL": 400} {
		r.auth.Respond(http.MethodPost, "/v1/webauthn/login/finish", authtest.Response{Status: 400, Body: `{"error":{"code":"` + code + `","message":"m"}}`})
		rec := r.call(http.MethodPost, "/api/webauthn/login/finish", "", `{"id":"cred","ceremonyId":"ceremony-1"}`)
		require.Equal(t, status, rec.Code, code)
		require.Empty(t, setCookie(rec, auth.CookieName), code)
	}

	calls := r.auth.Calls(http.MethodPost, "/v1/webauthn/login/finish")
	rec := r.call(http.MethodPost, "/api/webauthn/login/finish", "", `{"id":"cred","type":"public-key"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Equal(t, "missing ceremonyId\n", rec.Body.String())
	require.Equal(t, calls, r.auth.Calls(http.MethodPost, "/v1/webauthn/login/finish"), "no ceremony id, no request")
}

func TestRelay_Registration(t *testing.T) {
	r := newRelayStack(t)
	token := r.session(t)

	begin := r.call(http.MethodPost, "/api/webauthn/register/begin", token, "")
	require.Equal(t, http.StatusOK, begin.Code)
	require.JSONEq(t, `{"publicKey":{"challenge":"cmVn"}}`, begin.Body.String())
	require.JSONEq(t, `{"session_token":"`+token+`"}`, r.lastBody(t, "/v1/webauthn/register/begin"))

	finish := r.call(http.MethodPost, "/api/webauthn/register/finish", token,
		`{"id":"cred","response":{"attestationObject":"o"},"nickname":"iPhone"}`)
	require.Equal(t, http.StatusOK, finish.Code)
	require.JSONEq(t, `{"id":"Y3JlZC0x","nickname":"iPhone","transports":"internal","created_at":"2026-12-11T10:00:00Z"}`, finish.Body.String())
	require.JSONEq(t, `{"session_token":"`+token+`","credential":{"id":"cred","response":{"attestationObject":"o"}},"nickname":"iPhone"}`,
		r.lastBody(t, "/v1/webauthn/register/finish"))

	r.auth.Respond(http.MethodPost, "/v1/webauthn/register/finish", authtest.Response{Status: 400, Body: `{"error":{"code":"REGISTRATION_FAILED","message":"m"}}`})
	failed := r.call(http.MethodPost, "/api/webauthn/register/finish", token, `{"id":"cred","response":{"attestationObject":"o"}}`)
	require.Equal(t, http.StatusBadRequest, failed.Code)
	require.Equal(t, "registration failed: m\n", failed.Body.String())
}

func TestRelay_Probe(t *testing.T) {
	r := newRelayStack(t)
	token := r.session(t)

	begin := r.call(http.MethodPost, "/api/webauthn/register/probe-begin", token, `{"credentialId":"-_8"}`)
	require.Equal(t, http.StatusOK, begin.Code)
	require.JSONEq(t, `{"publicKey":{"challenge":"cHJvYmU"}}`, begin.Body.String())
	require.JSONEq(t, `{"session_token":"`+token+`","credential_id":"-_8"}`, r.lastBody(t, "/v1/webauthn/register/probe-begin"))

	finish := r.call(http.MethodPost, "/api/webauthn/register/probe-finish", token, `{"id":"cred","credentialId":"-_8"}`)
	require.Equal(t, http.StatusNoContent, finish.Code)
	require.JSONEq(t, `{"session_token":"`+token+`","credential":{"id":"cred"}}`, r.lastBody(t, "/v1/webauthn/register/probe-finish"))

	for code, status := range map[string]int{"NO_PRF": 422, "SLOT_FAILED": 409, "PROBE_FAILED": 400} {
		r.auth.Respond(http.MethodPost, "/v1/webauthn/register/probe-finish", authtest.Response{Status: 400, Body: `{"error":{"code":"` + code + `","message":"m"}}`})
		require.Equal(t, status, r.call(http.MethodPost, "/api/webauthn/register/probe-finish", token, `{"id":"cred","credentialId":"-_8"}`).Code, code)
	}
	r.auth.Respond(http.MethodPost, "/v1/webauthn/register/probe-begin", authtest.Response{Status: 404, Body: `{"error":{"code":"UNKNOWN_CREDENTIAL","message":"m"}}`})
	require.Equal(t, http.StatusNotFound, r.call(http.MethodPost, "/api/webauthn/register/probe-begin", token, `{"credentialId":"-_8"}`).Code)
}

func TestRelay_ListAndDelete(t *testing.T) {
	r := newRelayStack(t)
	token := r.session(t)

	list := r.call(http.MethodGet, "/api/webauthn/credentials", token, "")
	require.Equal(t, http.StatusOK, list.Code)
	require.Equal(t, "null\n", list.Body.String(), "none is null, as before")
	require.JSONEq(t, `{"session_token":"`+token+`"}`, r.lastBody(t, "/v1/webauthn/credentials/list"))

	r.auth.Respond(http.MethodPost, "/v1/webauthn/credentials/list", authtest.Response{Status: 200,
		Body: `{"credentials":[{"id":"AQID","nickname":"iPhone","transports":"internal","created_at":"c"}]}`})
	list = r.call(http.MethodGet, "/api/webauthn/credentials", token, "")
	require.JSONEq(t, `[{"id":"AQID","nickname":"iPhone","transports":"internal","created_at":"c"}]`, list.Body.String(), "a bare array")

	del := r.call(http.MethodDelete, "/api/webauthn/credentials/-_8", token, "")
	require.Equal(t, http.StatusNoContent, del.Code)
	require.JSONEq(t, `{"session_token":"`+token+`","credential_id":"-_8"}`, r.lastBody(t, "/v1/webauthn/credentials/delete"))

	r.auth.Respond(http.MethodPost, "/v1/webauthn/credentials/delete", authtest.Response{Status: 409, Body: `{"error":{"code":"LAST_KEY_SLOT","message":"m"}}`})
	del = r.call(http.MethodDelete, "/api/webauthn/credentials/-_8", token, "")
	require.Equal(t, http.StatusConflict, del.Code)

	calls := r.auth.Calls(http.MethodPost, "/v1/webauthn/credentials/delete")
	del = r.call(http.MethodDelete, "/api/webauthn/credentials/!!", token, "")
	require.Equal(t, http.StatusBadRequest, del.Code)
	require.Equal(t, "invalid credential id\n", del.Body.String())
	require.Equal(t, calls, r.auth.Calls(http.MethodPost, "/v1/webauthn/credentials/delete"), "an id that is no base64url is never sent")
}

// A cookie miranda-auth doesn't know is a logout; an outage is a 502 that
// keeps the cookie (B-10 over the real client).
func TestRelay_SessionCheck(t *testing.T) {
	r := newRelayStack(t)
	token := r.session(t)

	require.Equal(t, http.StatusNoContent, r.call(http.MethodGet, "/api/session", token, "").Code)
	require.JSONEq(t, `{"session_token":"`+token+`"}`, r.lastBody(t, "/v1/sessions/introspect"))
	require.Equal(t, http.StatusUnauthorized, r.call(http.MethodGet, "/api/session", "unknown", "").Code)

	r.auth.SetDown(true)
	other := "not-cached-yet"
	rec := r.call(http.MethodGet, "/api/session", other, "")
	require.Equal(t, http.StatusBadGateway, rec.Code)
	require.Empty(t, rec.Header().Values("Set-Cookie"))
	require.Equal(t, http.StatusNoContent, r.call(http.MethodGet, "/api/session", token, "").Code, "cached within 60 s")
}

// Logout ends the session in miranda-auth and the cookie stops working at
// once (B-19 through the web UI).
func TestRelay_Logout(t *testing.T) {
	r := newRelayStack(t)
	token := sessionToken(t, postLoginForm(r.h, "alex", "pw"))
	require.True(t, r.auth.KeyUnlocked("alex"))

	rec := r.call(http.MethodPost, "/logout", token, "")
	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.JSONEq(t, `{"session_token":"`+token+`"}`, r.lastBody(t, "/v1/logout"))
	require.False(t, r.auth.KeyUnlocked("alex"))
	require.Equal(t, http.StatusUnauthorized, r.call(http.MethodGet, "/api/session", token, "").Code)
}
