package delegate

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/synopackageland/syno-pkg-land-sdk/background"
)

// An idle pass lets the worker wait for a spool change or the next schedule;
// a pass that ran a job looks again at once; a failed pass retries after the
// former 500 ms loop interval.
func TestWorkerPassWaitsOnlyWhenIdle(t *testing.T) {
	ctx := context.Background()
	s := service(t, nil)
	if wait, ran := s.runPass(ctx); ran || wait != background.NoScheduleDue {
		t.Fatalf("idle pass: wait %s ran %v", wait, ran)
	}
	if _, _, err := s.Store.Submit(ctx, background.SubmitRequest{Key: "job", Name: "job", Data: []byte("input"), Submitter: background.Submitter{User: "alice", UID: "1205"}}); err != nil {
		t.Fatal(err)
	}
	if _, ran := s.runPass(ctx); !ran {
		t.Fatal("queued job not run")
	}
	if wait, ran := s.runPass(ctx); ran || wait != background.NoScheduleDue {
		t.Fatalf("pass after the job: wait %s ran %v", wait, ran)
	}
	broken := filepath.Join(t.TempDir(), "spool")
	if err := os.WriteFile(broken, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Store = background.NewStore(broken)
	if wait, _ := s.runPass(ctx); wait != workerPoll {
		t.Fatalf("failed pass waits %s, want %s", wait, workerPoll)
	}
}
