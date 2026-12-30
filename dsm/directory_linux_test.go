//go:build linux

package dsm

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSearchDirectoryBridgeArgumentsAndErrors(t *testing.T) {
	saved := directoryBridges
	t.Cleanup(func() { directoryBridges = saved })
	args := filepath.Join(t.TempDir(), "args")
	directoryBridges = map[string][]byte{runtime.GOARCH: []byte("#!/bin/sh\nprintf '%s|' \"$@\" > " + args + "\ncase \"$4\" in unavailable) exit 2;; slow) exec /bin/sleep 10;; garbage) echo nope;; *) printf '%s' '{\"total\":0,\"collected\":0,\"entries\":[]}';; esac\n")}
	r, err := SearchDirectory(context.Background(), DirectoryQuery{Kind: PrincipalGroup, Text: "Team A", Sources: []AccountSource{AccountSourceDomain, AccountSourceLocal}, Limit: 5})
	got, _ := os.ReadFile(args)
	if err != nil || len(r.Entries) != 0 || r.More || string(got) != "group|local,domain|5|Team A|" {
		t.Fatalf("%+v %v %q", r, err, got)
	}
	if _, err := SearchDirectory(context.Background(), DirectoryQuery{Kind: PrincipalUser, Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(args); string(got) != "user|local,domain,ldap|25|x|" {
		t.Fatalf("defaults %q", got)
	}
	for _, text := range []string{"unavailable", "garbage"} {
		if _, err := SearchDirectory(context.Background(), DirectoryQuery{Kind: PrincipalUser, Text: text}); !errors.Is(err, ErrDirectoryUnavailable) {
			t.Fatalf("%s: %v", text, err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = SearchDirectory(ctx, DirectoryQuery{Kind: PrincipalUser, Text: "slow"})
	if !errors.Is(err, ErrDirectoryUnavailable) || !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > time.Second {
		t.Fatal(err)
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := SearchDirectory(canceled, DirectoryQuery{Kind: PrincipalUser, Text: "x"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// The real bridge source with synthetic NSS, SDK and winbind boundaries.
func TestNativeDirectoryBridgeFixture(t *testing.T) {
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
	run := func(args ...string) (string, error) {
		cmd := exec.Command(binary, args...)
		cmd.Env = []string{"LANG=C"}
		out, err := cmd.Output()
		return string(out), err
	}
	out, err := run("user", "local,domain,ldap", "25", "x")
	if err != nil || out != directoryFixtureJSON {
		t.Fatalf("%v\n%s", err, out)
	}
	// Only the first search fills the limit; the others only count.
	out, err = run("user", "local,domain,ldap", "2", "x")
	if err != nil || !strings.HasPrefix(out, `{"total":8,"collected":2,`) || strings.Count(out, `"name"`) != 2 {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err = run("group", "local,domain", "25", "x")
	if err != nil || !strings.Contains(out, `"name":"staff","id":1001,"source":"local","display":"","sid":null,"disabled":null,"members":3}`) ||
		!strings.Contains(out, `"name":"users","id":100,"source":"local","display":"","sid":null,"disabled":null,"members":1}`) ||
		!strings.Contains(out, `"name":"EXAMPLE\\team","id":2969567800,"source":"domain","display":"","sid":"S-1-5-21-1-2-3-1147","disabled":null,"members":null}`) {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, args := range [][]string{
		{"user", "local", "2", "flood"}, {"user", "local", "25", "fail"}, {"user", "nis", "25", "x"},
		{"user", "local,local", "25", "x"}, {"user", "local", "26", "x"}, {"user", "local", "0", "x"},
		{"person", "local", "25", "x"}, {"user", "local", "25", ""}, {"user", "local", "25", "a\tb"},
		{"user", "local", "25", strings.Repeat("a", 65)}, {"user", "local", "25"},
	} {
		out, err := run(args...)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 || out != "" {
			t.Fatalf("%q: %v %q", args, err, out)
		}
	}
	// End to end through the sealed bridge transport.
	payload, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	saved := directoryBridges
	t.Cleanup(func() { directoryBridges = saved })
	directoryBridges = map[string][]byte{runtime.GOARCH: payload}
	r, err := SearchDirectory(context.Background(), DirectoryQuery{Kind: PrincipalUser, Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	checkDirectoryFixtureUsers(t, r)
}
