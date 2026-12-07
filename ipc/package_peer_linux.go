package ipc

import (
	"context"
	"errors"
	"net"

	"golang.org/x/sys/unix"
)

func startPackagePeerUnix(ctx context.Context, path string, authorize PeerAuthorizer, h func(context.Context, net.Conn, PeerCredentials), limit int) (*PeerServer, error) {
	l, fd, cleanup, err := listenPackageSocket(ctx, path, "package peer")
	if err != nil {
		return nil, err
	}
	handlerCtx, cancel := context.WithCancel(ctx)
	s := &PeerServer{listener: l, ctx: handlerCtx, cancel: cancel, done: make(chan struct{}), closed: make(chan struct{}), conns: make(map[*peerConn]struct{}), slots: make(chan struct{}, limit)}
	s.cleanup = func() { defer unix.Close(fd); s.err = errors.Join(s.err, cleanup()) }
	// Reuse the bounded peer lifecycle, keeping the root executor's UID policy
	// separate from this caller-supplied, non-executor authorization decision.
	go s.servePackagePeers(ctx, l, authorize, h)
	go func() {
		select {
		case <-ctx.Done():
			s.Close()
		case <-s.closed:
		}
	}()
	return s, nil
}

func (s *PeerServer) servePackagePeers(ctx context.Context, l *net.UnixListener, authorize PeerAuthorizer, h func(context.Context, net.Conn, PeerCredentials)) {
	// The shared loop authenticates first and bounds callbacks before invoking
	// this wrapper. A nil authorizer is deliberately fail closed.
	s.serveVerifiedPeers(ctx, l, nil, func(ctx context.Context, c net.Conn, p PeerCredentials) {
		if authorize == nil || !authorize(ctx, p) || ctx.Err() != nil {
			c.Close()
			return
		}
		h(ctx, c, p)
	})
}
