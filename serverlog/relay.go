package serverlog

import (
	"bytes"
	"io"
)

// MaxRelayBytes bounds what one Relay keeps; later lines are counted and
// written as one "WARN log event=dropped n=<lines>" line at Close.
const MaxRelayBytes = 256 << 10

// Relay writes the server log lines a child process prints (the bridge
// runtime's App process, whose stderr it reads) to this process's output:
// whole lines only, each in the line format and at most MaxLine bytes, at
// most MaxRelayBytes in all. Everything else goes to Other unchanged (nil:
// dropped), so free text, a stack trace or an error's message never reaches
// the log. Use one Relay per child; it is not safe for concurrent writes.
type Relay struct {
	Other   io.Writer
	buf     []byte
	long    bool // the current line is over MaxLine and goes to Other
	kept    int
	dropped int
}

func (r *Relay) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		chunk := p
		if i >= 0 {
			chunk = p[:i+1]
		}
		p = p[len(chunk):]
		if !r.long && len(r.buf)+len(chunk) > MaxLine {
			r.long = true
			r.other(r.buf)
			r.buf = r.buf[:0]
		}
		if r.long {
			r.other(chunk)
		} else {
			r.buf = append(r.buf, chunk...)
		}
		if i >= 0 {
			if !r.long {
				r.line(r.buf)
			}
			r.buf, r.long = r.buf[:0], false
		}
	}
	return n, nil
}

// Close ends the child's output: a last line without a newline is not a
// whole line and goes to Other; the dropped count is written.
func (r *Relay) Close() error {
	r.other(r.buf)
	r.buf, r.long = nil, false
	if r.dropped > 0 {
		l := newLine(clock(), levelWarn, "log")
		l.add("event", "dropped")
		l.add("n", r.dropped)
		r.dropped = 0
		emit(l)
	}
	return nil
}

func (r *Relay) line(p []byte) {
	if !IsLine(p) {
		r.other(p)
		return
	}
	if r.kept+len(p) > MaxRelayBytes {
		r.dropped++
		return
	}
	r.kept += len(p)
	outMu.Lock()
	w := writer()
	outMu.Unlock()
	writeLines(w, [][]byte{p})
}

func (r *Relay) other(p []byte) {
	if r.Other != nil && len(p) > 0 {
		_, _ = r.Other.Write(p)
	}
}

// IsLine reports whether p is one whole line in the line format (see the
// package documentation), newline included, at most MaxLine bytes.
func IsLine(p []byte) bool {
	if len(p) > MaxLine || len(p) < 2 || p[len(p)-1] != '\n' {
		return false
	}
	fields := bytes.Split(p[:len(p)-1], []byte{' '})
	if len(fields) < 3 || !isTime(fields[0]) || !Token(string(fields[2])) {
		return false
	}
	switch string(fields[1]) {
	case levelError, levelWarn, levelInfo, levelDetail:
	default:
		return false
	}
	for _, f := range fields[3:] {
		k, v, ok := bytes.Cut(f, []byte{'='})
		if !ok || !validKey(string(k)) || !(string(v) == "?" || Token(string(v))) {
			return false
		}
	}
	return true
}

// isTime checks the shape 2027-01-01T09:30:00.123Z.
func isTime(b []byte) bool {
	const shape = "0000-00-00T00:00:00.000Z"
	if len(b) != len(shape) {
		return false
	}
	for i := range b {
		if shape[i] == '0' {
			if b[i] < '0' || b[i] > '9' {
				return false
			}
		} else if b[i] != shape[i] {
			return false
		}
	}
	return true
}
