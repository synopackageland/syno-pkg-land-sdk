package idgateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/synopackageland/syno-pkg-land-sdk/internal/runtimebudget"
)

func TestComposeEntryWaitsForPublicIngress(t *testing.T) {
	cfg := Config{Package: "Fixture", ContainerApp: true, NativeIngress: true, IngressPath: "/reader/", LaunchPath: "/app/#/home"}
	w := httptest.NewRecorder()
	entryHandlerWithAvailability(cfg, func() error { return nil }, nil, nil, func() MenuSources { return MenuSources{} }, nil, func() bool { return false }).ServeHTTP(w, httptest.NewRequest("GET", "https://nas.example:5001/webman/3rdparty/Fixture/sso/open.cgi", nil))
	if w.Code != http.StatusOK || w.Header().Get("Location") != "" || w.Header().Get("Cache-Control") != "no-store" ||
		!strings.Contains(w.Header().Get("Content-Security-Policy"), composeIngressWaitHash) {
		t.Fatal(w.Code, w.Header())
	}
	for _, want := range []string{
		`data-package="Fixture"`, `data-ping="/reader/_spl/ping"`, `data-target="https://nas.example:5001/reader/app/#/home"`,
		fmt.Sprintf(`data-timeout="%d"`, runtimebudget.Operation.Milliseconds()),
	} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("missing %q in %s", want, w.Body.String())
		}
	}
}

func TestComposeEntryIngressRetryScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("browser script test requires Node")
	}
	cmd := exec.Command(node, "--test", "compose_entry.test.mjs")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser probe: %v\n%s", err, out)
	}
}
