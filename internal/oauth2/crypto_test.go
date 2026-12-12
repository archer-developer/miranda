package oauth2

import (
	"bytes"
	"encoding/hex"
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

// The vector below was produced by the former internal/keyring's Wrap (the
// helper this package's wrap replaced) and must never be regenerated: it
// pins the stored token format, so a self-consistent change to wrap/unwrap
// fails here instead of on the tokens already in data/oauth.db.
func TestUnwrap_GoldenVectorFromTheKeyringEra(t *testing.T) {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i*7 + 1)
	}
	nonce, err := hex.DecodeString("762cb3d123edb49af011ee8f")
	require.NoError(t, err)
	ciphertext, err := hex.DecodeString("0557136332574db8dc65c0551cd3aeccc781cef08dafffc767eb82c86b45e95b8cbf5ffafe05dea974633b043c")
	require.NoError(t, err)
	aad := []byte("alex|google_calendar|refresh")

	got, err := unwrap(key, ciphertext, nonce, aad)
	require.NoError(t, err)
	require.Equal(t, []byte("1//0refresh-token-fixed-value"), got)

	_, err = unwrap(key, ciphertext, nonce, []byte("alex|google_calendar|access"))
	require.Error(t, err)
}
