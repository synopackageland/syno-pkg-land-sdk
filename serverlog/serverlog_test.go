package serverlog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func capture(t *testing.T) *bytes.Buffer {
	t.Helper()
	Flush()
	var buf bytes.Buffer
	SetOutput(&buf)
	t.Cleanup(func() { Flush(); SetOutput(nil) })
	return &buf
}

func TestRefFormat(t *testing.T) {
	for range 100 {
		ref := NewRef()
		if got, ok := ParseRef(string(ref)); !ok || got != ref {
			t.Fatalf("%q does not parse", ref)
		}
	}
	for _, bad := range []string{"", "7k3m-q9td", "7K3M-Q9TDX", "7K3MQ9TD", "7K3I-Q9TD", "7K3M Q9TD", "<script>"} {
		if _, ok := ParseRef(bad); ok {
			t.Fatalf("accepted %q", bad)
		}
	}
	ctx := WithRef(context.Background(), "not-a-ref")
	if RefOf(ctx) != "" {
		t.Fatal("an invalid number was carried")
	}
	if RefOf(WithRef(context.Background(), "7K3M-Q9TD")) != "7K3M-Q9TD" {
		t.Fatal("a valid number was not carried")
	}
}

func TestCauseNeverTakesTheText(t *testing.T) {
	for err, want := range map[error]string{
		fmt.Errorf("write /volume1/a: %w", syscall.ENOSPC):         "enospc",
		context.DeadlineExceeded:                                   "deadline",
		&os.PathError{Op: "open", Path: "/x", Err: os.ErrNotExist}: "not_exist",
		errors.New("password=hunter2"):                             "error",
		Cause(errors.New("x"), "db.locked"):                        "db.locked",
		Cause(errors.New("x"), "Jane Doe"):                         "app",
	} {
		if got := CauseOf(err); got != want {
			t.Fatalf("%v: %q, want %q", err, got, want)
		}
	}
}

func TestJobLinesFoldAndSummarise(t *testing.T) {
	buf := capture(t)
	ref := JobFailed(context.Background(), "sync.nightly", syscall.ECONNREFUSED)
	if again := JobFailed(context.Background(), "sync.nightly", syscall.ECONNREFUSED); again != ref {
		t.Fatalf("folded job failure has another number: %s %s", ref, again)
	}
	JobRecovered(context.Background(), "sync.nightly", 90*time.Second, 2)
	JobFinished(context.Background(), "import", 2*time.Second, "files", 1200, "note", "a file name.pdf")
	Flush()
	got := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(got) != 4 || !strings.Contains(got[0], "ERROR job op=sync.nightly ref="+string(ref)+" cause=econnrefused") ||
		!strings.Contains(got[1], "INFO job op=sync.nightly event=recovered ms=90000 failures=2") ||
		!strings.Contains(got[2], "INFO job op=import event=finished ms=2000 files=1200 note=?") ||
		!strings.Contains(got[3], "n=1") {
		t.Fatalf("%q", got)
	}
}

func TestLineStartsWithItsOwnTime(t *testing.T) {
	buf := capture(t)
	Started("1.4.0")
	if _, err := time.Parse("2006-01-02T15:04:05.000Z07:00", strings.SplitN(buf.String(), " ", 2)[0]); err != nil || !strings.Contains(buf.String(), " INFO service event=start version=1.4.0\n") {
		t.Fatalf("%q %v", buf, err)
	}
}

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time { return c.t }

func declared(t *testing.T, dir string) (*Details, *fakeClock) {
	t.Helper()
	d := Declare(Category{ID: Database}, Category{ID: "sync", Label: map[string]string{"en": "Sync"}})
	clock := &fakeClock{time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)}
	d.now = clock.now
	d.mu.Lock()
	d.dir, d.boot = dir, "boot-a"
	d.mu.Unlock()
	return d, clock
}

func TestDetailCategoryOnAndOff(t *testing.T) {
	buf := capture(t)
	d, _ := declared(t, t.TempDir())
	db := d.Category(Database)
	ctx := WithRef(context.Background(), "7K3M-Q9TD")
	db.Line(ctx, "query", "rows", 3)
	if db.On() || buf.Len() != 0 {
		t.Fatalf("off wrote %q", buf)
	}
	var audited []Audit
	d.SetAudit(func(_ context.Context, a Audit) error { audited = append(audited, a); return nil })
	st, err := d.Set(context.Background(), "admin", []string{Database})
	if err != nil || !db.On() || d.Category("sync").On() || st.RemainingSeconds != 1800 || st.Until != "2027-01-01T09:30:00Z" {
		t.Fatalf("%+v %v", st, err)
	}
	db.Line(ctx, "query", "rows", 3)
	if _, err := d.Set(context.Background(), "admin", nil); err != nil || db.On() {
		t.Fatal(err)
	}
	db.Line(ctx, "query", "rows", 4)
	got := strings.Split(strings.TrimSpace(buf.String()), "\n")
	// With a hook the audit trail names the person, the log line does not.
	if len(got) != 3 || !strings.HasSuffix(got[0], "INFO detail event=on cats=db until=2027-01-01T09:30:00Z reason=admin") ||
		!strings.Contains(got[1], "DETAIL db.query ref=7K3M-Q9TD rows=3") || !strings.HasSuffix(got[2], "INFO detail event=off reason=admin") {
		t.Fatalf("%q", got)
	}
	if len(audited) != 2 || audited[0].User != "admin" || audited[0].Reason != "admin" || audited[0].Categories[0] != Database || len(audited[1].Categories) != 0 || audited[1].Reason != "admin" {
		t.Fatalf("%+v", audited)
	}
	if _, err := d.Set(context.Background(), "admin", []string{"nope"}); !errors.Is(err, ErrUnknownCategory) {
		t.Fatal(err)
	}
}

func TestDetailLineNamesThePersonOnlyWithoutAHook(t *testing.T) {
	buf := capture(t)
	d, _ := declared(t, t.TempDir())
	if _, err := d.Set(context.Background(), "admin", []string{Database}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "INFO detail event=on cats=db until=2027-01-01T09:30:00Z reason=admin by=admin\n") {
		t.Fatalf("%q", buf)
	}
}

// auditLog records the hook's calls.
type auditLog struct {
	mu   sync.Mutex
	list []Audit
	err  error
}

func (a *auditLog) hook(_ context.Context, x Audit) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.list = append(a.list, x)
	if x.Reason == "admin" {
		return nil
	}
	return a.err
}

func (a *auditLog) reasons() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []string
	for _, x := range a.list {
		if x.Reason != "admin" && (x.User != "" || len(x.Categories) != 0) {
			out = append(out, "bad:"+x.Reason)
			continue
		}
		out = append(out, x.Reason)
	}
	return out
}

func TestDetailSwitchesOffAfterThirtyMinutesOnce(t *testing.T) {
	buf := capture(t)
	dir := t.TempDir()
	d, clock := declared(t, dir)
	var audit auditLog
	d.SetAudit(audit.hook)
	d.Set(context.Background(), "admin", []string{Database})
	other, otherClock := declared(t, dir) // a second process of the App
	other.SetAudit(audit.hook)
	other.check()
	if !other.Category(Database).On() {
		t.Fatal("the second process did not follow the state")
	}
	clock.t = clock.t.Add(DetailDuration)
	otherClock.t = clock.t
	d.check()
	other.check()
	if d.Category(Database).On() || other.Category(Database).On() {
		t.Fatal("still on after 30 minutes")
	}
	if n := strings.Count(buf.String(), "event=off reason=expired"); n != 1 {
		t.Fatalf("off said %d times: %q", n, buf)
	}
	if got := audit.reasons(); !slices.Equal(got, []string{"admin", "expired"}) {
		t.Fatalf("audited %v", got)
	}
}

func TestDetailFailingAuditHookLeavesTheCategoriesOff(t *testing.T) {
	buf := capture(t)
	d, clock := declared(t, t.TempDir())
	audit := auditLog{err: errors.New("audit store read-only")}
	d.SetAudit(audit.hook)
	d.Set(context.Background(), "admin", []string{Database})
	clock.t = clock.t.Add(DetailDuration)
	d.check()
	d.check()
	if d.Category(Database).On() || !strings.Contains(buf.String(), "event=off reason=expired") || strings.Count(buf.String(), "ERROR job op=detail.audit ") != 1 {
		t.Fatalf("%q", buf)
	}
	if got := audit.reasons(); !slices.Equal(got, []string{"admin", "expired"}) {
		t.Fatalf("audited %v", got)
	}
}

func TestDetailByteLimit(t *testing.T) {
	buf := capture(t)
	d, _ := declared(t, "")
	d.SetByteLimit(64 << 10)
	var audit auditLog
	d.SetAudit(audit.hook)
	d.Set(context.Background(), "admin", []string{Database})
	db := d.Category(Database)
	for i := 0; i < 10000 && db.On(); i++ {
		db.Line(context.Background(), "query", "rows", i)
	}
	if db.On() || strings.Contains(buf.String(), "event=off reason=bytes") || buf.Len() > 70<<10 {
		t.Fatalf("on=%t bytes=%d", db.On(), buf.Len())
	}
	d.check()
	if !strings.Contains(buf.String(), "event=off reason=bytes") {
		t.Fatal("the watcher did not publish the switch-off")
	}
	if got := audit.reasons(); !slices.Equal(got, []string{"admin", "bytes"}) {
		t.Fatalf("audited %v", got)
	}
}

func TestDetailArgumentsAreNotComputedWhenOff(t *testing.T) {
	d, _ := declared(t, "")
	db := d.Category(Database)
	computed := 0
	expensive := func() int { computed++; return 1 }
	for range 100 {
		if db.On() {
			db.Line(context.Background(), "query", "rows", expensive())
		}
	}
	if computed != 0 {
		t.Fatalf("computed %d times", computed)
	}
	if n := testing.AllocsPerRun(100, func() {
		if db.On() {
			db.Line(context.Background(), "query", "rows", expensive())
		}
	}); n != 0 {
		t.Fatalf("%v allocations when off", n)
	}
}

func TestDetailRestartSwitchesOff(t *testing.T) {
	buf := capture(t)
	dir := t.TempDir()
	d, _ := declared(t, dir)
	var audit auditLog
	d.SetAudit(audit.hook)
	d.Set(context.Background(), "admin", []string{Database})
	if err := d.Restarted(); err != nil || d.Category(Database).On() || !strings.Contains(buf.String(), "event=off reason=restart") {
		t.Fatalf("%v %q", err, buf)
	}
	if got := audit.reasons(); !slices.Equal(got, []string{"admin", "restart"}) {
		t.Fatalf("audited %v", got)
	}
	// State from another boot is off for a process that opens it.
	d.Set(context.Background(), "admin", []string{Database})
	rebooted, _ := declared(t, dir)
	rebooted.boot = "boot-b"
	rebooted.check()
	if rebooted.Category(Database).On() {
		t.Fatal("detail survived a machine restart")
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, stateFile)); !strings.Contains(string(raw), `"on":[]`) {
		t.Fatalf("%s", raw)
	}
}

func TestPhaseCostsNothingWithoutARequest(t *testing.T) {
	ctx := context.Background()
	if n := testing.AllocsPerRun(100, func() { Phase(ctx, "db") }); n != 0 {
		t.Fatalf("%v allocations", n)
	}
	ctx, r := NewRequest(ctx, time.Now())
	if n := testing.AllocsPerRun(100, func() { Phase(ctx, "db"); Phase(ctx, "render") }); n != 0 {
		t.Fatalf("%v allocations in a request", n)
	}
	if t0 := r.Finish(time.Now()); t0.Phase != "render" {
		t.Fatalf("%+v", t0)
	}
}

// Two Details on one directory stand in for two processes of the App.
func TestDetailChangeIsNotLostWhenUsageIsFlushedFirst(t *testing.T) {
	capture(t)
	dir := t.TempDir()
	a, _ := declared(t, dir)
	b, _ := declared(t, dir)
	b.check()
	for _, on := range [][]string{{Database}, nil} {
		if _, err := a.Set(context.Background(), "admin", on); err != nil {
			t.Fatal(err)
		}
		b.used.Add(10) // a request ended in b: its flush reads the file first
		b.check()
		if b.Category(Database).On() != (len(on) > 0) {
			t.Fatalf("b missed the change to %v", on)
		}
	}
}

func TestDetailNewSwitchOnStartsItsByteCountAndRenewalIsNotSwitchedOff(t *testing.T) {
	buf := capture(t)
	dir := t.TempDir()
	a, clockA := declared(t, dir)
	b, clockB := declared(t, dir)
	a.SetByteLimit(64 << 10)
	b.SetByteLimit(64 << 10)
	a.Set(context.Background(), "admin", []string{Database})
	b.check()
	for i := 0; i < 10000 && b.Category(Database).On(); i++ {
		b.Category(Database).Line(context.Background(), "query", "rows", i)
	}
	b.check()
	if !strings.Contains(buf.String(), "reason=bytes") {
		t.Fatal("no byte-limit switch-off")
	}
	a.Set(context.Background(), "admin", []string{Database})
	b.check()
	b.Category(Database).Line(context.Background(), "query", "rows", 1)
	if !b.Category(Database).On() || b.used.Load() > 1024 {
		t.Fatalf("the old switch-on's bytes switched the new one off (used %d)", b.used.Load())
	}
	// b sees the 30 minutes run out, a renews them before b switches off.
	clockB.t = clockB.t.Add(DetailDuration)
	if b.offReason(b.snapshot()) != "expired" {
		t.Fatal("b should see its copy expired")
	}
	clockA.t = clockB.t
	a.Set(context.Background(), "admin", []string{Database})
	b.check()
	if !b.Category(Database).On() || !a.Category(Database).On() {
		t.Fatal("a renewal was switched off")
	}
}

func TestDetailAuditHookMayWriteDetailLines(t *testing.T) {
	capture(t)
	d, _ := declared(t, t.TempDir())
	db := d.Category(Database)
	d.Set(context.Background(), "admin", []string{Database})
	d.SetAudit(func(ctx context.Context, a Audit) error {
		if db.On() {
			db.Line(ctx, "audit_insert", "rows", 1)
		}
		return nil
	})
	done := make(chan error, 1)
	go func() { _, err := d.Set(context.Background(), "admin", []string{Database}); done <- err }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Set hung in the audit hook")
	}
}

func TestFoldSummaryIsWrittenWhenTheWindowEnds(t *testing.T) {
	buf := capture(t)
	old := foldWindow
	foldWindow = 50 * time.Millisecond
	t.Cleanup(func() { foldWindow = old })
	SlowAction(context.Background(), "search", 3*time.Second, "requests", 121)
	SlowAction(context.Background(), "search", 5*time.Second, "requests", 140)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		writeMu.Lock()
		got := buf.String()
		writeMu.Unlock()
		if strings.Count(got, "\n") == 2 {
			lines := strings.Split(strings.TrimSpace(got), "\n")
			if !strings.Contains(lines[0], "WARN action op=search ref=") || !strings.Contains(lines[0], "ms=3000 requests=121") ||
				!strings.Contains(lines[1], "WARN action op=search") || !strings.Contains(lines[1], "ms=5000 n=1") {
				t.Fatalf("%q", lines)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no summary: %q", buf)
}

func TestSlowActionUsesTheNumberOfItsContext(t *testing.T) {
	capture(t)
	ctx := WithRef(context.Background(), "7K3M-Q9TD")
	if ref := SlowAction(ctx, "export", time.Minute, "requests", 30); ref != "7K3M-Q9TD" {
		t.Fatal(ref)
	}
}

func TestPanicErrorNamesTheFrameNotTheValue(t *testing.T) {
	var err error
	func() {
		defer func() { err = PanicError(recover()) }()
		panic("password=hunter2")
	}()
	if CauseOf(err) != "panic" || !strings.HasPrefix(AtOf(err), "serverlog_test.go:") || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("%v %q", err, AtOf(err))
	}
}

func TestDetailMemoryOnlyWatcherExpires(t *testing.T) {
	d := Declare(Category{ID: Database})
	start := time.Now().Truncate(time.Second)
	var advanced atomic.Bool
	d.now = func() time.Time {
		if advanced.Load() {
			return start.Add(DetailDuration)
		}
		return start
	}
	off := make(chan Audit, 1)
	d.SetAudit(func(_ context.Context, a Audit) error {
		if a.Reason != "admin" {
			off <- a
		}
		return nil
	})
	if err := d.Open(""); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Set(context.Background(), "admin", []string{Database}); err != nil {
		t.Fatal(err)
	}
	advanced.Store(true)
	select {
	case a := <-off:
		if a.Reason != "expired" || d.Category(Database).On() {
			t.Fatalf("audit %+v, category on=%v", a, d.Category(Database).On())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("memory-only details never expired")
	}
}

func TestDetailDescriptionInStatus(t *testing.T) {
	d := Declare(Category{ID: Database}, Category{ID: Performance, Description: map[string]string{"en": "Timings of the App's own jobs"}},
		Category{ID: "sync", Label: map[string]string{"en": "Sync"}, Description: map[string]string{"en": "Each sync run and its counts", "de": "Jeder Abgleich mit Zahlen"}})
	st := d.Status()
	if st.Categories[0].Description != nil || st.Categories[1].Description["en"] != "Timings of the App's own jobs" || st.Categories[2].Description["de"] != "Jeder Abgleich mit Zahlen" {
		t.Fatalf("%+v", st.Categories)
	}
	raw, _ := json.Marshal(st.Categories[0])
	if strings.Contains(string(raw), "description") {
		t.Fatalf("%s", raw)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a description over 160 bytes was accepted")
		}
	}()
	Declare(Category{ID: "long", Label: map[string]string{"en": "Long"}, Description: map[string]string{"en": strings.Repeat("x", 161)}})
}

func TestErrorLogSkipsOrdinaryConnectionEnds(t *testing.T) {
	for _, msg := range []string{
		"http: TLS handshake error from 192.0.2.1:50000: EOF",
		"http: TLS handshake error from 192.0.2.1:50000: read tcp 192.0.2.2:443->192.0.2.1:50000: read: connection reset by peer",
		"http: TLS handshake error from 192.0.2.1:50000: remote error: tls: unknown certificate",
		"http: TLS handshake error from 192.0.2.1:50000: client sent an HTTP request to an HTTPS server",
		"http: TLS handshake error from 192.0.2.1:50000: tls: first record does not look like a TLS handshake",
		"http: URL query contains semicolon, which is no longer a supported separator; parts of the query may be stripped when parsed; see golang.org/issue/25192",
	} {
		if !ordinaryEnd([]byte(msg)) {
			t.Errorf("a line for %q", msg)
		}
	}
	for _, msg := range []string{
		"http: TLS handshake error from 192.0.2.1:50000: tls: no certificates configured",
		"http: Accept error: accept tcp [::]:443: accept4: too many open files; retrying in 5ms",
		"http: panic serving 192.0.2.1:50000: EOF",
		"httputil: ReverseProxy read error during body copy: unexpected EOF",
	} {
		if ordinaryEnd([]byte(msg)) {
			t.Errorf("no line for %q", msg)
		}
	}
}
