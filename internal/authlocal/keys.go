package authlocal

import (
	"context"

	"github.com/archer-developer/miranda/internal/auth"
)

// KeyGetter is the one keyring method KeyProvider needs.
type KeyGetter interface {
	Get(username string) ([]byte, bool)
}

// KeyProvider is the local auth.KeyProvider over the keyring cache.
type KeyProvider struct {
	keys KeyGetter
}

var _ auth.KeyProvider = (*KeyProvider)(nil)

// NewKeyProvider builds the local KeyProvider.
func NewKeyProvider(keys KeyGetter) *KeyProvider {
	return &KeyProvider{keys: keys}
}

// Get returns a copy of username's unlocked key, or ErrKeyLocked. Unlike
// miranda-auth it doesn't ask for a live session: the key is returned
// whenever it is unlocked, as before. It never returns ErrUnavailable.
func (p *KeyProvider) Get(_ context.Context, username string) ([]byte, error) {
	key, ok := p.keys.Get(username)
	if !ok {
		return nil, auth.ErrKeyLocked
	}
	return key, nil
}
