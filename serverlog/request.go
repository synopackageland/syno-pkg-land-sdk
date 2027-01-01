package serverlog

import (
	"context"
	"sync"
	"time"
)

// MaxPhases is how many distinct phases one request keeps; later new names
// count toward the last one.
const MaxPhases = 8

// Request is the log state of one request an SDK handler serves (api.Server,
// api.WithServerLog, api.WithObserver or the bridge runtime). Apps do not
// make one; they use Phase, NoSlow and RefOf with the request's context.
type Request struct {
	mu      sync.Mutex
	ref     Ref
	start   time.Time
	phases  [MaxPhases]phaseTime
	nphases int
	current int // index into phases plus one; 0 before the first Phase
	since   time.Time
	noSlow  bool
	adopted bool // ref came from a folded line or a trusted caller
	written bool // the request's one line is out
}

// claim reports whether the request's one line may still be written, and
// takes it.
func (r *Request) claim() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.written {
		return false
	}
	r.written = true
	return true
}

type phaseTime struct {
	name string
	dur  time.Duration
}

type requestKey struct{}

// NewRequest attaches a fresh Request to ctx. start is when the request
// reached the SDK (api.IngressTime).
func NewRequest(ctx context.Context, start time.Time) (context.Context, *Request) {
	r := &Request{}
	return r.Start(ctx, start), r
}

// Start makes the zero Request r the record of a request that reached the
// SDK at start and attaches it to ctx, for a handler that keeps r inside its
// own state.
func (r *Request) Start(ctx context.Context, start time.Time) context.Context {
	r.start = start
	return context.WithValue(ctx, requestKey{}, r)
}

// RequestOf returns the Request behind ctx, or nil.
func RequestOf(ctx context.Context) *Request {
	if ctx == nil {
		return nil
	}
	r, _ := ctx.Value(requestKey{}).(*Request)
	return r
}

// Ref returns the request's error number, making it on the first call.
func (r *Request) Ref() Ref {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ref == "" {
		r.ref = NewRef()
	}
	return r.ref
}

// HasRef reports whether the request's number was made or adopted already.
func (r *Request) HasRef() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ref != ""
}

// Phase says which phase the request behind ctx is in from now on, for
// example "auth", "db", "outbound", "render". The failure or slow line names
// the phase the request was in when it ended and the phase that took the most
// time. Names follow the value format (at most 24 characters); up to
// MaxPhases distinct names are timed. Without an SDK request in ctx it does
// nothing; it never allocates.
func Phase(ctx context.Context, name string) {
	r := RequestOf(ctx)
	if r == nil {
		return
	}
	r.phase(name, time.Now())
}

func (r *Request) phase(name string, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closePhase(now)
	for i := 0; i < r.nphases; i++ {
		if r.phases[i].name == name {
			r.current = i + 1
			return
		}
	}
	if r.nphases < MaxPhases {
		r.phases[r.nphases].name = name
		r.nphases++
		r.current = r.nphases
		return
	}
	r.current = MaxPhases
}

func (r *Request) closePhase(now time.Time) {
	if r.current > 0 && !r.since.IsZero() {
		r.phases[r.current-1].dur += now.Sub(r.since)
	}
	r.since = now
}

// NoSlow marks the request behind ctx as one that is long by design, such as
// a long poll, a stream or a download: it never writes a slow line. Failures
// still do.
func NoSlow(ctx context.Context) {
	if r := RequestOf(ctx); r != nil {
		r.mu.Lock()
		r.noSlow = true
		r.mu.Unlock()
	}
}

// Timing is what a Request measured, for the line an SDK handler writes.
type Timing struct {
	Duration time.Duration
	// Phase is the phase the request was in when it ended; "" without one.
	Phase string
	// Top is the phase with the most time and its time.
	Top    string
	TopDur time.Duration
	NoSlow bool
}

// Finish ends the current phase and returns the timing at now.
func (r *Request) Finish(now time.Time) Timing {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closePhase(now)
	t := Timing{Duration: now.Sub(r.start), NoSlow: r.noSlow}
	if r.current > 0 {
		t.Phase = r.phases[r.current-1].name
	}
	for i := 0; i < r.nphases; i++ {
		if r.phases[i].dur > t.TopDur {
			t.Top, t.TopDur = r.phases[i].name, r.phases[i].dur
		}
	}
	return t
}

// Adopt gives the request ref, the number of a trusted caller or of the
// process whose error it relays, unless it has a number already.
func (r *Request) Adopt(ref Ref) {
	if _, ok := ParseRef(string(ref)); !ok {
		return
	}
	r.mu.Lock()
	if r.ref == "" {
		r.ref, r.adopted = ref, true
	}
	r.mu.Unlock()
}
