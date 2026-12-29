package idgateway

import (
	"net"
	"net/http"
	"strconv"

	"github.com/synopackageland/syno-pkg-land-sdk/internal/runtimebudget"
)

// GatewayAvailable checks only a local listener. It does not infer DSM sign-in
// from a stopped service, contact an external address or start the application.
func GatewayAvailable(cfg Config) bool {
	network, address := "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Listen.HTTP))
	if cfg.NativeIngress {
		network, address = "unix", nativeSocketPath(cfg.Package)
	} else if cfg.Listen.HTTPS != 0 {
		address = net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.Listen.HTTPS))
	}
	c, err := net.DialTimeout(network, address, runtimebudget.Operation)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func writeAppStopped(w http.ResponseWriter, r *http.Request) {
	locale, m := denialMessages(r)
	w.Header().Set("Content-Language", locale)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Add("Vary", "Accept-Language")
	noticePage{locale: locale, title: m["stopped_title"], message: m["stopped"], code: "app_not_running", framed: true}.write(w, http.StatusServiceUnavailable)
}
