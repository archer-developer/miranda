package webui

// Plan C: the statuses and messages for miranda-auth error codes that have
// no local counterpart (extraction plan §5.2).

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
)

// liveStub is a stubAuth with passkeys on and a live session for alex.
func liveStub() *stubAuth {
	return &stubAuth{info: auth.Info{WebAuthnEnabled: true}, validate: auth.Session{User: auth.User{Username: "alex"}}}
}

func TestPasswordLogin_RateLimitedRedirectsWithTheMinutes(t *testing.T) {
	for retry, minutes := range map[time.Duration]string{
		30 * time.Second: "1", 61 * time.Second: "2", 15 * time.Minute: "15", 100 * time.Hour: "1440",
	} {
		h := newStubHandler(t, &stubAuth{loginErr: &auth.RateLimitedError{RetryAfter: retry}})
		rec := postLoginForm(h, "alex", "x")
		require.Equal(t, http.StatusSeeOther, rec.Code)
		require.Equal(t, "/login?error=rate_limited&retry="+minutes, rec.Header().Get("Location"), retry)
		require.Empty(t, rec.Header().Values("Set-Cookie"))
	}
}

// Only ErrInvalidCredentials is "wrong password"; any other failure is the
// service's, shown as unavailable, so a right password isn't retried into
// the rate limiter.
func TestPasswordLogin_OnlyInvalidCredentialsIsAWrongPassword(t *testing.T) {
	for err, location := range map[error]string{
		auth.ErrInvalidCredentials:                     "/login?error=1",
		auth.ErrUnavailable:                            "/login?error=unavailable",
		auth.Wrap(auth.ErrInternal, nil):               "/login?error=unavailable",
		auth.ErrUnknownCredential:                      "/login?error=unavailable",
		auth.ErrBadCredential:                          "/login?error=unavailable",
		auth.ErrInvalidSession:                         "/login?error=unavailable",
		auth.ErrNotFound:                               "/login?error=unavailable",
		auth.ErrBadRequest:                             "/login?error=unavailable",
		errors.New("authclient: something unforeseen"): "/login?error=unavailable",
	} {
		h := newStubHandler(t, &stubAuth{loginErr: err})
		rec := postLoginForm(h, "alex", "x")
		require.Equal(t, http.StatusSeeOther, rec.Code, "%v", err)
		require.Equal(t, location, rec.Header().Get("Location"), "%v", err)
		require.Empty(t, rec.Header().Values("Set-Cookie"), "%v", err)
	}
}

func TestLoginPage_RateLimitedText(t *testing.T) {
	h := newStubHandler(t, &stubAuth{validateErr: auth.ErrInvalidSession})
	for query, want := range map[string]string{
		"retry=15":    "<span>Слишком много неудачных попыток входа. Попробуйте снова через 15 мин.</span>",
		"retry=abc":   "через 1 мин.</span>",
		"retry=0":     "через 1 мин.</span>",
		"retry=99999": "через 1440 мин.</span>",
	} {
		rec := serveStub(h, httptest.NewRequest(http.MethodGet, "/login?error=rate_limited&"+query, nil))
		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Body.String(), want, query)
		require.NotContains(t, rec.Body.String(), bannerWrongPassword, query)
	}
	req := httptest.NewRequest(http.MethodGet, "/login?error=rate_limited&retry=3", nil)
	req.AddCookie(&http.Cookie{Name: langCookieName, Value: "en"})
	require.Contains(t, serveStub(h, req).Body.String(), "<span>Too many failed sign-in attempts. Try again in 3 min.</span>")
}

func TestPasskeyLoginFinish_StatusPerCode(t *testing.T) {
	for err, status := range map[error]int{
		auth.ErrOriginNotAllowed:   http.StatusForbidden,
		auth.ErrBadCredential:      http.StatusBadRequest,
		auth.ErrWebAuthnDisabled:   http.StatusNotFound,
		auth.ErrInvalidCeremony:    http.StatusUnauthorized,
		auth.ErrInvalidAssertion:   http.StatusUnauthorized,
		auth.ErrUnavailable:        http.StatusBadGateway,
		auth.ErrInternal:           http.StatusInternalServerError,
		auth.ErrInvalidCredentials: http.StatusUnauthorized,
	} {
		stub := liveStub()
		stub.loginErr = err
		h := newStubHandler(t, stub)
		req := httptest.NewRequest(http.MethodPost, "/api/webauthn/login/finish", strings.NewReader(`{"ceremonyId":"c"}`))
		require.Equal(t, status, serveStub(h, req).Code, "%v", err)
	}
}

func TestPasskeyEndpoints_WebAuthnDisabledSinceInfoWasAnswered(t *testing.T) {
	stub := liveStub()
	stub.passkeyErr = auth.ErrWebAuthnDisabled
	h := newStubHandler(t, stub)
	for _, route := range [][2]string{
		{http.MethodPost, "/api/webauthn/login/begin"},
		{http.MethodPost, "/api/webauthn/register/begin"},
		{http.MethodPost, "/api/webauthn/register/finish"},
		{http.MethodPost, "/api/webauthn/register/probe-begin"},
		{http.MethodPost, "/api/webauthn/register/probe-finish"},
		{http.MethodGet, "/api/webauthn/credentials"},
		{http.MethodDelete, "/api/webauthn/credentials/AQID"},
	} {
		rec := serveStub(h, stubRequest(route[0], route[1]))
		require.Equal(t, http.StatusNotFound, rec.Code, route[1])
		require.Equal(t, "WEBAUTHN_DISABLED\n", rec.Body.String(), route[1])
	}
}

func TestPasskeyCeremonies_OriginNotAllowedIs403(t *testing.T) {
	stub := liveStub()
	stub.passkeyErr = auth.ErrOriginNotAllowed
	h := newStubHandler(t, stub)
	for _, path := range []string{"/api/webauthn/register/finish", "/api/webauthn/register/probe-finish"} {
		require.Equal(t, http.StatusForbidden, serveStub(h, stubRequest(http.MethodPost, path)).Code, path)
	}
}

func TestProbeBegin_UnknownCredentialIs404(t *testing.T) {
	stub := liveStub()
	stub.passkeyErr = auth.ErrUnknownCredential
	h := newStubHandler(t, stub)
	require.Equal(t, http.StatusNotFound, serveStub(h, stubRequest(http.MethodPost, "/api/webauthn/register/probe-begin")).Code)
}

func TestDeleteCredential_LastKeySlotIs409(t *testing.T) {
	stub := liveStub()
	stub.passkeyErr = auth.ErrLastKeySlot
	h := newStubHandler(t, stub)
	rec := serveStub(h, stubRequest(http.MethodDelete, "/api/webauthn/credentials/AQID"))
	require.Equal(t, http.StatusConflict, rec.Code)
	require.Equal(t, "this passkey holds your only key slot\n", rec.Body.String())
}

// The profile screen's 409 message exists in every language.
func TestLastKeySlotMessage_IsTranslated(t *testing.T) {
	for _, lang := range []string{"ru", "be", "en"} {
		require.NotEmpty(t, localizedStrings(lang)["profile_passkey_last_slot"], lang)
		require.Contains(t, localizedStrings(lang)["login_rate_limited"], "{minutes}", lang)
	}
}
