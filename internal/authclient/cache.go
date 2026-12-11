package authclient

import (
	"crypto/sha256"
	"sync"
	"time"

	"github.com/archer-developer/miranda/internal/auth"
)

// sessionCache holds positive introspections (extraction plan §4.4: 60 s).
// Keys are the SHA-256 of the token, and cached sessions carry no token,
// so the cache never holds a raw session token. Negative answers are not
// cached: a dead token never comes back to life, and not caching them
// keeps garbage cookies from growing the map.
//
// generation guards against a stale positive answer outliving a logout: an
// introspection that was in flight while evict ran must not put its
// "active" back afterwards. Validate reads the generation before it calls
// the service and stores the answer with putIfCurrent, which drops it when
// any evict happened in between.
type sessionCache struct {
	ttl time.Duration

	mu         sync.Mutex
	entries    map[[sha256.Size]byte]cacheEntry
	generation uint64
}

type cacheEntry struct {
	session auth.Session // Token cleared
	until   time.Time
}

// pruneThreshold is the size above which put drops expired entries.
const pruneThreshold = 256

func newSessionCache(ttl time.Duration) *sessionCache {
	return &sessionCache{ttl: ttl, entries: make(map[[sha256.Size]byte]cacheEntry)}
}

// get returns token's session if it was cached and is still fresh.
func (c *sessionCache) get(token string, now time.Time) (auth.Session, bool) {
	key := sha256.Sum256([]byte(token))
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return auth.Session{}, false
	}
	if !now.Before(e.until) {
		delete(c.entries, key)
		return auth.Session{}, false
	}
	s := e.session
	s.Token = token
	return s, true
}

// current returns the eviction generation, to pass to putIfCurrent.
func (c *sessionCache) current() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.generation
}

// put caches s until the TTL or the session's own expiry, whichever is
// first. Only for a session that was just created (a login): nothing can
// have evicted its token yet.
func (c *sessionCache) put(s auth.Session, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.putLocked(s, now)
}

// putIfCurrent caches s like put, unless an evict happened since
// generation was read: the answer may predate a logout.
func (c *sessionCache) putIfCurrent(s auth.Session, now time.Time, generation uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.generation != generation {
		return
	}
	c.putLocked(s, now)
}

func (c *sessionCache) putLocked(s auth.Session, now time.Time) {
	until := now.Add(c.ttl)
	if !s.ExpiresAt.IsZero() && s.ExpiresAt.Before(until) {
		until = s.ExpiresAt
	}
	key := sha256.Sum256([]byte(s.Token))
	s.Token = ""
	if len(c.entries) >= pruneThreshold {
		for k, e := range c.entries {
			if !now.Before(e.until) {
				delete(c.entries, k)
			}
		}
	}
	c.entries[key] = cacheEntry{session: s, until: until}
}

// evict forgets token at once (logout, or the service called it dead) and
// starts a new generation, so an introspection already in flight can't
// cache it again.
func (c *sessionCache) evict(token string) {
	key := sha256.Sum256([]byte(token))
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
	c.generation++
}

// infoCache holds the last successful GET /v1/info.
type infoCache struct {
	mu    sync.Mutex
	info  auth.Info
	until time.Time
}

func (c *infoCache) get(now time.Time) (auth.Info, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info, now.Before(c.until)
}

func (c *infoCache) put(info auth.Info, until time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.info, c.until = info, until
}
