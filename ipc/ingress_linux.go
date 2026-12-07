package ipc

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"
)

// prepareIngress creates varDir/ingress with mode 0711, or repairs the mode of
// the package's own directory (a umask may narrow it; nginx must traverse it).
// varDir is pinned once (DSM makes it a platform symlink) and must not be
// writable by another account, which could otherwise rename the directory.
func prepareIngress(varDir string) error {
	if os.Geteuid() == 0 {
		return errors.New("ipc: run as the package account")
	}
	parent, err := unix.Open(varDir, unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(parent)
	var st unix.Stat_t
	if err := unix.Fstat(parent, &st); err != nil || st.Uid != uint32(os.Geteuid()) || st.Mode&0o022 != 0 {
		return errors.New("ipc: package var must be owned by the package account and writable only by it")
	}
	if err := unix.Mkdirat(parent, ingressDir, 0o711); err != nil && err != unix.EEXIST {
		return err
	}
	fd, err := unix.Openat(parent, ingressDir, unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if err := unix.Fstat(fd, &st); err != nil || st.Uid != uint32(os.Geteuid()) {
		return errors.New("ipc: var/ingress must be a directory owned by the package account")
	}
	if st.Mode&0o7777 != 0o711 {
		return unix.Fchmod(fd, 0o711)
	}
	return nil
}

type ingressListener struct {
	*net.UnixListener
	once    sync.Once
	cleanup func()
	err     error
}

func (l *ingressListener) Close() error {
	l.once.Do(func() {
		l.err = l.UnixListener.Close()
		l.cleanup()
	})
	return l.err
}

func listenIngress(ctx context.Context, varDir string) (net.Listener, error) {
	if err := prepareIngress(varDir); err != nil {
		return nil, err
	}
	l, fd, cleanup, err := listenPackageSocket(ctx, filepath.Join(varDir, ingressDir, ingressName), "ingress")
	if err != nil {
		return nil, err
	}
	return &ingressListener{UnixListener: l, cleanup: func() { cleanup(); unix.Close(fd) }}, nil
}
