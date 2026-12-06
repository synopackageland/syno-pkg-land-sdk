package dsm

import (
	"container/list"
	"crypto/sha256"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
)

// MaxSessionCacheTTL bounds how long a daemon may trust a verified session.
const MaxSessionCacheTTL = time.Hour

const sessionCacheEntries = 4096

// SessionCache is an api.Authenticator for a resident daemon that remembers
// each verified DSM session (the id cookie, SynoToken and client address
// together) for ttl, so a busy page does not run authenticate.cgi and the
// administrator check on every request. Only successes are kept.
//
// The cost is staleness: for up to ttl after a sign-out, a disabled account
// or a lost administrator role, a request carrying that session's cookie and
// SynoToken is still accepted with the identity it had. Wrap only the session
// authenticator, inside dsm.NewEntryGate, so App entry decisions keep their
// own EntryCacheTTL. A CGI gains nothing from it: each request is a new process.
type SessionCache struct {
	next                                api.Authenticator
	ttl                                 time.Duration
	now                                 func() time.Time
	mu                                  sync.Mutex
	entries                             map[[32]byte]*list.Element
	recent                              list.List
	capacityEvictions, expiredEvictions uint64
	nativeCalls                         atomic.Uint64
}

type cachedSession struct {
	key [32]byte
	id  api.Identity
	at  time.Time
}

// CacheSessions wraps next with a SessionCache of ttl (1s to MaxSessionCacheTTL).
func CacheSessions(next api.Authenticator, ttl time.Duration) (*SessionCache, error) {
	if next == nil || ttl < time.Second || ttl > MaxSessionCacheTTL {
		return nil, errInvalidSessionCache
	}
	return &SessionCache{next: next, ttl: ttl, now: time.Now, entries: map[[32]byte]*list.Element{}}, nil
}

var errInvalidSessionCache = errors.New("session cache needs an authenticator and a TTL from 1s to 1h")

// SessionCacheStats returns aggregate process-local counters without cache keys.
func (c *SessionCache) SessionCacheStats() map[string]uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return map[string]uint64{"nativeCalls": c.nativeCalls.Load(), "capacityEvictions": c.capacityEvictions, "expiredEvictions": c.expiredEvictions}
}

func (c *SessionCache) Authenticate(r *http.Request) (api.Identity, error) {
	key, ok := sessionKey(r)
	if !ok {
		c.nativeCalls.Add(1)
		return c.next.Authenticate(r)
	}
	now := c.now()
	c.mu.Lock()
	if elem := c.entries[key]; elem != nil {
		hit := elem.Value.(cachedSession)
		if !now.Before(hit.at) && now.Sub(hit.at) < c.ttl {
			c.recent.MoveToFront(elem)
			c.mu.Unlock()
			return hit.id, nil
		}
		c.recent.Remove(elem)
		delete(c.entries, key)
		c.expiredEvictions++
	}
	c.mu.Unlock()
	c.nativeCalls.Add(1)
	id, err := c.next.Authenticate(r)
	if err != nil || id.User == "" {
		return id, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := cachedSession{key: key, id: id, at: now}
	if elem := c.entries[key]; elem != nil {
		// Concurrent cache misses can verify the same key. Keep the freshest
		// verification timestamp and only one node for the key.
		if !now.Before(elem.Value.(cachedSession).at) {
			elem.Value = entry
			c.recent.MoveToFront(elem)
		}
	} else {
		if len(c.entries) >= sessionCacheEntries {
			oldest := c.recent.Back()
			victim := c.recent.Remove(oldest).(cachedSession)
			delete(c.entries, victim.key)
			if now.Before(victim.at) || now.Sub(victim.at) >= c.ttl {
				c.expiredEvictions++
			} else {
				c.capacityEvictions++
			}
		}
		c.entries[key] = c.recent.PushFront(entry)
	}
	return id, nil
}

// sessionKey is everything authenticate.cgi sees (sessionEnv): the whole
// Cookie header, the SynoToken and the client address. Without a DSM session
// cookie there is nothing to remember.
func sessionKey(r *http.Request) ([32]byte, bool) {
	if cookie, err := r.Cookie("id"); err != nil || cookie.Value == "" {
		return [32]byte{}, false
	}
	addr, err := api.ClientAddress(r)
	if err != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256([]byte(r.Header.Get("Cookie") + "\x00" + r.Header.Get("X-SYNO-TOKEN") + "\x00" + addr)), true
}
