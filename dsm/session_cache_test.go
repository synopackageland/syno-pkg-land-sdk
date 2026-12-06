package dsm

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
)

type countingAuth struct {
	calls int
	err   error
}

func (a *countingAuth) Authenticate(*http.Request) (api.Identity, error) {
	a.calls++
	if a.err != nil {
		return api.Identity{}, a.err
	}
	return api.Identity{User: "alice", Admin: a.calls == 1}, nil
}

func cacheRequest(cookie, token, addr string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	if cookie != "" {
		r.Header.Set("Cookie", cookie)
	}
	r.Header.Set("X-SYNO-TOKEN", token)
	r.RemoteAddr = addr + ":0"
	return r
}

func TestSessionCacheKeepsVerifiedSessionsForTTL(t *testing.T) {
	next := &countingAuth{}
	c, err := CacheSessions(next, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	auth := func(cookie, token, addr string) api.Identity {
		t.Helper()
		id, err := c.Authenticate(cacheRequest(cookie, token, addr))
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	if id := auth("id=s1", "t1", "192.0.2.1"); !id.Admin {
		t.Fatalf("first identity %+v", id)
	}
	// The cached identity, administrator flag included, until the TTL ends.
	now = now.Add(9 * time.Minute)
	if id := auth("id=s1", "t1", "192.0.2.1"); !id.Admin || next.calls != 1 {
		t.Fatalf("not cached: %+v after %d calls", id, next.calls)
	}
	for _, other := range [][3]string{{"id=s2", "t1", "192.0.2.1"}, {"id=s1", "t2", "192.0.2.1"}, {"id=s1", "t1", "192.0.2.2"}, {"id=s1; _SSID=x", "t1", "192.0.2.1"}} {
		before := next.calls
		auth(other[0], other[1], other[2])
		if next.calls != before+1 {
			t.Fatalf("%v reused another session", other)
		}
	}
	now = now.Add(time.Minute)
	before := next.calls
	if id := auth("id=s1", "t1", "192.0.2.1"); id.Admin || next.calls != before+1 {
		t.Fatalf("expired entry reused: %+v", id)
	}
	// No DSM session cookie: never cached.
	before = next.calls
	auth("other=1", "t1", "192.0.2.1")
	auth("other=1", "t1", "192.0.2.1")
	if next.calls != before+2 {
		t.Fatal("cached a request without a session cookie")
	}
}

func TestSessionCacheNeverKeepsFailures(t *testing.T) {
	next := &countingAuth{err: api.ErrNoSession}
	c, _ := CacheSessions(next, time.Minute)
	for i := 0; i < 2; i++ {
		if _, err := c.Authenticate(cacheRequest("id=s1", "t", "192.0.2.1")); !errors.Is(err, api.ErrNoSession) {
			t.Fatal(err)
		}
	}
	if next.calls != 2 {
		t.Fatalf("failure cached: %d calls", next.calls)
	}
	for _, ttl := range []time.Duration{0, time.Millisecond, 2 * time.Hour} {
		if _, err := CacheSessions(next, ttl); err == nil {
			t.Fatalf("accepted TTL %v", ttl)
		}
	}
}

func TestSessionCacheIsBounded(t *testing.T) {
	c, _ := CacheSessions(&countingAuth{}, time.Hour)
	for i := 0; i < sessionCacheEntries+10; i++ {
		c.Authenticate(cacheRequest("id=s"+string(rune('a'+i%26))+time.Duration(i).String(), "t", "192.0.2.1"))
	}
	if len(c.entries) > sessionCacheEntries {
		t.Fatalf("%d entries", len(c.entries))
	}
}

func TestSessionCacheOverflowPreservesRecentlyUsedSessions(t *testing.T) {
	for _, hot := range []int{100, 500, 1000, 2000, sessionCacheEntries} {
		next := &countingAuth{}
		c, _ := CacheSessions(next, time.Hour)
		request := func(i int) {
			t.Helper()
			if _, err := c.Authenticate(cacheRequest(fmt.Sprintf("id=s%d", i), "t", "192.0.2.1")); err != nil {
				t.Fatal(err)
			}
		}
		for i := range sessionCacheEntries {
			request(i)
		}
		for i := range hot {
			request(i)
		}
		before := next.calls
		request(sessionCacheEntries)
		for i := range hot {
			request(i)
		}
		want := 1
		if hot == sessionCacheEntries {
			want += hot
		}
		if got := next.calls - before; got != want || c.SessionCacheStats()["capacityEvictions"] != uint64(want) {
			t.Fatalf("hot=%d got=%d want=%d stats=%v", hot, got, want, c.SessionCacheStats())
		}
		t.Logf("hot=%d native=%d", hot, next.calls-before)
	}
}

type parallelVerifier struct{}

func (parallelVerifier) Authenticate(*http.Request) (api.Identity, error) {
	return api.Identity{User: "alice"}, nil
}
func TestSessionCacheConcurrentCapacityAndExpiry(t *testing.T) {
	c, _ := CacheSessions(parallelVerifier{}, time.Minute)
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	var group sync.WaitGroup
	for worker := range 8 {
		group.Go(func() {
			for i := range sessionCacheEntries + 1 {
				_, err := c.Authenticate(cacheRequest(fmt.Sprintf("id=s%d", (i+worker)%(sessionCacheEntries+1)), "t", "192.0.2.1"))
				if err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	group.Wait()
	if len(c.entries) != sessionCacheEntries || len(c.entries) != c.recent.Len() {
		t.Fatal(len(c.entries), c.recent.Len())
	}
	req := cacheRequest("id=revoked", "t", "192.0.2.1")
	c.Authenticate(req)
	now = now.Add(time.Minute)
	c.next = &countingAuth{err: api.ErrNoSession}
	for range 2 {
		if _, err := c.Authenticate(req); !errors.Is(err, api.ErrNoSession) {
			t.Fatal(err)
		}
	}
	if c.SessionCacheStats()["expiredEvictions"] != 1 {
		t.Fatal(c.SessionCacheStats())
	}
}
