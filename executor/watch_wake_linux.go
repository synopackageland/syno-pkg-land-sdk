//go:build linux

package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// Name and metadata changes only: the monitor's own reads (open, access,
// close without write) must not wake it. IN_DONT_FOLLOW keeps a symlink
// planted as the final component from being watched; that case polls.
const lifecycleWatchMask = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MODIFY | unix.IN_CLOSE_WRITE |
	unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_ATTRIB | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF |
	unix.IN_ONLYDIR | unix.IN_DONT_FOLLOW

// inotifyWake wakes the monitor when an entry in a watched directory changes.
// The mailbox is replaced by rename, so the directory is watched, not the file.
// A missing directory is watched through its nearest existing ancestor until
// it appears. Each wake re-adds the watches by path, so a replaced or removed
// directory is followed. If a watch cannot be added, that wait polls at the
// original interval and the next wake tries again.
type inotifyWake struct {
	fd       int
	file     *os.File
	dirs     []string
	wds      map[string]int
	armed    bool
	events   chan struct{}
	ended    chan struct{}
	interval time.Duration
	now      func() time.Time
	after    func(time.Duration) <-chan time.Time
	due      time.Time
	addWatch func(fd int, path string, mask uint32) (int, error)
}

func newLifecycleWake(dirs []string, interval time.Duration) lifecycleWake {
	return openInotifyWake(dirs, interval, time.Now, time.After, unix.InotifyInit1, unix.InotifyAddWatch)
}

func openInotifyWake(dirs []string, interval time.Duration, now func() time.Time, after func(time.Duration) <-chan time.Time, initialize func(int) (int, error), addWatch func(int, string, uint32) (int, error)) lifecycleWake {
	fd, err := initialize(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		// No instance left (fs.inotify.max_user_instances) or no inotify.
		return pollWake{interval, after}
	}
	w := &inotifyWake{fd: fd, file: os.NewFile(uintptr(fd), "inotify"), dirs: dirs, wds: map[string]int{}, events: make(chan struct{}, 1), ended: make(chan struct{}), interval: interval, now: now, after: after, addWatch: addWatch}
	go w.read()
	// Watch before the monitor's first read: a request written in between is
	// then seen either by that read or as an event.
	w.armed = w.arm()
	return w
}

// read signals any event, including IN_Q_OVERFLOW and IN_IGNORED: each wake
// re-reads everything and re-adds the watches, so event details do not matter.
func (w *inotifyWake) read() {
	defer close(w.ended)
	buf := make([]byte, 4096)
	for {
		n, err := w.file.Read(buf)
		if err != nil {
			return
		}
		if n > 0 {
			select {
			case w.events <- struct{}{}:
			default:
			}
		}
	}
}

// existingAncestor is dir or its nearest ancestor that exists, so that the
// creation of a missing directory is an event.
func existingAncestor(dir string) string {
	for {
		if _, err := os.Lstat(dir); err == nil || !os.IsNotExist(err) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

func (w *inotifyWake) arm() bool {
	next, used, ok := map[string]int{}, map[int]bool{}, true
	for _, dir := range w.dirs {
		path := existingAncestor(dir)
		wd, err := w.addWatch(w.fd, path, lifecycleWatchMask)
		if err != nil {
			// ENOSPC (fs.inotify.max_user_watches), a file system without
			// inotify, a symlink or a non-directory: poll this time.
			ok = false
			continue
		}
		next[path], used[wd] = wd, true
	}
	// A replaced directory has a new watch; drop the one on the old inode.
	for _, wd := range w.wds {
		if !used[wd] {
			unix.InotifyRmWatch(w.fd, uint32(wd))
		}
	}
	w.wds = next
	return ok
}

func (w *inotifyWake) wait(ctx context.Context) {
	if w.file == nil {
		pollWake{w.interval, w.after}.wait(ctx)
		return
	}
	delay := w.interval * lifecycleSafetyPolls
	if !w.armed {
		delay = w.interval
	}
	select {
	case <-ctx.Done():
		return
	case <-w.ended:
		// The descriptor failed: poll from now on, as before.
		w.close()
		return
	case <-w.events:
		w.throttle(ctx)
	case <-w.after(delay):
	}
	select {
	case <-w.events:
	default:
	}
	w.armed = w.arm()
}

// throttle allows lifecycleBurst wakes at once and then one per interval
// (a generic cell rate limit). The longest wait is one interval, so a request
// is still read within the original poll interval.
func (w *inotifyWake) throttle(ctx context.Context) {
	now := w.now()
	if w.due.Before(now) {
		w.due = now
	}
	if early := w.due.Sub(now) - (lifecycleBurst-1)*w.interval; early > 0 {
		select {
		case <-ctx.Done():
			return
		case <-w.after(early):
		}
	}
	w.due = w.due.Add(w.interval)
}

func (w *inotifyWake) close() {
	if w.file == nil {
		return
	}
	w.file.Close()
	<-w.ended
	w.file = nil
}
