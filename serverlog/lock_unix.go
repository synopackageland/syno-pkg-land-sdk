//go:build unix

package serverlog

import (
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// lockDir holds an exclusive lock on <dir>/detail.lock, so one process at a
// time changes the state file and only it writes the line that says so.
func lockDir(dir string) func() {
	if dir == "" {
		return func() {}
	}
	f, err := os.OpenFile(filepath.Join(dir, "detail.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX) != nil {
		f.Close()
		return func() {}
	}
	return func() { f.Close() }
}

// noFollow opens without following a link and without waiting on a FIFO.
const noFollow = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// tryLock takes an exclusive lock on f, trying for at most wait.
func tryLock(f *os.File, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
	return true
}
