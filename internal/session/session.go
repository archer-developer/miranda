// Package session is a minimal in-memory login session store for the web
// UI. It's intentionally simple — one process, no persistence across
// restarts, no sliding renewal — matching the project's "single small home
// appliance on a trusted LAN" trust model (see server.auth_token's similar
// stance in internal/config). Sessions are just an opaque random token
// mapped to a username; nothing about them is validated cryptographically,
// so treat the token like a password and only ever transmit it as an
// HttpOnly cookie.
package session

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"sync"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
)

const tokenBytes = 32

// CookieName is an alias of auth.CookieName, kept so existing tests that
// spell session.CookieName still compile. Production code uses
// auth.CookieName.
const CookieName = auth.CookieName

// Store maps session tokens to the username that created them, expiring
// them after TTL.
type Store struct {
	mu       sync.Mutex
	sessions map[string]entry
	ttl      time.Duration
}

type entry struct {
	username  string
	expiresAt time.Time
}

// NewStore creates a Store whose sessions expire ttl after creation.
func NewStore(ttl time.Duration) *Store {
	return &Store{sessions: make(map[string]entry), ttl: ttl}
}

// TTL returns the session lifetime, so callers setting the session cookie
// can give it a matching Max-Age.
func (s *Store) TTL() time.Duration {
	return s.ttl
}

// Create starts a new session for username and returns its token.
func (s *Store) Create(username string) (string, error) {
	buf := make([]byte, tokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("session: generate token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(buf)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[token] = entry{username: username, expiresAt: time.Now().Add(s.ttl)}
	return token, nil
}

// Validate returns the username associated with token, if it exists and
// hasn't expired. An expired session is evicted on lookup.
func (s *Store) Validate(token string) (string, bool) {
	username, _, ok := s.Lookup(token)
	return username, ok
}

// Lookup is Validate plus the session's expiry time, for callers that
// report it (internal/authlocal's SessionValidator).
func (s *Store) Lookup(token string) (username string, expiresAt time.Time, ok bool) {
	if token == "" {
		return "", time.Time{}, false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	e, found := s.sessions[token]
	if !found {
		return "", time.Time{}, false
	}
	if time.Now().After(e.expiresAt) {
		delete(s.sessions, token)
		return "", time.Time{}, false
	}
	return e.username, e.expiresAt, true
}

// Destroy invalidates token (logout).
func (s *Store) Destroy(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, token)
}
