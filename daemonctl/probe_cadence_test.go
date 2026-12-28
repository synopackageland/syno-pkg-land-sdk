package main

import (
	"testing"
	"time"
)

func TestProbeCadenceSlowWhileHealthyFastAfterFailure(t *testing.T) {
	start := time.Unix(1000, 0)
	lowest := func(time.Duration) time.Duration { return 0 }
	highest := func(n time.Duration) time.Duration { return n - 1 }
	// Before the first healthy answer (startup and recovery): one second.
	if got := probeDelay(start, start, false, highest); got != healthFast {
		t.Fatalf("unhealthy cadence %s", got)
	}
	// Healthy: about five seconds, jittered within +/- healthJitter.
	for _, random := range []func(time.Duration) time.Duration{lowest, highest} {
		got := probeDelay(start, start, true, random)
		if got < healthSteady-healthJitter || got >= healthSteady+healthJitter {
			t.Fatalf("healthy cadence %s", got)
		}
	}
	// The first failure after a healthy period returns to one second at once.
	if got := probeDelay(start, start, false, highest); got != healthFast {
		t.Fatalf("cadence after failure %s", got)
	}
	// The cadence counts from the start of the probe that just ended.
	if got := probeDelay(start, start.Add(300*time.Millisecond), false, highest); got != 700*time.Millisecond {
		t.Fatalf("cadence after a 300 ms probe %s", got)
	}
	if got := probeDelay(start, start.Add(time.Minute), true, highest); got != 0 {
		t.Fatalf("probe that outlasted the cadence waits %s", got)
	}
}

// A healthy App that stops answering is noticed by the next probe: at most
// healthSteady+healthJitter after the last healthy probe started, plus that
// probe's own budget for a hung App (was one second plus the budget).
// Each further probe then runs at the one-second cadence.
func TestProbeCadenceBoundsUnavailableNotice(t *testing.T) {
	start := time.Unix(1000, 0)
	worst := probeDelay(start, start, true, func(n time.Duration) time.Duration { return n - 1 })
	if worst >= healthSteady+healthJitter || healthSteady+healthJitter > 6*time.Second {
		t.Fatalf("healthy App's failure noticed after %s", worst)
	}
	failedAt := start.Add(worst)
	if got := probeDelay(failedAt, failedAt.Add(10*time.Millisecond), false, nil); got > healthFast {
		t.Fatalf("probe after failure waits %s", got)
	}
}
