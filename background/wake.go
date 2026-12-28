package background

import (
	"context"
	"time"
)

const (
	// wakeSafetyPolls is the safety poll under a working watch, counted in poll
	// intervals: 60 x 500 ms = 30 s. It catches a watch lost without an event.
	wakeSafetyPolls = 60
	// wakeBurst bounds wakes from a burst of spool changes: four at once, then
	// one per poll interval, the rate of the former polling.
	wakeBurst = 4
)

// Wake tells an idle worker when to look at the spool again: when the spool
// directory changes (inotify on Linux), when the caller's next due time
// passes, or at a safety poll. Every spool commit (journal, bindings) is a
// rename into the spool directory, so a change from any process is an event.
// Where no watch can be set up, it polls at the poll interval as before.
type Wake struct {
	poll  time.Duration
	now   func() time.Time
	after func(time.Duration) <-chan time.Time
	w     spoolWatcher
	armed bool
	due   time.Time
}

// spoolWatcher is the platform watch of one directory.
type spoolWatcher interface {
	events() <-chan struct{}
	ended() <-chan struct{}
	// arm (re)adds the watch on the directory, or on its nearest existing
	// ancestor while it does not exist; false means poll this time.
	arm() bool
	close()
}

// NewWake watches the spool. Call it before the first read of the spool, so a
// change made between that read and Wait is an event. poll is the former poll
// interval: it is the fallback and the retry interval.
func (s *Store) NewWake(poll time.Duration) *Wake {
	return newWake(poll, time.Now, time.After, openSpoolWatcher(s.dir))
}

func newWake(poll time.Duration, now func() time.Time, after func(time.Duration) <-chan time.Time, w spoolWatcher) *Wake {
	k := &Wake{poll: max(poll, time.Millisecond), now: now, after: after, w: w}
	if w != nil {
		k.armed = w.arm()
	}
	return k
}

// Wait returns after at most d, earlier on a spool change, and after at most
// the poll interval when the spool cannot be watched. d is capped at the
// safety poll. A change made while the caller worked returns at once.
func (k *Wake) Wait(ctx context.Context, d time.Duration) {
	if !k.armed {
		d = min(d, k.poll)
	}
	d = min(d, k.poll*wakeSafetyPolls)
	if k.w == nil {
		k.sleep(ctx, d)
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-k.w.ended():
		// The descriptor failed: poll from now on.
		k.Close()
		return
	case <-k.w.events():
		k.throttle(ctx)
	case <-k.after(max(d, 0)):
	}
	select {
	case <-k.w.events():
	default:
	}
	k.armed = k.w.arm()
}

func (k *Wake) sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-k.after(max(d, 0)):
	}
}

// throttle allows wakeBurst event wakes at once, then one per poll interval
// (a generic cell rate limit): never later than the former poll.
func (k *Wake) throttle(ctx context.Context) {
	now := k.now()
	if k.due.Before(now) {
		k.due = now
	}
	if early := k.due.Sub(now) - (wakeBurst-1)*k.poll; early > 0 {
		k.sleep(ctx, early)
	}
	k.due = k.due.Add(k.poll)
}

// Close ends the watch; Wait then polls.
func (k *Wake) Close() {
	if k.w != nil {
		k.w.close()
		k.w, k.armed = nil, false
	}
}
