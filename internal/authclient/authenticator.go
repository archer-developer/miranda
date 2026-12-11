package authclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
)

var _ auth.Authenticator = (*Client)(nil)

type userJSON struct {
	Username string `json:"username"`
	FullName string `json:"full_name,omitempty"`
}

func (u userJSON) user() auth.User {
	return auth.User{Username: u.Username, FullName: u.FullName}
}

// loginResponse is every login endpoint's success body.
type loginResponse struct {
	SessionToken string    `json:"session_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	KeyBearing   bool      `json:"key_bearing"`
	User         userJSON  `json:"user"`
}

// session turns a login response into a Session and primes the cache, so
// the redirect that follows a login doesn't introspect again.
func (c *Client) session(r loginResponse) (auth.Session, error) {
	if r.SessionToken == "" || r.User.Username == "" {
		return auth.Session{}, auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: login response without session_token or user"))
	}
	s := auth.Session{Token: r.SessionToken, User: r.User.user(), ExpiresAt: r.ExpiresAt, KeyBearing: r.KeyBearing}
	c.sessions.put(s, c.now())
	return s, nil
}

// Info implements auth.Authenticator: GET /v1/info, cached InfoCacheTTL.
// Failures are not cached.
func (c *Client) Info(ctx context.Context) (auth.Info, error) {
	now := c.now()
	if info, ok := c.info.get(now); ok {
		return info, nil
	}
	var out struct {
		WebAuthnEnabled bool `json:"webauthn_enabled"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/info", nil, &out); err != nil {
		return auth.Info{}, err
	}
	info := auth.Info{WebAuthnEnabled: out.WebAuthnEnabled}
	c.info.put(info, now.Add(InfoCacheTTL))
	return info, nil
}

// Users implements auth.Authenticator: GET /v1/users.
func (c *Client) Users(ctx context.Context) ([]auth.User, error) {
	var out struct {
		Users []userJSON `json:"users"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/users", nil, &out); err != nil {
		return nil, err
	}
	list := make([]auth.User, 0, len(out.Users))
	for _, u := range out.Users {
		list = append(list, u.user())
	}
	return list, nil
}

// LoginPassword implements auth.Authenticator: POST /v1/login/password.
func (c *Client) LoginPassword(ctx context.Context, username, password string) (auth.Session, error) {
	in := struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}{username, password}
	var out loginResponse
	if err := c.do(ctx, http.MethodPost, "/v1/login/password", in, &out); err != nil {
		return auth.Session{}, err
	}
	return c.session(out)
}

// BeginPasskeyLogin implements auth.Authenticator: POST
// /v1/webauthn/login/begin (no body).
func (c *Client) BeginPasskeyLogin(ctx context.Context) (auth.Ceremony, error) {
	var out struct {
		ChallengeID      string          `json:"challenge_id"`
		PublicKeyOptions json.RawMessage `json:"public_key_options"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/webauthn/login/begin", nil, &out); err != nil {
		return auth.Ceremony{}, err
	}
	return auth.Ceremony{ID: out.ChallengeID, Options: out.PublicKeyOptions}, nil
}

// FinishPasskeyLogin implements auth.Authenticator: POST
// /v1/webauthn/login/finish. The browser's sibling ceremonyId is removed
// from the credential; ceremonyID travels as challenge_id.
func (c *Client) FinishPasskeyLogin(ctx context.Context, ceremonyID string, credential json.RawMessage) (auth.Session, error) {
	cred, err := withoutField(credential, "ceremonyId")
	if err != nil {
		return auth.Session{}, err
	}
	in := struct {
		ChallengeID string          `json:"challenge_id"`
		Credential  json.RawMessage `json:"credential"`
	}{ceremonyID, cred}
	var out loginResponse
	if err := c.do(ctx, http.MethodPost, "/v1/webauthn/login/finish", in, &out); err != nil {
		return auth.Session{}, err
	}
	return c.session(out)
}

// Logout implements auth.Authenticator: evicts token from the
// introspection cache first (B-19), then POST /v1/logout, then evicts
// again, whether the call worked or not. The first evict means even a
// failed logout re-checks the session on its next use; the second drops
// what a Validate running during the call cached ("active", answered
// before the service processed the logout), and the new generation it
// starts keeps an introspection still in flight from caching it later.
func (c *Client) Logout(ctx context.Context, token string) error {
	c.sessions.evict(token)
	defer c.sessions.evict(token)
	return c.do(ctx, http.MethodPost, "/v1/logout", tokenRequest{token}, nil)
}

// tokenRequest is the {session_token} body.
type tokenRequest struct {
	SessionToken string `json:"session_token"`
}

// withoutField removes Miranda's own sibling field from the browser's
// credential JSON, which miranda-auth would reject. A credential that is
// not a JSON object is ErrBadCredential and is never sent.
func withoutField(credential json.RawMessage, field string) (json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(credential, &obj); err != nil || obj == nil {
		return nil, auth.Wrap(auth.ErrBadCredential, fmt.Errorf("authclient: credential is not a JSON object"))
	}
	delete(obj, field)
	out, err := json.Marshal(obj)
	if err != nil {
		return nil, auth.Wrap(auth.ErrBadCredential, err)
	}
	return out, nil
}
