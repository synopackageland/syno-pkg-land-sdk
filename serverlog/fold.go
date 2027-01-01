package serverlog

import "time"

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
}

// folder keeps at most FoldKeys open faults. The caller holds outMu.
type folder struct {
	open_   map[foldKey]*fold
	pending [][]byte
}

func newFolder() *folder { return &folder{open_: map[foldKey]*fold{}} }

// hit counts an occurrence of key when its first line is still within the
// window and returns that line's number.
func (f *folder) hit(key foldKey, ref Ref, now time.Time) (Ref, bool) {
	e := f.open_[key]
	if e == nil || now.Sub(e.first) >= FoldWindow {
		return "", false
	}
	e.n++
	if ref != "" && ref != e.ref {
		if len(e.refs) < MaxFoldRefs {
			e.refs = append(e.refs, ref)
		} else {
			e.more++
		}
	}
	return e.ref, true
}

// active returns the number of key's open line, if it is within the window.
func (f *folder) active(key foldKey, now time.Time) (Ref, bool) {
	e := f.open_[key]
	if e == nil || now.Sub(e.first) >= FoldWindow {
		return "", false
	}
	return e.ref, true
}

// open starts folding key under the line just written.
func (f *folder) open(key foldKey, ref Ref, _ *line, now time.Time) {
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
	f.open_[key] = &fold{key: key, ref: ref, first: now}
}

func (f *folder) close(e *fold) {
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
		if now.Sub(e.first) >= FoldWindow {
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
