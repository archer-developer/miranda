// Package authtest is an in-memory stand-in for miranda-auth's HTTP API
// (extraction plan §4.2), served over TLS by httptest, for Miranda's tests.
// It is not a second implementation of miranda-auth: passwords are compared
// in plain text, keys are fixed per user and passkey ceremonies are not
// verified (their answers are canned). What it does reproduce exactly is
// what Miranda's client and relays depend on:
//   - the bearer-token check (401 UNAUTHORIZED_CLIENT);
//   - strict decoding of the top-level request body: an unknown field or
//     a body that is not one JSON object is 400 BAD_REQUEST, as
//     miranda-auth answers. The credential itself is a json.RawMessage
//     here and in miranda-auth, which ignores unknown fields inside it, so
//     a browser field left inside the credential is not refused: tests pin
//     the exact bodies sent instead (JSONEq on Requests);
//   - the response shapes, status codes and error codes;
//   - session introspection, logout and the key lifecycle of production's
//     keys.lock_on_expiry: false (a password login unlocks the key; logout
//     of the user's last live key-bearing session locks it).
//
// Where it differs from the real service, on purpose: a passkey login
// (login/finish, after SetPasskeyUser) is always key-bearing, as a PRF
// login; Create is never key-bearing; login/begin refuses any body; the
// body is decoded before the passkeys-enabled check; nothing checks an
// origin, a challenge or a credential. Also: logout of a long-expired
// key-bearing session always locks the key (the fake has no reaper; the real
// service locks nothing once the reaper or a later login removed the
// session; pinned against the real binary in Task 15); there is no login
// rate limiter and no key_release check (429/403 only through Respond); a
// body of null is accepted by both; GET /v1/keys/a/b is a prefix match here
// (409 KEY_LOCKED) but 404 NOT_FOUND in the real service; credential_id is
// not validated as base64url (the real service answers 400 BAD_REQUEST; the
// relays' exact-body assertions and the real-binary tests cover it). The web UI characterization tests
// and test/integration run the same flows against the real binary
// (StartBinary), which covers those paths.
//
// Every request body is recorded (Requests), any endpoint's answer can be
// replaced (Respond), and SetDown makes every call a transport failure.
// Tests against the real service live in test/integration. This package
// imports nothing from Miranda, so internal/authclient's own tests can use
// it: build the client from URL, Token and CertPEM.
package authtest

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// Request is one call the server received.
type Request struct {
	Method string
	Path   string
	Body   []byte
}

// Response is a canned answer for Respond.
type Response struct {
	Status int
	Body   string            // JSON; empty for none
	Header map[string]string // e.g. {"Retry-After": "120"}
}

type user struct {
	fullName string
	password string
	key      []byte
}

type session struct {
	username   string
	expiresAt  time.Time
	keyBearing bool
}

// Server is the fake. Methods are safe for concurrent use.
type Server struct {
	// URL is the https base URL.
	URL string
	// CertPEM is the server certificate, for authclient.Options.CACertPEM.
	CertPEM []byte
	// Token is the client token the server accepts.
	Token string

	srv *httptest.Server

	mu          sync.Mutex
	order       []string
	users       map[string]*user
	sessions    map[string]*session
	unlocked    map[string]bool
	webauthn    bool
	ttl         time.Duration
	passkeyUser string
	canned      map[string]Response
	requests    []Request
	down        bool
}

// New starts a server with passkeys enabled, a 1 h session TTL and no
// users; it stops when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{
		Token:    randomString(),
		users:    make(map[string]*user),
		sessions: make(map[string]*session),
		unlocked: make(map[string]bool),
		webauthn: true,
		ttl:      time.Hour,
		canned:   make(map[string]Response),
	}
	s.srv = httptest.NewTLSServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	s.URL = s.srv.URL
	s.CertPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.srv.Certificate().Raw})
	return s
}

// AddUser configures a user with a password and a fixed random key.
func (s *Server) AddUser(username, fullName, password string) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[username]; !ok {
		s.order = append(s.order, username)
	}
	s.users[username] = &user{fullName: fullName, password: password, key: key}
}

// SetWebAuthn switches passkeys on or off (GET /v1/info, and every
// /v1/webauthn/* call answers 404 WEBAUTHN_DISABLED while off).
func (s *Server) SetWebAuthn(enabled bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.webauthn = enabled
}

// SetSessionTTL sets the lifetime of sessions created from now on.
func (s *Server) SetSessionTTL(ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ttl = ttl
}

// SetPasskeyUser makes POST /v1/webauthn/login/finish succeed as username
// (a key-bearing session, as a PRF login), whatever the credential.
// Empty (the default) answers 401 INVALID_ASSERTION.
func (s *Server) SetPasskeyUser(username string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.passkeyUser = username
}

// Respond replaces the answer for method and path (e.g. "POST",
// "/v1/login/password") after the token check and strict decoding.
func (s *Server) Respond(method, path string, r Response) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.canned[method+" "+path] = r
}

// SetDown makes every call fail at the transport (the connection is
// closed without an answer) until SetDown(false).
func (s *Server) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

// Requests returns the bodies received for method and path, oldest first.
func (s *Server) Requests(method, path string) [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out [][]byte
	for _, r := range s.requests {
		if r.Method == method && r.Path == path {
			out = append(out, r.Body)
		}
	}
	return out
}

// Calls counts the requests received for method and path.
func (s *Server) Calls(method, path string) int {
	return len(s.Requests(method, path))
}

// Create starts a session for username directly, without a login and
// without unlocking anything, as the removed internal/session.Store.Create
// did. An unknown username is added as a user without a password, so
// tests can make sessions for users Miranda's registry doesn't know.
func (s *Server) Create(username string) (string, error) {
	if username == "" {
		return "", errors.New("authtest: empty username")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[username]; !ok {
		s.order = append(s.order, username)
		s.users[username] = &user{key: make([]byte, 32)}
	}
	return s.createLocked(username, false), nil
}

// Live reports whether token is a live session.
func (s *Server) Live(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.liveLocked(token)
	return ok
}

// Expire makes token's session expired now.
func (s *Server) Expire(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.sessions[token]; ok {
		sess.expiresAt = time.Now().Add(-time.Second)
	}
}

// KeyUnlocked reports whether username's key is unlocked.
func (s *Server) KeyUnlocked(username string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.unlocked[username]
}

// Key returns username's master key (to compare with what a client got).
func (s *Server) Key(username string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u, ok := s.users[username]; ok {
		return bytes.Clone(u.key)
	}
	return nil
}

func (s *Server) createLocked(username string, keyBearing bool) string {
	token := randomString()
	s.sessions[token] = &session{username: username, expiresAt: time.Now().Add(s.ttl), keyBearing: keyBearing}
	if keyBearing {
		s.unlocked[username] = true
	}
	return token
}

// liveLocked returns token's live session.
func (s *Server) liveLocked(token string) (*session, bool) {
	sess, ok := s.sessions[token]
	if !ok || !time.Now().Before(sess.expiresAt) {
		return nil, false
	}
	return sess, true
}

func randomString() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// serve is the whole API.
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	down := s.down
	s.mu.Unlock()
	if down {
		hijackAndClose(w)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
		_, _ = io.WriteString(w, "ok\n")
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+s.Token {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED_CLIENT", "invalid client token")
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))

	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, Request{Method: r.Method, Path: r.URL.Path, Body: body})

	route, ok := routes[r.Method+" "+routeKey(r.URL.Path)]
	if !ok {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "no such endpoint")
		return
	}
	var req any
	if route.newRequest != nil {
		req = route.newRequest()
	}
	if req != nil && !decodeStrict(body, req) {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "invalid JSON body")
		return
	}
	if req == nil && len(bytes.TrimSpace(body)) > 0 {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "this endpoint takes no body")
		return
	}
	if c, ok := s.canned[r.Method+" "+r.URL.Path]; ok {
		for k, v := range c.Header {
			w.Header().Set(k, v)
		}
		if c.Body != "" {
			w.Header().Set("Content-Type", "application/json")
		}
		w.WriteHeader(c.Status)
		_, _ = io.WriteString(w, c.Body)
		return
	}
	route.handle(s, w, r, req)
}

// routeKey folds /v1/keys/{username} into one route.
func routeKey(path string) string {
	if strings.HasPrefix(path, "/v1/keys/") {
		return "/v1/keys/"
	}
	return path
}

func hijackAndClose(w http.ResponseWriter) {
	if hj, ok := w.(http.Hijacker); ok {
		if conn, _, err := hj.Hijack(); err == nil {
			_ = conn.Close()
			return
		}
	}
	panic(http.ErrAbortHandler)
}

func decodeStrict(body []byte, dst any) bool {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return false
	}
	// As miranda-auth's decodeJSON: nothing but whitespace may follow.
	return errors.Is(dec.Decode(&struct{}{}), io.EOF)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
