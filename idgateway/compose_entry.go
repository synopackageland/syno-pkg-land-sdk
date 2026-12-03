package idgateway

import (
	_ "embed"
	"fmt"
	"html"
	"net/http"

	"github.com/synopackageland/syno-pkg-land-sdk/internal/runtimebudget"
)

//go:embed compose_entry.js
var composeIngressWaitScript string

var composeIngressWaitHash = cspHash(composeIngressWaitScript)

// The local socket can already be listening while DSM nginx still serves a
// 404 for the public path. Probe a side-effect-free endpoint through nginx
// before leaving the DSM entry, and never navigate to a probe's redirect.
func writeComposeIngressWait(w http.ResponseWriter, r *http.Request, cfg Config, target string) {
	locale, messages := denialMessages(r)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Language", locale)
	w.Header().Add("Vary", "Accept-Language")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src "+composeIngressWaitHash+"; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	fmt.Fprintf(w, `<!doctype html><html lang="%s" data-package="%s" data-ping="%s" data-target="%s" data-timeout="%d"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title><p role="status">%s</p><p><a href="%s">%s</a></p><noscript><p><a href="%s">%s</a></p></noscript><script>%s</script></html>`,
		locale, html.EscapeString(cfg.Package), html.EscapeString(ingressRoute(cfg.IngressPath, PingPath)), html.EscapeString(target),
		runtimebudget.Operation.Milliseconds(),
		html.EscapeString(messages["starting_title"]), html.EscapeString(messages["starting"]), packageCenterLink, html.EscapeString(messages["menu_package_center"]), html.EscapeString(target),
		html.EscapeString(messages["menu_open_anyway"]), composeIngressWaitScript)
}
