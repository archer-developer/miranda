package authclient

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
)

var _ auth.SessionValidator = (*Client)(nil)

// Validate implements auth.SessionValidator: a cached positive answer, or
// POST /v1/sessions/introspect. Inactive is ErrInvalidSession; a failed
// call is the call's error (ErrUnavailable for an outage), never
// ErrInvalidSession, so the caller answers 502 instead of logging the
// user out.
func (c *Client) Validate(ctx context.Context, token string) (auth.Session, error) {
	if token == "" {
		return auth.Session{}, auth.ErrInvalidSession
	}
	if s, ok := c.sessions.get(token, c.now()); ok {
		return s, nil
	}
	generation := c.sessions.current()
	var out struct {
		Active     bool      `json:"active"`
		User       *userJSON `json:"user"`
		ExpiresAt  time.Time `json:"expires_at"`
		KeyBearing bool      `json:"key_bearing"`
	}
	if err := c.doSession(ctx, http.MethodPost, "/v1/sessions/introspect", token, tokenRequest{token}, &out); err != nil {
		return auth.Session{}, err
	}
	if !out.Active || out.User == nil || out.User.Username == "" {
		c.sessions.evict(token)
		return auth.Session{}, auth.ErrInvalidSession
	}
	s := auth.Session{Token: token, User: out.User.user(), ExpiresAt: out.ExpiresAt, KeyBearing: out.KeyBearing}
	// Not cached when a logout (or any evict) ran while the call was in
	// flight: the answer may predate it.
	c.sessions.putIfCurrent(s, c.now(), generation)
	return s, nil
}

// doSession is do for a call that carries token: when miranda-auth says
// the session is dead (INVALID_SESSION), token leaves the introspection
// cache too, so the page guard (Validate) and the API agree at once
// instead of after the cache TTL.
func (c *Client) doSession(ctx context.Context, method, path, token string, in, out any) error {
	err := c.do(ctx, method, path, in, out)
	if errors.Is(err, auth.ErrInvalidSession) {
		c.sessions.evict(token)
	}
	return err
}
