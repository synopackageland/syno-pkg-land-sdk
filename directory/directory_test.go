package directory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
	"github.com/synopackageland/syno-pkg-land-sdk/dsm"
)

// fakeDSM is the DSM side: local files in a temp directory and the native
// answers the service would get.
type fakeDSM struct {
	t        *testing.T
	dir      string
	mu       sync.Mutex
	logs     []string
	search   func(dsm.DirectoryQuery) (dsm.DirectoryResult, error)
	names    map[string]dsm.DirectoryEntry // kind|source|name
	nameErr  map[string]error
	groups   map[uint32]dsm.DirectoryEntry
	accounts map[string]dsm.AccountInfo
	priv     map[string]bool // user|app
	privErr  error
	privAsks int
	lookups  int
}

func newFake(t *testing.T) (*Service, *fakeDSM) {
	t.Helper()
	dir := t.TempDir()
	f := &fakeDSM{t: t, dir: dir, names: map[string]dsm.DirectoryEntry{}, nameErr: map[string]error{},
		groups: map[uint32]dsm.DirectoryEntry{}, accounts: map[string]dsm.AccountInfo{}, priv: map[string]bool{}}
	f.write("passwd", "root:x:0:0::/root:/bin/sh\nalice:x:1026:100:Alice Chen:/home/alice:/sbin/nologin\nbob:x:1027:100::/home/bob:/sbin/nologin\n")
	f.write("group", "users:x:100:\nstaff:x:1001:alice\n")
	s := f.service(t)
	f.verified("admin", 1024, true)
	return s, f
}

func (f *fakeDSM) service(t *testing.T) *Service {
	s, err := New(Config{DataDir: filepath.Join(f.dir, "data"), PackageID: "Recorder", EntryMode: dsm.EntryAppPrivilege})
	if err != nil {
		t.Fatal(err)
	}
	s.passwd, s.group = filepath.Join(f.dir, "passwd"), filepath.Join(f.dir, "group")
	s.confirmDelay = time.Millisecond
	s.fileOwner = uint32(os.Getuid())
	s.logf = func(format string, args ...any) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.logs = append(f.logs, fmt.Sprintf(format, args...))
	}
	s.search = func(_ context.Context, q dsm.DirectoryQuery) (dsm.DirectoryResult, error) {
		if f.search == nil {
			return dsm.DirectoryResult{}, dsm.ErrDirectoryUnavailable
		}
		return f.search(q)
	}
	s.lookupName = func(_ context.Context, kind dsm.PrincipalKind, source dsm.AccountSource, name string) (dsm.DirectoryEntry, bool, error) {
		f.lookups++
		key := string(kind) + "|" + string(source) + "|" + name
		if err := f.nameErr[key]; err != nil {
			return dsm.DirectoryEntry{}, false, err
		}
		e, ok := f.names[key]
		return e, ok, nil
	}
	s.groupsByID = func(_ context.Context, gids []uint32) ([]dsm.DirectoryEntry, error) {
		out := []dsm.DirectoryEntry{}
		for _, gid := range gids {
			if e, ok := f.groups[gid]; ok {
				out = append(out, e)
			}
		}
		return out, nil
	}
	s.account = func(_ context.Context, name string) (dsm.AccountInfo, error) {
		a, ok := f.accounts[name]
		if !ok {
			return dsm.AccountInfo{}, dsm.ErrAccountUnavailable
		}
		return a, nil
	}
	s.appPrivilege = func(_ context.Context, user, app, addr string) (bool, error) {
		f.privAsks++
		if addr != "192.0.2.7" {
			f.t.Fatalf("privilege asked for %q", addr)
		}
		return f.priv[user+"|"+app], f.privErr
	}
	return s
}

func (f *fakeDSM) write(name, content string) {
	f.t.Helper()
	path := filepath.Join(f.dir, name)
	if err := os.WriteFile(path+".tmp", []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Chmod(path+".tmp", 0o644); err != nil {
		f.t.Fatal(err)
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		f.t.Fatal(err)
	}
}

// verified gives name a fresh DSM account: enabled, local, admin as asked.
func (f *fakeDSM) verified(name string, uid uint32, admin bool) {
	f.accounts[name] = dsm.AccountInfo{Exists: true, Username: name, UID: uid, GID: 100, Admin: admin, Expired: "normal", Groups: []uint32{100}, Source: dsm.AccountSourceLocal}
}

type testAuth struct{ id api.Identity }

func (a testAuth) Authenticate(*http.Request) (api.Identity, error) { return a.id, nil }

func callerFor(t *testing.T, user string, admin bool) api.Caller {
	t.Helper()
	var caller api.Caller
	route := api.HandleRequest("test.caller", func(_ context.Context, c api.Caller, _ *http.Request, _ json.RawMessage) (any, error) {
		caller = c
		return struct{}{}, nil
	})
	srv, err := api.NewServerWithPermissions(testAuth{api.Identity{User: user, Admin: admin}}, []byte(`{"schema":1,"default":"administrators","methods":{"test.caller":"authenticated"}}`), route)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"method":"test.caller","params":{}}`))
	r.Header.Set("Origin", "http://"+r.Host)
	r.Header.Set("Content-Type", "application/json")
	srv.ServeHTTP(httptest.NewRecorder(), r)
	if caller.User() != user {
		t.Fatal("no caller")
	}
	return caller
}

func bp(v bool) *bool { return &v }
func ip(v int) *int   { return &v }

const addr = "192.0.2.7"

func localSearch(entries ...dsm.DirectoryEntry) func(dsm.DirectoryQuery) (dsm.DirectoryResult, error) {
	return func(q dsm.DirectoryQuery) (dsm.DirectoryResult, error) {
		r := dsm.DirectoryResult{Entries: []dsm.DirectoryEntry{}}
		for _, e := range entries {
			if e.Kind == q.Kind {
				r.Entries = append(r.Entries, e)
			}
		}
		for _, src := range q.Sources {
			r.Sources = append(r.Sources, dsm.DirectorySource{Source: src, Searched: true, DisplayNames: src == dsm.AccountSourceLocal && q.Kind == dsm.PrincipalUser})
		}
		return r, nil
	}
}

var aliceEntry = dsm.DirectoryEntry{Kind: dsm.PrincipalUser, Name: "alice", DisplayName: "Alice Chen", ID: 1026, Source: dsm.AccountSourceLocal, Disabled: bp(false)}

func TestRefTextIsStableVersionedAndCompared(t *testing.T) {
	local := Ref{Kind: dsm.PrincipalUser, Source: dsm.AccountSourceLocal, ID: 1026, Generation: strings.Repeat("a", 32) + ".3", Name: "alice"}
	domain := Ref{Kind: dsm.PrincipalGroup, Source: dsm.AccountSourceDomain, ID: 2969567800, SID: "S-1-5-21-1-2-3-1147", Name: `EXAMPLE\team`}
	ldap := Ref{Kind: dsm.PrincipalUser, Source: dsm.AccountSourceLDAP, ID: 50001, Name: "erin"}
	for _, r := range []Ref{local, domain, ldap} {
		text := r.String()
		if !strings.HasPrefix(text, "dsmref1.") {
			t.Fatal(text)
		}
		back, err := ParseRef(text)
		if err != nil || back != r || !back.Is(r) || back.String() != text {
			t.Fatalf("%+v %v", back, err)
		}
		raw, err := json.Marshal(map[string]Ref{"who": r})
		var decoded map[string]Ref
		if err != nil || json.Unmarshal(raw, &decoded) != nil || decoded["who"] != r || !strings.Contains(string(raw), text) {
			t.Fatalf("%s %v", raw, err)
		}
	}
	for _, bad := range []string{"", "alice", "dsmref1.", "dsmref1.!!", "dsmref2." + local.String()[8:], local.String() + "x",
		Ref{Kind: "user", Source: "local", ID: 1026, Name: "alice"}.String(),   // no generation
		Ref{Kind: "user", Source: "domain", ID: 7, Name: `EXAMPLE\a`}.String(), // no SID
		Ref{Kind: "robot", Source: "local", ID: 1, Generation: local.Generation, Name: "x"}.String()} {
		if _, err := ParseRef(bad); !errors.Is(err, ErrInvalidRef) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	renamed, regenerated := local, local
	renamed.Name, regenerated.Generation = "alicia", strings.Repeat("a", 32)+".4"
	if local.Is(renamed) || local.Is(regenerated) {
		t.Fatal("a renamed or recreated local account is someone else")
	}
	movedDomain := domain
	movedDomain.Name, movedDomain.ID = `EXAMPLE\team-renamed`, 1
	otherSID := domain
	otherSID.SID = "S-1-5-21-1-2-3-9999"
	if !domain.Is(movedDomain) || domain.Is(otherSID) {
		t.Fatal("a domain group is its SID")
	}
	if local.Is(Ref{}) || (Ref{}).Is(Ref{}) {
		t.Fatal("an invalid ref matches nothing")
	}
}

func TestEveryVerifiedAppUserMaySearch(t *testing.T) {
	s, f := newFake(t)
	f.search = localSearch(aliceEntry)
	bob := callerFor(t, "bob", false)
	q := SearchQuery{Text: "al", Kinds: []dsm.PrincipalKind{dsm.PrincipalUser}}
	search := func(c api.Caller) error {
		_, err := s.Search(context.Background(), c, addr, q)
		return err
	}
	// App-privilege mode: the App's own privilege, asked fresh; DSM's
	// File Station setting plays no part.
	f.verified("bob", 1027, false)
	if err := search(bob); err != ErrNotAllowed {
		t.Fatal("not allowed by Application Privileges:", err)
	}
	f.priv["bob|SYNO.SDS.Recorder.Instance"] = true
	if err := search(bob); err != nil {
		t.Fatal(err)
	}
	f.privErr = errors.New("bridge")
	if err := search(bob); err != ErrUnavailable {
		t.Fatal(err)
	}
	f.privErr = nil
	// An administrator needs no privilege; the admin bit is DSM's answer now,
	// not the session's.
	if err := search(callerFor(t, "admin", true)); err != nil {
		t.Fatal(err)
	}
	asks := f.privAsks
	if err := search(callerFor(t, "admin", false)); err != nil || f.privAsks != asks {
		t.Fatal("DSM says administrator:", err)
	}
	// Disabled or expired, deleted, or not verifiable: no results.
	f.accounts["bob"] = dsm.AccountInfo{Exists: true, Username: "bob", UID: 1027, Expired: "now", Source: dsm.AccountSourceLocal}
	if err := search(bob); err != ErrNotAllowed {
		t.Fatal("disabled:", err)
	}
	delete(f.accounts, "bob")
	if err := search(bob); err != ErrUnavailable {
		t.Fatal("unverifiable:", err)
	}
	s.account = func(context.Context, string) (dsm.AccountInfo, error) {
		return dsm.AccountInfo{}, dsm.ErrAccountNotFound
	}
	if err := search(bob); err != ErrNotAllowed {
		t.Fatal("deleted:", err)
	}
	if err := search(api.Caller{}); err != ErrNotAllowed {
		t.Fatal("no caller:", err)
	}
	// Refused: the same answer for an existing and a missing exact name, and
	// DSM's directory is never asked.
	f.names["user|local|alice"] = aliceEntry
	before := f.lookups
	for _, name := range []string{"alice", "nobody"} {
		if _, err := s.Search(context.Background(), bob, addr, SearchQuery{Text: name, Exact: true}); err != ErrNotAllowed {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if f.lookups != before {
		t.Fatal("a refused lookup asked DSM")
	}

	// Admin-only App: only administrators, by DSM's answer.
	s2, f2 := newFake(t)
	f2.search = localSearch(aliceEntry)
	s2.cfg.EntryMode = dsm.EntryAdminOnly
	f2.verified("bob", 1027, false)
	f2.priv["bob|SYNO.SDS.Recorder.Instance"] = true
	if _, err := s2.Search(context.Background(), bob, addr, q); err != ErrNotAllowed {
		t.Fatal("admin-only:", err)
	}
	if _, err := s2.Search(context.Background(), callerFor(t, "admin", false), addr, q); err != nil {
		t.Fatal(err)
	}
	// No entry mode: every verified account.
	s2.cfg.EntryMode = ""
	if _, err := s2.Search(context.Background(), bob, addr, q); err != nil {
		t.Fatal(err)
	}
}

func TestQueryLengthAndLimits(t *testing.T) {
	s, f := newFake(t)
	f.search = localSearch(aliceEntry)
	admin := callerFor(t, "admin", true)
	for _, text := range []string{"a", "王", " a ", ""} {
		if _, err := s.Search(context.Background(), admin, addr, SearchQuery{Text: text}); err != ErrQueryTooShort {
			t.Errorf("%q: %v", text, err)
		}
	}
	for _, q := range []SearchQuery{{Text: strings.Repeat("a", 65)}, {Text: "al", Limit: 26}, {Text: "al", Limit: -1},
		{Text: "al", Kinds: []dsm.PrincipalKind{"robot"}}, {Text: "al", Sources: []dsm.AccountSource{"nis"}}, {Text: "a\tb"}} {
		var apiErr *api.Error
		if _, err := s.Search(context.Background(), admin, addr, q); !errors.As(err, &apiErr) || apiErr.Code != "bad_request" {
			t.Errorf("%+v: %v", q, err)
		}
	}
	if _, err := s.Search(context.Background(), admin, addr, SearchQuery{Text: "王小"}); err != nil {
		t.Fatal("two Chinese characters are enough:", err)
	}
}

func TestTwentySearchesPerMinutePerCaller(t *testing.T) {
	s, f := newFake(t)
	f.search = localSearch(aliceEntry)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	other := f.service(t) // another process of the same App
	other.now = s.now
	admin, bob := callerFor(t, "admin", true), callerFor(t, "bob", false)
	for i := 0; i < SearchesPerMinute; i++ {
		svc := s
		if i%2 == 1 {
			svc = other
		}
		if _, err := svc.Search(context.Background(), admin, addr, SearchQuery{Text: "al"}); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := s.Search(context.Background(), admin, addr, SearchQuery{Text: "al"}); err != ErrRateLimited {
		t.Fatal(err)
	}
	// Another caller has their own count; refused searches count too.
	if _, err := s.Search(context.Background(), bob, addr, SearchQuery{Text: "al"}); err != ErrUnavailable {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if _, err := s.Search(context.Background(), admin, addr, SearchQuery{Text: "al"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(f.dir, "data", "directory", rateFile))
	if strings.Contains(string(raw), "admin") || strings.Contains(string(raw), "bob") {
		t.Fatal("account names stored in the rate limit")
	}
}

func TestSearchAnswerForThePeoplePicker(t *testing.T) {
	s, f := newFake(t)
	dave := dsm.DirectoryEntry{Kind: dsm.PrincipalUser, Name: `EXAMPLE\dave`, DisplayName: "Dave Example", ID: 2969567732, Source: dsm.AccountSourceDomain, SID: "S-1-5-21-1-2-3-1145"}
	staff := dsm.DirectoryEntry{Kind: dsm.PrincipalGroup, Name: "staff", ID: 1001, Source: dsm.AccountSourceLocal, Members: ip(3)}
	f.search = func(q dsm.DirectoryQuery) (dsm.DirectoryResult, error) {
		if q.Kind == dsm.PrincipalUser {
			return dsm.DirectoryResult{Entries: []dsm.DirectoryEntry{aliceEntry, dave}, More: true, Sources: []dsm.DirectorySource{
				{Source: dsm.AccountSourceLocal, Searched: true, DisplayNames: true}, {Source: dsm.AccountSourceDomain, Searched: true}, {Source: dsm.AccountSourceLDAP}}}, nil
		}
		return dsm.DirectoryResult{Entries: []dsm.DirectoryEntry{staff}, Sources: []dsm.DirectorySource{
			{Source: dsm.AccountSourceLocal, Searched: true}, {Source: dsm.AccountSourceDomain, Searched: true}, {Source: dsm.AccountSourceLDAP}}}, nil
	}
	f.accounts["alice"] = dsm.AccountInfo{Exists: true, Username: "alice", UID: 1026, Expired: "normal", Source: dsm.AccountSourceLocal}
	f.priv["alice|SYNO.SDS.Recorder.Instance"] = true
	f.verified("bob", 1027, false)
	f.priv["bob|SYNO.SDS.Recorder.Instance"] = true
	route := s.Routes()[0]
	srv, err := api.NewServerWithPermissions(testAuth{api.Identity{User: "bob"}}, []byte(`{"schema":1,"default":"administrators","methods":{}}`), route)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"method":"nas.directory.search","params":{"query":"Alice CH","access":true}}`))
	r.RemoteAddr = addr + ":40000"
	r.Header.Set("Origin", "http://"+r.Host)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, r)
	var reply struct {
		Success bool         `json:"success"`
		Data    SearchAnswer `json:"data"`
		Error   any          `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || !reply.Success {
		t.Fatalf("%s %v", w.Body.String(), err)
	}
	a := reply.Data
	if len(a.Options) != 3 || !a.Truncated || len(a.Unsearched) != 1 || a.Unsearched[0] != dsm.AccountSourceLDAP ||
		!a.DisplayNames[dsm.AccountSourceLocal] || a.DisplayNames[dsm.AccountSourceDomain] {
		t.Fatalf("%s", w.Body.String())
	}
	alice, daveOpt, staffOpt := a.Options[0], a.Options[1], a.Options[2]
	if alice.Kind != "user" || alice.Name != "alice" || alice.DisplayName != "Alice Chen" || alice.Disabled == nil || *alice.Disabled ||
		alice.Members != nil || alice.Access != AccessAllowed || alice.Source != dsm.AccountSourceLocal {
		t.Fatalf("%+v", alice)
	}
	if daveOpt.Disabled != nil || daveOpt.Access != AccessUnknown || staffOpt.Kind != "group" || staffOpt.Members == nil || *staffOpt.Members != 3 ||
		staffOpt.Access != AccessUnknown || staffOpt.Disabled != nil {
		t.Fatalf("%+v %+v", daveOpt, staffOpt)
	}
	for _, o := range a.Options {
		ref, err := ParseRef(o.Key)
		if err != nil || ref.Name != o.Name || string(ref.Kind) != string(o.Kind) {
			t.Fatal(o.Key, err)
		}
	}
	if !strings.Contains(w.Body.String(), `"disabled":false`) || strings.Contains(w.Body.String(), "email") {
		t.Fatal(w.Body.String())
	}
	logged := strings.Join(f.logs, "\n")
	if !strings.Contains(logged, `caller="bob" results=3 query_chars=8`) || strings.Contains(logged, "Alice") || strings.Contains(logged, "alice") {
		t.Fatalf("log: %s", logged)
	}

	// Every source failed: an error, never an empty answer.
	f.search = func(dsm.DirectoryQuery) (dsm.DirectoryResult, error) {
		return dsm.DirectoryResult{}, dsm.ErrDirectoryUnavailable
	}
	if _, err := s.Search(context.Background(), callerFor(t, "admin", true), addr, SearchQuery{Text: "al"}); err != ErrUnavailable {
		t.Fatal(err)
	}
}

func TestExactLookupMarksUnreachableSources(t *testing.T) {
	s, f := newFake(t)
	f.names["user|local|alice"] = aliceEntry
	f.nameErr["user|domain|alice"] = dsm.ErrDirectoryUnavailable
	r, err := s.Search(context.Background(), callerFor(t, "admin", true), addr, SearchQuery{Text: "alice", Exact: true, Kinds: []dsm.PrincipalKind{dsm.PrincipalUser}})
	if err != nil || len(r.Entries) != 1 || r.Entries[0].Ref.Name != "alice" || len(r.Unsearched) != 1 || r.Unsearched[0] != dsm.AccountSourceDomain {
		t.Fatalf("%+v %v", r, err)
	}
}

func localRef(t *testing.T, s *Service, kind dsm.PrincipalKind, id uint32, name string) Ref {
	t.Helper()
	st, err := s.local()
	if err != nil {
		t.Fatal(err)
	}
	table := st.users
	if kind == dsm.PrincipalGroup {
		table = st.groups
	}
	e, ok := table[id]
	if !ok || e.Name != name {
		t.Fatalf("no %s %d %s", kind, id, name)
	}
	return Ref{Kind: kind, Source: dsm.AccountSourceLocal, ID: id, Name: name, Generation: st.generation(e)}
}

func states(t *testing.T, s *Service, refs ...Ref) []State {
	t.Helper()
	res, err := s.Resolve(context.Background(), refs)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]State, len(res))
	for i, r := range res {
		out[i] = r.State
	}
	return out
}

func TestLocalGenerations(t *testing.T) {
	s, f := newFake(t)
	alice := localRef(t, s, dsm.PrincipalUser, 1026, "alice")
	bob := localRef(t, s, dsm.PrincipalUser, 1027, "bob")
	staff := localRef(t, s, dsm.PrincipalGroup, 1001, "staff")
	if got := states(t, s, alice, bob, staff); fmt.Sprint(got) != "[same same same]" {
		t.Fatal(got)
	}
	// Renamed: same uid, new name.
	f.write("passwd", "alice2:x:1026:100::/h:/s\nbob:x:1027:100::/h:/s\n")
	if got := states(t, s, alice, bob); fmt.Sprint(got) != "[changed same]" {
		t.Fatal("renamed:", got)
	}
	// Deleted.
	f.write("passwd", "bob:x:1027:100::/h:/s\n")
	if got := states(t, s, alice); fmt.Sprint(got) != "[gone]" {
		t.Fatal("deleted:", got)
	}
	// Recreated with the same name: a new account, also with the same uid,
	// because the SDK saw the deletion in between.
	f.write("passwd", "bob:x:1027:100::/h:/s\nalice:x:1026:100::/h:/s\n")
	if got := states(t, s, alice); fmt.Sprint(got) != "[changed]" {
		t.Fatal("recreated:", got)
	}
	// Same name, another uid; and the old uid reused by someone else.
	f.write("passwd", "bob:x:1027:100::/h:/s\nalice:x:1030:100::/h:/s\n")
	if got := states(t, s, localRef(t, s, dsm.PrincipalUser, 1027, "bob")); fmt.Sprint(got) != "[same]" {
		t.Fatal(got)
	}
	newAlice := localRef(t, s, dsm.PrincipalUser, 1030, "alice")
	f.write("passwd", "bob:x:1027:100::/h:/s\nmallory:x:1030:100::/h:/s\n")
	if got := states(t, s, newAlice); fmt.Sprint(got) != "[changed]" {
		t.Fatal("reused uid:", got)
	}
	// Deleted while no process ran: noticed on the next comparison.
	f.write("group", "users:x:100:\n")
	if got := states(t, s, staff); fmt.Sprint(got) != "[gone]" {
		t.Fatal(got)
	}
	// The one limit: deleted and created again with the same name and id
	// between two comparisons looks the same.
	carol := func() Ref {
		f.write("passwd", "bob:x:1027:100::/h:/s\ncarol:x:1040:100::/h:/s\n")
		return localRef(t, s, dsm.PrincipalUser, 1040, "carol")
	}()
	f.write("passwd", "bob:x:1027:100::/h:/s\n")
	f.write("passwd", "bob:x:1027:100::/h:/s\ncarol:x:1040:100::/h:/s\n")
	if got := states(t, s, carol); fmt.Sprint(got) != "[same]" {
		t.Fatal(got)
	}
}

func TestDamagedOrMissingLedgerNeverValidatesOldRefs(t *testing.T) {
	s, f := newFake(t)
	alice := localRef(t, s, dsm.PrincipalUser, 1026, "alice")
	path := filepath.Join(f.dir, "data", "directory", ledgerFile)
	for name, damage := range map[string]func(){
		"garbage": func() { os.WriteFile(path, []byte("{not json"), 0o600) },
		"missing": func() { os.Remove(path) },
		"invalid": func() {
			os.WriteFile(path, []byte(`{"version":1,"epoch":"zz","next":1,"users":{},"groups":{}}`), 0o600)
		},
	} {
		damage()
		if got := states(t, s, alice); fmt.Sprint(got) != "[unknown]" {
			t.Fatalf("%s: %v", name, got)
		}
		alice = localRef(t, s, dsm.PrincipalUser, 1026, "alice")
		if got := states(t, s, alice); fmt.Sprint(got) != "[same]" {
			t.Fatalf("%s: a fresh ref resolves: %v", name, got)
		}
	}
	// Unreadable local files: unknown, not gone.
	f.write("passwd", "alice:x:1026:100::/h:/s\n")
	os.Chmod(filepath.Join(f.dir, "passwd"), 0o666)
	if got := states(t, s, alice); fmt.Sprint(got) != "[unknown]" {
		t.Fatal(got)
	}
	if strings.Count(strings.Join(f.logs, "\n"), "ledger was damaged") < 2 {
		t.Fatal(f.logs)
	}
}

func TestTwoProcessesShareOneLedger(t *testing.T) {
	s, f := newFake(t)
	other := f.service(t)
	var wg sync.WaitGroup
	refs := make(chan Ref, 64)
	for _, svc := range []*Service{s, other} {
		wg.Add(1)
		go func(svc *Service) {
			defer wg.Done()
			for i := 0; i < 32; i++ {
				st, err := svc.local()
				if err != nil {
					t.Error(err)
					return
				}
				e := st.users[1026]
				refs <- Ref{Kind: dsm.PrincipalUser, Source: dsm.AccountSourceLocal, ID: 1026, Name: "alice", Generation: st.generation(e)}
			}
		}(svc)
	}
	wg.Wait()
	close(refs)
	first := <-refs
	for r := range refs {
		if !r.Is(first) {
			t.Fatal("generations diverged between processes")
		}
	}
	if got := states(t, other, first); fmt.Sprint(got) != "[same]" {
		t.Fatal(got)
	}
}

func TestDirectoryRefsResolveWithoutGuessing(t *testing.T) {
	s, f := newFake(t)
	dave := Ref{Kind: dsm.PrincipalUser, Source: dsm.AccountSourceDomain, ID: 2969567732, SID: "S-1-5-21-1-2-3-1145", Name: `EXAMPLE\dave`}
	erin := Ref{Kind: dsm.PrincipalUser, Source: dsm.AccountSourceLDAP, ID: 50001, Name: "erin"}
	f.names[`user|domain|EXAMPLE\dave`] = dsm.DirectoryEntry{Kind: dsm.PrincipalUser, Name: `EXAMPLE\dave`, ID: 2969567732, SID: dave.SID, Source: dsm.AccountSourceDomain}
	f.names["user|ldap|erin"] = dsm.DirectoryEntry{Kind: dsm.PrincipalUser, Name: "erin", ID: 50001, Source: dsm.AccountSourceLDAP}
	if got := states(t, s, dave, erin); fmt.Sprint(got) != "[same same]" {
		t.Fatal(got)
	}
	// Another person now has the name.
	f.names[`user|domain|EXAMPLE\dave`] = dsm.DirectoryEntry{Kind: dsm.PrincipalUser, Name: `EXAMPLE\dave`, ID: 2969567799, SID: "S-1-5-21-1-2-3-2000", Source: dsm.AccountSourceDomain}
	f.names["user|ldap|erin"] = dsm.DirectoryEntry{Kind: dsm.PrincipalUser, Name: "erin", ID: 50002, Source: dsm.AccountSourceLDAP}
	if got := states(t, s, dave, erin); fmt.Sprint(got) != "[changed changed]" {
		t.Fatal(got)
	}
	// Not found, or the controller does not answer: unknown, never gone.
	delete(f.names, `user|domain|EXAMPLE\dave`)
	f.nameErr["user|ldap|erin"] = dsm.ErrDirectoryUnavailable
	if got := states(t, s, dave, erin); fmt.Sprint(got) != "[unknown unknown]" {
		t.Fatal(got)
	}
	if got := states(t, s, Ref{Name: "junk"}); fmt.Sprint(got) != "[unknown]" {
		t.Fatal(got)
	}
	if _, err := s.Resolve(context.Background(), make([]Ref, MaxRefs+1)); err == nil {
		t.Fatal("unbounded resolve")
	}
}

func TestMayAccessFollowsCurrentMembership(t *testing.T) {
	s, f := newFake(t)
	alice := callerFor(t, "alice", false)
	f.accounts["alice"] = dsm.AccountInfo{Exists: true, Username: "alice", UID: 1026, GID: 100, Expired: "normal", Groups: []uint32{100, 1001, 2969567800}, Source: dsm.AccountSourceLocal}
	f.groups[100] = dsm.DirectoryEntry{Kind: dsm.PrincipalGroup, Name: "users", ID: 100, Source: dsm.AccountSourceLocal, Members: ip(2)}
	f.groups[1001] = dsm.DirectoryEntry{Kind: dsm.PrincipalGroup, Name: "staff", ID: 1001, Source: dsm.AccountSourceLocal, Members: ip(1)}
	f.groups[2969567800] = dsm.DirectoryEntry{Kind: dsm.PrincipalGroup, Name: `EXAMPLE\team`, ID: 2969567800, SID: "S-1-5-21-1-2-3-1147", Source: dsm.AccountSourceDomain}
	staff := localRef(t, s, dsm.PrincipalGroup, 1001, "staff")
	team := Ref{Kind: dsm.PrincipalGroup, Source: dsm.AccountSourceDomain, ID: 2969567800, SID: "S-1-5-21-1-2-3-1147", Name: `EXAMPLE\team`}
	self := localRef(t, s, dsm.PrincipalUser, 1026, "alice")
	bob := localRef(t, s, dsm.PrincipalUser, 1027, "bob")

	m, err := s.Memberships(context.Background(), alice)
	if err != nil || m.State != CallerOK || !m.Self.Is(self) || len(m.Groups) != 3 {
		t.Fatalf("%+v %v", m, err)
	}
	may := func(refs ...Ref) bool {
		t.Helper()
		ok, err := s.MayAccess(context.Background(), alice, refs)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !may(self) || !may(bob, staff) || !may(team) || may(bob) {
		t.Fatal("membership answers")
	}
	// Removed from staff: no longer.
	f.accounts["alice"] = dsm.AccountInfo{Exists: true, Username: "alice", UID: 1026, GID: 100, Expired: "normal", Groups: []uint32{100}, Source: dsm.AccountSourceLocal}
	if may(staff) || may(team) {
		t.Fatal("a removed membership still counts")
	}
	// staff deleted and created again: the old ref is someone else's group.
	f.accounts["alice"] = dsm.AccountInfo{Exists: true, Username: "alice", UID: 1026, GID: 100, Expired: "normal", Groups: []uint32{100, 1001}, Source: dsm.AccountSourceLocal}
	f.write("group", "users:x:100:\n")
	states(t, s, staff)
	f.write("group", "users:x:100:\nstaff:x:1001:alice\n")
	if may(staff) {
		t.Fatal("a recreated group inherits shares")
	}
	// Disabled, unverifiable, renamed: no.
	f.accounts["alice"] = dsm.AccountInfo{Exists: true, Username: "alice", UID: 1026, GID: 100, Expired: "now", Groups: []uint32{100}, Source: dsm.AccountSourceLocal}
	if may(self) {
		t.Fatal("disabled")
	}
	delete(f.accounts, "alice")
	if may(self) {
		t.Fatal("unknown")
	}
	f.write("passwd", "alice:x:1026:100::/h:/s\n")
	f.write("passwd", "alicia:x:1026:100::/h:/s\n")
	f.accounts["alicia"] = dsm.AccountInfo{Exists: true, Username: "alicia", UID: 1026, GID: 100, Expired: "normal", Groups: []uint32{100}, Source: dsm.AccountSourceLocal}
	if ok, _ := s.MayAccess(context.Background(), callerFor(t, "alicia", false), []Ref{self}); ok {
		t.Fatal("a renamed account sees the old name's items")
	}
	// Domain caller: matched by SID.
	f.accounts[`EXAMPLE\dave`] = dsm.AccountInfo{Exists: true, Username: `EXAMPLE\dave`, UID: 2969567732, Expired: "normal", Groups: []uint32{2969567800}, Source: dsm.AccountSourceDomain}
	f.names[`user|domain|EXAMPLE\dave`] = dsm.DirectoryEntry{Kind: dsm.PrincipalUser, Name: `EXAMPLE\dave`, ID: 2969567732, SID: "S-1-5-21-1-2-3-1145", Source: dsm.AccountSourceDomain}
	daveRef := Ref{Kind: dsm.PrincipalUser, Source: dsm.AccountSourceDomain, ID: 2969567732, SID: "S-1-5-21-1-2-3-1145", Name: `EXAMPLE\dave-old-name`}
	dave := callerFor(t, `EXAMPLE\dave`, false)
	if ok, err := s.MayAccess(context.Background(), dave, []Ref{daveRef}); !ok || err != nil {
		t.Fatal("domain self", err)
	}
	if ok, _ := s.MayAccess(context.Background(), dave, []Ref{team}); !ok {
		t.Fatal("domain group")
	}
	// The controller does not answer: unknown, no.
	f.nameErr[`user|domain|EXAMPLE\dave`] = dsm.ErrDirectoryUnavailable
	if ok, _ := s.MayAccess(context.Background(), dave, []Ref{daveRef}); ok {
		t.Fatal("unreachable domain")
	}
}

func TestAccessPerPerson(t *testing.T) {
	s, f := newFake(t)
	alice := localRef(t, s, dsm.PrincipalUser, 1026, "alice")
	bob := localRef(t, s, dsm.PrincipalUser, 1027, "bob")
	staff := localRef(t, s, dsm.PrincipalGroup, 1001, "staff")
	f.accounts["alice"] = dsm.AccountInfo{Exists: true, Username: "alice", UID: 1026, Expired: "normal", Source: dsm.AccountSourceLocal}
	f.accounts["bob"] = dsm.AccountInfo{Exists: true, Username: "bob", UID: 1027, Expired: "normal", Source: dsm.AccountSourceLocal}
	f.priv["alice|SYNO.SDS.Recorder.Instance"] = true
	gone := alice
	gone.Generation = strings.Repeat("0", 32) + ".1"
	got := func() string {
		res, err := s.Access(context.Background(), []Ref{alice, bob, staff, gone}, addr)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range res {
			out = append(out, string(r.Access))
		}
		return strings.Join(out, " ")
	}
	if g := got(); g != "allowed refused unknown unknown" {
		t.Fatal(g)
	}
	f.accounts["bob"] = dsm.AccountInfo{Exists: true, Username: "bob", UID: 1027, Expired: "now", Source: dsm.AccountSourceLocal}
	f.privErr = errors.New("bridge")
	if g := got(); g != "unknown refused unknown unknown" {
		t.Fatal("disabled is refused; no answer is unknown:", g)
	}
	f.privErr = nil
	s.cfg.EntryMode = dsm.EntryAdminOnly
	f.accounts["bob"] = dsm.AccountInfo{Exists: true, Username: "bob", UID: 1027, Expired: "normal", Admin: true, Source: dsm.AccountSourceLocal}
	if g := got(); g != "refused allowed unknown unknown" {
		t.Fatal("admin-only:", g)
	}
	if _, err := s.Access(context.Background(), make([]Ref, MaxAccessRefs+1), addr); err == nil {
		t.Fatal("unbounded access")
	}
}

func TestWatchComparesAtStartAndOnChange(t *testing.T) {
	s, f := newFake(t)
	alice := localRef(t, s, dsm.PrincipalUser, 1026, "alice")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Watch(ctx) }()
	time.Sleep(100 * time.Millisecond)
	// Deleted and created again quickly: the watcher sees the deletion.
	f.write("passwd", "bob:x:1027:100::/h:/s\n")
	deadline := time.Now().Add(5 * time.Second)
	for {
		raw, _ := os.ReadFile(filepath.Join(f.dir, "data", "directory", ledgerFile))
		if !strings.Contains(string(raw), `"alice"`) {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Skip("no inotify on this system")
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.write("passwd", "bob:x:1027:100::/h:/s\nalice:x:1026:100::/h:/s\n")
	cancel()
	<-done
	if got := states(t, s, alice); fmt.Sprint(got) != "[changed]" {
		t.Fatal(got)
	}
}

// A process that read the account files must not write a ledger over one a
// later process wrote from newer files: the files are read under the lock.
func TestLedgerReadsTheFilesUnderItsLock(t *testing.T) {
	s, f := newFake(t)
	other := f.service(t)
	paused, resume := make(chan struct{}), make(chan struct{})
	s.afterRead = func() {
		s.afterRead = nil
		close(paused)
		<-resume
	}
	aDone := make(chan error, 1)
	go func() { _, err := s.local(); aDone <- err }()
	<-paused // A read the old files (no carol) and holds the lock.
	f.write("passwd", "root:x:0:0::/root:/bin/sh\nalice:x:1026:100:Alice Chen:/h:/s\nbob:x:1027:100::/h:/s\ncarol:x:1028:100::/h:/s\n")
	bDone := make(chan *localState, 1)
	go func() {
		st, err := other.local()
		if err != nil {
			t.Error(err)
		}
		bDone <- st
	}()
	select {
	case <-bDone:
		t.Fatal("the second process did not wait for the lock")
	case <-time.After(50 * time.Millisecond):
	}
	close(resume)
	if err := <-aDone; err != nil {
		t.Fatal(err)
	}
	st := <-bDone
	carol, ok := st.user(1028)
	if !ok {
		t.Fatal("carol missing")
	}
	ref := Ref{Kind: dsm.PrincipalUser, Source: dsm.AccountSourceLocal, ID: 1028, Name: "carol", Generation: st.generation(carol)}
	for i := 0; i < 2; i++ {
		if got := states(t, s, ref); fmt.Sprint(got) != "[same]" {
			t.Fatal("a just-added account lost its generation:", got)
		}
	}
}

func TestCutAccountFileIsNeverADeletion(t *testing.T) {
	s, f := newFake(t)
	full := "root:x:0:0::/root:/bin/sh\nalice:x:1026:100:Alice Chen:/h:/s\nbob:x:1027:100::/h:/s\ncarol:x:1028:100::/h:/s\n"
	f.write("passwd", full)
	bob, carol := localRef(t, s, dsm.PrincipalUser, 1027, "bob"), localRef(t, s, dsm.PrincipalUser, 1028, "carol")

	// Cut at a line end while DSM writes in place; the write ends before
	// the second read. A new account in the cut file counts at once.
	f.write("passwd", "root:x:0:0::/root:/bin/sh\nalice:x:1026:100:Alice Chen:/h:/s\ndave:x:1029:100::/h:/s\n")
	s.beforeConfirm = func() {
		s.beforeConfirm = nil
		f.write("passwd", full+"dave:x:1029:100::/h:/s\n")
	}
	if got := states(t, s, bob, carol); fmt.Sprint(got) != "[unknown unknown]" {
		t.Fatal("cut at a line end:", got)
	}
	dave := localRef(t, s, dsm.PrincipalUser, 1029, "dave")
	if got := states(t, s, bob, carol, dave); fmt.Sprint(got) != "[same same same]" {
		t.Fatal("after the write:", got)
	}

	// Cut inside a line: the partial line is no account, and nothing is
	// deleted, also without a second read.
	f.write("passwd", "root:x:0:0::/root:/bin/sh\nalice:x:1026:100:Alice Chen:/h:/s\nbob:x:10")
	if got := states(t, s, bob, carol, dave); fmt.Sprint(got) != "[unknown unknown unknown]" {
		t.Fatal("cut inside a line:", got)
	}
	st, err := s.local()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.users[10]; ok {
		t.Fatal("a partial line became an account")
	}
	f.write("passwd", full+"dave:x:1029:100::/h:/s\n")
	if got := states(t, s, bob, carol, dave); fmt.Sprint(got) != "[same same same]" {
		t.Fatal(got)
	}

	// A real deletion: complete, and the second read agrees.
	f.write("passwd", "root:x:0:0::/root:/bin/sh\nalice:x:1026:100:Alice Chen:/h:/s\nbob:x:1027:100::/h:/s\ndave:x:1029:100::/h:/s\n")
	if got := states(t, s, bob, carol); fmt.Sprint(got) != "[same gone]" {
		t.Fatal("deleted:", got)
	}
}

func userEntry(name, display string, id uint32) dsm.DirectoryEntry {
	return dsm.DirectoryEntry{Kind: dsm.PrincipalUser, Name: name, DisplayName: display, ID: id, Source: dsm.AccountSourceLocal, Disabled: bp(false)}
}

func names(r SearchResult) (out []string) {
	for _, e := range r.Entries {
		out = append(out, e.Ref.Name)
	}
	return out
}

func TestExactAndLeadingMatchesComeFirst(t *testing.T) {
	s, f := newFake(t)
	passwd := "root:x:0:0::/root:/bin/sh\nalice:x:1026:100:Alice Chen:/h:/s\nan:x:1030:100::/h:/s\nanna:x:1031:100::/h:/s\n"
	var dsmOrder []dsm.DirectoryEntry
	for i := 1; i <= 30; i++ {
		name := fmt.Sprintf("dan%02d", i)
		passwd += fmt.Sprintf("%s:x:%d:100::/h:/s\n", name, 1100+i)
		dsmOrder = append(dsmOrder, userEntry(name, "", uint32(1100+i)))
	}
	f.write("passwd", passwd)
	// DSM's 25 names contain "an" but neither the exact "an" nor "anna".
	f.search = func(q dsm.DirectoryQuery) (dsm.DirectoryResult, error) {
		r := dsm.DirectoryResult{More: true, Sources: []dsm.DirectorySource{{Source: dsm.AccountSourceLocal, Searched: true, DisplayNames: true}}}
		if q.Kind == dsm.PrincipalUser {
			r.Entries = append(append([]dsm.DirectoryEntry{}, dsmOrder[:24]...), userEntry("anna", "", 1031))
		}
		return r, nil
	}
	f.names["user|local|an"] = userEntry("an", "", 1030)
	f.names["user|local|alice"] = userEntry("alice", "Alice Chen", 1026)
	admin := callerFor(t, "admin", true)
	q := SearchQuery{Text: "an", Kinds: []dsm.PrincipalKind{dsm.PrincipalUser}, Sources: []dsm.AccountSource{dsm.AccountSourceLocal}}
	r, err := s.Search(context.Background(), admin, addr, q)
	if err != nil || len(r.Entries) != 25 || !r.Truncated {
		t.Fatal(r, err)
	}
	if got := names(r); got[0] != "an" || got[1] != "anna" || got[2] != "dan01" {
		t.Fatal("exact, then leading, then the rest:", got)
	}
	// A whole full name is an exact match too, beyond DSM's results.
	q.Text = "alice chen"
	if r, err := s.Search(context.Background(), admin, addr, q); err != nil || names(r)[0] != "alice" {
		t.Fatal("whole full name:", names(r), err)
	}
}

func TestGroupsKeepRoomBesideManyUsers(t *testing.T) {
	s, f := newFake(t)
	passwd, group := "root:x:0:0::/root:/bin/sh\n", "users:x:100:\n"
	var users, groups []dsm.DirectoryEntry
	for i := 1; i <= 30; i++ {
		name := fmt.Sprintf("salesrep%02d", i)
		passwd += fmt.Sprintf("%s:x:%d:100::/h:/s\n", name, 1100+i)
		users = append(users, userEntry(name, "", uint32(1100+i)))
	}
	for i, name := range []string{"presales", "salesteam", "sales"} {
		group += fmt.Sprintf("%s:x:%d:\n", name, 2000+i)
		groups = append(groups, dsm.DirectoryEntry{Kind: dsm.PrincipalGroup, Name: name, ID: uint32(2000 + i), Source: dsm.AccountSourceLocal, Members: ip(0)})
	}
	f.write("passwd", passwd)
	f.write("group", group)
	f.search = func(q dsm.DirectoryQuery) (dsm.DirectoryResult, error) {
		r := dsm.DirectoryResult{Sources: []dsm.DirectorySource{{Source: dsm.AccountSourceLocal, Searched: true}}}
		if q.Kind == dsm.PrincipalUser {
			r.Entries, r.More = users[:25], true
		} else {
			r.Entries = groups
		}
		return r, nil
	}
	r, err := s.Search(context.Background(), callerFor(t, "admin", true), addr, SearchQuery{Text: "sales", Sources: []dsm.AccountSource{dsm.AccountSourceLocal}})
	if err != nil || len(r.Entries) != 25 || !r.Truncated {
		t.Fatal(r, err)
	}
	got := names(r)
	groupCount := 0
	for _, e := range r.Entries {
		if e.Ref.Kind == dsm.PrincipalGroup {
			groupCount++
		}
	}
	if got[0] != "sales" || groupCount != 3 {
		t.Fatal("the exact group first and room for all three groups:", got)
	}
	// Users only: all places are theirs.
	r, err = s.Search(context.Background(), callerFor(t, "admin", true), addr, SearchQuery{Text: "sales", Kinds: []dsm.PrincipalKind{dsm.PrincipalUser}, Sources: []dsm.AccountSource{dsm.AccountSourceLocal}})
	if err != nil || len(r.Entries) != 25 {
		t.Fatal(r, err)
	}
}

func TestOneAllowancePerAccountWhateverTheSpelling(t *testing.T) {
	s, f := newFake(t)
	f.search = localSearch(aliceEntry)
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	f.groups[100] = dsm.DirectoryEntry{Kind: dsm.PrincipalGroup, Name: "users", ID: 100, Source: dsm.AccountSourceLocal, Members: ip(2)}
	// DSM accepts several spellings of one account and echoes the one asked.
	for _, name := range []string{"alice", "Alice", "ALICE"} {
		f.accounts[name] = dsm.AccountInfo{Exists: true, Username: name, UID: 1026, GID: 100, Expired: "normal", Groups: []uint32{100}, Source: dsm.AccountSourceLocal}
		f.priv[name+"|SYNO.SDS.Recorder.Instance"] = true
	}
	search := func(c api.Caller) error {
		_, err := s.Search(context.Background(), c, addr, SearchQuery{Text: "al"})
		return err
	}
	lower, upper := callerFor(t, "alice", false), callerFor(t, "ALICE", false)
	for i := 0; i < SearchesPerMinute; i++ {
		c := lower
		if i%2 == 1 {
			c = upper
		}
		if err := search(c); err != nil {
			t.Fatal(i, err)
		}
	}
	for _, c := range []api.Caller{lower, upper, callerFor(t, "Alice", false)} {
		if err := search(c); err != ErrRateLimited {
			t.Fatal(c.User(), err)
		}
	}
	if err := search(callerFor(t, "admin", true)); err != nil {
		t.Fatal("another account:", err)
	}
	// A caller DSM cannot verify is limited by the case-folded name.
	for i := 0; i < SearchesPerMinute; i++ {
		name := "carol"
		if i%2 == 1 {
			name = "Carol"
		}
		if err := search(callerFor(t, name, false)); err != ErrUnavailable {
			t.Fatal(i, err)
		}
	}
	if err := search(callerFor(t, "CAROL", false)); err != ErrRateLimited {
		t.Fatal("unverifiable:", err)
	}
	// Memberships names the caller with DSM's spelling, not the session's.
	self := localRef(t, s, dsm.PrincipalUser, 1026, "alice")
	m, err := s.Memberships(context.Background(), upper)
	if err != nil || m.State != CallerOK || m.Self.Name != "alice" || !m.Self.Is(self) {
		t.Fatalf("%+v %v", m, err)
	}
	if ok, err := s.MayAccess(context.Background(), upper, []Ref{self}); err != nil || !ok {
		t.Fatal("may access own ref:", ok, err)
	}
}
