// Package authclient is the remote implementation of internal/auth's four
// interfaces: miranda-auth's HTTP API (extraction plan §4.2) over HTTPS,
// with Miranda's per-client bearer token and miranda-auth's self-signed
// certificate pinned.
//
// One *Client implements Authenticator, SessionValidator, PasskeyService
// and KeyProvider, so cmd/miranda can't build them from two clients: they
// share one HTTP client and one introspection cache, and Logout evicts the
// token from that cache (requirement B-19 in internal/auth's package doc).
//
// Error mapping: every contract error code becomes its internal/auth
// sentinel (auth.FromCode). A transport failure, a body that isn't the
// contract's JSON, an unknown code, and the codes that mean Miranda itself
// is misconfigured or out of date (UNAUTHORIZED_CLIENT, FORBIDDEN,
// BAD_REQUEST, NOT_FOUND) are auth.ErrUnavailable for the callers — "the
// auth service can't answer this" — with the specific sentinel still in
// the chain; the misconfiguration codes are also logged at Error.
// RATE_LIMITED is an *auth.RateLimitedError carrying Retry-After.
//
// Never logged or put into an error: the client token, session tokens,
// passwords, credentials and keys. Request bodies carry all of them; only
// method, path, status and code appear in errors and logs.
package authclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
)

const (
	// DefaultTimeout bounds one call to miranda-auth. A password login
	// runs bcrypt and, for Miranda, an Argon2id unlock: well under a
	// second on the host, so 10 s only trips on a hung service.
	DefaultTimeout = 10 * time.Second
	// SessionCacheTTL is how long a positive introspection is reused
	// (extraction plan §4.4). Logout evicts the entry at once.
	SessionCacheTTL = 60 * time.Second
	// InfoCacheTTL is how long GET /v1/info is reused; the web UI asks for
	// it on every login page and passkey request.
	InfoCacheTTL = 60 * time.Second
	// maxResponseBytes bounds a response body. The largest is a list of
	// passkeys or WebAuthn options: a few KB.
	maxResponseBytes = 1 << 20
	// defaultRetryAfter is used when a 429 carries no usable Retry-After.
	defaultRetryAfter = time.Minute
)

// Options configures a Client.
type Options struct {
	// URL is miranda-auth's base URL; it must be https.
	URL string
	// Token is Miranda's client token (config auth.token_env).
	Token string
	// CACertPEM is the PEM certificate(s) miranda-auth's certificate must
	// chain to: its self-signed cert.pem (config auth.ca_cert).
	CACertPEM []byte
	// CertSHA256 optionally pins the server certificate's SHA-256 (hex of
	// the DER bytes; colons and case ignored), in addition to CACertPEM.
	CertSHA256 string
	// Timeout bounds each call; 0 or less means DefaultTimeout.
	Timeout time.Duration
	// Logger receives misconfiguration errors; nil discards them.
	Logger *slog.Logger
}

// Client talks to miranda-auth. Safe for concurrent use.
type Client struct {
	baseURL string // no trailing slash
	token   string
	http    *http.Client
	logger  *slog.Logger
	now     func() time.Time

	sessions *sessionCache
	info     infoCache
}

// New validates o and builds a Client. It makes no network call, so
// Miranda starts even while miranda-auth is down.
func New(o Options) (*Client, error) {
	base, err := url.Parse(o.URL)
	if err != nil || base.Scheme != "https" || base.Host == "" {
		return nil, fmt.Errorf("authclient: url must be https://host:port, got %q", o.URL)
	}
	if o.Token == "" {
		return nil, errors.New("authclient: empty client token")
	}
	tlsConfig, err := pinnedTLS(o.CACertPEM, o.CertSHA256)
	if err != nil {
		return nil, err
	}
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, errors.New("authclient: http.DefaultTransport is not an *http.Transport")
	}
	transport = transport.Clone()
	transport.TLSClientConfig = tlsConfig
	transport.Proxy = nil // a loopback service; never through HTTPS_PROXY

	timeout := o.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	logger := o.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Client{
		baseURL: strings.TrimRight(base.String(), "/"),
		token:   o.Token,
		http: &http.Client{
			Transport: transport,
			Timeout:   timeout,
			// miranda-auth never redirects; following one would carry the
			// bearer token elsewhere. A 3xx is a non-contract answer.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		logger:   logger,
		now:      time.Now,
		sessions: newSessionCache(SessionCacheTTL),
	}, nil
}

// pinnedTLS trusts exactly caPEM's certificates (never the system roots)
// and, when fingerprint is set, also requires the server's leaf
// certificate to have that SHA-256.
func pinnedTLS(caPEM []byte, fingerprint string) (*tls.Config, error) {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("authclient: ca_cert holds no PEM certificate")
	}
	cfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	if fingerprint == "" {
		return cfg, nil
	}
	want, err := hex.DecodeString(strings.ToLower(strings.ReplaceAll(fingerprint, ":", "")))
	if err != nil || len(want) != sha256.Size {
		return nil, fmt.Errorf("authclient: cert_sha256 must be 64 hex digits, got %q", fingerprint)
	}
	cfg.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("authclient: server sent no certificate")
		}
		got := sha256.Sum256(cs.PeerCertificates[0].Raw)
		if subtle.ConstantTimeCompare(got[:], want) != 1 {
			return errors.New("authclient: server certificate does not match cert_sha256")
		}
		return nil
	}
	return cfg, nil
}

// errorBody is the contract's error shape.
type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// configCodes mean Miranda's own config or version is wrong, not that the
// request failed on its merits: callers see ErrUnavailable.
var configCodes = map[string]bool{
	"UNAUTHORIZED_CLIENT": true,
	"FORBIDDEN":           true,
	"BAD_REQUEST":         true,
	"NOT_FOUND":           true,
}

// do sends one request. path is already escaped ("/v1/keys/" +
// url.PathEscape(username)). in (may be nil) is the JSON body; out (may be
// nil) receives a 2xx JSON response.
func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("authclient: encode %s %s: %w", method, path, err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, body)
	if err != nil {
		return fmt.Errorf("authclient: %s %s: %w", method, path, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: %s %s: %w", method, path, err))
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: %s %s: read response: %w", method, path, err))
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if out == nil || resp.StatusCode == http.StatusNoContent {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: %s %s: decode %d response: %w", method, path, resp.StatusCode, err))
		}
		return nil
	}
	return c.responseError(method, path, resp, data)
}

// responseError maps a non-2xx response to an internal/auth error.
func (c *Client) responseError(method, path string, resp *http.Response, data []byte) error {
	var eb errorBody
	_ = json.Unmarshal(data, &eb)
	code := eb.Error.Code
	kind := auth.FromCode(code)
	if kind == nil {
		return auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: %s %s: status %d without a known error code", method, path, resp.StatusCode))
	}
	if code == "RATE_LIMITED" {
		return &auth.RateLimitedError{RetryAfter: retryAfter(resp.Header.Get("Retry-After"))}
	}
	if configCodes[code] {
		c.logger.Error("authclient: miranda-auth refused Miranda's request; check auth.token_env, the miranda client's key_release and both versions",
			"method", method, "path", path, "status", resp.StatusCode, "code", code)
		return auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: %s %s: %w: %s", method, path, kind, eb.Error.Message))
	}
	if eb.Error.Message == "" {
		return auth.Wrap(kind, nil) // Error() is the sentinel's text
	}
	return auth.Wrap(kind, errors.New(eb.Error.Message))
}

// retryAfter parses Retry-After in seconds (miranda-auth always sends
// whole seconds); anything else is defaultRetryAfter.
func retryAfter(v string) time.Duration {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return defaultRetryAfter
	}
	return time.Duration(n) * time.Second
}
