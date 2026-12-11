package webui

// Characterization tests for the web UI's auth behaviour, run over the real
// stack: session.Store, users.Registry with bcrypt, keyring.Service on
// SQLite and webauthn.Service driven by virtualwebauthn. They pin what a
// browser observes today: cookie name and attributes, redirects, status
// codes, JSON shapes, and the key's lock state.
//
// Plan B (docs/plans/2026-12-11-miranda-auth-interfaces-plan.md in the
// baby-terminal repo) rewires newCharStack only. Every assertion below must
// keep passing unchanged; that is what makes the refactor provably
// behaviour-preserving.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/authlocal"
	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/keyring"
	"github.com/archer-developer/miranda/internal/session"
	"github.com/archer-developer/miranda/internal/users"
	"github.com/archer-developer/miranda/internal/webauthn"
)

const (
	charRPID     = "miranda.example.com"
	charOrigin   = "https://" + charRPID
	charPassword = "555"
	// charCookie is spelled out, not taken from a constant: renaming the
	// cookie logs every user out, so it is part of the pinned behaviour.
	charCookie = "miranda_session"
)

// sessionSetCookie is the exact Set-Cookie line a login writes with a 1h
// session TTL: a 43-character base64url token (32 random bytes), no Secure
// attribute, SameSite=Lax.
var sessionSetCookie = regexp.MustCompile(`^miranda_session=[A-Za-z0-9_-]{43}; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax$`)

// charStack is the real auth stack behind one Handler.
type charStack struct {
	handler  http.Handler
	sessions *session.Store
	keyring  *keyring.Service
	krStore  *keyring.Store
	webauthn *webauthn.Service
	waStore  *webauthn.Store
}

// newCharStack builds a Handler over the real stack with one user, "alex"
// (password charPassword, language "en"). passkeys=false is
// webauthn.enabled: false.
func newCharStack(t *testing.T, ttl time.Duration, passkeys bool) *charStack {
	t.Helper()
	dir := t.TempDir()
	cfgs := []config.UserConfig{
		{Username: "alex", PasswordHash: mustHash(t, charPassword), FullName: "Alex", Language: "en"},
	}
	registry, err := users.NewRegistry(cfgs)
	require.NoError(t, err)
	sessions := session.NewStore(ttl)

	krStore, err := keyring.Open(filepath.Join(dir, "keyring.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = krStore.Close() })
	kr := keyring.NewService(krStore, keyring.NewCache())

	waStore, err := webauthn.Open(filepath.Join(dir, "webauthn.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = waStore.Close() })
	wa, err := webauthn.NewService(charRPID, "Miranda Test", []string{charOrigin}, waStore, webauthn.NewCeremonyStore(time.Minute), registry)
	require.NoError(t, err)

	d := authlocal.Deps{
		Users:     registry,
		Passwords: authlocal.NewPasswords(cfgs),
		Sessions:  sessions,
		Keyring:   kr,
		Logger:    testLogger(),
	}
	if passkeys { // left a nil interface when disabled
		d.WebAuthn = wa
	}
	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil,
		authlocal.NewAuthenticator(d), authlocal.NewSessionValidator(sessions, registry, kr), authlocal.NewPasskeys(d),
		registry, "ru", "", testLogger())
	require.NoError(t, err)
	return &charStack{handler: h, sessions: sessions, keyring: kr, krStore: krStore, webauthn: wa, waStore: waStore}
}

func (s *charStack) serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	return rec
}

// passwordLogin submits the login form the way login.html does.
func (s *charStack) passwordLogin(username, password string) *httptest.ResponseRecorder {
	form := url.Values{"username": {username}, "password": {password}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return s.serve(req)
}

// withSession adds the session cookie the browser would send.
func withSession(req *http.Request, token string) *http.Request {
	req.AddCookie(&http.Cookie{Name: charCookie, Value: token})
	return req
}

func (s *charStack) keyUnlocked(username string) bool {
	key, ok := s.keyring.Get(username)
	clear(key)
	return ok
}

// setCookie returns the Set-Cookie line for name, or "" if none was written.
func setCookie(rec *httptest.ResponseRecorder, name string) string {
	for _, line := range rec.Header().Values("Set-Cookie") {
		if strings.HasPrefix(line, name+"=") {
			return line
		}
	}
	return ""
}

func sessionToken(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == charCookie {
			return c.Value
		}
	}
	t.Fatal("no session cookie set")
	return ""
}

func TestChar_PasswordLogin_SetsSessionCookieAndRedirects(t *testing.T) {
	s := newCharStack(t, time.Hour, true)

	rec := s.passwordLogin("alex", charPassword)

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/", rec.Header().Get("Location"))
	require.Regexp(t, sessionSetCookie, setCookie(rec, charCookie))
	require.Equal(t, "miranda_lang=en; Path=/; Max-Age=31536000; SameSite=Lax", setCookie(rec, "miranda_lang"),
		"the first login adopts the account's language")

	username, ok := s.sessions.Validate(sessionToken(t, rec))
	require.True(t, ok)
	require.Equal(t, "alex", username)
}

func TestChar_PasswordLogin_UnlocksKey(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	require.False(t, s.keyUnlocked("alex"))

	s.passwordLogin("alex", charPassword)

	require.True(t, s.keyUnlocked("alex"), "a password login bootstraps or unwraps the master key")
}

func TestChar_PasswordLogin_FailuresRedirectWithError(t *testing.T) {
	s := newCharStack(t, time.Hour, true)

	for _, tc := range []struct{ username, password string }{
		{"alex", "wrong"},
		{"nobody", charPassword},
		{"", ""},
	} {
		rec := s.passwordLogin(tc.username, tc.password)
		require.Equal(t, http.StatusSeeOther, rec.Code)
		require.Equal(t, "/login?error=1", rec.Header().Get("Location"))
		require.Empty(t, setCookie(rec, charCookie))
	}
	require.False(t, s.keyUnlocked("alex"))
}

func TestChar_LoginPage_RedirectsWhenAlreadyLoggedIn(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)

	rec := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/login", nil), token))

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/", rec.Header().Get("Location"))
}

func TestChar_Session_Validation(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	alex, err := s.sessions.Create("alex")
	require.NoError(t, err)
	ghost, err := s.sessions.Create("ghost") // a session for a user the registry doesn't know
	require.NoError(t, err)

	require.Equal(t, http.StatusNoContent, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), alex)).Code)
	require.Equal(t, http.StatusUnauthorized, s.serve(httptest.NewRequest(http.MethodGet, "/api/session", nil)).Code)
	require.Equal(t, http.StatusUnauthorized, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), "bogus")).Code)
	require.Equal(t, http.StatusUnauthorized, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), ghost)).Code)

	page := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), ghost))
	require.Equal(t, http.StatusSeeOther, page.Code)
	require.Equal(t, "/login", page.Header().Get("Location"))
}

func TestChar_Session_ExpiredCookieIsRejected(t *testing.T) {
	s := newCharStack(t, -time.Second, true) // every session is born expired
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)

	page := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), token))
	require.Equal(t, http.StatusSeeOther, page.Code)
	require.Equal(t, "/login", page.Header().Get("Location"))
	require.Equal(t, http.StatusUnauthorized, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), token)).Code)
}

func TestChar_Logout_LocksKeyClearsCookieAndRedirects(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token := sessionToken(t, s.passwordLogin("alex", charPassword))
	require.True(t, s.keyUnlocked("alex"))

	rec := s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), token))

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/login", rec.Header().Get("Location"))
	require.Equal(t, "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", setCookie(rec, charCookie))
	_, ok := s.sessions.Validate(token)
	require.False(t, ok)
	require.False(t, s.keyUnlocked("alex"))
}

func TestChar_Logout_WithoutCookieStillRedirects(t *testing.T) {
	s := newCharStack(t, time.Hour, true)

	rec := s.serve(httptest.NewRequest(http.MethodPost, "/logout", nil))

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/login", rec.Header().Get("Location"))
	require.Equal(t, "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", setCookie(rec, charCookie))
}

// A logout that names no live session locks nothing: neither a request
// without the cookie nor one with a token the store doesn't know touches
// the key of the user who is logged in elsewhere.
func TestChar_Logout_WithoutLiveSessionLeavesKeyUnlocked(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token := sessionToken(t, s.passwordLogin("alex", charPassword))
	require.True(t, s.keyUnlocked("alex"))

	none := s.serve(httptest.NewRequest(http.MethodPost, "/logout", nil))
	require.Equal(t, http.StatusSeeOther, none.Code)
	require.True(t, s.keyUnlocked("alex"), "no cookie: nothing is locked")

	bogus := s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), "bogus"))
	require.Equal(t, http.StatusSeeOther, bogus.Code)
	require.Equal(t, "/login", bogus.Header().Get("Location"))
	require.Equal(t, "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", setCookie(bogus, charCookie))
	require.True(t, s.keyUnlocked("alex"), "an unknown token: nothing is locked")

	_, ok := s.sessions.Validate(token)
	require.True(t, ok, "the live session is untouched")
}

// Edge E1 (differs from miranda-auth's lock-on-last-session rule): today any
// logout locks the user's key, even while another session of the same user
// is still live.
func TestChar_Logout_OfOneSessionLocksKeyForAll(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	first := sessionToken(t, s.passwordLogin("alex", charPassword))
	second := sessionToken(t, s.passwordLogin("alex", charPassword))

	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), first))

	_, ok := s.sessions.Validate(second)
	require.True(t, ok, "the other session survives")
	require.False(t, s.keyUnlocked("alex"), "but the key is locked anyway")
}

// Edge E2 (differs from miranda-auth): logging out an already-expired
// session does not lock the key, and expiry alone never locks it.
func TestChar_Logout_AfterExpiryLeavesKeyUnlocked(t *testing.T) {
	s := newCharStack(t, -time.Second, true)
	token := sessionToken(t, s.passwordLogin("alex", charPassword))
	require.True(t, s.keyUnlocked("alex"), "the unlock happens before the (already expired) session is created")

	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), token))

	require.True(t, s.keyUnlocked("alex"))
}

func TestChar_PasskeysDisabled_HidesUIAndRoutes(t *testing.T) {
	s := newCharStack(t, time.Hour, false)
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)

	login := s.serve(httptest.NewRequest(http.MethodGet, "/login", nil))
	require.Equal(t, http.StatusOK, login.Code)
	require.NotContains(t, login.Body.String(), `id="password-divider"`)

	index := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), token))
	require.Regexp(t, `window\.MIRANDA_WEBAUTHN_ENABLED = +false *;`, index.Body.String())

	for _, path := range []string{
		"/api/webauthn/login/begin", "/api/webauthn/login/finish",
		"/api/webauthn/register/begin", "/api/webauthn/register/finish",
		"/api/webauthn/register/probe-begin", "/api/webauthn/register/probe-finish",
	} {
		require.Equal(t, http.StatusNotFound, s.serve(withSession(httptest.NewRequest(http.MethodPost, path, nil), token)).Code, path)
	}
	require.Equal(t, http.StatusNotFound, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/webauthn/credentials", nil), token)).Code)
}

func TestChar_PasskeysEnabled_ShowsUI(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token, err := s.sessions.Create("alex")
	require.NoError(t, err)

	login := s.serve(httptest.NewRequest(http.MethodGet, "/login", nil))
	require.Contains(t, login.Body.String(), `id="password-divider"`)

	index := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), token))
	require.Regexp(t, `window\.MIRANDA_WEBAUTHN_ENABLED = +true *;`, index.Body.String())
}
