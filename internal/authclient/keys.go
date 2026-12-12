package authclient

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"

	"github.com/archer-developer/miranda/internal/auth"
)

var _ auth.KeyProvider = (*Client)(nil)

// keySize is a master key's length (AES-256, miranda-auth's keyring).
const keySize = 32

// Get implements auth.KeyProvider: GET /v1/keys/{username}, on every call
// (no client-side key cache). ErrKeyLocked when the key isn't unlocked;
// anything else, ErrUnavailable included, fails the tool call. The call
// is by username and carries no session token, so nothing is evicted.
// An empty username is ErrKeyLocked without a call, as it was locally
// (GET /v1/keys/ would be a 404, which reads as a misconfiguration).
func (c *Client) Get(ctx context.Context, username string) ([]byte, error) {
	if username == "" {
		return nil, auth.ErrKeyLocked
	}
	var out struct {
		KeyHex string `json:"key_hex"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/keys/"+url.PathEscape(username), nil, &out); err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(out.KeyHex)
	if err != nil || len(key) != keySize {
		clear(key)
		return nil, auth.Wrap(auth.ErrUnavailable, fmt.Errorf("authclient: key response is not %d hex-encoded bytes", keySize))
	}
	return key, nil
}
