package oauth2

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
)

// wrap encrypts plaintext under key (the server-held 32-byte master key)
// with AES-256-GCM and a fresh random nonce, returning the ciphertext (GCM
// tag appended) and the nonce. aad binds the ciphertext to its row (see
// tokenAAD), so a row spliced into another's identity fails to open.
//
// A copy of the former internal/keyring's Wrap, made when the keyring moved
// to miranda-auth (extraction plan §3): the stored format is byte-for-byte
// the same, so data/oauth.db written before the move still opens.
func wrap(key, plaintext, aad []byte) (ciphertext, nonce []byte, err error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, nil, err
	}
	nonce = make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, fmt.Errorf("oauth2: generate nonce: %w", err)
	}
	return gcm.Seal(nil, nonce, plaintext, aad), nonce, nil
}

// unwrap reverses wrap. It fails (tag mismatch) unless key, ciphertext,
// nonce and aad all match what wrap produced together.
func unwrap(key, ciphertext, nonce, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	plaintext, err := gcm.Open(nil, nonce, ciphertext, aad)
	if err != nil {
		return nil, fmt.Errorf("oauth2: unwrap: %w", err)
	}
	return plaintext, nil
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("oauth2: new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("oauth2: new gcm: %w", err)
	}
	return gcm, nil
}
