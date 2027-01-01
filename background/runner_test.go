package background

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
	"github.com/synopackageland/syno-pkg-land-sdk/serverlog"
)

func fastRunner(s *Store, work Work) *Runner {
	return &Runner{Store: s, Work: work, Timeout: 2 * time.Second, Poll: 5 * time.Millisecond, CancelPoll: 5 * time.Millisecond,
		Beat: 10 * time.Millisecond, Info: WorkerInfo{PID: os.Getpid(), UID: os.Getuid(), Username: "pkg"}}
}

func start(t *testing.T, r *Runner) (stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	return func() error { cancel(); return <-done }
}

func waitState(t *testing.T, s *Store, id string, want State) Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		job, err := s.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if job.State == want {
			return job
		}
		time.Sleep(5 * time.Millisecond)
	}
	job, _ := s.Get(context.Background(), id)
	t.Fatalf("job %s never reached %s: %+v", id, want, job)
	return job
}

func TestSHA256V1WorkHashesInput(t *testing.T) {
	res, err := HashInput(context.Background(), strings.NewReader("abc"))
	if err != nil || res.Bytes != 3 || res.SHA256 != digest([]byte("abc")) {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestSHA256V1WorkStopsWhenContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := HashInput(ctx, strings.NewReader(strings.Repeat("x", 1<<20))); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
}

func TestRefuseRoot(t *testing.T) {
	if RefuseRoot(0) == nil || RefuseRoot(1000) != nil {
		t.Fatal("the worker must refuse to run as root")
	}
}

func TestRunnerProcessesQueuedJobEndToEnd(t *testing.T) {
	s, _ := newStore(t)
	job := submit(t, s, "k", []byte("hello"))
	stop := start(t, fastRunner(s, SHA256V1))
	done := waitState(t, s, job.ID, StateSucceeded)
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	if done.Result == nil || done.Result.SHA256 != digest([]byte("hello")) || done.Result.Bytes != 5 {
		t.Fatalf("%+v", done)
	}
	st, _ := s.Status(context.Background())
	if st.Worker != nil {
		t.Fatalf("a stopped worker must invalidate its observation: %+v", st.Worker)
	}
}

func TestRunnerFailsJobWhoseInputChanged(t *testing.T) {
	s, dir := newStore(t)
	job := submit(t, s, "k", []byte("hello"))
	if err := os.WriteFile(dir+"/inputs/"+job.ID, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	stop := start(t, fastRunner(s, SHA256V1))
	got := waitState(t, s, job.ID, StateFailed)
	_ = stop()
	if got.ErrorCode != "input-changed" {
		t.Fatalf("%+v", got)
	}
}

func TestRunnerTimesOutLongJob(t *testing.T) {
	s, _ := newStore(t)
	job := submit(t, s, "k", []byte("x"))
	r := fastRunner(s, func(ctx context.Context, _ *Task) (Result, error) { <-ctx.Done(); return Result{}, ctx.Err() })
	r.Timeout = 50 * time.Millisecond
	stop := start(t, r)
	got := waitState(t, s, job.ID, StateFailed)
	_ = stop()
	if got.ErrorCode != "timeout" {
		t.Fatalf("%+v", got)
	}
}

func TestRunnerHonorsCancelOfRunningJob(t *testing.T) {
	s, _ := newStore(t)
	job := submit(t, s, "k", []byte("x"))
	var started atomic.Bool
	r := fastRunner(s, func(ctx context.Context, _ *Task) (Result, error) {
		started.Store(true)
		<-ctx.Done()
		return Result{}, ctx.Err()
	})
	stop := start(t, r)
	for !started.Load() {
		time.Sleep(time.Millisecond)
	}
	if _, err := s.Cancel(context.Background(), job.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, job.ID, StateCanceled)
	_ = stop()
}

func TestRunnerRecoversStaleRunningJobOnStart(t *testing.T) {
	s, _ := newStore(t)
	job := submit(t, s, "k", []byte("x"))
	if _, err := s.Claim(context.Background()); err != nil {
		t.Fatal(err)
	}
	stop := start(t, fastRunner(s, SHA256V1))
	waitState(t, s, job.ID, StateInterrupted)
	_ = stop()
}

func TestRunnerRunsJobsOneAfterAnother(t *testing.T) {
	s, _ := newStore(t)
	var running, peak atomic.Int32
	r := fastRunner(s, func(ctx context.Context, task *Task) (Result, error) {
		n := running.Add(1)
		defer running.Add(-1)
		if n > peak.Load() {
			peak.Store(n)
		}
		time.Sleep(10 * time.Millisecond)
		return SHA256V1(ctx, task)
	})
	var ids []string
	for _, k := range []string{"ka", "kb", "kc"} {
		job, _, err := s.Submit(context.Background(), SubmitRequest{Key: k, Name: "a.txt", Data: []byte(k), Submitter: Submitter{User: k, UID: "1025"}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, job.ID)
	}
	stop := start(t, r)
	for _, id := range ids {
		waitState(t, s, id, StateSucceeded)
	}
	_ = stop()
	if peak.Load() != 1 {
		t.Fatalf("at most one job may run at a time, saw %d", peak.Load())
	}
}

func TestNewRunnerUsesProductLimitsAndTheFixedWorker(t *testing.T) {
	r := NewRunner(t.TempDir(), WorkerInfo{UID: 5})
	if r.Timeout != JobTimeout || r.Work == nil || r.Info.UID != 5 || r.Poll <= 0 || r.CancelPoll <= 0 || r.Beat <= 0 {
		t.Fatalf("%+v", r)
	}
	res, err := r.Work(context.Background(), &Task{Input: strings.NewReader("abc")})
	if err != nil || res.SHA256 != digest([]byte("abc")) {
		t.Fatalf("the production worker must be sha256-v1: %+v %v", res, err)
	}
}

func TestSlowJobKeepsProgressAfterSubmittingRequestEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := newStore(t)
		request, disconnect := context.WithCancel(context.Background())
		job, _, err := s.Submit(request, SubmitRequest{
			Key: "slow", Name: "NAS operation", Data: []byte("input"), Submitter: Submitter{User: "alice", UID: "1025"},
		})
		if err != nil {
			t.Fatal(err)
		}
		disconnect()
		claimed, err := s.Claim(context.Background())
		if err != nil || claimed == nil {
			t.Fatalf("claim: %v %v", claimed, err)
		}
		r := NewRunner(s.dir, WorkerInfo{UID: 5})
		if r.Timeout != 5*time.Minute {
			t.Fatalf("job budget %v, want 5m", r.Timeout)
		}
		r.Timeout = 30 * time.Minute // Explicit trusted allowance for this six-minute job.
		r.Work = func(ctx context.Context, task *Task) (Result, error) {
			task.Report(Progress{Phase: "contacting-nas"})
			select {
			case <-time.After(6 * time.Minute):
				return Result{JSON: []byte(`{"joined":true}`)}, nil
			case <-ctx.Done():
				return Result{}, ctx.Err()
			}
		}
		done := make(chan struct{})
		go func() { r.Process(context.Background(), claimed); close(done) }()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		pending, err := s.Get(context.Background(), job.ID)
		if err != nil || pending.State != StateRunning || pending.ErrorCode != "" || pending.Progress == nil || pending.Progress.Phase != "contacting-nas" {
			t.Fatalf("slow job must remain running with progress: %+v %v", pending, err)
		}
		<-done
		completed, err := s.Get(context.Background(), job.ID)
		if err != nil || completed.State != StateSucceeded || completed.Result == nil || string(completed.Result.JSON) != `{"joined":true}` {
			t.Fatalf("completed: %+v %v", completed, err)
		}
	})
}

// Unlimited local maintenance can outlive any request while retaining the same
// journal, progress and explicit cancel protocol. The ordinary default is tested
// by TestRunnerTimesOutLongJob.
func TestRunnerNoTimeoutStillHonorsCancel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := newStore(t)
		job := submit(t, s, "unlimited", []byte("input"))
		claimed, err := s.Claim(context.Background())
		if err != nil || claimed == nil {
			t.Fatal(claimed, err)
		}
		r := NewRunner(s.dir, WorkerInfo{UID: 5})
		r.NoTimeout = true
		r.CancelPoll = time.Hour // Keep the virtual-day assertion to 24 journal polls
		started := make(chan struct{})
		r.Work = func(ctx context.Context, task *Task) (Result, error) {
			task.Report(Progress{Phase: "maintenance"})
			close(started)
			<-ctx.Done()
			return Result{}, ctx.Err()
		}
		done := make(chan struct{})
		go func() { r.Process(context.Background(), claimed); close(done) }()
		<-started
		time.Sleep(24 * time.Hour)
		synctest.Wait()
		pending, err := s.Get(context.Background(), job.ID)
		if err != nil || pending.State != StateRunning || pending.Progress == nil {
			t.Fatal(pending, err)
		}
		if _, err = s.Cancel(context.Background(), job.ID); err != nil {
			t.Fatal(err)
		}
		<-done
		ended, err := s.Get(context.Background(), job.ID)
		if err != nil || ended.State != StateCanceled {
			t.Fatal(ended, err)
		}
	})
}

func TestRunnerNoTimeoutPauseStopAndRecovery(t *testing.T) {
	for _, reason := range []string{PauseUser, PauseStopped} {
		t.Run(string(reason), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, dir := newStore(t)
				job := submit(t, s, "unlimited", []byte("input"))
				claimed, err := s.Claim(context.Background())
				if err != nil || claimed == nil {
					t.Fatal(claimed, err)
				}
				r := NewRunner(dir, WorkerInfo{UID: 5})
				r.NoTimeout, r.CancelPoll = true, time.Hour
				started := make(chan struct{})
				r.Work = func(ctx context.Context, task *Task) (Result, error) {
					if err := task.Checkpoint("durable-step"); err != nil {
						t.Error(err)
					}
					task.Report(Progress{Phase: "maintenance"})
					close(started)
					<-ctx.Done()
					return Result{}, ctx.Err()
				}
				ctx, stop := context.WithCancel(context.Background())
				defer stop()
				done := make(chan struct{})
				go func() { r.Process(ctx, claimed); close(done) }()
				<-started
				time.Sleep(24 * time.Hour)
				synctest.Wait()
				if reason == PauseUser {
					if _, err := s.PauseFor(context.Background(), job.ID, Access{Admin: true}); err != nil {
						t.Fatal(err)
					}
				} else {
					stop()
				}
				<-done
				fresh := NewStore(dir)
				got, err := fresh.Get(context.Background(), job.ID)
				if err != nil || got.State != StatePaused || got.PauseReason != reason || got.Checkpoint != "durable-step" || got.Progress == nil {
					t.Fatalf("paused journal: %+v %v", got, err)
				}
				if err := fresh.Recover(context.Background()); err != nil {
					t.Fatal(err)
				}
				got, err = fresh.Get(context.Background(), job.ID)
				want := StatePaused
				if reason == PauseStopped {
					want = StateQueued
				}
				if err != nil || got.State != want || got.Checkpoint != "durable-step" {
					t.Fatalf("recovery: %+v %v", got, err)
				}
			})
		})
	}
}

func TestRunnerNoTimeoutCrashDoesNotReplay(t *testing.T) {
	s, dir := newStore(t)
	job := submit(t, s, "unlimited", []byte("input"))
	if _, err := s.Claim(context.Background()); err != nil {
		t.Fatal(err)
	}
	// NoTimeout is runner configuration; it creates no lease or replay permission
	// in the journal. A replacement store cannot take over a running operation.
	fresh := NewStore(dir)
	if err := fresh.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := fresh.Get(context.Background(), job.ID)
	if err != nil || got.State != StateInterrupted || got.ErrorCode != "worker-stopped" {
		t.Fatalf("%+v %v", got, err)
	}
	if next, err := fresh.Claim(context.Background()); err != nil || next != nil {
		t.Fatalf("replayed: %+v %v", next, err)
	}
}

func TestRunnerFailureLogsRegisteredJobKindAndSkipsExpectedErrors(t *testing.T) {
	serverlog.Flush()
	var buf bytes.Buffer
	serverlog.SetOutput(&buf)
	t.Cleanup(func() { serverlog.Flush(); serverlog.SetOutput(nil) })
	s, _ := newStore(t)
	ctx := context.Background()
	cause := errors.New("fault")
	r := fastRunner(s, func(_ context.Context, task *Task) (Result, error) {
		if task.Job.Kind == "refusal" {
			return Result{}, api.Expected(cause)
		}
		return Result{}, cause
	})
	var refs []string
	for i, kind := range []string{"index", "export", "index", "refusal"} {
		job, _, err := s.Submit(ctx, SubmitRequest{
			Key: fmt.Sprint(i), Kind: kind, Name: "private-file.txt", Data: []byte("input"), Submitter: admin,
		})
		if err != nil {
			t.Fatal(err)
		}
		claimed, err := s.Claim(ctx)
		if err != nil || claimed == nil || claimed.ID != job.ID || claimed.Kind != kind {
			t.Fatalf("claimed %+v, err %v", claimed, err)
		}
		r.Process(ctx, claimed)
		result, err := s.Get(ctx, job.ID)
		if err != nil || result.State != StateFailed {
			t.Fatalf("result %+v, err %v", result, err)
		}
		refs = append(refs, result.ErrorRef)
	}
	serverlog.Flush()
	got := buf.String()
	if refs[0] == "" || refs[1] == "" || refs[0] != refs[2] || refs[0] == refs[1] || refs[3] != "" ||
		strings.Count(got, " ERROR job ") != 3 || strings.Count(got, "op=bg.job.index ") != 2 ||
		!strings.Contains(got, "op=bg.job.export ref="+refs[1]) || !strings.Contains(got, " n=1") ||
		strings.Contains(got, "sha256-v1") || strings.Contains(got, "private-file.txt") {
		t.Fatalf("refs %q, log %q", refs, got)
	}
}
