package oauth2

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWrapUnwrap_RoundTrips(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	aad := tokenAAD("alex", "google_calendar", "access")

	ciphertext, nonce, err := wrap(key, []byte("access-token"), aad)
	require.NoError(t, err)
	got, err := unwrap(key, ciphertext, nonce, aad)
	require.NoError(t, err)
	require.Equal(t, []byte("access-token"), got)
}

func TestUnwrap_FailsOnWrongKeyOrSplicedAAD(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	aad := tokenAAD("alex", "google_calendar", "access")
	ciphertext, nonce, err := wrap(key, []byte("access-token"), aad)
	require.NoError(t, err)

	_, err = unwrap(bytes.Repeat([]byte{2}, 32), ciphertext, nonce, aad)
	require.Error(t, err)
	_, err = unwrap(key, ciphertext, nonce, tokenAAD("anna", "google_calendar", "access"))
	require.Error(t, err)
	_, err = unwrap(key, ciphertext, nonce, tokenAAD("alex", "google_calendar", "refresh"))
	require.Error(t, err)
}
