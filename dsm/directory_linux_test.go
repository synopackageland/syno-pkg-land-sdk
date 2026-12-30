//go:build linux

package dsm

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const emptyDirectoryJSON = `{"total":0,"collected":0,"display_names":false,"entries":[]}`

func TestSearchDirectoryRunsOneBridgePerSource(t *testing.T) {
	saved := directoryBridges
	t.Cleanup(func() { directoryBridges = saved })
	dir := t.TempDir()
	directoryBridges = map[string][]byte{runtime.GOARCH: []byte("#!/bin/sh\nprintf '%s|' \"$@\" > " + dir + "/$2\nprintf '%s' '" + emptyDirectoryJSON + "'\n")}
	r, err := SearchDirectory(context.Background(), DirectoryQuery{Kind: PrincipalGroup, Text: "Team A", Sources: []AccountSource{AccountSourceDomain, AccountSourceLocal}, Limit: 5})
	if err != nil || len(r.Entries) != 0 || r.More || len(r.Unsearched()) != 0 ||
		!slices.Equal(r.Sources, []DirectorySource{{Source: AccountSourceLocal, Searched: true}, {Source: AccountSourceDomain, Searched: true}}) {
		t.Fatalf("%+v %v", r, err)
	}
	for source, want := range map[string]string{"local": "group|local|5|Team A|", "domain": "group|domain|5|Team A|"} {
		if got, _ := os.ReadFile(filepath.Join(dir, source)); string(got) != want {
			t.Fatalf("%s: %q", source, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "ldap")); err == nil {
		t.Fatal("an unrequested source was searched")
	}
	if _, err := SearchDirectory(context.Background(), DirectoryQuery{Kind: PrincipalUser, Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "ldap")); string(got) != "user|ldap|25|x|" {
		t.Fatalf("defaults %q", got)
	}
}

// A failing or silent directory never hides local results, and never reads
// as "no match".
func TestSearchDirectoryKeepsAnsweringSources(t *testing.T) {
	saved := directoryBridges
	t.Cleanup(func() { directoryBridges = saved })
	local := `{"total":3,"collected":1,"display_names":true,"entries":[{"name":"alice","id":1026,"source":"local","display":"Alice Chen","sid":null,"disabled":false,"members":null}]}`
	directoryBridges = map[string][]byte{runtime.GOARCH: []byte("#!/bin/sh\ncase \"$2:$4\" in local:fail|domain:*) exit 2;; ldap:*) exec /bin/sleep 10;; local:garbage) echo nope;; local:*) printf '%s' '" + local + "';; esac\n")}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	r, err := SearchDirectory(ctx, DirectoryQuery{Kind: PrincipalUser, Text: "al", Limit: 1})
	if elapsed := time.Since(start); err != nil || elapsed >= time.Second {
		t.Fatalf("%+v %v after %v", r, err, elapsed)
	}
	if len(r.Entries) != 1 || r.Entries[0].Name != "alice" || !r.More ||
		!slices.Equal(r.Unsearched(), []AccountSource{AccountSourceDomain, AccountSourceLDAP}) ||
		!slices.Equal(r.Sources, []DirectorySource{{AccountSourceLocal, true, true}, {AccountSourceDomain, false, false}, {AccountSourceLDAP, false, false}}) {
		t.Fatalf("%+v", r)
	}
	if ctx.Err() != nil {
		t.Fatal("local results came back only at the caller's deadline")
	}

	for _, text := range []string{"fail", "garbage"} {
		if _, err := SearchDirectory(context.Background(), DirectoryQuery{Kind: PrincipalUser, Text: text, Sources: []AccountSource{AccountSourceLocal, AccountSourceDomain}}); !errors.Is(err, ErrDirectoryUnavailable) {
			t.Fatalf("every source failed (%s): %v", text, err)
		}
	}
	short, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stop()
	start = time.Now()
	if _, err := SearchDirectory(short, DirectoryQuery{Kind: PrincipalUser, Text: "x", Sources: []AccountSource{AccountSourceLDAP}}); !errors.Is(err, ErrDirectoryUnavailable) ||
		!errors.Is(err, context.DeadlineExceeded) || time.Since(start) > time.Second {
		t.Fatal(err)
	}
	canceled, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, err := SearchDirectory(canceled, DirectoryQuery{Kind: PrincipalUser, Text: "x"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func buildDirectoryFixture(t *testing.T) string {
	t.Helper()
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Fatal("native directory fixture requires cc:", err)
	}
	binary := filepath.Join(t.TempDir(), "directory")
	if out, err := exec.Command(cc, "-std=c11", "-O2", "-Wall", "-Wextra", "-Werror",
		"testdata/directory_fixture.c", "-ldl", "-o", binary).CombinedOutput(); err != nil {
		t.Fatalf("build native fixture: %v\n%s", err, out)
	}
	for _, path := range []string{"testdata/directory_passwd", "testdata/directory_group"} {
		// The bridge trusts only files that others cannot write.
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return binary
}

func localEntry(name string, id int, display, disabled string) string {
	return `{"name":"` + name + `","id":` + strconv.Itoa(id) + `,"source":"local","display":"` + display + `","sid":null,"disabled":` + disabled + `,"members":null}`
}

// The real bridge source with synthetic NSS, SDK and winbind boundaries.
func TestNativeDirectoryBridgeFixture(t *testing.T) {
	binary := buildDirectoryFixture(t)
	run := func(args ...string) (string, error) {
		cmd := exec.Command(binary, args...)
		cmd.Env = []string{"LANG=C"}
		out, err := cmd.Output()
		return string(out), err
	}
	alice := localEntry("alice", 1026, "Alice Chen", "false")
	carol := localEntry("carol", 1028, "Carol", "true")
	wang := localEntry("wang", 1029, "王小明", "false")
	xu := localEntry("xu", 1031, "Xu Alice", "false")
	for _, tc := range []struct{ args, want string }{
		// The name match and the full-name match of alice give one entry; xu
		// matches by full name; the package account is not in DSM's list.
		{"user|local|25|alice", `{"total":2,"collected":2,"display_names":true,"entries":[` + alice + `,` + xu + `]}`},
		{"user|local|25|ALICE CHEN", `{"total":1,"collected":1,"display_names":true,"entries":[` + alice + `]}`},
		{"user|local|25|王小明", `{"total":1,"collected":1,"display_names":true,"entries":[` + wang + `]}`},
		{"user|local|25|小明", `{"total":1,"collected":1,"display_names":true,"entries":[` + wang + `]}`},
		{"user|local|25|service", `{"total":0,"collected":0,"display_names":true,"entries":[]}`},
		// Four name matches (one not confirmed) and one full-name match.
		{"user|local|25|a", `{"total":5,"collected":5,"display_names":true,"entries":[` + alice + `,` + carol + `,` + wang + `,` + xu + `]}`},
		{"user|local|2|a", `{"total":5,"collected":2,"display_names":true,"entries":[` + alice + `,` + carol + `]}`},
		// A failed expiry check is unknown; a too-long name is left out.
		{"user|local|25|odd", `{"total":1,"collected":1,"display_names":true,"entries":[` + localEntry("oddexp", 1032, "Odd", "null") + `]}`},
		{"user|local|25|long", `{"total":1,"collected":1,"display_names":true,"entries":[]}`},
		{"user|domain|25|e", `{"total":3,"collected":3,"display_names":false,"entries":[` +
			`{"name":"EXAMPLE\\dave","id":2969567732,"source":"domain","display":"Dave Example","sid":"S-1-5-21-1-2-3-1145","disabled":null,"members":null},` +
			`{"name":"EXAMPLE\\plain","id":2969567734,"source":"domain","display":"plain","sid":"S-1-5-21-1-2-3-1146","disabled":null,"members":null}]}`},
		{"user|ldap|25|erin", `{"total":1,"collected":1,"display_names":false,"entries":[{"name":"erin","id":50001,"source":"ldap","display":"Erin","sid":null,"disabled":null,"members":null}]}`},
		{"group|local|25|s", `{"total":2,"collected":2,"display_names":false,"entries":[` +
			`{"name":"staff","id":1001,"source":"local","display":"","sid":null,"disabled":null,"members":3},` +
			`{"name":"users","id":100,"source":"local","display":"","sid":null,"disabled":null,"members":4}]}`},
		{"group|domain|25|team", `{"total":1,"collected":1,"display_names":false,"entries":[{"name":"EXAMPLE\\team","id":2969567800,"source":"domain","display":"","sid":"S-1-5-21-1-2-3-1147","disabled":null,"members":null}]}`},
	} {
		out, err := run(strings.Split(tc.args, "|")...)
		if err != nil || out != tc.want+"\n" {
			t.Fatalf("%s: %v\n got %s\nwant %s", tc.args, err, out, tc.want)
		}
	}
	for _, args := range [][]string{
		{"user", "local", "2", "flood"}, {"user", "local", "25", "fail"}, {"user", "nis", "25", "x"},
		{"user", "local,domain", "25", "x"}, {"user", "local", "26", "x"}, {"user", "local", "0", "x"},
		{"person", "local", "25", "x"}, {"user", "local", "25", ""}, {"user", "local", "25", "a\tb"},
		{"user", "local", "25", strings.Repeat("a", 65)}, {"user", "local", "25"},
	} {
		out, err := run(args...)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 || out != "" {
			t.Fatalf("%q: %v %q", args, err, out)
		}
	}

	// End to end through the sealed bridge transport: one run per source,
	// merged in source order with one limit.
	payload, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	saved := directoryBridges
	t.Cleanup(func() { directoryBridges = saved })
	directoryBridges = map[string][]byte{runtime.GOARCH: payload}
	r, err := SearchDirectory(context.Background(), DirectoryQuery{Kind: PrincipalUser, Text: "a"})
	names := func(r DirectoryResult) (out []string) {
		for _, e := range r.Entries {
			out = append(out, e.Name)
		}
		return out
	}
	// Local: 5 matches, 1 unconfirmed. Domain: 3 matches, 1 unconfirmed. LDAP: none.
	if err != nil || !slices.Equal(names(r), []string{"alice", "carol", "wang", "xu", `EXAMPLE\dave`, `EXAMPLE\plain`}) ||
		r.More || r.Omitted != 2 || len(r.Unsearched()) != 0 || !r.Sources[0].DisplayNames || r.Sources[1].DisplayNames {
		t.Fatalf("%+v %v", r, err)
	}
	if r.Entries[3].DisplayName != "Xu Alice" || r.Entries[4].SID != "S-1-5-21-1-2-3-1145" || r.Entries[5].DisplayName != "" {
		t.Fatalf("%+v", r.Entries)
	}
	r, err = SearchDirectory(context.Background(), DirectoryQuery{Kind: PrincipalUser, Text: "a", Limit: 5})
	if err != nil || !slices.Equal(names(r), []string{"alice", "carol", "wang", "xu"}) || !r.More || r.Omitted != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	r, err = SearchDirectory(context.Background(), DirectoryQuery{Kind: PrincipalUser, Text: "odd", Sources: []AccountSource{AccountSourceLocal}})
	if err != nil || len(r.Entries) != 1 || r.Entries[0].Disabled != nil {
		t.Fatalf("%+v %v", r, err)
	}
}

// Exact names and group ids, through the real bridge source and transport.
func TestDirectoryExactNamesAndGroupIDs(t *testing.T) {
	binary := buildDirectoryFixture(t)
	payload, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	saved := directoryBridges
	t.Cleanup(func() { directoryBridges = saved })
	directoryBridges = map[string][]byte{runtime.GOARCH: payload}
	ctx := context.Background()
	alice, found, err := LookupDirectoryName(ctx, PrincipalUser, AccountSourceLocal, "alice")
	if err != nil || !found || alice.ID != 1026 || alice.DisplayName != "Alice Chen" || alice.Disabled == nil || *alice.Disabled {
		t.Fatalf("%+v %v %v", alice, found, err)
	}
	dave, found, err := LookupDirectoryName(ctx, PrincipalUser, AccountSourceDomain, `EXAMPLE\dave`)
	if err != nil || !found || dave.SID != "S-1-5-21-1-2-3-1145" || dave.Disabled != nil {
		t.Fatalf("%+v %v %v", dave, found, err)
	}
	for _, tc := range []struct {
		source AccountSource
		name   string
	}{{AccountSourceDomain, `EXAMPLE\nobody`}, {AccountSourceLocal, "mallory"}, {AccountSourceLocal, "pkgsvc-missing"}} {
		if e, found, err := LookupDirectoryName(ctx, PrincipalUser, tc.source, tc.name); err != nil || found {
			t.Fatalf("%s: %+v %v %v", tc.name, e, found, err)
		}
	}
	// An NSS failure is no answer, never "not found".
	if _, found, err := LookupDirectoryName(ctx, PrincipalUser, AccountSourceDomain, `EXAMPLE\unreachable`); !errors.Is(err, ErrDirectoryUnavailable) || found {
		t.Fatal(found, err)
	}
	for _, name := range []string{"", "a\nb", strings.Repeat("a", 512)} {
		if _, _, err := LookupDirectoryName(ctx, PrincipalUser, AccountSourceLocal, name); !errors.Is(err, ErrDirectoryQuery) {
			t.Fatalf("%q: %v", name, err)
		}
	}
	staff, found, err := LookupDirectoryName(ctx, PrincipalGroup, AccountSourceLocal, "staff")
	if err != nil || !found || staff.Members == nil || *staff.Members != 3 {
		t.Fatalf("%+v %v %v", staff, found, err)
	}

	groups, err := DirectoryGroups(ctx, []uint32{100, 1001, 2969567800, 4242})
	if err != nil || len(groups) != 3 || groups[0].Name != "users" || groups[1].Name != "staff" ||
		groups[2].Source != AccountSourceDomain || groups[2].SID != "S-1-5-21-1-2-3-1147" {
		t.Fatalf("%+v %v", groups, err)
	}
	if g, err := DirectoryGroups(ctx, nil); err != nil || len(g) != 0 {
		t.Fatal(g, err)
	}
	if _, err := DirectoryGroups(ctx, make([]uint32, MaxDirectoryGroupIDs+1)); !errors.Is(err, ErrDirectoryQuery) {
		t.Fatal(err)
	}
	// A group the bridge names that was not asked for is left out.
	if g, err := parseDirectoryGroups([]byte(`{"total":1,"collected":1,"display_names":false,"entries":[{"name":"staff","id":1001,"source":"local","display":"","sid":null,"disabled":null,"members":3}]}`), []uint32{100}); err != nil || len(g) != 0 {
		t.Fatal(g, err)
	}
}
