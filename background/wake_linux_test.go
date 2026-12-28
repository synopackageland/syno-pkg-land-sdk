package background

import (
	"context"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// timerRequest is one after() call of the Wake under test.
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

func (f fakeTimers) next(t *testing.T) timerRequest {
	t.Helper()
	select {
	case r := <-f:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("worker started no timer")
		return timerRequest{}
	}
}

// lateClock moves an hour per reading, so the burst limit never waits.
func lateClock() func() time.Time {
	var now atomic.Int64
	now.Store(time.Unix(1000, 0).UnixNano())
	return func() time.Time { return time.Unix(0, now.Add(int64(time.Hour))) }
}

// idleRunner runs r with an hour-long poll: a job that starts within the
// test's bound was woken by the watch, never by a poll.
func idleRunner(t *testing.T, s *Store, open func(dir string) spoolWatcher) (*Runner, fakeTimers) {
	t.Helper()
	timers := make(fakeTimers, 16)
	r := fastRunner(s, SHA256V1)
	r.Poll = time.Hour
	r.wake = func() *Wake { return newWake(r.Poll, lateClock(), timers.after, open(s.dir)) }
	return r, timers
}

func queued(t *testing.T, s *Store, id string) {
	t.Helper()
	time.Sleep(50 * time.Millisecond)
	if job, err := s.Get(context.Background(), id); err != nil || job.State != StateQueued {
		t.Fatalf("job ran without a wake: %+v %v", job, err)
	}
}

// The spool does not exist yet when the worker starts (it is watched through
// its parent); a job submitted while the worker waits starts at once.
func TestRunnerStartsJobSubmittedWhileIdle(t *testing.T) {
	s, _ := newStore(t)
	r, timers := idleRunner(t, s, openSpoolWatcher)
	stop := start(t, r)
	defer stop()
	if got := timers.next(t).d; got != wakeSafetyPolls*time.Hour {
		t.Fatalf("idle worker waits %s, want the safety poll", got)
	}
	job := submit(t, s, "new", []byte("input"))
	waitState(t, s, job.ID, StateSucceeded)
}

// A change made after the watch is armed but before Wait (while the worker
// reads the spool) returns from Wait at once.
func TestWakeReturnsForChangeMadeBeforeWait(t *testing.T) {
	s, _ := newStore(t)
	submit(t, s, "first", []byte("a"))
	never := func(time.Duration) <-chan time.Time { return nil }
	w := newWake(time.Hour, lateClock(), never, openSpoolWatcher(s.dir))
	defer w.Close()
	if !w.armed {
		t.Fatal("inotify unavailable on the test host")
	}
	submit(t, s, "gap", []byte("b"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	w.Wait(ctx, time.Hour)
	if ctx.Err() != nil {
		t.Fatal("change made before Wait was lost")
	}
}

// An idle worker waits exactly until the next schedule falls due and admits
// it then: no later than the due time, no earlier poll needed.
func TestRunnerWakesWhenScheduleFallsDue(t *testing.T) {
	s, now, _, sc := scheduledStore(t)
	var clock atomic.Int64
	clock.Store(now.UnixNano())
	s.now = func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	r, timers := idleRunner(t, s, openSpoolWatcher)
	stop := start(t, r)
	defer stop()
	due := timers.next(t)
	if due.d != time.Hour {
		t.Fatalf("idle worker waits %s, want the schedule's hour", due.d)
	}
	clock.Store(sc.NextAt.UnixNano())
	due.ch <- time.Now()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		jobs, _ := s.List(context.Background())
		for _, job := range jobs {
			if job.ScheduleID == sc.ID && job.State == StateSucceeded {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("due schedule was not admitted and run")
}

// A job left running by a crashed worker is interrupted on start, and a
// queued job behind it runs without waiting for a poll.
func TestRunnerRecoversCrashAndRunsQueuedJob(t *testing.T) {
	s, _ := newStore(t)
	lost := submit(t, s, "lost", []byte("a"))
	if job, err := s.Claim(context.Background()); err != nil || job == nil || job.ID != lost.ID {
		t.Fatalf("claim %+v %v", job, err)
	}
	next := submit(t, s, "next", []byte("b"))
	r, _ := idleRunner(t, s, openSpoolWatcher)
	stop := start(t, r)
	defer stop()
	waitState(t, s, next.ID, StateSucceeded)
	if job, err := s.Get(context.Background(), lost.ID); err != nil || job.State != StateInterrupted {
		t.Fatalf("crashed job %+v %v", job, err)
	}
}

// Without a watch the worker polls at its poll interval, as before.
func TestRunnerFallsBackToPolling(t *testing.T) {
	for name, open := range map[string]func(string) spoolWatcher{
		"no inotify instance": func(dir string) spoolWatcher {
			return openInotifySpool(dir, func(int) (int, error) { return -1, syscall.EMFILE }, unix.InotifyAddWatch)
		},
		"watch limit reached": func(dir string) spoolWatcher {
			return openInotifySpool(dir, unix.InotifyInit1, func(int, string, uint32) (int, error) { return -1, syscall.ENOSPC })
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, _ := newStore(t)
			r, timers := idleRunner(t, s, open)
			stop := start(t, r)
			defer stop()
			poll := timers.next(t)
			if poll.d != time.Hour {
				t.Fatalf("fallback waits %s, want the poll interval", poll.d)
			}
			job := submit(t, s, "polled", []byte("c"))
			queued(t, s, job.ID)
			poll.ch <- time.Now()
			waitState(t, s, job.ID, StateSucceeded)
		})
	}
}

// After a failed read or a due schedule that a tick could not admit, the
// worker retries after the poll interval; otherwise it waits for the due time.
func TestIdleWaitRetriesAtPollInterval(t *testing.T) {
	poll := 500 * time.Millisecond
	for _, c := range []struct {
		due  time.Duration
		ok   bool
		want time.Duration
	}{{time.Hour, false, poll}, {0, true, poll}, {time.Hour, true, time.Hour}, {NoScheduleDue, true, NoScheduleDue}} {
		if got := idleWait(c.due, poll, c.ok); got != c.want {
			t.Fatalf("idleWait(%s, %v) = %s, want %s", c.due, c.ok, got, c.want)
		}
	}
}

// Event bursts wake at once up to wakeBurst times, then at most once per poll
// interval: never later than the former poll.
func TestWakeBurstLimit(t *testing.T) {
	timers := make(fakeTimers, 8)
	now := time.Unix(1000, 0)
	w := &Wake{poll: 500 * time.Millisecond, now: func() time.Time { return now }, after: timers.after}
	for i := 0; i < wakeBurst; i++ {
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
	if r.d <= 0 || r.d > w.poll {
		t.Fatalf("throttled wake waits %s, want at most %s", r.d, w.poll)
	}
	r.ch <- now
	<-done
}
