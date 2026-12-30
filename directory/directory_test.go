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
	f.write("synoinfo.conf", "company_title=\"Synology\"\n")
	s := f.service(t)
	return s, f
}

func (f *fakeDSM) service(t *testing.T) *Service {
	s, err := New(Config{DataDir: filepath.Join(f.dir, "data"), PackageID: "Recorder", EntryMode: dsm.EntryAppPrivilege})
	if err != nil {
		t.Fatal(err)
	}
	s.passwd, s.group, s.synoinfo = filepath.Join(f.dir, "passwd"), filepath.Join(f.dir, "group"), filepath.Join(f.dir, "synoinfo.conf")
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

func (f *fakeDSM) share(on bool) {
	value := "no"
	if on {
		value = "yes"
	}
	f.write("synoinfo.conf", "company_title=\"Synology\"\nenable_list_usergrp=\""+value+"\"\n")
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

func TestOnlyDSMsOwnRuleMaySearch(t *testing.T) {
	s, f := newFake(t)
	f.search = localSearch(aliceEntry)
	bob, admin := callerFor(t, "bob", false), callerFor(t, "root-admin", true)
	f.priv["bob|"+fileStationApp] = true
	q := SearchQuery{Text: "al", Kinds: []dsm.PrincipalKind{dsm.PrincipalUser}}

	// An administrator may, whatever the setting.
	if r, err := s.Search(context.Background(), admin, addr, q); err != nil || len(r.Entries) != 1 {
		t.Fatal(r, err)
	}
	for name, content := range map[string]string{
		"absent":     "company_title=\"Synology\"\n",
		"off":        "enable_list_usergrp=\"no\"\n",
		"unquoted":   "enable_list_usergrp=yes\n",
		"duplicated": "enable_list_usergrp=\"yes\"\nenable_list_usergrp=\"yes\"\n",
		"other":      "enable_list_usergrp=\"YES\"\n",
	} {
		f.write("synoinfo.conf", content)
		if _, err := s.Search(context.Background(), bob, addr, q); err != ErrNotShared {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Unreadable or untrusted: not shared.
	os.Remove(filepath.Join(f.dir, "synoinfo.conf"))
	if _, err := s.Search(context.Background(), bob, addr, q); err != ErrNotShared {
		t.Fatal(err)
	}
	f.share(true)
	os.Chmod(filepath.Join(f.dir, "synoinfo.conf"), 0o666)
	if _, err := s.Search(context.Background(), bob, addr, q); err != ErrNotShared {
		t.Fatal("a file others can write is not DSM's setting:", err)
	}
	f.share(true)
	if r, err := s.Search(context.Background(), bob, addr, q); err != nil || len(r.Entries) != 1 {
		t.Fatal("shared and File Station allowed:", r, err)
	}
	// Shared, but not allowed to use File Station.
	f.priv["bob|"+fileStationApp] = false
	if _, err := s.Search(context.Background(), bob, addr, q); err != ErrNotShared {
		t.Fatal(err)
	}
	f.privErr = errors.New("bridge")
	if _, err := s.Search(context.Background(), bob, addr, q); err != ErrUnavailable {
		t.Fatal(err)
	}

	// Not shared: an exact lookup gets the same answer for an existing and a
	// missing name, and DSM is never asked.
	f.privErr = nil
	f.share(false)
	f.names["user|local|alice"] = aliceEntry
	before := f.lookups
	for _, name := range []string{"alice", "nobody"} {
		if _, err := s.Search(context.Background(), bob, addr, SearchQuery{Text: name, Exact: true}); err != ErrNotShared {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if f.lookups != before {
		t.Fatal("a refused lookup asked DSM")
	}
	if _, err := s.Search(context.Background(), api.Caller{}, addr, q); err != ErrNotShared {
		t.Fatal("no caller:", err)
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
	if _, err := s.Search(context.Background(), bob, addr, SearchQuery{Text: "al"}); err != ErrNotShared {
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
	f.share(true)
	f.priv["bob|"+fileStationApp] = true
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
