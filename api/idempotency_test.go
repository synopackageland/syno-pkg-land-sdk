package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func idempotencyOperation(name, effect string) string {
	return fmt.Sprintf(`%q:{"summary":"%s","ai":"hidden","effect":%q,"permission":"authenticated","paramsSchema":{"type":"object"},"resultSchema":{"type":"object"},"flow":{"type":"invoke","method":%q}}`, name, name, effect, name)
}

type idempotencyFixture struct {
	srv   *Server
	store *IdempotencyStore
	runs  map[string]int
	now   time.Time
}

// newIdempotencyServer serves demo.write (write), demo.fail (write, refuses),
// demo.big (write, large reply) and demo.read (read), all for signed-in users.
func newIdempotencyServer(t *testing.T, auth Authenticator) *idempotencyFixture {
	t.Helper()
	f := &idempotencyFixture{runs: map[string]int{}, now: time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)}
	handler := func(method string) Handler {
		return func(_ context.Context, c Caller, params json.RawMessage) (any, error) {
			f.runs[method]++
			switch method {
			case "demo.fail":
				return nil, &Error{"not_found", "no such item"}
			case "demo.big":
				return map[string]string{"blob": strings.Repeat("x", MaxIdempotencyResultBytes)}, nil
			}
			return map[string]any{"run": f.runs[method], "user": c.User(), "params": params}, nil
		}
	}
	methods := []string{"demo.write", "demo.fail", "demo.big", "demo.read"}
	var ops []string
	var routes []Route
	perms := map[string]string{}
	for _, m := range methods {
		effect := "write"
		if m == "demo.read" {
			effect = "read"
		}
		ops = append(ops, idempotencyOperation(m, effect))
		routes = append(routes, Handle(m, handler(m)))
		perms[m] = "authenticated"
	}
	registry := []byte(`{"format":"synopkgland.api","version":2,"operations":{` + strings.Join(ops, ",") + `}}`)
	permissions, _ := json.Marshal(map[string]any{"schema": 1, "default": "administrators", "methods": perms})
	srv, err := NewServerWithOperations(auth, registry, permissions, routes...)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "idempotency")
	f.store = NewIdempotencyStore(dir)
	f.store.now = func() time.Time { return f.now }
	if err := srv.EnableIdempotency(f.store); err != nil {
		t.Fatal(err)
	}
	f.srv = srv
	return f
}

func withKey(key string) func(*http.Request) {
	return func(r *http.Request) { r.Header.Add(IdempotencyKeyHeader, key) }
}

func TestIdempotentReplayReturnsTheFirstReplyAndRunsOnce(t *testing.T) {
	f := newIdempotencyServer(t, &fakeAuth{user: "alice"})
	body := `{"method":"demo.write","params":{"b":1,"a":"x"}}`
	first, env := post(t, f.srv, body, withKey("op_123"))
	if !env.Success || first.Header().Get(IdempotentReplayedHeader) != "false" {
		t.Fatalf("first: %s %v", first.Body, first.Header())
	}
	// Same params in another member order and spacing are the same call.
	again, _ := post(t, f.srv, `{"method":"demo.write","params":{ "a":"x", "b":1 }}`, withKey("op_123"))
	if f.runs["demo.write"] != 1 || again.Header().Get(IdempotentReplayedHeader) != "true" || again.Body.String() != first.Body.String() {
		t.Fatalf("runs=%d replay=%q\nfirst %s\nagain %s", f.runs["demo.write"], again.Header().Get(IdempotentReplayedHeader), first.Body, again.Body)
	}
	// A refusal is a reply too: replayed, not run again.
	failed, env := post(t, f.srv, `{"method":"demo.fail","params":{}}`, withKey("op_124"))
	replayed, _ := post(t, f.srv, `{"method":"demo.fail","params":{}}`, withKey("op_124"))
	if env.Error == nil || env.Error.Code != "not_found" || f.runs["demo.fail"] != 1 || replayed.Body.String() != failed.Body.String() {
		t.Fatalf("refusal replay: runs=%d %s", f.runs["demo.fail"], replayed.Body)
	}
	// Without a key every call runs.
	post(t, f.srv, body)
	post(t, f.srv, body)
	if f.runs["demo.write"] != 3 {
		t.Fatalf("calls without a key ran %d times", f.runs["demo.write"])
	}
}

func TestIdempotencyKeyWithDifferentCallIsRefused(t *testing.T) {
	f := newIdempotencyServer(t, &fakeAuth{user: "alice"})
	post(t, f.srv, `{"method":"demo.write","params":{"a":1}}`, withKey("k1"))
	for _, body := range []string{`{"method":"demo.write","params":{"a":2}}`, `{"method":"demo.fail","params":{"a":1}}`} {
		rec, env := post(t, f.srv, body, withKey("k1"))
		if env.Error == nil || env.Error.Code != "idempotency_conflict" || rec.Header().Get(IdempotentReplayedHeader) != "" {
			t.Fatalf("%s: %s", body, rec.Body)
		}
	}
	if f.runs["demo.write"] != 1 || f.runs["demo.fail"] != 0 {
		t.Fatalf("runs %v", f.runs)
	}
	// Keys belong to the caller: another user's same key is a new call.
	other := &fakeAuth{user: "bob"}
	f2 := *f.srv
	f2.auth = other
	_, env := post(t, &f2, `{"method":"demo.write","params":{"a":2}}`, withKey("k1"))
	if !env.Success || f.runs["demo.write"] != 2 || !strings.Contains(string(env.Data), `"user":"bob"`) {
		t.Fatalf("other user: %+v runs %v", env, f.runs)
	}
}

func TestIdempotencyKeyExpires(t *testing.T) {
	f := newIdempotencyServer(t, &fakeAuth{user: "alice"})
	body := `{"method":"demo.write","params":{}}`
	post(t, f.srv, body, withKey("k1"))
	f.now = f.now.Add(IdempotencyTTL - time.Second)
	post(t, f.srv, body, withKey("k1"))
	if f.runs["demo.write"] != 1 {
		t.Fatal("replay before the TTL ran the call")
	}
	f.now = f.now.Add(2 * time.Second)
	rec, env := post(t, f.srv, `{"method":"demo.write","params":{"changed":true}}`, withKey("k1"))
	if !env.Success || f.runs["demo.write"] != 2 || rec.Header().Get(IdempotentReplayedHeader) != "false" {
		t.Fatalf("expired key: runs %d %s", f.runs["demo.write"], rec.Body)
	}
}

func TestReadMethodsIgnoreIdempotencyKey(t *testing.T) {
	f := newIdempotencyServer(t, &fakeAuth{user: "alice"})
	for i := 0; i < 2; i++ {
		rec, env := post(t, f.srv, `{"method":"demo.read","params":{}}`, withKey("k1"))
		if !env.Success || rec.Header().Get(IdempotentReplayedHeader) != "" {
			t.Fatalf("read: %s", rec.Body)
		}
	}
	// Even an invalid key is not looked at on a read.
	if _, env := post(t, f.srv, `{"method":"demo.read","params":{}}`, withKey("not a key")); !env.Success {
		t.Fatal("read refused an invalid key")
	}
	if f.runs["demo.read"] != 3 {
		t.Fatalf("reads ran %d times", f.runs["demo.read"])
	}
	// A read-only batch ignores it; a batch with a write is refused.
	if _, env := post(t, f.srv, `{"v":1,"calls":[{"method":"demo.read","params":{}}]}`, withKey("k1")); !env.Success {
		t.Fatal("read batch refused")
	}
	if _, env := post(t, f.srv, `{"v":1,"calls":[{"method":"demo.read"},{"method":"demo.write"}]}`, withKey("k1")); env.Error == nil || env.Error.Code != "bad_request" || f.runs["demo.write"] != 0 {
		t.Fatalf("write batch with key: %+v", env)
	}
	// Leaving the key out of the store's directory: reads stored nothing.
	entries, _ := os.ReadDir(f.store.dir)
	if len(entries) != 0 {
		t.Fatalf("store has %d entries", len(entries))
	}
}

func TestIdempotencyKeyBoundsAndStates(t *testing.T) {
	f := newIdempotencyServer(t, &fakeAuth{user: "alice"})
	for _, key := range []string{"has space", strings.Repeat("k", 129), "-lead"} {
		if _, env := post(t, f.srv, `{"method":"demo.write","params":{}}`, withKey(key)); env.Error == nil || env.Error.Code != "bad_request" {
			t.Fatalf("key %q accepted", key)
		}
	}
	if _, env := post(t, f.srv, `{"method":"demo.write","params":{}}`, withKey("a"), withKey("b")); env.Error == nil || env.Error.Code != "bad_request" {
		t.Fatal("repeated header accepted")
	}
	if f.runs["demo.write"] != 0 {
		t.Fatal("refused key ran the call")
	}

	// A huge reply is kept as its size and digest only.
	first, _ := post(t, f.srv, `{"method":"demo.big","params":{}}`, withKey("big"))
	rec, env := post(t, f.srv, `{"method":"demo.big","params":{}}`, withKey("big"))
	if f.runs["demo.big"] != 1 || env.Error == nil || env.Error.Code != "idempotency_result_too_large" || !strings.Contains(rec.Body.String(), fmt.Sprintf(`"bytes":%d`, first.Body.Len())) {
		t.Fatalf("large reply: %s", rec.Body)
	}
	name := filepath.Join(f.store.dir, idempotencyName("alice", "big"))
	if info, err := os.Stat(name); err != nil || info.Size() > 4096 || info.Mode().Perm() != 0o600 {
		t.Fatalf("stored large reply: %v %v", info, err)
	}

	// A claim still running answers in progress, then unknown after its lease.
	running := idempotencyRecord{Version: 1, User: "alice", Method: "demo.write", Params: mustDigest(t, `{}`), Created: f.now, LeaseEnds: f.now.Add(time.Minute)}
	root, err := f.store.open()
	if err != nil {
		t.Fatal(err)
	}
	if err := writeIdempotencyRecord(root, idempotencyName("alice", "busy"), running, true); err != nil {
		t.Fatal(err)
	}
	root.Close()
	if _, env := post(t, f.srv, `{"method":"demo.write","params":{}}`, withKey("busy")); env.Error == nil || env.Error.Code != "idempotency_in_progress" {
		t.Fatalf("running: %+v", env)
	}
	f.now = f.now.Add(2 * time.Minute)
	if _, env := post(t, f.srv, `{"method":"demo.write","params":{}}`, withKey("busy")); env.Error == nil || env.Error.Code != "idempotency_unknown" {
		t.Fatalf("lease over: %+v", env)
	}
	if f.runs["demo.write"] != 0 {
		t.Fatal("ran a call whose key was still claimed")
	}
}

func TestIdempotencyStoreStaysBoundedAndPrivate(t *testing.T) {
	f := newIdempotencyServer(t, &fakeAuth{user: "alice"})
	f.store.maxEntries = 3
	f.store.now = time.Now
	for i := 0; i < 3; i++ {
		post(t, f.srv, `{"method":"demo.write","params":{}}`, withKey(fmt.Sprintf("k%d", i)))
	}
	// Age the entries past the running lease so they may be evicted.
	old := time.Now().Add(-time.Hour)
	entries, _ := os.ReadDir(f.store.dir)
	for i, e := range entries {
		os.Chtimes(filepath.Join(f.store.dir, e.Name()), old, old.Add(time.Duration(i)*time.Second))
	}
	post(t, f.srv, `{"method":"demo.write","params":{}}`, withKey("k3"))
	if entries, _ = os.ReadDir(f.store.dir); len(entries) > 3 {
		t.Fatalf("store holds %d entries, limit 3", len(entries))
	}

	// A store another account could read is refused, and nothing runs.
	g := newIdempotencyServer(t, &fakeAuth{user: "alice"})
	if err := os.MkdirAll(g.store.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Chmod(g.store.dir, 0o755)
	if _, env := post(t, g.srv, `{"method":"demo.write","params":{}}`, withKey("k1")); env.Error == nil || env.Error.Code != "idempotency_unavailable" || g.runs["demo.write"] != 0 {
		t.Fatalf("open store: %+v", env)
	}
}

func TestIdempotencyIsOptIn(t *testing.T) {
	n := 0
	plain := newTestServer(t, &fakeAuth{user: "alice"}, countingRoutes(&n)...)
	if err := plain.EnableIdempotency(NewIdempotencyStore(t.TempDir())); err == nil {
		t.Fatal("enabled without operation effects")
	}
	for i := 0; i < 2; i++ {
		rec, env := post(t, plain, `{"method":"demo.user","params":{}}`, withKey("k1"))
		if !env.Success || rec.Header().Get(IdempotentReplayedHeader) != "" {
			t.Fatalf("%s", rec.Body)
		}
	}
	if n != 2 {
		t.Fatalf("ran %d times", n)
	}
}

func mustDigest(t *testing.T, raw string) string {
	t.Helper()
	d, err := DigestJSON(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	return d
}
