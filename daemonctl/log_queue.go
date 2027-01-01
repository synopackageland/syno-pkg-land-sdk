package main

import "sync"

// Line classes by priority: a full queue drops detail first, failures last.
const (
	classFailure = iota
	classOrdinary
	classDetail
)

// maxQueuedLines bounds the queue's entries besides its bytes.
const maxQueuedLines = 4096

// lineClass reads the level a server log line carries after its time
// (docs/server-log.md): ERROR and WARN are failures, DETAIL is detail,
// anything else is ordinary output.
func lineClass(line []byte) int {
	for i, c := range line {
		if c != ' ' {
			continue
		}
		rest := line[i+1:]
		switch {
		case hasPrefix(rest, "ERROR "), hasPrefix(rest, "WARN "):
			return classFailure
		case hasPrefix(rest, "DETAIL "):
			return classDetail
		}
		return classOrdinary
	}
	return classOrdinary
}

func hasPrefix(b []byte, p string) bool {
	return len(b) >= len(p) && string(b[:len(p)]) == p
}

// lineQueue is a bounded FIFO of whole lines. When a line does not fit, the
// newest queued lines of a lower priority make room for it; otherwise the
// line itself is dropped. Order stays the order of arrival.
type lineQueue struct {
	mu      sync.Mutex
	ready   *sync.Cond
	entries []queued
	head    int
	bytes   int
	count   int // live entries
	limit   int
	closed  bool
}

type queued struct {
	line  []byte // nil once evicted
	class int
}

func newLineQueue(limit int) *lineQueue {
	q := &lineQueue{limit: limit}
	q.ready = sync.NewCond(&q.mu)
	return q
}

// push queues line and returns the bytes it dropped to stay in bounds.
func (q *lineQueue) push(line []byte, class int) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return len(line)
	}
	dropped := 0
	for q.bytes+len(line) > q.limit || q.count >= maxQueuedLines {
		n := q.evict(class)
		if n < 0 {
			return dropped + len(line)
		}
		dropped += n
	}
	q.entries = append(q.entries, queued{line, class})
	q.bytes += len(line)
	q.count++
	q.ready.Signal()
	return dropped
}

// evict removes the newest queued line whose class is lower in priority than
// class, the lowest class first; -1 when there is none.
func (q *lineQueue) evict(class int) int {
	for victim := classDetail; victim > class; victim-- {
		for i := len(q.entries) - 1; i >= q.head; i-- {
			e := &q.entries[i]
			if e.line != nil && e.class == victim {
				n := len(e.line)
				q.bytes -= n
				q.count--
				e.line = nil
				if i == len(q.entries)-1 {
					q.entries = q.entries[:i]
				}
				return n
			}
		}
	}
	return -1
}

// pop waits for the next line; false once the queue is closed and empty.
func (q *lineQueue) pop() ([]byte, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for {
		for q.head < len(q.entries) {
			e := q.entries[q.head]
			q.entries[q.head] = queued{}
			q.head++
			if q.head == len(q.entries) {
				q.entries, q.head = q.entries[:0], 0
			} else if q.head >= maxQueuedLines && q.head*2 > len(q.entries) {
				// Reclaim the consumed front under steady load.
				n := copy(q.entries, q.entries[q.head:])
				clear(q.entries[n:])
				q.entries, q.head = q.entries[:n], 0
			}
			if e.line != nil {
				q.bytes -= len(e.line)
				q.count--
				return e.line, true
			}
		}
		if q.closed {
			return nil, false
		}
		q.ready.Wait()
	}
}

func (q *lineQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.ready.Broadcast()
	q.mu.Unlock()
}
