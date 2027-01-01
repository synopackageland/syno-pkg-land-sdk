//go:build unix

package serverlog

import (
	"os"
	"path/filepath"
	"syscall"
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
