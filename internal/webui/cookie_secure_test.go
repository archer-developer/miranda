package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
)

func TestSessionCookie_SecureFollowsConfig(t *testing.T) {
	for _, tc := range []struct {
		secure         bool
		login, cleared string
	}{
		{
			secure:  false, // the default: today's cookie, byte for byte
			login:   "miranda_session=tok; Path=/; Max-Age=7200; HttpOnly; SameSite=Lax",
			cleared: "miranda_session=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax",
		},
		{
			secure:  true,
			login:   "miranda_session=tok; Path=/; Max-Age=7200; HttpOnly; Secure; SameSite=Lax",
			cleared: "miranda_session=; Path=/; Max-Age=0; HttpOnly; Secure; SameSite=Lax",
		},
	} {
		stub := &stubAuth{login: auth.Session{Token: "tok", User: auth.User{Username: "alex"}, ExpiresAt: time.Now().Add(2 * time.Hour)}}
		h := newStubHandler(t, stub)
		h.SetCookieSecure(tc.secure)

		login := postLoginForm(h, "alex", "x")
		require.Contains(t, login.Header().Values("Set-Cookie"), tc.login, "secure=%v", tc.secure)

		logout := serveStub(h, stubRequest(http.MethodPost, "/logout"))
		require.Equal(t, []string{tc.cleared}, logout.Header().Values("Set-Cookie"), "secure=%v", tc.secure)
	}
}

func TestSessionCookie_SecureCoversPasskeyLogin(t *testing.T) {
	stub := &stubAuth{
		info:  auth.Info{WebAuthnEnabled: true},
		login: auth.Session{Token: "tok", User: auth.User{Username: "alex"}, ExpiresAt: time.Now().Add(2 * time.Hour)},
	}
	h := newStubHandler(t, stub)
	h.SetCookieSecure(true)

	req := httptest.NewRequest(http.MethodPost, "/api/webauthn/login/finish", strings.NewReader(`{"ceremonyId":"c"}`))
	finish := serveStub(h, req)

	require.Equal(t, http.StatusOK, finish.Code, finish.Body.String())
	require.Contains(t, finish.Header().Values("Set-Cookie"), "miranda_session=tok; Path=/; Max-Age=7200; HttpOnly; Secure; SameSite=Lax")
}
