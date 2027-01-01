package serverlog

import (
	"context"
	"time"
)

// Failure is what an SDK handler knows about a request that failed
// unexpectedly, for WriteFailure.
type Failure struct {
	// Op is the App method; "" when the request named none (written "-").
	Op     string
	Code   string
	Cause  string
	Status int
	// Started is true when a transfer failed after its response started, so
	// the browser saw no error and no number.
	Started bool
	// More counts further failed calls of the same batch.
	More int
	// At is file.go:line of the frame that panicked (see AtOf), else "".
	At string
}

func opOrDash(op string) string {
	if op == "" {
		return "-"
	}
	return op
}

// FailureRef returns the number the error response carries. A request that
// has none yet takes the number of the identical failure line folding now,
// so a user's report leads to that line and its count.
func (r *Request) FailureRef(op, code, cause string) Ref {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.ref != "" {
		return r.ref
	}
	if ref, ok := activeRef(foldKey{levelError, "request", opOrDash(op), code, cause}); ok {
		r.ref, r.adopted = ref, true
		return ref
	}
	r.ref = NewRef()
	return r.ref
}

// WriteFailure writes the request's one failure line, or counts it into the
// identical line folding now. A request writes at most one line: a second
// WriteFailure or WriteSlow does nothing.
func (r *Request) WriteFailure(f Failure, t Timing) {
	r.writeFailure(f, t, true)
}

// writeFailure leaves ms out when nothing measured the failure (Failed
// outside a request): ms=0 would read as measured.
func (r *Request) writeFailure(f Failure, t Timing, measured bool) {
	ref := r.FailureRef(f.Op, f.Code, f.Cause)
	if !r.claim() {
		return
	}
	key := foldKey{levelError, "request", opOrDash(f.Op), f.Code, f.Cause}
	now := clock()
	l := newLine(now, levelError, "request")
	l.add("op", opOrDash(f.Op))
	l.add("code", f.Code)
	l.add("ref", ref)
	if measured {
		l.add("ms", ms(t.Duration))
	}
	r.addTiming(l, t)
	if f.Cause != "" {
		l.add("cause", f.Cause)
	}
	if f.Status != 0 {
		l.add("status", f.Status)
	}
	if f.Started {
		l.add("started", true)
	}
	if f.More > 0 {
		l.add("more", f.More)
	}
	if f.At != "" {
		l.add("at", f.At)
	}
	foldOrWrite(key, ref, ref, now, t.Duration, l)
}

// WriteSlow writes the request's slow line (limit is the limit it passed).
// Repeats for the same method fold like failures.
func (r *Request) WriteSlow(op string, limit time.Duration, status int, t Timing) {
	if !r.claim() {
		return
	}
	ref := r.Ref()
	key := foldKey{levelWarn, "request", opOrDash(op), "", ""}
	now := clock()
	l := newLine(now, levelWarn, "request")
	l.add("op", opOrDash(op))
	l.add("ref", ref)
	l.add("ms", ms(t.Duration))
	l.add("slow", ms(limit))
	r.addTiming(l, t)
	if status != 0 {
		l.add("status", status)
	}
	foldOrWrite(key, ref, ref, now, t.Duration, l)
}

func (r *Request) addTiming(l *line, t Timing) {
	if t.Phase != "" {
		l.add("phase", t.Phase)
	}
	if t.Top != "" {
		l.add("top", t.Top+":"+itoa(ms(t.TopDur)))
	}
}

func itoa(n int64) string {
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
		if n == 0 {
			break
		}
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// Failed writes a request failure line outside an SDK request record: in a
// process that answers through its own protocol (the bridge runtime, an
// administrator invocation) or for a writer outside every SDK handler. op is
// the method ("" written as "-"), code the error code, cause a token. It
// uses the number of ctx (RefOf) or makes one, folds like request failures,
// and returns the number for the error the caller answers with.
func Failed(ctx context.Context, op, code, cause string) Ref {
	return failed(ctx, Failure{Op: op, Code: code, Cause: cause})
}

// FailedWith is Failed with the cause (CauseOf) and panic location (AtOf) of
// err.
func FailedWith(ctx context.Context, op, code string, err error) Ref {
	return failed(ctx, Failure{Op: op, Code: code, Cause: CauseOf(err), At: AtOf(err)})
}

func failed(ctx context.Context, f Failure) Ref {
	if r := RequestOf(ctx); r != nil {
		r.WriteFailure(f, r.Finish(clock()))
		return r.Ref()
	}
	r := &Request{start: clock()}
	if ref := RefOf(ctx); ref != "" {
		r.ref = ref
	}
	r.writeFailure(f, Timing{}, false)
	return r.Ref()
}
