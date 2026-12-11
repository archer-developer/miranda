package authclient

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
)

const testToken = "client-token-Zq7-not-a-real-one"

// tlsServer starts an httptest TLS server running h and returns it with
// its certificate as PEM.
func tlsServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, []byte) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	return srv, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
}

func newTestClient(t *testing.T, srv *httptest.Server, certPEM []byte, logger *slog.Logger) *Client {
	t.Helper()
	c, err := New(Options{URL: srv.URL, Token: testToken, CACertPEM: certPEM, Logger: logger})
	require.NoError(t, err)
	return c
}

// answer replies with status, the JSON body and optional header pairs.
func answer(status int, body string, header ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		for i := 0; i+1 < len(header); i += 2 {
			w.Header().Set(header[i], header[i+1])
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func TestNew_ValidatesOptions(t *testing.T) {
	_, certPEM := tlsServer(t, answer(200, "{}"))
	for name, o := range map[string]Options{
		"http url":      {URL: "http://127.0.0.1:8795", Token: "t", CACertPEM: certPEM},
		"no token":      {URL: "https://127.0.0.1:8795", CACertPEM: certPEM},
		"no cert":       {URL: "https://127.0.0.1:8795", Token: "t"},
		"bad pin":       {URL: "https://127.0.0.1:8795", Token: "t", CACertPEM: certPEM, CertSHA256: "abc"},
		"not a pem pin": {URL: "https://127.0.0.1:8795", Token: "t", CACertPEM: []byte("junk")},
	} {
		_, err := New(o)
		require.Error(t, err, name)
	}
}

func TestDo_SendsBearerTokenAndJSON(t *testing.T) {
	var got *http.Request
	var body []byte
	srv, certPEM := tlsServer(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"users":[]}`)
	})
	c := newTestClient(t, srv, certPEM, nil)

	_, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.Error(t, err, "the canned body is not a login response")
	require.Equal(t, "Bearer "+testToken, got.Header.Get("Authorization"))
	require.Equal(t, "application/json", got.Header.Get("Content-Type"))
	require.Equal(t, "/v1/login/password", got.URL.Path)
	require.JSONEq(t, `{"username":"alex","password":"pw"}`, string(body))
}

// otherCertPEM is a self-signed certificate for 127.0.0.1 that is not the
// test server's (every httptest server shares one certificate).
func otherCertPEM(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestTLS_UntrustedCertificateIsUnavailable(t *testing.T) {
	srv, _ := tlsServer(t, answer(200, `{"webauthn_enabled":true}`))
	c := newTestClient(t, srv, otherCertPEM(t), nil)

	_, err := c.Info(context.Background())
	require.ErrorIs(t, err, auth.ErrUnavailable)
}

func TestTLS_FingerprintPin(t *testing.T) {
	srv, certPEM := tlsServer(t, answer(200, `{"webauthn_enabled":true}`))
	sum := sha256.Sum256(srv.Certificate().Raw)
	right := strings.ToUpper(hex.EncodeToString(sum[:]))
	wrong := strings.Repeat("00", sha256.Size)

	c, err := New(Options{URL: srv.URL, Token: testToken, CACertPEM: certPEM, CertSHA256: right[:2] + ":" + right[2:]})
	require.NoError(t, err)
	info, err := c.Info(context.Background())
	require.NoError(t, err)
	require.True(t, info.WebAuthnEnabled)

	c, err = New(Options{URL: srv.URL, Token: testToken, CACertPEM: certPEM, CertSHA256: wrong})
	require.NoError(t, err)
	_, err = c.Info(context.Background())
	require.ErrorIs(t, err, auth.ErrUnavailable, "the CA matches but the pin doesn't")
}

// Every contract code maps to its own sentinel; the misconfiguration codes
// are ErrUnavailable as well.
func TestErrors_EveryCodeMapsToItsSentinel(t *testing.T) {
	codes := map[string]error{
		"UNAUTHORIZED_CLIENT": auth.ErrUnauthorizedClient, "FORBIDDEN": auth.ErrForbidden,
		"BAD_REQUEST": auth.ErrBadRequest, "INVALID_CREDENTIALS": auth.ErrInvalidCredentials,
		"RATE_LIMITED": auth.ErrRateLimited, "INVALID_SESSION": auth.ErrInvalidSession,
		"KEY_LOCKED": auth.ErrKeyLocked, "WEBAUTHN_DISABLED": auth.ErrWebAuthnDisabled,
		"BAD_CREDENTIAL": auth.ErrBadCredential, "ORIGIN_NOT_ALLOWED": auth.ErrOriginNotAllowed,
		"INVALID_CEREMONY": auth.ErrInvalidCeremony, "INVALID_ASSERTION": auth.ErrInvalidAssertion,
		"REGISTRATION_FAILED": auth.ErrRegistrationFailed, "UNKNOWN_CREDENTIAL": auth.ErrUnknownCredential,
		"PROBE_FAILED": auth.ErrProbeFailed, "NO_PRF": auth.ErrNoPRF, "SLOT_FAILED": auth.ErrSlotFailed,
		"LAST_KEY_SLOT": auth.ErrLastKeySlot, "NOT_FOUND": auth.ErrNotFound, "INTERNAL": auth.ErrInternal,
	}
	for code, sentinel := range codes {
		srv, certPEM := tlsServer(t, answer(418, `{"error":{"code":"`+code+`","message":"msg for `+code+`"}}`))
		c := newTestClient(t, srv, certPEM, nil)

		err := c.do(context.Background(), http.MethodGet, "/v1/x", nil, nil)
		require.ErrorIs(t, err, sentinel, code)
		require.Equal(t, configCodes[code], errors.Is(err, auth.ErrUnavailable), "%s: ErrUnavailable only for misconfiguration codes", code)
		if !configCodes[code] && code != "RATE_LIMITED" {
			require.Equal(t, "msg for "+code, err.Error(), "the service's message is kept")
		}
	}
}

func TestErrors_MisconfigurationIsLoggedWithoutSecrets(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	srv, certPEM := tlsServer(t, answer(401, `{"error":{"code":"UNAUTHORIZED_CLIENT","message":"invalid client token"}}`))
	c := newTestClient(t, srv, certPEM, logger)

	_, err := c.LoginPassword(context.Background(), "alex", "Zq7-correct-horse-battery")
	require.ErrorIs(t, err, auth.ErrUnavailable, "a wrong client token must never read as a wrong password")
	require.ErrorIs(t, err, auth.ErrUnauthorizedClient)
	require.Contains(t, logs.String(), "code=UNAUTHORIZED_CLIENT")
	require.NotContains(t, logs.String(), testToken)
	require.NotContains(t, logs.String(), "Zq7-correct-horse-battery")
	require.NotContains(t, err.Error(), testToken)
}

func TestErrors_RateLimitedCarriesRetryAfter(t *testing.T) {
	for header, want := range map[string]time.Duration{"120": 2 * time.Minute, "": time.Minute, "soon": time.Minute} {
		srv, certPEM := tlsServer(t, answer(429, `{"error":{"code":"RATE_LIMITED","message":"m"}}`, "Retry-After", header))
		c := newTestClient(t, srv, certPEM, nil)

		_, err := c.LoginPassword(context.Background(), "alex", "pw")
		var rl *auth.RateLimitedError
		require.ErrorAs(t, err, &rl, header)
		require.Equal(t, want, rl.RetryAfter, header)
		require.ErrorIs(t, err, auth.ErrRateLimited)
	}
}

func TestErrors_UnusableResponsesAreUnavailable(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"html 502":     answer(502, "<html>Bad Gateway</html>"),
		"unknown code": answer(500, `{"error":{"code":"SOMETHING_NEW","message":"m"}}`),
		"bad 200 JSON": answer(200, `{"webauthn_enabled":`),
		"empty 503":    answer(503, ""),
	} {
		srv, certPEM := tlsServer(t, h)
		c := newTestClient(t, srv, certPEM, nil)
		_, err := c.Info(context.Background())
		require.ErrorIs(t, err, auth.ErrUnavailable, name)
	}
}

func TestErrors_ConnectionRefusedIsUnavailable(t *testing.T) {
	srv, certPEM := tlsServer(t, answer(200, "{}"))
	c := newTestClient(t, srv, certPEM, nil)
	srv.Close()

	_, err := c.Validate(context.Background(), "tok")
	require.ErrorIs(t, err, auth.ErrUnavailable)
	require.NotErrorIs(t, err, auth.ErrInvalidSession, "an outage is never a logout")
}

func TestErrors_TimeoutIsUnavailable(t *testing.T) {
	release := make(chan struct{})
	srv, certPEM := tlsServer(t, func(w http.ResponseWriter, _ *http.Request) { <-release })
	t.Cleanup(func() { close(release) })
	c, err := New(Options{URL: srv.URL, Token: testToken, CACertPEM: certPEM, Timeout: 100 * time.Millisecond})
	require.NoError(t, err)

	_, err = c.Info(context.Background())
	require.ErrorIs(t, err, auth.ErrUnavailable)
}

// The client never follows a redirect: it would carry the bearer token to
// another location, and miranda-auth never redirects.
func TestDo_RedirectIsNotFollowed(t *testing.T) {
	var followed atomic.Int32
	srv, certPEM := tlsServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			followed.Add(1)
			_, _ = io.WriteString(w, `{"webauthn_enabled":true}`)
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})
	c := newTestClient(t, srv, certPEM, nil)

	_, err := c.Info(context.Background())
	require.ErrorIs(t, err, auth.ErrUnavailable, "a 302 is not a contract answer")
	require.Zero(t, followed.Load(), "the redirect target got no request")
}

func TestErrors_EmptyMessageKeepsANonEmptyError(t *testing.T) {
	s := authtest.New(t)
	s.Respond(http.MethodPost, "/v1/login/password",
		authtest.Response{Status: 401, Body: `{"error":{"code":"INVALID_CREDENTIALS","message":""}}`})
	c, err := New(Options{URL: s.URL, Token: s.Token, CACertPEM: s.CertPEM})
	require.NoError(t, err)

	_, err = c.LoginPassword(context.Background(), "alex", "pw")
	require.ErrorIs(t, err, auth.ErrInvalidCredentials)
	require.NotEmpty(t, err.Error())
}

func TestNew_NonPositiveTimeoutIsTheDefault(t *testing.T) {
	_, certPEM := tlsServer(t, answer(200, "{}"))
	for _, timeout := range []time.Duration{0, -time.Second} {
		c, err := New(Options{URL: "https://127.0.0.1:8795", Token: "t", CACertPEM: certPEM, Timeout: timeout})
		require.NoError(t, err)
		require.Equal(t, DefaultTimeout, c.http.Timeout, timeout)
	}
}
