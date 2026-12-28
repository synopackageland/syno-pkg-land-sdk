//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// timerRequest is one after() call of the wake under test.
type timerRequest struct {
	d  time.Duration
	ch chan time.Time
}

// fakeTimers hands each after() call to the test, which decides when it fires.
type fakeTimers chan timerRequest

func (f fakeTimers) after(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	f <- timerRequest{d, ch}
	return ch
}

// next returns the next timer the wake started, failing after a bound.
func (f fakeTimers) next(t *testing.T) timerRequest {
	t.Helper()
	select {
	case r := <-f:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("wake started no timer")
		return timerRequest{}
	}
}

// enteredWake reports each time the monitor starts waiting, after its read.
type enteredWake struct {
	lifecycleWake
	entered chan struct{}
}

func (e enteredWake) wait(ctx context.Context) {
	select {
	case e.entered <- struct{}{}:
	default:
	}
	e.lifecycleWake.wait(ctx)
}

// lateClock moves an hour per reading, so the burst limit never waits.
func lateClock() func() time.Time {
	now := time.Unix(1000, 0)
	return func() time.Time { now = now.Add(time.Hour); return now }
}

type watchFixture struct {
	pkg, control string
	monitor      *lifecycleMonitor
	entered      chan struct{}
	result       chan string
	cancel       context.CancelFunc
}

// newWatchFixture starts a monitor whose wake comes from open. The poll
// interval is an hour: a request seen within the test's bound came from a watch.
func newWatchFixture(t *testing.T, mailbox bool, open func(dirs []string, interval time.Duration) lifecycleWake) *watchFixture {
	t.Helper()
	pkg := realTestPath(t, t.TempDir())
	if err := os.WriteFile(filepath.Join(pkg, "INFO"), []byte("package=\"TestApp\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	control := filepath.Join(pkg, "var", "executor", "control")
	if mailbox {
		if err := os.MkdirAll(filepath.Dir(control), 0700); err != nil {
			t.Fatal(err)
		}
	}
	f := &watchFixture{pkg: pkg, control: control, entered: make(chan struct{}, 1), result: make(chan string, 1)}
	f.monitor = newLifecycleMonitor("TestApp", pkg, control, func(string) {})
	f.monitor.wake = func(interval time.Duration) lifecycleWake {
		return enteredWake{open([]string{pkg, filepath.Dir(control)}, interval), f.entered}
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	t.Cleanup(func() { cancel(); <-f.result })
	go func() { f.result <- f.monitor.watch(ctx, time.Hour) }()
	f.waiting(t)
	return f
}

func (f *watchFixture) waiting(t *testing.T) {
	t.Helper()
	select {
	case <-f.entered:
	case got := <-f.result:
		f.result <- got
		t.Fatalf("monitor returned %q before waiting", got)
	case <-time.After(5 * time.Second):
		t.Fatal("monitor never waited")
	}
}

// request writes the mailbox as the lifecycle helper does: a temporary file
// renamed over control.
func (f *watchFixture) request(t *testing.T, action string) {
	t.Helper()
	tmp := filepath.Join(filepath.Dir(f.control), ".control-test")
	if err := os.WriteFile(tmp, []byte(action+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, f.control); err != nil {
		t.Fatal(err)
	}
}

func (f *watchFixture) expect(t *testing.T, want string) {
	t.Helper()
	select {
	case got := <-f.result:
		f.result <- got
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("%s request not noticed", want)
	}
}

func (f *watchFixture) idle(t *testing.T) {
	t.Helper()
	select {
	case got := <-f.result:
		f.result <- got
		t.Fatalf("unexpected action %q", got)
	case <-time.After(50 * time.Millisecond):
	}
}

func realWake(dirs []string, interval time.Duration) lifecycleWake {
	never := func(time.Duration) <-chan time.Time { return nil }
	return openInotifyWake(dirs, interval, lateClock(), never, unix.InotifyInit1, unix.InotifyAddWatch)
}

func TestLifecycleWatchSeesMailboxRequestAtOnce(t *testing.T) {
	probe := realWake([]string{t.TempDir()}, time.Hour)
	if w, ok := probe.(*inotifyWake); !ok || !w.armed {
		t.Fatal("inotify unavailable on the test host")
	}
	probe.close()
	f := newWatchFixture(t, true, realWake)
	f.request(t, "stop")
	f.expect(t, "stop")
}

// The mailbox directory appears after the monitor started, is removed and is
// created again: each step moves the watch.
func TestLifecycleWatchFollowsMailboxDirectoryCreatedLateAndReplaced(t *testing.T) {
	f := newWatchFixture(t, false, realWake)
	dir := filepath.Dir(f.control)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f.waiting(t)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	f.waiting(t)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f.waiting(t)
	f.request(t, "purge")
	f.expect(t, "purge")
}

// A watch lost without an event (here: never placed on the real directories)
// is covered by the safety poll.
func TestLifecycleWatchSafetyPollCatchesLostWatch(t *testing.T) {
	timers := make(fakeTimers, 8)
	elsewhere := t.TempDir()
	lost := func(fd int, _ string, mask uint32) (int, error) { return unix.InotifyAddWatch(fd, elsewhere, mask) }
	f := newWatchFixture(t, true, func(dirs []string, interval time.Duration) lifecycleWake {
		return openInotifyWake(dirs, interval, lateClock(), timers.after, unix.InotifyInit1, lost)
	})
	safety := timers.next(t)
	if safety.d != lifecycleSafetyPolls*time.Hour {
		t.Fatalf("safety poll %s", safety.d)
	}
	f.request(t, "stop")
	f.idle(t)
	safety.ch <- time.Now()
	f.expect(t, "stop")
}

func TestLifecycleWatchFallsBackToPolling(t *testing.T) {
	for name, open := range map[string]func(timers fakeTimers) func([]string, time.Duration) lifecycleWake{
		"no inotify instance": func(timers fakeTimers) func([]string, time.Duration) lifecycleWake {
			return func(dirs []string, interval time.Duration) lifecycleWake {
				refuse := func(int) (int, error) { return -1, syscall.EMFILE }
				return openInotifyWake(dirs, interval, lateClock(), timers.after, refuse, unix.InotifyAddWatch)
			}
		},
		"watch limit reached": func(timers fakeTimers) func([]string, time.Duration) lifecycleWake {
			return func(dirs []string, interval time.Duration) lifecycleWake {
				full := func(int, string, uint32) (int, error) { return -1, syscall.ENOSPC }
				return openInotifyWake(dirs, interval, lateClock(), timers.after, unix.InotifyInit1, full)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			timers := make(fakeTimers, 8)
			f := newWatchFixture(t, true, open(timers))
			poll := timers.next(t)
			if poll.d != time.Hour {
				t.Fatalf("fallback waits %s, want the poll interval", poll.d)
			}
			f.request(t, "stop")
			f.idle(t)
			poll.ch <- time.Now()
			f.expect(t, "stop")
		})
	}
}

// A symlink planted as the mailbox directory is not watched; the monitor
// polls, and its reads keep their own checks.
func TestLifecycleWatchDoesNotFollowFinalSymlink(t *testing.T) {
	dir := realTestPath(t, t.TempDir())
	link := filepath.Join(dir, "executor")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	timers := make(fakeTimers, 8)
	w := openInotifyWake([]string{link}, time.Hour, lateClock(), timers.after, unix.InotifyInit1, unix.InotifyAddWatch)
	defer w.close()
	if w.(*inotifyWake).armed {
		t.Fatal("watched through a symlink")
	}
}

// Event bursts wake at once up to lifecycleBurst times, then once per poll
// interval at most: never later than the original poll would have.
func TestLifecycleWakeBurstLimit(t *testing.T) {
	timers := make(fakeTimers, 8)
	now := time.Unix(1000, 0)
	w := &inotifyWake{interval: 500 * time.Millisecond, now: func() time.Time { return now }, after: timers.after}
	for i := 0; i < lifecycleBurst; i++ {
		w.throttle(context.Background())
	}
	select {
	case r := <-timers:
		t.Fatalf("burst waited %s", r.d)
	default:
	}
	done := make(chan struct{})
	go func() { w.throttle(context.Background()); close(done) }()
	r := timers.next(t)
	if r.d <= 0 || r.d > w.interval {
		t.Fatalf("throttled wake waits %s, want at most %s", r.d, w.interval)
	}
	r.ch <- now
	<-done
}
