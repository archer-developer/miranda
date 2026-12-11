package authlocal

import (
	"bytes"
	"errors"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/archer-developer/miranda/internal/auth"
	"github.com/archer-developer/miranda/internal/keyring"
)

func newCacheKeyring(t *testing.T) (*keyring.Service, *keyring.Cache) {
	t.Helper()
	store, err := keyring.Open(filepath.Join(t.TempDir(), "keyring.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	cache := keyring.NewCache()
	return keyring.NewService(store, cache), cache
}

func TestKeyProvider_ReturnsUnlockedKeyOrErrKeyLocked(t *testing.T) {
	svc, cache := newCacheKeyring(t)
	key := bytes.Repeat([]byte{9}, 32)
	cache.Unlock("alex", bytes.Clone(key))
	p := NewKeyProvider(svc)

	got, err := p.Get(t.Context(), "alex")
	require.NoError(t, err)
	require.Equal(t, key, got)

	_, err = p.Get(t.Context(), "anna")
	require.ErrorIs(t, err, auth.ErrKeyLocked)

	svc.Lock("alex")
	_, err = p.Get(t.Context(), "alex")
	require.ErrorIs(t, err, auth.ErrKeyLocked)
}

// Every Get must return either the whole key or ErrKeyLocked, never a torn
// or zeroed key, while another goroutine keeps locking (which zeroes the
// cached bytes in place) and unlocking. Each reader also scribbles over the
// key it got: if Get handed out the cache's own array, or one shared copy,
// that would corrupt what later readers see. Checked on every read, not
// only at the end. The writer keeps each unlock until some reader has got
// the key, so every round has hits and the scribbling is exercised.
func TestKeyProvider_ConcurrentLockNeverYieldsATornKey(t *testing.T) {
	svc, cache := newCacheKeyring(t)
	want := bytes.Repeat([]byte{0xA5}, 32)
	p := NewKeyProvider(svc)

	var stop atomic.Bool
	var hits, misses atomic.Int64
	var wg sync.WaitGroup
	wg.Go(func() {
		defer stop.Store(true)
		for range 500 {
			target := hits.Load() + 1
			cache.Unlock("alex", bytes.Clone(want))
			for hits.Load() < target && !stop.Load() {
				runtime.Gosched()
			}
			svc.Lock("alex")
			if stop.Load() {
				return // a reader failed
			}
		}
	})
	for range 4 {
		wg.Go(func() {
			for !stop.Load() {
				got, err := p.Get(t.Context(), "alex")
				switch {
				case errors.Is(err, auth.ErrKeyLocked):
					misses.Add(1)
				case err != nil:
					t.Errorf("unexpected error: %v", err)
					stop.Store(true)
					return
				case !bytes.Equal(got, want):
					t.Errorf("torn key: %x", got)
					stop.Store(true)
					return
				default:
					hits.Add(1)
					clear(got) // must not affect the cache or another reader
				}
			}
		})
	}
	wg.Wait()

	require.GreaterOrEqual(t, hits.Load(), int64(500), "every unlock was read at least once")
	cache.Unlock("alex", bytes.Clone(want))
	got, err := p.Get(t.Context(), "alex")
	require.NoError(t, err)
	require.Equal(t, want, got)
}
