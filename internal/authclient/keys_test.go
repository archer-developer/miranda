package authclient

import (
	"context"
	"net/http"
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

func TestGet_EscapesTheUsername(t *testing.T) {
	s, c := fake(t)
	_, err := c.Get(context.Background(), "a/b c")
	require.ErrorIs(t, err, auth.ErrKeyLocked)
	require.Equal(t, 1, s.Calls(http.MethodGet, "/v1/keys/a/b c"), "one path segment, decoded by the server")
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
