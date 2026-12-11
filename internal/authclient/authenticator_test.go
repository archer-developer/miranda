package authclient

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
)

// fake starts an authtest server with one user, alex/"pw", and a client
// for it.
func fake(t *testing.T) (*authtest.Server, *Client) {
	t.Helper()
	s := authtest.New(t)
	s.AddUser("alex", "Alex", "pw")
	c, err := New(Options{URL: s.URL, Token: s.Token, CACertPEM: s.CertPEM})
	require.NoError(t, err)
	return s, c
}

func TestLoginPassword_ReturnsTheSession(t *testing.T) {
	s, c := fake(t)
	before := time.Now()

	sess, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.NoError(t, err)
	require.NotEmpty(t, sess.Token)
	require.Equal(t, auth.User{Username: "alex", FullName: "Alex"}, sess.User)
	require.True(t, sess.KeyBearing)
	require.WithinDuration(t, before.Add(time.Hour), sess.ExpiresAt, time.Minute)
	require.True(t, s.KeyUnlocked("alex"))
}

func TestLoginPassword_WrongPassword(t *testing.T) {
	_, c := fake(t)
	_, err := c.LoginPassword(context.Background(), "alex", "nope")
	require.ErrorIs(t, err, auth.ErrInvalidCredentials)
	require.NotErrorIs(t, err, auth.ErrUnavailable)
}

func TestInfo_IsCachedAndFailuresAreNot(t *testing.T) {
	s, c := fake(t)
	s.Respond(http.MethodGet, "/v1/info", authtest.Response{Status: 503})
	_, err := c.Info(context.Background())
	require.ErrorIs(t, err, auth.ErrUnavailable)

	s.Respond(http.MethodGet, "/v1/info", authtest.Response{Status: 200, Body: `{"webauthn_enabled":true}`})
	for range 3 {
		info, err := c.Info(context.Background())
		require.NoError(t, err)
		require.True(t, info.WebAuthnEnabled)
	}
	require.Equal(t, 2, s.Calls(http.MethodGet, "/v1/info"), "one failed call, then one cached answer")

	now := time.Now()
	c.now = func() time.Time { return now.Add(InfoCacheTTL + time.Second) }
	_, err = c.Info(context.Background())
	require.NoError(t, err)
	require.Equal(t, 3, s.Calls(http.MethodGet, "/v1/info"), "asked again after the TTL")
}

func TestUsers_ListsTheServiceUsers(t *testing.T) {
	s, c := fake(t)
	s.AddUser("anna", "", "pw2")
	list, err := c.Users(context.Background())
	require.NoError(t, err)
	require.Equal(t, []auth.User{{Username: "alex", FullName: "Alex"}, {Username: "anna"}}, list)
}

func TestValidate_IntrospectsOnceThenUsesTheCache(t *testing.T) {
	s, c := fake(t)
	token, err := s.Create("alex")
	require.NoError(t, err)

	for range 3 {
		sess, err := c.Validate(context.Background(), token)
		require.NoError(t, err)
		require.Equal(t, token, sess.Token)
		require.Equal(t, "alex", sess.User.Username)
		require.False(t, sess.KeyBearing, "Create makes a session that unlocked nothing")
	}
	require.Equal(t, 1, s.Calls(http.MethodPost, "/v1/sessions/introspect"))
	require.JSONEq(t, `{"session_token":"`+token+`"}`, string(s.Requests(http.MethodPost, "/v1/sessions/introspect")[0]))
}

func TestValidate_CacheExpiresAfterTheTTL(t *testing.T) {
	s, c := fake(t)
	token, err := s.Create("alex")
	require.NoError(t, err)
	_, err = c.Validate(context.Background(), token)
	require.NoError(t, err)

	s.Expire(token)
	now := time.Now()
	c.now = func() time.Time { return now.Add(SessionCacheTTL + time.Second) }
	_, err = c.Validate(context.Background(), token)
	require.ErrorIs(t, err, auth.ErrInvalidSession)
}

func TestValidate_InactiveAndEmptyAreInvalidSession(t *testing.T) {
	s, c := fake(t)
	_, err := c.Validate(context.Background(), "unknown")
	require.ErrorIs(t, err, auth.ErrInvalidSession)
	_, err = c.Validate(context.Background(), "")
	require.ErrorIs(t, err, auth.ErrInvalidSession)
	require.Equal(t, 1, s.Calls(http.MethodPost, "/v1/sessions/introspect"), "an empty token is never sent")
}

func TestValidate_OutageIsUnavailableButTheCacheStillAnswers(t *testing.T) {
	s, c := fake(t)
	cached, err := s.Create("alex")
	require.NoError(t, err)
	uncached, err := s.Create("alex")
	require.NoError(t, err)
	_, err = c.Validate(context.Background(), cached)
	require.NoError(t, err)

	s.SetDown(true)
	_, err = c.Validate(context.Background(), cached)
	require.NoError(t, err, "within the cache TTL a session still validates (§4.4)")
	_, err = c.Validate(context.Background(), uncached)
	require.ErrorIs(t, err, auth.ErrUnavailable)
	require.NotErrorIs(t, err, auth.ErrInvalidSession)
}

// B-19: Logout evicts the token from the one cache Validate reads, so a
// logged-out cookie stops validating at once, not after the TTL.
func TestLogout_EvictsTheCachedSession(t *testing.T) {
	s, c := fake(t)
	sess, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.NoError(t, err)
	_, err = c.Validate(context.Background(), sess.Token)
	require.NoError(t, err)
	require.Equal(t, 0, s.Calls(http.MethodPost, "/v1/sessions/introspect"), "the login primed the cache")

	require.NoError(t, c.Logout(context.Background(), sess.Token))
	require.JSONEq(t, `{"session_token":"`+sess.Token+`"}`, string(s.Requests(http.MethodPost, "/v1/logout")[0]))
	_, err = c.Validate(context.Background(), sess.Token)
	require.ErrorIs(t, err, auth.ErrInvalidSession)
	require.False(t, s.KeyUnlocked("alex"))
}

func TestLogout_FailureStillEvicts(t *testing.T) {
	s, c := fake(t)
	sess, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.NoError(t, err)

	s.SetDown(true)
	require.ErrorIs(t, c.Logout(context.Background(), sess.Token), auth.ErrUnavailable)
	_, err = c.Validate(context.Background(), sess.Token)
	require.ErrorIs(t, err, auth.ErrUnavailable, "re-checked with the service, not served from the cache")
}

// B-19, the first evict: while the logout call is in flight the cached
// session is already gone, so a request in that window re-checks with the
// service instead of being served from the cache.
func TestLogout_EvictsBeforeTheCall(t *testing.T) {
	s, c := fake(t)
	sess, err := c.LoginPassword(context.Background(), "alex", "pw")
	require.NoError(t, err)
	p := pause(t, c, "/v1/logout", true)

	loggedOut := make(chan error, 1)
	go func() { loggedOut <- c.Logout(context.Background(), sess.Token) }()
	<-p.arrived
	_, err = c.Validate(context.Background(), sess.Token)
	require.NoError(t, err, "still active at miranda-auth")
	require.Equal(t, 1, s.Calls(http.MethodPost, "/v1/sessions/introspect"), "re-checked, not served from the cache the login primed")
	p.unblock()
	require.NoError(t, <-loggedOut)
}

// pausing wraps the client's transport and holds the first request to
// path until unblock is called: before it is sent (before) or after it
// was answered, before the caller sees the answer. arrived is closed when
// that request is held; later requests pass straight through.
type pausing struct {
	base    http.RoundTripper
	path    string
	before  bool
	arrived chan struct{}
	release chan struct{}
	once    sync.Once
	unblock func() // closes release; safe to call more than once
}

func (p *pausing) RoundTrip(req *http.Request) (*http.Response, error) {
	hold := false
	if req.URL.Path == p.path {
		p.once.Do(func() { hold = true })
	}
	if !hold {
		return p.base.RoundTrip(req)
	}
	if p.before {
		close(p.arrived)
		<-p.release
		return p.base.RoundTrip(req)
	}
	resp, err := p.base.RoundTrip(req)
	close(p.arrived)
	<-p.release
	return resp, err
}

// pause installs a pausing transport on c. The held request is released
// at the end of the test at the latest, so a failed assertion never leaves
// a goroutine blocked on it.
func pause(t *testing.T, c *Client, path string, before bool) *pausing {
	t.Helper()
	p := &pausing{base: c.http.Transport, path: path, before: before, arrived: make(chan struct{}), release: make(chan struct{})}
	p.unblock = sync.OnceFunc(func() { close(p.release) })
	t.Cleanup(p.unblock)
	c.http.Transport = p
	return p
}

// A Validate racing a Logout must not leave the logged-out token cached
// as active: the cookie would keep validating for the cache TTL.
func TestLogout_RacingIntrospectionIsNotCached(t *testing.T) {
	t.Run("answered active before the logout, returned after it", func(t *testing.T) {
		s, c := fake(t)
		token, err := s.Create("alex")
		require.NoError(t, err)
		p := pause(t, c, "/v1/sessions/introspect", false)

		validated := make(chan error, 1)
		go func() {
			_, err := c.Validate(context.Background(), token)
			validated <- err
		}()
		<-p.arrived // miranda-auth has answered "active"
		require.NoError(t, c.Logout(context.Background(), token))
		p.unblock()
		require.NoError(t, <-validated, "that Validate began before the logout")

		_, err = c.Validate(context.Background(), token)
		require.ErrorIs(t, err, auth.ErrInvalidSession)
		require.Equal(t, 2, s.Calls(http.MethodPost, "/v1/sessions/introspect"), "re-checked, not served from the cache")
	})
	t.Run("run while the logout call is in flight", func(t *testing.T) {
		s, c := fake(t)
		token, err := s.Create("alex")
		require.NoError(t, err)
		p := pause(t, c, "/v1/logout", true)

		loggedOut := make(chan error, 1)
		go func() { loggedOut <- c.Logout(context.Background(), token) }()
		<-p.arrived // Logout has evicted; miranda-auth hasn't seen the logout yet
		_, err = c.Validate(context.Background(), token)
		require.NoError(t, err, "still active at miranda-auth")
		p.unblock()
		require.NoError(t, <-loggedOut)

		_, err = c.Validate(context.Background(), token)
		require.ErrorIs(t, err, auth.ErrInvalidSession)
	})
}

func TestCache_ConcurrentUseIsSafe(t *testing.T) {
	s, c := fake(t)
	token, err := s.Create("alex")
	require.NoError(t, err)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			_, _ = c.Validate(context.Background(), token)
			c.sessions.evict(token)
		})
	}
	wg.Wait()
}

// §5.2 rows 2 and 3: login begin returns the id and options unwrapped;
// finish strips the browser's ceremonyId and sends it as challenge_id.
func TestPasskeyLogin_RelayShapes(t *testing.T) {
	s, c := fake(t)
	s.SetPasskeyUser("alex")

	ceremony, err := c.BeginPasskeyLogin(context.Background())
	require.NoError(t, err)
	require.Equal(t, "ceremony-1", ceremony.ID)
	require.JSONEq(t, `{"publicKey":{"challenge":"Y2hhbGxlbmdl"}}`, string(ceremony.Options))
	require.Empty(t, s.Requests(http.MethodPost, "/v1/webauthn/login/begin")[0], "begin has no body")

	browser := json.RawMessage(`{"id":"cred","type":"public-key","response":{"clientDataJSON":"e30"},"ceremonyId":"ceremony-1"}`)
	sess, err := c.FinishPasskeyLogin(context.Background(), "ceremony-1", browser)
	require.NoError(t, err)
	require.Equal(t, "alex", sess.User.Username)
	require.JSONEq(t,
		`{"challenge_id":"ceremony-1","credential":{"id":"cred","type":"public-key","response":{"clientDataJSON":"e30"}}}`,
		string(s.Requests(http.MethodPost, "/v1/webauthn/login/finish")[0]))
}

func TestPasskeyLogin_Errors(t *testing.T) {
	s, c := fake(t)
	_, err := c.FinishPasskeyLogin(context.Background(), "c", json.RawMessage(`{"ceremonyId":"c"}`))
	require.ErrorIs(t, err, auth.ErrInvalidAssertion)

	_, err = c.FinishPasskeyLogin(context.Background(), "c", json.RawMessage(`[1]`))
	require.ErrorIs(t, err, auth.ErrBadCredential)
	require.Equal(t, 1, s.Calls(http.MethodPost, "/v1/webauthn/login/finish"), "a non-object credential is never sent")

	s.SetWebAuthn(false)
	_, err = c.BeginPasskeyLogin(context.Background())
	require.ErrorIs(t, err, auth.ErrWebAuthnDisabled)
}
