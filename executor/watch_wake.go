package main

import (
	"context"
	"time"
)

// lifecycleWake decides when the lifecycle monitor reads the package
// directory and its mailbox again. It never decides what a read means:
// every wake runs the same checks, with the same file validation.
type lifecycleWake interface {
	wait(ctx context.Context)
	close()
}

const (
	// lifecycleSafetyPolls is the safety poll under a working watch, counted in
	// poll intervals: 60 x 500 ms = 30 s. It catches a watch that was lost
	// without an event, for example when an ancestor directory is replaced.
	lifecycleSafetyPolls = 60
	// lifecycleBurst bounds wakes that a burst of directory events causes. The
	// rate stays at one per poll interval, as with polling: an App writing in
	// its own directories cannot make root read more often than before.
	lifecycleBurst = 4
)

// pollWake is the original fixed-interval poll, used where a watch cannot be set up.
type pollWake struct {
	interval time.Duration
	after    func(time.Duration) <-chan time.Time
}

func (p pollWake) wait(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-p.after(p.interval):
	}
}

func (pollWake) close() {}
