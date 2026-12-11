package httpapi

// What authorize() does when the auth backend can't answer a session check
// (ErrUnavailable, ErrInternal, ErrRateLimited), which the local
// implementation never reports and Plan C's remote client will.

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda-llm/llmtest"
	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
	"github.com/archer-developer/miranda/internal/auth"
)

// failingSessions is a SessionValidator whose every check fails with err.
type failingSessions struct{ err error }

func (f failingSessions) Validate(context.Context, string) (auth.Session, error) {
	return auth.Session{}, f.err
}

// sessionCheckErrors are the failures that leave a session's state unknown.
var sessionCheckErrors = []error{
	auth.ErrUnavailable,
	auth.Wrap(auth.ErrInternal, errors.New("boom")),
	&auth.RateLimitedError{RetryAfter: time.Minute},
}

// newFailingServer is a server whose session checks fail with err, with
// file upload on so every authorize() caller is routed.
func newFailingServer(t *testing.T, authToken string, err error) *httptest.Server {
	t.Helper()
	o, _, _ := newTestOrchestrator(t, llmtest.New("local", llmtest.Response{Text: "hi"}))
	server := NewServer(o, o.Hub(), authToken, nil, nil, nil, failingSessions{err: err})
	server.SetUploadHandler(0)
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)
	return ts
}

// statusOf sends one request with the given cookie and bearer token (either
// may be empty) and returns the status code.
func statusOf(t *testing.T, method, url, cookie, bearer string) int {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader("{}"))
	require.NoError(t, err)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie})
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode
}

// authorizedRoutes are every route authorize() guards.
var authorizedRoutes = []struct{ method, path string }{
	{http.MethodPost, "/api/v1/input"},
	{http.MethodGet, "/ws/logs"},
	{http.MethodGet, "/ws/chat/alex"},
	{http.MethodPost, "/api/upload"},
	{http.MethodGet, "/api/files/some-id"},
}

func TestAuthorize_SessionCheckFailureIs502(t *testing.T) {
	for _, checkErr := range sessionCheckErrors {
		ts := newFailingServer(t, "secret", checkErr)
		for _, rt := range authorizedRoutes {
			require.Equal(t, http.StatusBadGateway, statusOf(t, rt.method, ts.URL+rt.path, "tok", ""),
				"%s %s with %v: an outage must not look like a logout", rt.method, rt.path, checkErr)
		}
	}
}

// A cookie that couldn't be checked wins over a valid bearer token: the
// browser is logged in as someone, and falling through would run its
// request under the bearer path's identity instead.
func TestAuthorize_SessionCheckFailureWinsOverTheBearerToken(t *testing.T) {
	for _, checkErr := range sessionCheckErrors {
		ts := newFailingServer(t, "secret", checkErr)

		require.Equal(t, http.StatusBadGateway, statusOf(t, http.MethodGet, ts.URL+"/ws/chat/alex", "tok", "secret"), "%v", checkErr)
		for _, rt := range authorizedRoutes {
			require.Equal(t, http.StatusBadGateway, statusOf(t, rt.method, ts.URL+rt.path, "tok", "secret"),
				"%s %s with %v", rt.method, rt.path, checkErr)
		}
	}
}

// With server.auth_token empty (LAN dev mode) the bearer check always
// passes; a cookie that couldn't be checked still answers 502 instead of
// running the request as the anonymous default user.
func TestAuthorize_SessionCheckFailureWinsOverOpenDevMode(t *testing.T) {
	ts := newFailingServer(t, "", auth.ErrUnavailable)

	require.Equal(t, http.StatusBadGateway, postInput(t, ts.URL, "tok", "", agentloop.InputRequest{Source: "web_ui", Text: "hi"}))
}

func TestAuthorize_BackendDownWithoutCookieIs401(t *testing.T) {
	ts := newFailingServer(t, "secret", auth.ErrUnavailable)

	require.Equal(t, http.StatusUnauthorized, postInput(t, ts.URL, "", "", agentloop.InputRequest{Source: "web_ui", Text: "hi"}),
		"no cookie means the backend was never asked")
}

func TestAuthorize_BackendDownStillAcceptsTheBearerTokenWithoutACookie(t *testing.T) {
	ts := newFailingServer(t, "secret", auth.ErrUnavailable)

	require.Equal(t, http.StatusOK, postInput(t, ts.URL, "", "secret", agentloop.InputRequest{Source: "cli", UserID: "bob", Text: "hi"}),
		"HA and scripts send no cookie and keep working through an auth outage")
}

// An invalid session is no session: the bearer token decides, as before.
func TestAuthorize_InvalidSessionFallsBackToTheBearerToken(t *testing.T) {
	ts := newFailingServer(t, "secret", auth.ErrInvalidSession)

	require.Equal(t, http.StatusOK, postInput(t, ts.URL, "tok", "secret", agentloop.InputRequest{Source: "cli", UserID: "bob", Text: "hi"}))
	require.Equal(t, http.StatusUnauthorized, postInput(t, ts.URL, "tok", "", agentloop.InputRequest{Source: "web_ui", Text: "hi"}))
}

// Plan C: the 502 branch logs the session-check error, never the cookie;
// a plain 401 logs nothing.
func TestAuthorize_SessionCheckFailureIsLoggedWithoutTheToken(t *testing.T) {
	var logs bytes.Buffer
	o, _, _ := newTestOrchestrator(t, llmtest.New("local", llmtest.Response{Text: "hi"}))
	server := NewServer(o, o.Hub(), "bearer-secret", nil, slog.New(slog.NewTextHandler(&logs, nil)), nil,
		failingSessions{err: auth.Wrap(auth.ErrUnavailable, errors.New("dial tcp: connection refused"))})
	ts := httptest.NewServer(server)
	t.Cleanup(ts.Close)

	require.Equal(t, http.StatusUnauthorized, statusOf(t, http.MethodPost, ts.URL+"/api/v1/input", "", ""))
	require.NotContains(t, logs.String(), "level=WARN", "a request without credentials is not an auth-service problem")

	require.Equal(t, http.StatusBadGateway, statusOf(t, http.MethodPost, ts.URL+"/api/v1/input", "cookie-secret-Zq7", ""))
	require.Contains(t, logs.String(), `level=WARN msg="auth: session check failed"`)
	require.Contains(t, logs.String(), "connection refused")
	require.NotContains(t, logs.String(), "cookie-secret-Zq7")
	require.NotContains(t, logs.String(), "bearer-secret")
}
