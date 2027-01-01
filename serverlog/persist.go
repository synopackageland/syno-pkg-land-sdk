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
	"time"
)

// MaxLogFile is the size at which <dir>/server.log moves to server.log.1
// (one old file).
const MaxLogFile = 1 << 20

const (
	logFileName = "server.log"
	foldsFile   = "folds.json"
	// foldLockWait bounds the wait for the fold file; after it the line is
	// written without folding.
	foldLockWait = 200 * time.Millisecond
)

var persistDir string // under outMu; set by Persist

// Persist sends the lines of this process to <dir>/server.log instead of
// log.Writer() and folds repeats across processes through <dir>/folds.json.
// A process that no supervisor captures (a CGI, whose stderr DSM does not
// keep) calls it once at the start, with the directory it passes to
// Details.Open. Nothing is created until a line is written; when the
// directory cannot be written, lines go to log.Writer(). Flush leaves the
// shared folds to the next process.
func Persist(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("serverlog: Persist needs an absolute directory")
	}
	outMu.Lock()
	persistDir = dir
	outMu.Unlock()
	return nil
}

// logFile appends to <dir>/server.log: private, regular, never through a
// link, one write per line.
type logFile string

func (dir logFile) Write(p []byte) (int, error) {
	path := filepath.Join(string(dir), logFileName)
	for try := 0; try < 2; try++ {
		f, err := openPrivate(path, os.O_WRONLY|os.O_APPEND)
		if err != nil {
			break
		}
		info, err := f.Stat()
		if err == nil && info.Size() > 0 && info.Size()+int64(len(p)) > MaxLogFile && try == 0 {
			f.Close()
			// Another process may have rotated it since.
			if now, err := os.Lstat(path); err == nil && os.SameFile(now, info) {
				_ = os.Rename(path, path+".1")
			}
			continue
		}
		defer f.Close()
		return f.Write(p)
	}
	return log.Writer().Write(p)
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
// fold file's lock and writes the lines to w. Without the lock within
// foldLockWait, fn runs on empty folds: its line is written, not folded.
// It returns the file as saved and when its first window ends.
func fileFolds(dir string, w io.Writer, fn func(*folder) []byte) (os.FileInfo, time.Time) {
	f := &folder{open_: map[foldKey]*fold{}, file: true}
	file, err := openPrivate(filepath.Join(dir, foldsFile), os.O_RDWR)
	if err == nil && !tryLock(file, foldLockWait) {
		file.Close()
		err = errors.New("serverlog: fold file busy")
	}
	if err != nil {
		writeLines(w, runFolds(f, fn))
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
		f.open_[k] = &fold{key: k, ref: s.Ref, first: first, n: s.N, refs: s.Refs, more: s.More, dur: time.Duration(s.Ms) * time.Millisecond}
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
