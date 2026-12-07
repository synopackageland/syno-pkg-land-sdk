//go:build !linux

package ipc

import (
	"context"
	"errors"
	"net"
)

func prepareIngress(string) error {
	return errors.New("ipc: the daemon ingress requires Linux")
}

func listenIngress(context.Context, string) (net.Listener, error) {
	return nil, errors.New("ipc: the daemon ingress requires Linux")
}
