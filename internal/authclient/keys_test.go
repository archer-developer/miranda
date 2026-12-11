package authclient

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/authclient/authtest"
)

func TestGet_ReturnsTheUnlockedKeyOnEveryCall(t *testing.T) {
	s, c := fake(t)
	_, err := c.Get(context.Background(), "alex")
	require.ErrorIs(t, err, auth.ErrKeyLocked)

	login(t, c)
	for range 2 {
		key, err := c.Get(context.Background(), "alex")
		require.NoError(t, err)
		require.Equal(t, s.Key("alex"), key)
	}
	require.Equal(t, 3, s.Calls(http.MethodGet, "/v1/keys/alex"), "no client-side key cache")
}

// recording wraps the client's transport and keeps every request's URL as
// it went on the wire.
type recording struct {
	base http.RoundTripper
	mu   sync.Mutex
	urls []*url.URL
}

func (r *recording) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.urls = append(r.urls, req.URL)
	r.mu.Unlock()
	return r.base.RoundTrip(req)
}

func record(c *Client) *recording {
	r := &recording{base: c.http.Transport}
	c.http.Transport = r
	return r
}

// The username is one escaped path segment: a "/" doesn't split it and a
// "?" doesn't start a query string.
func TestGet_EscapesTheUsername(t *testing.T) {
	s, c := fake(t)
	rec := record(c)
	_, err := c.Get(context.Background(), "a/b c?d")
	require.ErrorIs(t, err, auth.ErrKeyLocked)

	require.Len(t, rec.urls, 1)
	require.Equal(t, "/v1/keys/a%2Fb%20c%3Fd", rec.urls[0].EscapedPath())
	require.Empty(t, rec.urls[0].RawQuery, "no query string")
	require.Equal(t, 1, s.Calls(http.MethodGet, "/v1/keys/a/b c?d"), "one request, the whole username in the path")
}

// An empty username reads as a locked key, as it did locally, without a
// call: GET /v1/keys/ is a 404, which would read as a misconfiguration and
// fail the tool call.
func TestGet_EmptyUsernameIsLockedWithoutACall(t *testing.T) {
	s, c := fake(t)
	rec := record(c)
	_, err := c.Get(context.Background(), "")
	require.ErrorIs(t, err, auth.ErrKeyLocked)
	require.Empty(t, rec.urls, "no request sent")
	require.Zero(t, s.Calls(http.MethodGet, "/v1/keys/"))
}

func TestGet_OutageAndGarbageAreUnavailable(t *testing.T) {
	s, c := fake(t)
	s.Respond(http.MethodGet, "/v1/keys/alex", authtest.Response{Status: 200, Body: `{"key_hex":"abcd"}`})
	_, err := c.Get(context.Background(), "alex")
	require.ErrorIs(t, err, auth.ErrUnavailable, "a short key is never injected")

	s.SetDown(true)
	_, err = c.Get(context.Background(), "alex")
	require.ErrorIs(t, err, auth.ErrUnavailable)
	require.NotErrorIs(t, err, auth.ErrKeyLocked, "an outage must fail the tool call, not run it without a key")
}
