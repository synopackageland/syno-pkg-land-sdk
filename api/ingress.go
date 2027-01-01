package api

import (
	"context"
	"errors"
	"fmt"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/runtimebudget"
	"github.com/synopackageland/syno-pkg-land-sdk/ipc"
	"github.com/synopackageland/syno-pkg-land-sdk/serverlog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"strings"
	"time"
)

// Environment the packaging CLI gives a daemon that declares daemon.ingress.
const (
	IngressSocketEnv = "SYNOPKGLAND_INGRESS_SOCKET"
	IngressPathEnv   = "SYNOPKGLAND_INGRESS_PATH"
)

// DefaultIngressStreamTimeout matches the CLI's default nginx proxy timeout.
const DefaultIngressStreamTimeout = runtimebudget.Operation

var (
	ingressSocket = regexp.MustCompile(`^/var/packages/([A-Za-z][A-Za-z0-9]{1,63})/var/ingress/ingress\.sock$`)
	ingressPath   = regexp.MustCompile(`^/synopkgland/[A-Za-z][A-Za-z0-9]{1,63}/$`)
)

type ingressOptions struct {
	request, stream time.Duration
}

// IngressOption adjusts ServeIngress.
type IngressOption func(*ingressOptions)

// IngressTimeouts sets the deadline of JSON and transfer requests and of raw
// HTTP routes (api.HandleHTTP), which may stream for longer.
func IngressTimeouts(request, stream time.Duration) IngressOption {
	return func(o *ingressOptions) { o.request, o.stream = request, stream }
}

// ServeIngress serves the App's handler, normally its api.Server inside the
// same SDK middleware as its CGI, on the daemon ingress socket until ctx is
// canceled. DSM's nginx proxies the declared path to that socket, so the
// handler sees the same browser requests as the CGI: the SDK still checks
// origin, App entry, DSM session and route permission for each one.
//
// The request path loses the ingress prefix ("/synopkgland/<package>/rpc" arrives as
// "/rpc"), so api.HandleHTTP prefixes match as under CGI. The client address
// is nginx's X-Real-IP, which nginx sets from the TCP peer. The socket is
// /var/packages/<package>/var/ingress/ingress.sock (ipc.ListenIngress): only
// the package account can create or replace it, but it is mode 0666 because
// nginx runs as another account, so another local account that connects to it
// directly can choose that address. It never replaces DSM session verification.
func ServeIngress(ctx context.Context, h http.Handler, opts ...IngressOption) error {
	o, err := ingressSetup(h, opts)
	if err != nil {
		return err
	}
	socket, prefix := os.Getenv(IngressSocketEnv), os.Getenv(IngressPathEnv)
	match := ingressSocket.FindStringSubmatch(socket)
	if len(match) != 2 || prefix != "/synopkgland/"+match[1]+"/" {
		return fmt.Errorf("api: %s and %s must name the same package's /var/packages/<package>/var/ingress/ingress.sock and /synopkgland/<package>/ ingress", IngressSocketEnv, IngressPathEnv)
	}
	if ctx.Err() != nil {
		return nil
	}
	ln, err := ipc.ListenIngress(ctx, match[1])
	if err != nil {
		return fmt.Errorf("api: daemon ingress: %w", err)
	}
	return serveIngress(ctx, ln, ingressHandler(h, prefix, o))
}

// ServeIngressListener is ServeIngress on a listener the caller opened, so an
// App's tests can run its handler behind the real ingress handling (prefix,
// X-Real-IP, deadlines, accept time) on a temporary socket, without DSM or
// the package account. The prefix comes from SYNOPKGLAND_INGRESS_PATH and must
// be /synopkgland/<package>/; SYNOPKGLAND_INGRESS_SOCKET is not read. It
// closes ln when ctx is canceled. A daemon on DSM uses ServeIngress, whose
// socket only the package account can create.
func ServeIngressListener(ctx context.Context, ln net.Listener, h http.Handler, opts ...IngressOption) error {
	o, err := ingressSetup(h, opts)
	if err != nil {
		return err
	}
	if ln == nil {
		return errors.New("api: ServeIngressListener needs a listener")
	}
	prefix := os.Getenv(IngressPathEnv)
	if !ingressPath.MatchString(prefix) {
		ln.Close()
		return fmt.Errorf("api: %s must be /synopkgland/<package>/", IngressPathEnv)
	}
	return serveIngress(ctx, ln, ingressHandler(h, prefix, o))
}

func ingressSetup(h http.Handler, opts []IngressOption) (ingressOptions, error) {
	o := ingressOptions{request: DefaultRequestTimeout, stream: DefaultIngressStreamTimeout}
	if os.Getenv("GATEWAY_INTERFACE") != "" {
		return o, errors.New("api: ServeIngress runs in a daemon, not under CGI")
	}
	if h == nil {
		return o, errors.New("api: ServeIngress needs a handler")
	}
	for _, opt := range opts {
		opt(&o)
	}
	if o.request <= 0 || o.stream <= 0 {
		return o, errors.New("api: ingress timeouts must be positive")
	}
	return o, nil
}

// serveIngress serves ln until ctx is canceled and closes it.
func serveIngress(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 30 * time.Second, ErrorLog: serverlog.ErrorLog("ingress")}
	srv.ConnContext = accepted
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), runtimebudget.Operation)
		defer cancel()
		if err := srv.Shutdown(stop); err != nil {
			srv.Close()
		}
		<-done
		return nil
	}
}

func ingressHandler(h http.Handler, prefix string, o ingressOptions) http.Handler {
	return &routeWrapper{next: h, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = arrived(r)
		if !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		addr, err := netip.ParseAddr(r.Header.Get("X-Real-IP"))
		if err != nil || addr.Zone() != "" {
			http.Error(w, "missing client address", http.StatusBadRequest)
			return
		}
		r = r.Clone(r.Context())
		r.RemoteAddr = net.JoinHostPort(addr.Unmap().String(), "0")
		r.URL.Path = "/" + strings.TrimPrefix(r.URL.Path, prefix)
		r.URL.RawPath = ""
		r.RequestURI = r.URL.RequestURI()
		timeout := o.request
		if HTTPRouteMethod(h, r) != "" {
			timeout = o.stream
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		h.ServeHTTP(w, r.WithContext(ctx))
	})}
}
