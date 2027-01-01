package serverlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// MaxLogFile is the size at which <dir>/server.log moves to server.log.1
// (one old file).
const MaxLogFile = 1 << 20

const (
	logFileName = "server.log"
	foldsFile   = "folds.json"
	// foldLockWait bounds the watcher's or exiting CGI's lock acquisition.
	// Request paths use the in-memory fold cache.
	foldLockWait = 200 * time.Millisecond
)

var persisted *persistentFolds // under outMu; set by Persist

// Persist sends this process's lines to <dir>/server.log instead of
// log.Writer(). It loads cross-process folds in the background. A short CGI
// calls it at startup, then calls Flush after serving its response to publish
// its fold updates and detail usage.
func Persist(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("serverlog: Persist needs an absolute directory")
	}
	p := &persistentFolds{dir: dir, active: newFolder(), pending: make(map[*fold]*fold), ready: make(chan struct{})}
	p.active.file = true
	outMu.Lock()
	persisted = p
	outMu.Unlock()
	go func() {
		p.sync(true)
		close(p.ready)
	}()
	return nil
}

type persistentFolds struct {
	dir      string
	ready    chan struct{}
	syncMu   sync.Mutex      // only the watcher and exit take this lock
	active   *folder         // canonical refs this process knows about, under outMu
	pending  map[*fold]*fold // counts to publish, under outMu
	flushing int             // detached updates, under outMu
}

// record uses only in-memory state. A cache miss or full update buffer writes
// the line with its own number, so every number returned is backed by a line.
func (p *persistentFolds) record(key foldKey, given, ref Ref, now time.Time, dur time.Duration) (Ref, bool) {
	active, hit := p.active.active(key, now)
	e := p.active.open_[key]
	if hit && p.pending[e] != nil {
		add := p.pending[e]
		add.n++
		add.dur = max(add.dur, dur)
		add.addRef(given)
		return active, true
	}
	if len(p.pending)+p.flushing >= FoldKeys {
		return "", false
	}
	if !hit {
		p.active.open(key, ref, now, dur)
		e = p.active.open_[key]
	}
	update := *e
	if hit {
		update.n = 1
		update.dur = dur
		update.addRef(given)
	}
	p.pending[e] = &update
	return active, hit
}

// sync publishes the counts and refreshes the cache. No caller that
// produces a line takes syncMu or touches the fold file.
func (p *persistentFolds) sync(warm bool) {
	p.syncMu.Lock()
	defer p.syncMu.Unlock()
	outMu.Lock()
	if len(p.pending) == 0 && !warm {
		outMu.Unlock()
		return
	}
	batch := p.pending
	p.flushing = len(batch)
	p.pending = make(map[*fold]*fold)
	outMu.Unlock()

	var snapshot *folder
	if len(batch) == 0 {
		if _, err := os.Lstat(filepath.Join(p.dir, foldsFile)); err != nil {
			return
		}
	}
	fileFolds(p.dir, logFile(p.dir), func(f *folder) []byte {
		updates := make([]*fold, 0, len(batch))
		for _, update := range batch {
			updates = append(updates, update)
		}
		sort.Slice(updates, func(i, j int) bool { return updates[i].first.Before(updates[j].first) })
		for _, update := range updates {
			f.merge(update)
		}
		snapshot = newFolder()
		snapshot.file = true
		for k, e := range f.open_ {
			snapshot.open_[k] = &fold{key: k, ref: e.ref, first: e.first}
		}
		return nil
	})
	outMu.Lock()
	defer outMu.Unlock()
	p.flushing = 0
	if snapshot == nil {
		// Keep the updates to retry. Updates for the same ref may have
		// accumulated while the lock was busy.
		for base, update := range batch {
			if newer := p.pending[base]; newer != nil {
				update.add(newer)
			}
			p.pending[base] = update
		}
		return
	}
	// Keep the local entries that produced new work during I/O.
	for base := range p.pending {
		if p.active.open_[base.key] == base {
			if len(snapshot.open_) == FoldKeys && snapshot.open_[base.key] == nil {
				snapshot.open(base.key, base.ref, base.first, 0)
			}
			snapshot.open_[base.key] = base
		}
	}
	p.active = snapshot
}

func (f *folder) merge(update *fold) {
	e := f.open_[update.key]
	switch {
	case e != nil && e.ref == update.ref && e.first.UnixMilli() == update.first.UnixMilli():
		e.add(update)
	case clock().Sub(update.first) >= foldWindow || e != nil && e.first.After(update.first):
		if update.n != 0 {
			f.pending = append(f.pending, f.summary(update))
		}
	default:
		f.open(update.key, update.ref, update.first, 0)
		f.open_[update.key].add(update)
	}
}

func flushPersistedFolds(dir string) {
	outMu.Lock()
	p := persisted
	pending := p != nil && (len(p.pending) != 0 || p.flushing != 0)
	outMu.Unlock()
	if pending && (dir == "" || dir == p.dir) {
		<-p.ready
		p.sync(false)
	}
}

// logFile appends to <dir>/server.log: private, regular, never through a
// link, one write per line.
type logFile string

func (dir logFile) Write(p []byte) (int, error) {
	if n, err := appendLog(string(dir), p); err == nil {
		return n, nil
	}
	return log.Writer().Write(p)
}

// appendLog appends p, whole lines, to <dir>/server.log and moves a full
// file to server.log.1 first. Several processes (and containers) may append
// and rotate at once: each write is one append, and only the file that was
// found full is moved.
func appendLog(dir string, p []byte) (int, error) {
	if err := appendLines(dir, [][]byte{p}); err != nil {
		return 0, err
	}
	return len(p), nil
}

// appendLines is appendLog for several lines: one open, one write per line.
func appendLines(dir string, lines [][]byte) error {
	path := filepath.Join(dir, logFileName)
	size := 0
	for _, l := range lines {
		size += len(l)
	}
	for try := 0; try < 2; try++ {
		f, err := openPrivate(path, os.O_WRONLY|os.O_APPEND)
		if err != nil {
			return err
		}
		info, err := f.Stat()
		if err == nil && info.Size() > 0 && info.Size()+int64(size) > MaxLogFile && try == 0 {
			f.Close()
			// Another process may have rotated it since.
			if now, err := os.Lstat(path); err == nil && os.SameFile(now, info) {
				_ = os.Rename(path, path+".1")
			}
			continue
		}
		defer f.Close()
		for _, l := range lines {
			if _, err := f.Write(l); err != nil {
				return err
			}
		}
		return nil
	}
	return errors.New("serverlog: log file busy")
}

// KeepEnv names the directory whose server.log a container App's service
// also appends to; the SDK's Compose plan sets it (docs/server-log.md).
const KeepEnv = "SYNOPKGLAND_SERVERLOG_KEEP"

// keptDir is $SYNOPKGLAND_SERVERLOG_KEEP when it is absolute, read once.
var keptDir = sync.OnceValue(func() string {
	if d := os.Getenv(KeepEnv); filepath.IsAbs(d) {
		return d
	}
	return ""
})

// keptLog writes to log.Writer() (the container's output) and hands a copy
// to the kept queue, whose goroutine appends it to <dir>/server.log, which
// outlives the container. A failed append loses the line there only.
type keptLog string

func (dir keptLog) Write(p []byte) (int, error) {
	keptPut(string(dir), p)
	return log.Writer().Write(p)
}

// The kept queue. Only its goroutine makes the file's calls, so a disk that
// does not answer holds up neither a request, the output nor the detail
// watcher: past keptBound only the file's copy is dropped, counted once in a
// "WARN log event=dropped" line when the file takes lines again. Flush and
// Stopped wait for it at most keptWait; process exit does not wait.
const (
	keptBound = 1 << 20
	keptChunk = 64 << 10 // at most this much per open, so the size check stays close to 1 MiB
	keptWait  = 2 * time.Second
)

type keptLine struct {
	dir  string
	line []byte
}

var kept struct {
	mu      sync.Mutex
	queue   []keptLine
	size    int // bytes queued or being appended
	dropped int
	dir     string // of the last line, for the dropped note
	busy    bool
	wake    chan struct{}                // nil until the first line
	idle    chan struct{}                // closed when everything is appended; nil while no one waits
	append  func(string, [][]byte) error // tests: a writer that never returns
}

func keptPut(dir string, p []byte) {
	kept.mu.Lock()
	defer kept.mu.Unlock()
	if kept.size+len(p) > keptBound {
		kept.dropped++
		return
	}
	kept.queue = append(kept.queue, keptLine{dir, bytes.Clone(p)})
	kept.size += len(p)
	kept.dir = dir
	if kept.wake == nil {
		kept.wake = make(chan struct{}, 1)
		go keptRun(kept.wake)
	}
	select {
	case kept.wake <- struct{}{}:
	default:
	}
}

func keptRun(wake chan struct{}) {
	for range wake {
		for {
			kept.mu.Lock()
			if len(kept.queue) == 0 && kept.dropped == 0 {
				kept.busy = false
				if kept.idle != nil {
					close(kept.idle)
					kept.idle = nil
				}
				kept.mu.Unlock()
				break
			}
			batch, dropped, dir := kept.queue, kept.dropped, kept.dir
			kept.queue, kept.dropped, kept.busy = nil, 0, true
			write := kept.append
			kept.mu.Unlock()
			if write == nil {
				write = appendLines
			}
			size := 0
			for _, k := range batch {
				size += len(k.line)
			}
			if dropped > 0 {
				l := newLine(clock(), levelWarn, "log")
				l.add("event", "dropped")
				l.add("n", dropped)
				batch = append(batch, keptLine{dir, l.bytes()})
			}
			for i := 0; i < len(batch); {
				j, n := i, 0
				var lines [][]byte
				for ; j < len(batch) && batch[j].dir == batch[i].dir && (j == i || n+len(batch[j].line) <= keptChunk); j++ {
					lines = append(lines, batch[j].line)
					n += len(batch[j].line)
				}
				_ = write(batch[i].dir, lines)
				i = j
			}
			kept.mu.Lock()
			kept.size -= size
			kept.mu.Unlock()
		}
	}
}

// waitKept waits until the kept queue is appended, at most d.
func waitKept(d time.Duration) bool {
	kept.mu.Lock()
	if len(kept.queue) == 0 && kept.dropped == 0 && !kept.busy {
		kept.mu.Unlock()
		return true
	}
	if kept.idle == nil {
		kept.idle = make(chan struct{})
	}
	idle := kept.idle
	kept.mu.Unlock()
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-idle:
		return true
	case <-t.C:
		return false
	}
}

// openPrivate opens or creates a regular file 0600 without following a link.
func openPrivate(path string, flag int) (*os.File, error) {
	flag |= os.O_CREATE | noFollow
	f, err := os.OpenFile(path, flag, 0o600)
	if errors.Is(err, fs.ErrNotExist) && os.MkdirAll(filepath.Dir(path), 0o700) == nil {
		f, err = os.OpenFile(path, flag, 0o600)
	}
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, errors.New("serverlog: not a regular file")
	}
	if info.Mode().Perm() != 0o600 {
		_ = f.Chmod(0o600)
	}
	return f, nil
}

// savedFold is one open fold in <dir>/folds.json.
type savedFold struct {
	K     [5]string `json:"k"` // level, event, op, code, cause
	Ref   Ref       `json:"ref"`
	First int64     `json:"t"` // Unix milliseconds
	N     int       `json:"n,omitempty"`
	Refs  []Ref     `json:"refs,omitempty"`
	More  int       `json:"more,omitempty"`
	Ms    int64     `json:"ms,omitempty"`
}

// fileFolds runs fn (nil: only the due summaries) on dir's folds under the
// fold file's lock and writes the summaries to w. If the lock is busy
// it leaves the file and the caller's updates alone.
// It returns the file as saved and when its first window ends.
func fileFolds(dir string, w io.Writer, fn func(*folder) []byte) (os.FileInfo, time.Time) {
	f := &folder{open_: map[foldKey]*fold{}, file: true}
	file, err := openPrivate(filepath.Join(dir, foldsFile), os.O_RDWR)
	if err == nil && !tryLock(file, foldLockWait) {
		file.Close()
		err = errors.New("serverlog: fold file busy")
	}
	if err != nil {
		return nil, time.Time{}
	}
	defer file.Close()
	raw, _ := io.ReadAll(io.LimitReader(file, 256<<10))
	var saved []savedFold
	_ = json.Unmarshal(raw, &saved)
	for _, s := range saved {
		if len(f.open_) == FoldKeys {
			break
		}
		k := foldKey{s.K[0], s.K[1], s.K[2], s.K[3], s.K[4]}
		first := time.UnixMilli(s.First)
		if now := clock(); first.After(now) {
			first = now.Add(-foldWindow) // the clock was set back: the window is over
		}
		e := &fold{key: k, ref: s.Ref, first: first, n: s.N, more: s.More, dur: time.Duration(s.Ms) * time.Millisecond}
		for _, ref := range s.Refs {
			e.addRef(ref)
		}
		f.open_[k] = e
	}
	writeLines(w, runFolds(f, fn))
	saved = saved[:0]
	var next time.Time
	for _, e := range f.open_ {
		saved = append(saved, savedFold{[5]string{e.key.level, e.key.event, e.key.op, e.key.code, e.key.cause}, e.ref, e.first.UnixMilli(), e.n, e.refs, e.more, e.dur.Milliseconds()})
		if end := e.first.Add(foldWindow); next.IsZero() || end.Before(next) {
			next = end
		}
	}
	sort.Slice(saved, func(i, j int) bool { return saved[i].First < saved[j].First })
	out, _ := json.Marshal(saved)
	if !bytes.Equal(out, raw) && file.Truncate(0) == nil {
		_, _ = file.WriteAt(out, 0)
	}
	info, _ := file.Stat()
	return info, next
}

// watchFolds writes the summaries in dir's fold file whose window ended, to
// <dir>/server.log; a long-running process that opened the directory calls
// it every two seconds. It reads the file only when it changed since sig or
// holds a fold due by due.
func watchFolds(dir string, sig fileSig, due time.Time) (fileSig, time.Time) {
	info, err := os.Lstat(filepath.Join(dir, foldsFile))
	if err != nil || sig.same(info) && (due.IsZero() || clock().Before(due)) {
		return sig, due
	}
	info, due = fileFolds(dir, logFile(dir), nil)
	return fileSig{info}, due
}
