package ipc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/synopackageland/syno-pkg-land-sdk/internal/runtimebudget"
	"golang.org/x/sys/unix"
)

func packageSocket(fd int, name, kind string) (unix.Stat_t, error) {
	var st unix.Stat_t
	err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
	if err == nil && (st.Uid != uint32(os.Geteuid()) || st.Mode&unix.S_IFMT != unix.S_IFSOCK || st.Mode&07777 != 0666) {
		err = fmt.Errorf("ipc: %s socket must be owned by the package account with mode 0666", kind)
	}
	return st, err
}

// listenPackageSocket binds path's .sock name with mode 0666 in a dedicated
// package-owned directory of exact mode 0711, beneath a trusted parent pinned
// once (DSM's package var anchor may be a symlink). Other accounts can connect
// but cannot list, create, rename or remove entries. The directory descriptor
// stays open with a nonblocking lock for the listener's lifetime, so another
// SDK listener cannot replace this one; the caller closes it after cleanup,
// which removes only the inode created here. Only an owned 0666 socket proven
// stale by ECONNREFUSED is replaced; anything else is refused and kept.
func listenPackageSocket(ctx context.Context, path, kind string) (*net.UnixListener, int, func() error, error) {
	if os.Geteuid() == 0 {
		return nil, -1, nil, errors.New("ipc: run as the package account")
	}
	if err := ctx.Err(); err != nil {
		return nil, -1, nil, err
	}
	dir, name := filepath.Dir(path), filepath.Base(path)
	parent, err := unix.Open(filepath.Dir(dir), unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, -1, nil, err
	}
	defer unix.Close(parent)
	if err := unix.Mkdirat(parent, filepath.Base(dir), 0711); err != nil && err != unix.EEXIST {
		return nil, -1, nil, err
	}
	fd, err := unix.Openat(parent, filepath.Base(dir), unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, -1, nil, err
	}
	owned := false
	defer func() {
		if !owned {
			unix.Close(fd)
		}
	}()
	var dirStat unix.Stat_t
	if err := unix.Fstat(fd, &dirStat); err != nil || dirStat.Uid != uint32(os.Geteuid()) || dirStat.Mode&07777 != 0711 {
		return nil, -1, nil, fmt.Errorf("ipc: %s directory must be owned by the package account with mode 0711", kind)
	}
	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return nil, -1, nil, fmt.Errorf("ipc: %s directory is already in use", kind)
	}
	pinned := fmt.Sprintf("/proc/self/fd/%d/%s", fd, name)
	if stale, err := packageSocket(fd, name, kind); err == nil {
		c, dialErr := (&net.Dialer{Timeout: runtimebudget.Operation}).DialContext(ctx, "unix", pinned)
		if dialErr == nil {
			c.Close()
			return nil, -1, nil, fmt.Errorf("ipc: %s socket is live", kind)
		}
		if ctx.Err() != nil {
			return nil, -1, nil, ctx.Err()
		}
		if !errors.Is(dialErr, unix.ECONNREFUSED) {
			return nil, -1, nil, fmt.Errorf("ipc: cannot prove %s socket stale: %w", kind, dialErr)
		}
		current, err := packageSocket(fd, name, kind)
		if err != nil || current.Dev != stale.Dev || current.Ino != stale.Ino {
			return nil, -1, nil, fmt.Errorf("ipc: %s socket changed during stale check", kind)
		}
		if err := unix.Unlinkat(fd, name, 0); err != nil {
			return nil, -1, nil, err
		}
	} else if err != unix.ENOENT {
		return nil, -1, nil, err
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: pinned, Net: "unix"})
	if err != nil {
		return nil, -1, nil, err
	}
	l.SetUnlinkOnClose(false)
	// Remember the exact created inode even before applying its final mode.
	var created unix.Stat_t
	if err := unix.Fstatat(fd, name, &created, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		l.Close()
		return nil, -1, nil, err
	}
	cleanup := func() error {
		var current unix.Stat_t
		err := unix.Fstatat(fd, name, &current, unix.AT_SYMLINK_NOFOLLOW)
		if err == unix.ENOENT {
			return nil
		}
		if err != nil {
			return err
		}
		if current.Dev == created.Dev && current.Ino == created.Ino {
			return unix.Unlinkat(fd, name, 0)
		}
		return nil // Never unlink a replacement.
	}
	defer func() {
		if !owned {
			l.Close()
			_ = cleanup()
		}
	}()
	if err := unix.Fchmodat(fd, name, 0666, 0); err != nil {
		return nil, -1, nil, err
	}
	if _, err := packageSocket(fd, name, kind); err != nil {
		return nil, -1, nil, err
	}
	owned = true
	return l, fd, cleanup, nil
}
