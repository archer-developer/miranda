package webui

// Tests for what the web UI does with the auth seam's answers that the
// local implementation never gives (ErrUnavailable and the other backend
// errors, a failing Info, a session for a user the registry doesn't know)
// — Plan C's remote client will — plus the cookie lifetime and the login
// options splice.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/users"
)

// stubAuth implements all three auth interfaces with canned answers.
type stubAuth struct {
	info        auth.Info
	infoErr     error
	infoCalls   int
	login       auth.Session
	loginErr    error
	logoutErr   error
	validate    auth.Session
	validateErr error
	passkeyErr  error
	loggedOut   []string
}

func (s *stubAuth) Info(context.Context) (auth.Info, error) {
	s.infoCalls++
	return s.info, s.infoErr
}
func (s *stubAuth) Users(context.Context) ([]auth.User, error) { return nil, nil }
func (s *stubAuth) LoginPassword(context.Context, string, string) (auth.Session, error) {
	return s.login, s.loginErr
}
func (s *stubAuth) BeginPasskeyLogin(context.Context) (auth.Ceremony, error) {
	return auth.Ceremony{}, s.passkeyErr
}
func (s *stubAuth) FinishPasskeyLogin(context.Context, string, json.RawMessage) (auth.Session, error) {
	return s.login, s.loginErr
}
func (s *stubAuth) Logout(_ context.Context, token string) error {
	s.loggedOut = append(s.loggedOut, token)
	return s.logoutErr
}
func (s *stubAuth) Validate(context.Context, string) (auth.Session, error) {
	return s.validate, s.validateErr
}
func (s *stubAuth) BeginRegistration(context.Context, string) (json.RawMessage, error) {
	return nil, s.passkeyErr
}
func (s *stubAuth) FinishRegistration(context.Context, string, json.RawMessage, string) (auth.CredentialInfo, error) {
	return auth.CredentialInfo{}, s.passkeyErr
}
func (s *stubAuth) BeginProbe(context.Context, string, []byte) (json.RawMessage, error) {
	return nil, s.passkeyErr
}
func (s *stubAuth) FinishProbe(context.Context, string, json.RawMessage) error { return s.passkeyErr }
func (s *stubAuth) ListCredentials(context.Context, string) ([]auth.CredentialInfo, error) {
	return nil, s.passkeyErr
}
func (s *stubAuth) DeleteCredential(context.Context, string, []byte) error { return s.passkeyErr }

func newStubHandler(t *testing.T, stub *stubAuth) *Handler {
	t.Helper()
	registry, err := users.NewRegistry([]config.UserConfig{{Username: "alex", FullName: "Alex", Language: "en"}})
	require.NoError(t, err)
	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil, stub, stub, stub, registry, "ru", "", testLogger())
	require.NoError(t, err)
	return h
}

func stubRequest(method, target string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(`{"credentialId":"AQID"}`))
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "tok"})
	return req
}

func serveStub(h *Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// backendErrors are the session-check failures that are not
// ErrInvalidSession: the session's state is unknown.
var backendErrors = []error{
	auth.ErrUnavailable,
	auth.Wrap(auth.ErrInternal, errors.New("boom")),
	&auth.RateLimitedError{RetryAfter: time.Minute},
}

func TestSessionCheckFailure_Is502NeverALogout(t *testing.T) {
	for _, backendErr := range backendErrors {
		h := newStubHandler(t, &stubAuth{validateErr: backendErr})

		page := serveStub(h, stubRequest(http.MethodGet, "/"))
		require.Equal(t, http.StatusBadGateway, page.Code, "not a redirect to /login: %v", backendErr)
		require.Equal(t, "auth service unavailable\n", page.Body.String())
		require.Empty(t, page.Header().Values("Set-Cookie"), "the cookie stays")

		api := serveStub(h, stubRequest(http.MethodGet, "/api/session"))
		require.Equal(t, http.StatusBadGateway, api.Code, "not a 401, which auth-fetch.js treats as logged out: %v", backendErr)
		require.Empty(t, api.Header().Values("Set-Cookie"))

		login := serveStub(h, stubRequest(http.MethodGet, "/login"))
		require.Equal(t, http.StatusBadGateway, login.Code, "the login page renders, as a 502 (Plan C)")
		require.Contains(t, login.Body.String(), bannerUnavailable)
		require.Empty(t, login.Header().Values("Set-Cookie"))
	}
}

func TestSessionCheck_InvalidSessionIsStillALogout(t *testing.T) {
	h := newStubHandler(t, &stubAuth{validateErr: auth.ErrInvalidSession})

	page := serveStub(h, stubRequest(http.MethodGet, "/"))
	require.Equal(t, http.StatusSeeOther, page.Code)
	require.Equal(t, "/login", page.Header().Get("Location"))
	require.Equal(t, http.StatusUnauthorized, serveStub(h, stubRequest(http.MethodGet, "/api/session")).Code)
}

func TestLogout_BackendFailureKeepsTheCookie(t *testing.T) {
	for _, backendErr := range backendErrors {
		stub := &stubAuth{logoutErr: backendErr}
		h := newStubHandler(t, stub)

		rec := serveStub(h, stubRequest(http.MethodPost, "/logout"))

		require.Equal(t, http.StatusBadGateway, rec.Code, "%v", backendErr)
		require.Empty(t, rec.Header().Values("Set-Cookie"), "the session may still be live: the cookie stays")
		require.Equal(t, []string{"tok"}, stub.loggedOut)
	}
}

func TestLogout_InvalidSessionClearsTheCookie(t *testing.T) {
	h := newStubHandler(t, &stubAuth{logoutErr: auth.ErrInvalidSession})

	rec := serveStub(h, stubRequest(http.MethodPost, "/logout"))

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/login", rec.Header().Get("Location"))
	require.Equal(t, []string{"miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax"}, rec.Header().Values("Set-Cookie"))
}

func postLoginForm(h *Handler, username, password string) *httptest.ResponseRecorder {
	form := url.Values{"username": {username}, "password": {password}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return serveStub(h, req)
}

func TestPasswordLogin_UnavailableShowsTheServiceMessage(t *testing.T) {
	h := newStubHandler(t, &stubAuth{loginErr: auth.ErrUnavailable})

	rec := postLoginForm(h, "alex", "x")

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/login?error=unavailable", rec.Header().Get("Location"))
	require.Empty(t, rec.Header().Values("Set-Cookie"))

	// The alert box's text; every string is also in the page's i18n JSON.
	const unavailable = "<span>Сервис авторизации недоступен. Попробуйте позже.</span>"
	const wrongPassword = "<span>Неверное имя пользователя или пароль.</span>"
	page := serveStub(h, httptest.NewRequest(http.MethodGet, "/login?error=unavailable", nil)) // default language ru
	require.Equal(t, http.StatusOK, page.Code)
	require.Contains(t, page.Body.String(), unavailable)
	require.NotContains(t, page.Body.String(), wrongPassword)

	wrong := serveStub(h, httptest.NewRequest(http.MethodGet, "/login?error=1", nil))
	require.Contains(t, wrong.Body.String(), wrongPassword)
	require.NotContains(t, wrong.Body.String(), unavailable)
}

func TestPasswordLogin_WrongPasswordIsStillError1(t *testing.T) {
	h := newStubHandler(t, &stubAuth{loginErr: auth.ErrInvalidCredentials})

	require.Equal(t, "/login?error=1", postLoginForm(h, "alex", "x").Header().Get("Location"))
}

func TestPasskeyLogin_UnavailableIs502(t *testing.T) {
	h := newStubHandler(t, &stubAuth{info: auth.Info{WebAuthnEnabled: true}, loginErr: auth.ErrUnavailable})

	req := httptest.NewRequest(http.MethodPost, "/api/webauthn/login/finish", strings.NewReader(`{"ceremonyId":"c"}`))
	rec := serveStub(h, req)

	require.Equal(t, http.StatusBadGateway, rec.Code, "login.js shows the service message for a 502")
	require.Equal(t, "auth service unavailable\n", rec.Body.String())
	require.Empty(t, rec.Header().Values("Set-Cookie"))
}

func TestAuthUnavailable_PasskeyEndpointsAre502(t *testing.T) {
	stub := &stubAuth{
		info:       auth.Info{WebAuthnEnabled: true},
		validate:   auth.Session{User: auth.User{Username: "alex"}},
		passkeyErr: auth.ErrUnavailable,
	}
	h := newStubHandler(t, stub)

	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/webauthn/register/begin"},
		{http.MethodPost, "/api/webauthn/register/finish"},
		{http.MethodPost, "/api/webauthn/register/probe-begin"},
		{http.MethodPost, "/api/webauthn/register/probe-finish"},
		{http.MethodGet, "/api/webauthn/credentials"},
		{http.MethodDelete, "/api/webauthn/credentials/AQID"},
		{http.MethodPost, "/api/webauthn/login/begin"},
	} {
		require.Equal(t, http.StatusBadGateway, serveStub(h, stubRequest(tc.method, tc.path)).Code, tc.path)
	}
}

func TestPasskeyEndpoints_SessionGoneMidRequestIs401(t *testing.T) {
	stub := &stubAuth{
		info:       auth.Info{WebAuthnEnabled: true},
		validate:   auth.Session{User: auth.User{Username: "alex"}},
		passkeyErr: auth.ErrInvalidSession,
	}
	h := newStubHandler(t, stub)

	require.Equal(t, http.StatusUnauthorized, serveStub(h, stubRequest(http.MethodPost, "/api/webauthn/register/begin")).Code)
	require.Equal(t, http.StatusUnauthorized, serveStub(h, stubRequest(http.MethodGet, "/api/webauthn/credentials")).Code)
}

func TestNew_NeverCallsInfo(t *testing.T) {
	stub := &stubAuth{infoErr: auth.ErrUnavailable}

	h := newStubHandler(t, stub) // an auth outage at start-up

	require.Zero(t, stub.infoCalls)
	asset := serveStub(h, httptest.NewRequest(http.MethodGet, "/static/v"+h.assetVersion+"/brand/icon.svg", nil))
	require.Equal(t, http.StatusOK, asset.Code, "the web UI serves")
}

func TestPasskeyRoutes_FollowInfoPerRequest(t *testing.T) {
	// passkeyErr is a plain error (a 500): since Plan C an
	// ErrWebAuthnDisabled from the backend is itself a 404, which would
	// hide whether the route reached the handler.
	stub := &stubAuth{validate: auth.Session{User: auth.User{Username: "alex"}}, passkeyErr: errors.New("stub passkey error")}
	h := newStubHandler(t, stub)
	routes := []struct{ method, path string }{
		{http.MethodPost, "/api/webauthn/login/begin"},
		{http.MethodPost, "/api/webauthn/login/finish"},
		{http.MethodPost, "/api/webauthn/register/begin"},
		{http.MethodPost, "/api/webauthn/register/finish"},
		{http.MethodPost, "/api/webauthn/register/probe-begin"},
		{http.MethodPost, "/api/webauthn/register/probe-finish"},
		{http.MethodGet, "/api/webauthn/credentials"},
		{http.MethodDelete, "/api/webauthn/credentials/AQID"},
	}

	for _, rt := range routes { // disabled
		rec := serveStub(h, stubRequest(rt.method, rt.path))
		require.Equal(t, http.StatusNotFound, rec.Code, rt.path)
		require.Equal(t, "WEBAUTHN_DISABLED\n", rec.Body.String(), rt.path)
	}
	unauthenticated := serveStub(h, httptest.NewRequest(http.MethodPost, "/api/webauthn/register/begin", nil))
	require.Equal(t, http.StatusNotFound, unauthenticated.Code, "disabled is a 404 before the session check")

	stub.info = auth.Info{WebAuthnEnabled: true} // switched on, no restart
	require.Equal(t, http.StatusInternalServerError, serveStub(h, stubRequest(http.MethodPost, "/api/webauthn/login/begin")).Code,
		"the route now reaches the handler (the stub's passkey error is a 500)")

	stub.infoErr = auth.ErrUnavailable
	for _, rt := range routes {
		require.Equal(t, http.StatusBadGateway, serveStub(h, stubRequest(rt.method, rt.path)).Code, rt.path)
	}
}

func TestPages_InfoFailureIs502(t *testing.T) {
	stub := &stubAuth{validate: auth.Session{User: auth.User{Username: "alex"}}, infoErr: auth.ErrUnavailable}
	h := newStubHandler(t, stub)

	require.Equal(t, http.StatusBadGateway, serveStub(h, httptest.NewRequest(http.MethodGet, "/login", nil)).Code)
	require.Equal(t, http.StatusBadGateway, serveStub(h, stubRequest(http.MethodGet, "/")).Code)
	require.Equal(t, http.StatusNoContent, serveStub(h, stubRequest(http.MethodGet, "/api/session")).Code,
		"the APIs don't need Info")
}

func TestPages_PasskeyUIFollowsInfoPerRequest(t *testing.T) {
	stub := &stubAuth{validate: auth.Session{User: auth.User{Username: "alex"}}}
	h := newStubHandler(t, stub)

	require.NotContains(t, serveStub(h, httptest.NewRequest(http.MethodGet, "/login", nil)).Body.String(), `id="password-divider"`)
	require.Regexp(t, `window\.MIRANDA_WEBAUTHN_ENABLED = +false *;`, serveStub(h, stubRequest(http.MethodGet, "/")).Body.String())

	stub.info = auth.Info{WebAuthnEnabled: true}
	require.Contains(t, serveStub(h, httptest.NewRequest(http.MethodGet, "/login", nil)).Body.String(), `id="password-divider"`)
	require.Regexp(t, `window\.MIRANDA_WEBAUTHN_ENABLED = +true *;`, serveStub(h, stubRequest(http.MethodGet, "/")).Body.String())
}

func TestLogin_SessionForUserMissingFromRegistryIsDropped(t *testing.T) {
	stub := &stubAuth{login: auth.Session{Token: "orphan", User: auth.User{Username: "ghost"}, ExpiresAt: time.Now().Add(time.Hour)}}
	h := newStubHandler(t, stub)

	rec := postLoginForm(h, "ghost", "x")

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/login?error=1", rec.Header().Get("Location"))
	require.Empty(t, rec.Header().Values("Set-Cookie"))
	require.Equal(t, []string{"orphan"}, stub.loggedOut)
}

func TestPasskeyLogin_SessionForUserMissingFromRegistryIsDropped(t *testing.T) {
	stub := &stubAuth{
		info:  auth.Info{WebAuthnEnabled: true},
		login: auth.Session{Token: "orphan", User: auth.User{Username: "ghost"}, ExpiresAt: time.Now().Add(time.Hour)},
	}
	h := newStubHandler(t, stub)

	req := httptest.NewRequest(http.MethodPost, "/api/webauthn/login/finish", strings.NewReader(`{"ceremonyId":"c"}`))
	rec := serveStub(h, req)

	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.Empty(t, rec.Header().Values("Set-Cookie"))
	require.Equal(t, []string{"orphan"}, stub.loggedOut)
}

func TestPasskeyLogin_InternalErrorIs500(t *testing.T) {
	h := newStubHandler(t, &stubAuth{info: auth.Info{WebAuthnEnabled: true}, loginErr: auth.Wrap(auth.ErrInternal, nil)})

	req := httptest.NewRequest(http.MethodPost, "/api/webauthn/login/finish", strings.NewReader(`{"ceremonyId":"c"}`))
	require.Equal(t, http.StatusInternalServerError, serveStub(h, req).Code)
}

func TestLoginCookie_MaxAgeFollowsExpiresAt(t *testing.T) {
	stub := &stubAuth{login: auth.Session{Token: "tok", User: auth.User{Username: "alex"}, ExpiresAt: time.Now().Add(2 * time.Hour)}}
	h := newStubHandler(t, stub)

	rec := postLoginForm(h, "alex", "x")

	require.Equal(t, "/", rec.Header().Get("Location"))
	require.Contains(t, rec.Header().Values("Set-Cookie"), "miranda_session=tok; Path=/; Max-Age=7200; HttpOnly; SameSite=Lax")
}

func TestCookieMaxAge_RoundsUp(t *testing.T) {
	require.Equal(t, 3600, cookieMaxAge(time.Now().Add(time.Hour)))
	require.Equal(t, 1, cookieMaxAge(time.Now().Add(500*time.Millisecond)))
}

func TestCookieMaxAge_ExpiredDeletesTheCookie(t *testing.T) {
	require.Equal(t, -1, cookieMaxAge(time.Now()), "0 would make a cookie that lives until the browser closes")
	require.Equal(t, -1, cookieMaxAge(time.Now().Add(-time.Second)))
	require.Equal(t, -1, cookieMaxAge(time.Time{}))
}

func TestLoginCookie_ExpiredSessionGetsMaxAge0(t *testing.T) {
	stub := &stubAuth{login: auth.Session{Token: "tok", User: auth.User{Username: "alex"}, ExpiresAt: time.Now().Add(-time.Second)}}
	h := newStubHandler(t, stub)

	rec := postLoginForm(h, "alex", "x")

	require.Contains(t, rec.Header().Values("Set-Cookie"), "miranda_session=tok; Path=/; Max-Age=0; HttpOnly; SameSite=Lax")
}

func TestWithCeremonyID(t *testing.T) {
	for _, tc := range []struct {
		name, options, want string
	}{
		{"object", `{"publicKey":{"challenge":"abc"}}`, `{"ceremonyId":"c-1","publicKey":{"challenge":"abc"}}`},
		{"two members", `{"publicKey":{},"mediation":"conditional"}`, `{"ceremonyId":"c-1","publicKey":{},"mediation":"conditional"}`},
		{"empty object", `{}`, `{"ceremonyId":"c-1"}`},
		{"null", `null`, `{"ceremonyId":"c-1"}`},
		{"nothing", ``, `{"ceremonyId":"c-1"}`},
		{"whitespace", " {\"a\":1} \n", `{"ceremonyId":"c-1","a":1}`},
	} {
		got, err := withCeremonyID("c-1", json.RawMessage(tc.options))
		require.NoError(t, err, tc.name)
		require.Equal(t, tc.want, string(got), tc.name)
	}

	got, err := withCeremonyID(`a"<b>`, json.RawMessage(`{}`))
	require.NoError(t, err)
	id, err := json.Marshal(`a"<b>`)
	require.NoError(t, err)
	require.Equal(t, `{"ceremonyId":`+string(id)+`}`, string(got), "escaped exactly as encoding/json does")
	require.NotContains(t, string(got), "<", "HTML-escaped, as json.Encoder did")

	for _, bad := range []string{`[1]`, `"x"`, `{"a":`} {
		_, err := withCeremonyID("c", json.RawMessage(bad))
		require.Error(t, err, bad)
	}
}
