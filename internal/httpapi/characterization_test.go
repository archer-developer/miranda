package httpapi

// Characterization tests for authorize(): how a session cookie and the
// bearer token combine on POST /api/v1/input and GET /ws/logs. Plan B
// switches authorize() to auth.SessionValidator; these assertions must keep
// passing unchanged.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda-llm/llmtest"
	agentloop "github.com/archer-developer/miranda/internal/agent_loop"
	"github.com/archer-developer/miranda/internal/authlocal"
	"github.com/archer-developer/miranda/internal/config"
	"github.com/archer-developer/miranda/internal/session"
	"github.com/archer-developer/miranda/internal/users"
)

// postInput sends one /api/v1/input request with an optional session
// cookie (spelled out: the name is part of the pinned behaviour) and an
// optional bearer token, and returns the status code.
func postInput(t *testing.T, url, cookie, bearer string, in agentloop.InputRequest) int {
	t.Helper()
	body, err := json.Marshal(in)
	require.NoError(t, err)
	req, err := http.NewRequest(http.MethodPost, url+"/api/v1/input", bytes.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "miranda_session", Value: cookie})
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestChar_Authorize_ExpiredCookieFallsBackToBearer(t *testing.T) {
	o, historyStore, _ := newTestOrchestrator(t, llmtest.New("local", llmtest.Response{Text: "hi"}))
	sessions := session.NewStore(-time.Second) // born expired
	token, err := sessions.Create("anna")
	require.NoError(t, err)

	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, localSessions(sessions))
	ts := httptest.NewServer(server)
	defer ts.Close()

	require.Equal(t, http.StatusOK, postInput(t, ts.URL, token, "secret", agentloop.InputRequest{Source: "cli", UserID: "bob", Text: "hi"}))

	convos, err := historyStore.RecentConversations(t.Context(), "bob", 10)
	require.NoError(t, err)
	require.Len(t, convos, 1, "the bearer path keeps the client-supplied identity")
	anna, err := historyStore.RecentConversations(t.Context(), "anna", 10)
	require.NoError(t, err)
	require.Empty(t, anna, "an expired cookie confers no identity")
}

func TestChar_Authorize_ExpiredCookieWithoutBearerIsUnauthorized(t *testing.T) {
	o, _, _ := newTestOrchestrator(t, llmtest.New("local"))
	sessions := session.NewStore(-time.Second)
	token, err := sessions.Create("anna")
	require.NoError(t, err)

	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, localSessions(sessions))
	ts := httptest.NewServer(server)
	defer ts.Close()

	require.Equal(t, http.StatusUnauthorized, postInput(t, ts.URL, token, "", agentloop.InputRequest{Source: "web_ui", Text: "hi"}))
}

// The HTTP API trusts a live session's username as is; unlike the web UI's
// middleware it never checks the user against the registry, even with a
// registry configured (as in production) that doesn't know the user.
func TestChar_Authorize_SessionForUserMissingFromRegistryIsAccepted(t *testing.T) {
	o, historyStore, _ := newTestOrchestrator(t, llmtest.New("local", llmtest.Response{Text: "hi"}))
	registry, err := users.NewRegistry([]config.UserConfig{{Username: "anna", PasswordHash: "x"}})
	require.NoError(t, err)
	_, known := registry.Get("ghost")
	require.False(t, known)
	sessions := session.NewStore(time.Hour)
	token, err := sessions.Create("ghost")
	require.NoError(t, err)

	server := NewServer(o, o.Hub(), "secret", nil, nil, registry, authlocal.NewSessionValidator(sessions, registry, nil))
	ts := httptest.NewServer(server)
	defer ts.Close()

	require.Equal(t, http.StatusOK, postInput(t, ts.URL, token, "", agentloop.InputRequest{Source: "cli", UserID: "someone-else", Text: "hi"}))

	convos, err := historyStore.RecentConversations(t.Context(), "ghost", 10)
	require.NoError(t, err)
	require.Len(t, convos, 1)
}

func TestChar_WSLogs_SessionCookieAuthorizes(t *testing.T) {
	o, _, _ := newTestOrchestrator(t, llmtest.New("local"))
	sessions := session.NewStore(time.Hour)
	token, err := sessions.Create("anna")
	require.NoError(t, err)

	server := NewServer(o, o.Hub(), "secret", nil, nil, nil, localSessions(sessions))
	ts := httptest.NewServer(server)
	defer ts.Close()

	unauth, err := http.Get(ts.URL + "/ws/logs")
	require.NoError(t, err)
	defer unauth.Body.Close()
	require.Equal(t, http.StatusUnauthorized, unauth.StatusCode)

	header := http.Header{}
	header.Set("Cookie", "miranda_session="+token)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/logs"
	conn, _, err := websocket.Dial(t.Context(), wsURL, &websocket.DialOptions{HTTPHeader: header}) //nolint:bodyclose // closed below
	require.NoError(t, err)
	_ = conn.CloseNow()
}
