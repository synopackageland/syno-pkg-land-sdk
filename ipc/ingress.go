package ipc

import (
	"context"
	"errors"
	"net"
)

// The daemon ingress socket that DSM's nginx proxies /synopkgland/<package>/
// to. It lives in a directory the package account owns with mode 0711 inside
// the package's var directory: nginx's http worker may traverse it and
// connect, but no other account can create, rename or remove its entries, so
// nothing can take the path while the daemon is stopped or restarting.
const (
	ingressDir  = "ingress"
	ingressName = "ingress.sock"
)

// IngressSocket is the daemon ingress socket path of pkg.
func IngressSocket(pkg string) string {
	return packageVar(pkg) + "/" + ingressDir + "/" + ingressName
}

var errInvalidIngressPackage = errors.New("ipc: invalid ingress package")

func packageVar(pkg string) string { return "/var/packages/" + pkg + "/var" }

// PrepareIngress creates pkg's ingress directory, or checks and repairs its
// mode, for a daemon that binds IngressSocket itself. The package's var
// directory must be owned by the package account and writable only by it.
func PrepareIngress(pkg string) error {
	if !packageName.MatchString(pkg) {
		return errInvalidIngressPackage
	}
	return prepareIngress(packageVar(pkg))
}

// ListenIngress prepares pkg's ingress directory and listens on its
// IngressSocket with mode 0666, so the nginx http worker can connect, using
// the package peer socket rules (see StartPackagePeerUnix): any local account
// can connect, so the socket carries no trust; a stale socket of this account
// that nobody listens on is replaced; a live listener or any other file is
// refused and kept. Closing the listener removes the socket it created.
func ListenIngress(ctx context.Context, pkg string) (net.Listener, error) {
	if !packageName.MatchString(pkg) {
		return nil, errInvalidIngressPackage
	}
	return listenIngress(ctx, packageVar(pkg))
}
