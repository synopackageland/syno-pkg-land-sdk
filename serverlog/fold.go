package serverlog

import (
	"io"
	"time"
)

// foldWindow is FoldWindow; tests shorten it.
var foldWindow = FoldWindow

type foldKey struct {
	level, event, op, code, cause string
}

type fold struct {
	key   foldKey
	ref   Ref
	first time.Time
	n     int
	refs  []Ref
	more  int
	dur   time.Duration // the longest duration seen
	timer *time.Timer   // writes the summary when the window ends
}

// folder keeps at most FoldKeys open faults. The caller holds outMu, or
// the fold file's lock for a folder loaded from it (file: no timers; the
// next process or a watcher writes the summary).
type folder struct {
	open_   map[foldKey]*fold
	pending [][]byte
	file    bool
}

func newFolder() *folder { return &folder{open_: map[foldKey]*fold{}} }

// hit counts an occurrence of key when its first line is still within the
// window and returns that line's number.
func (f *folder) hit(key foldKey, ref Ref, now time.Time, dur time.Duration) (Ref, bool) {
	e := f.open_[key]
	if e == nil || now.Sub(e.first) >= foldWindow {
		return "", false
	}
	e.n++
	e.dur = max(e.dur, dur)
	if e.timer == nil && !f.file {
		// A quiet App writes nothing after this; the window's end writes the
		// summary itself.
		e.timer = time.AfterFunc(foldWindow-now.Sub(e.first), func() { f.expire(e) })
	}
	if ref != "" && ref != e.ref {
		if len(e.refs) < MaxFoldRefs {
			e.refs = append(e.refs, ref)
		} else {
			e.more++
		}
	}
	return e.ref, true
}

// foldOrWrite counts key (with the caller's own number given, or "") into
// its open line and returns that line's number, or writes l, whose number is
// ref, and starts folding key under it.
func foldOrWrite(key foldKey, given, ref Ref, now time.Time, dur time.Duration, l *line) (kept Ref, folded bool) {
	foldsDo(func(f *folder) []byte {
		if kept, folded = f.hit(key, given, now, dur); folded {
			return nil
		}
		f.open(key, ref, now, dur)
		return l.bytes()
	})
	return kept, folded
}

// activeRef returns the number of key's open line, if it is within the
// window.
func activeRef(key foldKey) (ref Ref, ok bool) {
	foldsDo(func(f *folder) []byte {
		ref, ok = f.active(key, clock())
		return nil
	})
	return ref, ok
}

// foldsDo runs fn on the folds and writes the summaries that are due, those
// fn closed and fn's line, in that order. With Persist the folds are the
// directory's fold file.
func foldsDo(fn func(f *folder) []byte) {
	outMu.Lock()
	defer outMu.Unlock()
	if persistDir != "" {
		fileFolds(persistDir, writer(), fn)
		return
	}
	writeLines(writer(), runFolds(folds, fn))
}

func runFolds(f *folder, fn func(*folder) []byte) [][]byte {
	lines := f.due(clock())
	if fn == nil {
		return lines
	}
	l := fn(f)
	lines = append(lines, f.take()...)
	if l != nil {
		lines = append(lines, l)
	}
	return lines
}

func writeLines(w io.Writer, lines [][]byte) {
	for _, l := range lines {
		_, _ = w.Write(l)
	}
}

// active returns the number of key's open line, if it is within the window.
func (f *folder) active(key foldKey, now time.Time) (Ref, bool) {
	e := f.open_[key]
	if e == nil || now.Sub(e.first) >= foldWindow {
		return "", false
	}
	return e.ref, true
}

// open starts folding key under the line just written.
func (f *folder) open(key foldKey, ref Ref, now time.Time, dur time.Duration) {
	if old := f.open_[key]; old != nil {
		f.close(old)
	}
	if len(f.open_) >= FoldKeys {
		var oldest *fold
		for _, e := range f.open_ {
			if oldest == nil || e.first.Before(oldest.first) {
				oldest = e
			}
		}
		f.close(oldest)
	}
	f.open_[key] = &fold{key: key, ref: ref, first: now, dur: dur}
}

// expire writes e's summary when its window ended and nothing else did.
func (f *folder) expire(e *fold) {
	outMu.Lock()
	defer outMu.Unlock()
	if f.open_[e.key] != e {
		return
	}
	f.close(e)
	for _, line := range f.take() {
		_, _ = writer().Write(line)
	}
}

func (f *folder) take() [][]byte {
	out := f.pending
	f.pending = nil
	return out
}

func (f *folder) close(e *fold) {
	if e.timer != nil {
		e.timer.Stop()
	}
	delete(f.open_, e.key)
	if e.n > 0 {
		f.pending = append(f.pending, f.summary(e))
	}
}

func (f *folder) summary(e *fold) []byte {
	l := newLine(clock(), e.key.level, e.key.event)
	l.add("op", e.key.op)
	if e.key.code != "" {
		l.add("code", e.key.code)
	}
	l.add("ref", e.ref)
	if e.key.cause != "" {
		l.add("cause", e.key.cause)
	}
	if e.dur > 0 {
		l.add("ms", ms(e.dur))
	}
	l.add("n", e.n)
	if len(e.refs) > 0 {
		b := make([]byte, 0, len(e.refs)*10)
		for i, r := range e.refs {
			if i > 0 {
				b = append(b, ',')
			}
			b = append(b, r...)
		}
		l.add("refs", string(b))
	}
	if e.more > 0 {
		l.add("more", e.more)
	}
	return l.bytes()
}

// due returns the lines to write before the next one: closed folds and
// windows that ended.
func (f *folder) due(now time.Time) [][]byte {
	for _, e := range f.open_ {
		if now.Sub(e.first) >= foldWindow {
			f.close(e)
		}
	}
	out := f.pending
	f.pending = nil
	return out
}

func (f *folder) all() [][]byte {
	for _, e := range f.open_ {
		f.close(e)
	}
	out := f.pending
	f.pending = nil
	return out
}
