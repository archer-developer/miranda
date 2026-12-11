package webui

// Plan C: what the web UI logs and shows while the auth backend can't
// answer.

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
)

// The login page's alert texts as rendered (ru). Every translation is also
// inlined as window.MIRANDA_I18N, so tests match the alert's <span>.
const (
	bannerUnavailable   = "<span>Сервис авторизации недоступен. Попробуйте позже.</span>"
	bannerWrongPassword = "<span>Неверное имя пользователя или пароль.</span>"
)

// withLogs points h's logger at a buffer.
func withLogs(h *Handler) *bytes.Buffer {
	var buf bytes.Buffer
	h.logger = slog.New(slog.NewTextHandler(&buf, nil))
	return &buf
}

func TestSessionCheckFailure_LogsTheErrorNeverTheToken(t *testing.T) {
	for _, backendErr := range backendErrors {
		h := newStubHandler(t, &stubAuth{validateErr: backendErr})
		logs := withLogs(h)

		for _, path := range []string{"/", "/api/session"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: "secret-token-Zq7"})
			require.Equal(t, http.StatusBadGateway, serveStub(h, req).Code)
		}

		require.Contains(t, logs.String(), `level=WARN msg="auth: session check failed"`, "%v", backendErr)
		require.Contains(t, logs.String(), "error=", "%v", backendErr)
		require.NotContains(t, logs.String(), "secret-token-Zq7")
	}
}

func TestSessionCheck_InvalidSessionIsNotLogged(t *testing.T) {
	h := newStubHandler(t, &stubAuth{validateErr: auth.ErrInvalidSession})
	logs := withLogs(h)
	serveStub(h, stubRequest(http.MethodGet, "/"))
	require.NotContains(t, logs.String(), "session check failed", "a dead cookie is routine, not a warning")
}

func TestLoginPage_OutageShowsTheUnavailableBanner(t *testing.T) {
	cases := map[string]*stubAuth{
		"session check failed": {validateErr: auth.ErrUnavailable, info: auth.Info{WebAuthnEnabled: true}},
		"info failed":          {validateErr: auth.ErrInvalidSession, infoErr: auth.ErrUnavailable},
	}
	for name, stub := range cases {
		h := newStubHandler(t, stub)
		logs := withLogs(h)

		rec := serveStub(h, stubRequest(http.MethodGet, "/login?error=1&expired=1"))

		require.Equal(t, http.StatusBadGateway, rec.Code, name)
		require.Equal(t, "text/html; charset=utf-8", rec.Header().Get("Content-Type"), name)
		body := rec.Body.String()
		require.Contains(t, body, bannerUnavailable, name)
		require.NotContains(t, body, bannerWrongPassword, "%s: never the wrong-password text", name)
		require.NotContains(t, body, "<span>Сессия истекла", name)
		require.NotContains(t, body, `id="password-divider"`, "%s: no passkey button while the backend can't answer", name)
		require.Contains(t, body, `name="password"`, "%s: the form is still there", name)
		require.Empty(t, rec.Header().Values("Set-Cookie"), name)
		require.Contains(t, logs.String(), "level=WARN", name)
	}
}

func TestLoginPage_DeadCookieIsAnOrdinaryLoginPage(t *testing.T) {
	h := newStubHandler(t, &stubAuth{validateErr: auth.ErrInvalidSession})
	rec := serveStub(h, stubRequest(http.MethodGet, "/login?error=1"))
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), bannerWrongPassword)
	require.NotContains(t, rec.Body.String(), bannerUnavailable)
}
