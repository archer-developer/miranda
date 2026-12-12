package webui

// Characterization tests for the web UI's auth behaviour, run over the real
// miranda-auth (authtest.StartBinary, the binary built from the sibling
// repository; skipped unless MIRANDA_AUTH_BIN is set — `make
// test-integration`) through internal/authclient, as production's
// auth.mode remote runs. They pin what a browser observes: cookie name and
// attributes, redirects, status codes, JSON shapes, and the key's lock
// state.
//
// Plan B wrote them over Miranda's former in-process stack and rewired only
// newCharStack. Plan C's Phase 5 moved them onto miranda-auth when that
// stack was deleted; the assertions that pinned the old stack's own rules
// (the behaviour edges E1, E2, E6, E7 in the interfaces plan) now pin
// miranda-auth's, each marked "Phase 5" where it changed.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/users"
)

const (
	charRPID     = "miranda.example.com"
	charOrigin   = "https://" + charRPID
	charPassword = "555"
	// charCookie is spelled out, not taken from a constant: renaming the
	// cookie logs every user out, so it is part of the pinned behaviour.
	charCookie = "miranda_session"
	// charGhostPassword logs in "ghost", a user miranda-auth knows and
	// Miranda's registry doesn't.
	charGhostPassword = "ghost-pw"
)

// sessionSetCookie is the exact Set-Cookie line a login writes with a 1h
// session TTL: a 43-character base64url token (32 random bytes), no Secure
// attribute, SameSite=Lax.
var sessionSetCookie = regexp.MustCompile(`^miranda_session=[A-Za-z0-9_-]{43}; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax$`)

// charStack is the web UI on a real miranda-auth.
type charStack struct {
	handler http.Handler
	bin     *authtest.Binary
	client  *authclient.Client
}

// newCharStack builds a Handler over a real miranda-auth with one Miranda
// user, "alex" (password charPassword, language "en"); miranda-auth also
// knows "ghost". passkeys=false is webauthn.enabled: false.
func newCharStack(t *testing.T, ttl time.Duration, passkeys bool) *charStack {
	t.Helper()
	cfg := authtest.BinaryConfig{
		Users: []authtest.BinaryUser{
			{Username: "alex", FullName: "Alex", Password: charPassword},
			{Username: "ghost", Password: charGhostPassword},
		},
		SessionTTL: ttl,
	}
	if passkeys {
		cfg.RPID, cfg.RPOrigins = charRPID, []string{charOrigin}
	}
	bin := authtest.StartBinary(t, cfg)
	client, err := authclient.New(authclient.Options{URL: bin.URL, Token: bin.Token, CACertPEM: bin.CertPEM})
	require.NoError(t, err)

	registry, err := users.NewRegistry([]config.UserConfig{{Username: "alex", FullName: "Alex", Language: "en"}})
	require.NoError(t, err)
	h, err := New(&fakeHistory{}, newFakeMemory(), nil, nil, client, client, client, registry, "ru", "", testLogger())
	require.NoError(t, err)
	return &charStack{handler: h, bin: bin, client: client}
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

// session logs username in with the service directly (not through the
// web UI) and returns the token. A password login: it unlocks the key.
func (s *charStack) session(t *testing.T, username, password string) string {
	t.Helper()
	sess, err := s.client.LoginPassword(context.Background(), username, password)
	require.NoError(t, err)
	return sess.Token
}

// valid reports whether miranda-auth still knows token as a live session.
// Only INVALID_SESSION counts as "not valid"; any other error (an outage)
// fails the test instead of passing a negative assertion vacuously.
func (s *charStack) valid(t *testing.T, token string) bool {
	t.Helper()
	_, err := s.client.Validate(context.Background(), token)
	if err != nil && !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("validate: %v", err)
	}
	return err == nil
}

// withSession adds the session cookie the browser would send.
func withSession(req *http.Request, token string) *http.Request {
	req.AddCookie(&http.Cookie{Name: charCookie, Value: token})
	return req
}

// keyUnlocked asks miranda-auth (GET /v1/keys) whether the key is released.
// Only KEY_LOCKED counts as "locked"; any other error (an outage) fails the
// test instead of passing a negative assertion vacuously.
func (s *charStack) keyUnlocked(t *testing.T, username string) bool {
	t.Helper()
	key, err := s.client.Get(context.Background(), username)
	clear(key)
	if err != nil && !errors.Is(err, auth.ErrKeyLocked) {
		t.Fatalf("key lookup: %v", err)
	}
	return err == nil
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

	sess, err := s.client.Validate(context.Background(), sessionToken(t, rec))
	require.NoError(t, err)
	require.Equal(t, "alex", sess.User.Username)
}

func TestChar_PasswordLogin_UnlocksKey(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	require.False(t, s.keyUnlocked(t, "alex"))

	s.passwordLogin("alex", charPassword)

	require.True(t, s.keyUnlocked(t, "alex"), "a password login bootstraps or unwraps the master key")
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
	require.False(t, s.keyUnlocked(t, "alex"))
}

func TestChar_LoginPage_RedirectsWhenAlreadyLoggedIn(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token := s.session(t, "alex", charPassword)

	rec := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/login", nil), token))

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/", rec.Header().Get("Location"))
}

func TestChar_Session_Validation(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	alex := s.session(t, "alex", charPassword)
	ghost := s.session(t, "ghost", charGhostPassword) // a session for a user the registry doesn't know

	require.Equal(t, http.StatusNoContent, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), alex)).Code)
	require.Equal(t, http.StatusUnauthorized, s.serve(httptest.NewRequest(http.MethodGet, "/api/session", nil)).Code)
	require.Equal(t, http.StatusUnauthorized, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), "bogus")).Code)
	require.Equal(t, http.StatusUnauthorized, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), ghost)).Code)

	page := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), ghost))
	require.Equal(t, http.StatusSeeOther, page.Code)
	require.Equal(t, "/login", page.Header().Get("Location"))
}

func TestChar_Session_ExpiredCookieIsRejected(t *testing.T) {
	// Phase 5: miranda-auth refuses a non-positive session_ttl, so the
	// session lives 1 s and the test waits it out (was: born expired).
	s := newCharStack(t, time.Second, true)
	token := s.session(t, "alex", charPassword)
	time.Sleep(1100 * time.Millisecond)

	page := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), token))
	require.Equal(t, http.StatusSeeOther, page.Code)
	require.Equal(t, "/login", page.Header().Get("Location"))
	require.Equal(t, http.StatusUnauthorized, s.serve(withSession(httptest.NewRequest(http.MethodGet, "/api/session", nil), token)).Code)
}

func TestChar_Logout_LocksKeyClearsCookieAndRedirects(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	token := sessionToken(t, s.passwordLogin("alex", charPassword))
	require.True(t, s.keyUnlocked(t, "alex"))

	rec := s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), token))

	require.Equal(t, http.StatusSeeOther, rec.Code)
	require.Equal(t, "/login", rec.Header().Get("Location"))
	require.Equal(t, "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", setCookie(rec, charCookie))
	require.False(t, s.valid(t, token))
	require.False(t, s.keyUnlocked(t, "alex"))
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
	require.True(t, s.keyUnlocked(t, "alex"))

	none := s.serve(httptest.NewRequest(http.MethodPost, "/logout", nil))
	require.Equal(t, http.StatusSeeOther, none.Code)
	require.True(t, s.keyUnlocked(t, "alex"), "no cookie: nothing is locked")

	bogus := s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), "bogus"))
	require.Equal(t, http.StatusSeeOther, bogus.Code)
	require.Equal(t, "/login", bogus.Header().Get("Location"))
	require.Equal(t, "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", setCookie(bogus, charCookie))
	require.True(t, s.keyUnlocked(t, "alex"), "an unknown token: nothing is locked")

	require.True(t, s.valid(t, token), "the live session is untouched")
}

// Edge E1, Phase 5: miranda-auth's rule. A logout locks the user's key only
// when it ends their last live key-bearing session (the in-process stack
// locked it on any logout, the other session notwithstanding).
func TestChar_Logout_LocksKeyOnlyWithTheLastSession(t *testing.T) {
	s := newCharStack(t, time.Hour, true)
	first := sessionToken(t, s.passwordLogin("alex", charPassword))
	second := sessionToken(t, s.passwordLogin("alex", charPassword))

	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), first))

	require.True(t, s.valid(t, second), "the other session survives")
	require.True(t, s.keyUnlocked(t, "alex"), "and keeps the key unlocked")

	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), second))
	require.False(t, s.keyUnlocked(t, "alex"), "the last one locks it")
}

// Edge E2, Phase 5 (production's keys.lock_on_expiry: false): expiry alone
// never locks the key, as before. Logging out the expired session does
// lock it now: miranda-auth holds an expired session until its reaper runs
// (every minute) and ends it like a live one, and it was the user's last
// key-bearing session (the in-process stack left the key unlocked).
func TestChar_Logout_AfterExpiryLocksTheKey(t *testing.T) {
	s := newCharStack(t, time.Second, true) // Phase 5: was born expired, see above
	token := sessionToken(t, s.passwordLogin("alex", charPassword))
	require.True(t, s.keyUnlocked(t, "alex"))
	time.Sleep(1100 * time.Millisecond)
	require.True(t, s.keyUnlocked(t, "alex"), "expiry alone never locks")

	s.serve(withSession(httptest.NewRequest(http.MethodPost, "/logout", nil), token))

	require.False(t, s.keyUnlocked(t, "alex"))
}

func TestChar_PasskeysDisabled_HidesUIAndRoutes(t *testing.T) {
	s := newCharStack(t, time.Hour, false)
	token := s.session(t, "alex", charPassword)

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
	token := s.session(t, "alex", charPassword)

	login := s.serve(httptest.NewRequest(http.MethodGet, "/login", nil))
	require.Contains(t, login.Body.String(), `id="password-divider"`)

	index := s.serve(withSession(httptest.NewRequest(http.MethodGet, "/", nil), token))
	require.Regexp(t, `window\.MIRANDA_WEBAUTHN_ENABLED = +true *;`, index.Body.String())
}
