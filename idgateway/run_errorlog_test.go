package idgateway

import (
	"bytes"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/serverlog"
)

type lockedLog struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// A broken TLS connection to the gateway leaves no line; a handler panic
// leaves one, without net/http's text.
func TestGatewayServerLogsFaultsNotConnectionEnds(t *testing.T) {
	out := &lockedLog{}
	serverlog.Flush()
	serverlog.SetOutput(out)
	t.Cleanup(func() { serverlog.Flush(); serverlog.SetOutput(nil) })
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("secret panic value")
	})
	ts := httptest.NewUnstartedServer(h)
	ts.Config = gatewayServer(h, "gateway")
	ts.StartTLS()
	defer ts.Close()
	addr := ts.Listener.Addr().String()

	// A client that leaves during the handshake, one that speaks plain HTTP
	// and one that refuses the certificate.
	if c, err := net.Dial("tcp", addr); err == nil {
		c.Close()
	}
	if c, err := net.Dial("tcp", addr); err == nil {
		_, _ = c.Write([]byte("GET / HTTP/1.0\r\n\r\n"))
		_, _ = c.Read(make([]byte, 512))
		c.Close()
	}
	if c, err := tls.Dial("tcp", addr, &tls.Config{}); err == nil {
		c.Close()
	}

	if resp, err := ts.Client().Get(ts.URL); err == nil {
		resp.Body.Close()
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "cause=panic") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond) // the handshake reports, if any, are written by now
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], " ERROR http op=gateway ref=") || !strings.HasSuffix(lines[0], " cause=panic") {
		t.Fatalf("lines %q", lines)
	}
	if strings.Contains(out.String(), "secret") {
		t.Fatal("net/http's text reached the log")
	}
}
