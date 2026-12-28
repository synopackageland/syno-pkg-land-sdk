package background

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Name changes only. Readers open the lock file read-write, so IN_CLOSE_WRITE
// would wake the worker on every read, its own included; every commit is a
// create and rename instead. IN_DONT_FOLLOW leaves a symlinked spool unwatched
// (the Store refuses it anyway); that case polls.
const spoolWatchMask = unix.IN_CREATE | unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO |
	unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ONLYDIR | unix.IN_DONT_FOLLOW

type inotifySpool struct {
	fd       int
	file     *os.File
	dir      string
	wd       int
	ev, end  chan struct{}
	addWatch func(int, string, uint32) (int, error)
}

func openSpoolWatcher(dir string) spoolWatcher {
	return openInotifySpool(dir, unix.InotifyInit1, unix.InotifyAddWatch)
}

func openInotifySpool(dir string, initialize func(int) (int, error), addWatch func(int, string, uint32) (int, error)) spoolWatcher {
	fd, err := initialize(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		// No instance left (fs.inotify.max_user_instances): poll.
		return nil
	}
	w := &inotifySpool{fd: fd, file: os.NewFile(uintptr(fd), "inotify"), dir: dir, wd: -1, ev: make(chan struct{}, 1), end: make(chan struct{}), addWatch: addWatch}
	go w.read()
	return w
}

// read signals any event, IN_Q_OVERFLOW and IN_IGNORED included: each wake
// reads the spool again and re-adds the watch.
func (w *inotifySpool) read() {
	defer close(w.end)
	buf := make([]byte, 4096)
	for {
		n, err := w.file.Read(buf)
		if err != nil {
			return
		}
		if n > 0 {
			select {
			case w.ev <- struct{}{}:
			default:
			}
		}
	}
}

func (w *inotifySpool) events() <-chan struct{} { return w.ev }
func (w *inotifySpool) ended() <-chan struct{}  { return w.end }

func (w *inotifySpool) arm() bool {
	path := w.dir
	for {
		if _, err := os.Lstat(path); err == nil || !os.IsNotExist(err) {
			break
		}
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		path = parent
	}
	wd, err := w.addWatch(w.fd, path, spoolWatchMask)
	if err != nil {
		// ENOSPC (fs.inotify.max_user_watches), no inotify on this file
		// system, a symlink: poll this time.
		return false
	}
	// A replaced or newly created directory has a new watch; drop the old one.
	if w.wd >= 0 && w.wd != wd {
		unix.InotifyRmWatch(w.fd, uint32(w.wd))
	}
	w.wd = wd
	return true
}

func (w *inotifySpool) close() {
	w.file.Close()
	<-w.end
}
