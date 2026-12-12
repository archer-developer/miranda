package oauth2

// Removed in Task 17 together with internal/keyring: proves the copy in
// crypto.go reads and writes exactly what keyring.Wrap/Unwrap did, so
// tokens already in data/oauth.db keep opening after the switch.

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/keyring"
)

func TestCrypto_CompatibleWithKeyring(t *testing.T) {
	key := bytes.Repeat([]byte{3}, 32)
	aad := tokenAAD("alex", "google_calendar", "refresh")

	ciphertext, nonce, err := keyring.Wrap(key, []byte("refresh-token"), aad)
	require.NoError(t, err)
	got, err := unwrap(key, ciphertext, nonce, aad)
	require.NoError(t, err)
	require.Equal(t, []byte("refresh-token"), got)

	ciphertext, nonce, err = wrap(key, []byte("refresh-token"), aad)
	require.NoError(t, err)
	got, err = keyring.Unwrap(key, ciphertext, nonce, aad)
	require.NoError(t, err)
	require.Equal(t, []byte("refresh-token"), got)
}
