//go:build unix

package serverlog

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func persistIn(t *testing.T, dir string) *persistentFolds {
	t.Helper()
	if err := Persist(dir); err != nil {
		t.Fatal(err)
	}
	p := persisted
	t.Cleanup(func() {
		<-p.ready
		outMu.Lock()
		persisted = nil
		outMu.Unlock()
	})
	return p
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

// TestPersistChild is one CGI process of TestPersistFoldsAcrossProcesses.
func TestPersistChild(t *testing.T) {
	dir := os.Getenv("SERVERLOG_PERSIST_DIR")
	if dir == "" {
		t.Skip("run by TestPersistFoldsAcrossProcesses")
	}
	foldWindow = 5 * time.Second
	p := persistIn(t, dir)
	<-p.ready
	os.Stdout.WriteString("REF=" + string(Failed(context.Background(), "files.list", "internal", "db.locked")) + "\n")
	Flush()
}

func TestPersistFoldsAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	var refs []string
	for range 2 {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPersistChild$", "-test.v")
		cmd.Env = append(os.Environ(), "SERVERLOG_PERSIST_DIR="+dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		_, ref, _ := strings.Cut(string(out), "REF=")
		refs = append(refs, strings.TrimSpace(strings.SplitN(ref, "\n", 2)[0]))
	}
	path := filepath.Join(dir, logFileName)
	lines := readLines(t, path)
	if len(lines) != 1 || !strings.Contains(lines[0], "ERROR request op=files.list code=internal ref="+refs[0]) || refs[1] != refs[0] {
		t.Fatalf("%q %q", lines, refs)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode())
	}
	old := foldWindow
	foldWindow = 5 * time.Second
	t.Cleanup(func() { foldWindow = old })
	sig, due := watchFolds(dir, fileSig{}, time.Time{})
	if len(readLines(t, path)) != 1 || due.IsZero() {
		t.Fatal("summary before the window ended")
	}
	time.Sleep(time.Until(due))
	watchFolds(dir, sig, due)
	lines = readLines(t, path)
	if len(lines) != 2 || !strings.Contains(lines[1], "ref="+refs[0]) || !strings.Contains(lines[1], " n=1") {
		t.Fatalf("%q", lines)
	}
}

func TestPersistRotates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, logFileName)
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), MaxLogFile-10), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := logFile(dir).Write([]byte("a line that does not fit\n")); err != nil {
		t.Fatal(err)
	}
	old, err1 := os.Stat(path + ".1")
	cur, err2 := os.ReadFile(path)
	if err1 != nil || err2 != nil || old.Size() != MaxLogFile-10 || string(cur) != "a line that does not fit\n" {
		t.Fatal(err1, err2, string(cur))
	}
}

func TestPersistDoesNotFollowALink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	os.WriteFile(target, nil, 0o600)
	if err := os.Symlink(target, filepath.Join(dir, logFileName)); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)
	logFile(dir).Write([]byte("line\n"))
	if raw, _ := os.ReadFile(target); len(raw) != 0 || buf.String() != "line\n" {
		t.Fatalf("%q %q", raw, buf.String())
	}
}

func TestPersistLockedFoldsDoNotStall(t *testing.T) {
	dir := t.TempDir()
	held, err := os.OpenFile(filepath.Join(dir, foldsFile), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	persistIn(t, dir)
	done := make(chan struct{})
	go func() {
		Failed(context.Background(), "files.list", "internal", "db.locked")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(150 * time.Millisecond):
		t.Fatal("a request waited for fold bookkeeping")
	}
	if lines := readLines(t, filepath.Join(dir, logFileName)); len(lines) != 1 {
		t.Fatalf("%q", lines)
	}
}

func TestPersistTouchesNothingOnSuccess(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "serverlog")
	persistIn(t, dir)
	ctx, r := NewRequest(context.Background(), time.Now())
	Phase(ctx, "db")
	r.Finish(time.Now())
	FlushDetails()
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("touched: %v", err)
	}
}

func TestPersistClockSetBackDoesNotHideFailures(t *testing.T) {
	dir := t.TempDir()
	later := time.Now().Add(24 * time.Hour).UnixMilli()
	raw := fmt.Sprintf(`[{"k":["ERROR","job","job.a","","error"],"ref":"7K3M-Q9TD","t":%d,"n":2}]`, later)
	if err := os.WriteFile(filepath.Join(dir, foldsFile), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	fileFolds(dir, logFile(dir), nil)
	out, _ := os.ReadFile(filepath.Join(dir, logFileName))
	if !strings.Contains(string(out), "n=2") {
		t.Fatalf("summary not written: %q", out)
	}
}

func TestDetailLineAndFlushDetailsIgnoreDirectoryLock(t *testing.T) {
	capture(t)
	dir := t.TempDir()
	d, _ := declared(t, dir)
	d.SetByteLimit(64 << 10)
	var audit auditLog
	d.SetAudit(audit.hook)
	ctx := context.Background()
	if _, err := d.Set(ctx, "admin", []string{Database}); err != nil {
		t.Fatal(err)
	}
	db := d.Category(Database)
	db.Line(ctx, "query", "rows", 1)
	Flush()
	d, _ = declared(t, dir)
	d.SetByteLimit(64 << 10)
	d.SetAudit(audit.hook)
	d.check()
	if d.Status().BytesUsed == 0 {
		t.Fatal("the first process exited without publishing usage")
	}
	db = d.Category(Database)
	locked := lockDir(dir)
	done := make(chan struct{})
	go func() {
		for db.On() {
			db.Line(ctx, "query", "rows", 1)
			FlushDetails()
		}
		close(done)
	}()
	select {
	case <-done:
		if got := audit.reasons(); len(got) != 1 {
			t.Errorf("audit ran on the request path: %v", got)
		}
		locked()
	case <-time.After(2 * time.Second):
		locked()
		<-done
		t.Fatal("detail accounting waited for the state lock")
	}
	// No watcher ran: the orderly exit still publishes the automatic stop.
	Flush()
	other, _ := declared(t, dir)
	other.check()
	if got := audit.reasons(); !slices.Equal(got, []string{"admin", "bytes"}) || other.Category(Database).On() {
		t.Fatalf("audit %v, other process on=%v", got, other.Category(Database).On())
	}
}

func TestKeptLogWritesTheOutputAndTheFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "serverlog")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := keptDir
	keptDir = func() string { return dir }
	t.Cleanup(func() { keptDir = old })
	var out bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&out)
	t.Cleanup(func() {
		log.SetOutput(prev)
		outMu.Lock()
		program = ""
		outMu.Unlock()
	})
	StartedAs("agent", "1.4.0")
	JobFailed(context.Background(), "kept", fmt.Errorf("secret"))
	Stopped("signal")
	kept := readLines(t, filepath.Join(dir, logFileName))
	if got := strings.Split(strings.TrimSpace(out.String()), "\n"); !slices.Equal(got, kept) || len(kept) != 3 {
		t.Fatalf("output %q, file %q", got, kept)
	}
	if !strings.HasSuffix(kept[0], " INFO service event=start prog=agent version=1.4.0") || !strings.HasSuffix(kept[2], " INFO service event=stop prog=agent reason=signal") {
		t.Fatal(kept)
	}
	if info, _ := os.Stat(filepath.Join(dir, logFileName)); info.Mode().Perm() != 0o600 {
		t.Fatal(info.Mode())
	}
}

func TestAppendLogRotatesOnceBetweenWriters(t *testing.T) {
	dir := t.TempDir()
	line := []byte(strings.Repeat("x", 99) + "\n")
	done := make(chan struct{})
	for range 4 {
		go func() {
			for range 5000 {
				if _, err := appendLog(dir, line); err != nil {
					t.Error(err)
				}
			}
			done <- struct{}{}
		}()
	}
	for range 4 {
		<-done
	}
	for _, name := range []string{logFileName, logFileName + ".1"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		// The size check and the append are not one step: a concurrent
		// writer's line may pass 1 MiB, never by more than one line each.
		if err != nil || len(raw) > MaxLogFile+4*len(line) || len(raw)%len(line) != 0 || bytes.Count(raw, line) != len(raw)/len(line) {
			t.Fatal(name, len(raw), err)
		}
	}
}

func TestFailedOutsideARequestWritesNoDuration(t *testing.T) {
	out := capture(t)
	Failed(context.Background(), "call.start", "internal", "db.locked")
	Failed(context.Background(), "call.start", "internal", "db.locked")
	Flush()
	if strings.Contains(out.String(), " ms=") || !strings.Contains(out.String(), " n=1") {
		t.Fatal(out.String())
	}
}
