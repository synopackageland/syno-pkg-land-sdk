package idgateway

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
)

// refuseWithLanguage runs the authorize CGI for the gateway's sign-in
// redirect start, refusing the account, with the DSM language the bootstrap
// page posted, and opens the CGI's return in the browser.
func refuseWithLanguage(t *testing.T, b *browser, start *httptest.ResponseRecorder, ingress, lang string, refusal error, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	loc, err := url.Parse(start.Header().Get("Location"))
	if err != nil || start.Code != http.StatusFound {
		t.Fatalf("start: %d %s", start.Code, start.Body)
	}
	h := newCGI(&fakeDSM{})
	h.IngressPath = ingress
	h.Verifier = verifierFunc(func(*http.Request) (api.Identity, error) { return api.Identity{}, refusal })
	r := httptest.NewRequest(http.MethodPost, cgiURL+"?"+loc.RawQuery, strings.NewReader(url.Values{"SynoToken": {"tok"}, "lang": {lang}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Cookie", "id=s1")
	r.RemoteAddr = "192.0.2.7:5555"
	r.TLS = &tls.ConnectionState{}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusFound {
		t.Fatalf("CGI: %d %s", w.Code, w.Body)
	}
	return b.do("GET", w.Header().Get("Location"), append(append([]string{}, navigate...), headers...)...)
}

func TestGatewayRefusalSpeaksTheAccountsDSMLanguage(t *testing.T) {
	for _, tc := range []struct{ lang, accept, locale, want string }{
		{"cht", "en-US", "zh-TW", "「App」僅供 administrators 群組的成員使用"},
		{"jpn", "de", "ja", "「App」は administrators グループのメンバーのみ利用できます"},
		// "def" (follow the browser), a language the SDK does not ship and a
		// value that is not a DSM code leave the browser's language.
		{"", "fr-FR", "fr", "Seuls les membres du groupe administrators"},
		{"rus", "de", "de", "Nur Mitglieder der Gruppe administrators"},
		{"zh-TW", "en", "en", "Only members of the administrators group can use App."},
	} {
		f, _ := newFront(t, ModeHeader, newUpstream(t, nil), func(c *FrontConfig) { c.Access = "dsm-admins" })
		b := newBrowser(t, f)
		w := refuseWithLanguage(t, b, b.do("GET", "https://nas.example:18443/", navigate...), "", tc.lang, api.ErrAdminRequired, "Accept-Language", tc.accept)
		if w.Code != 403 || w.Header().Get("Content-Language") != tc.locale || !strings.Contains(w.Body.String(), `lang="`+tc.locale+`"`) || !strings.Contains(w.Body.String(), tc.want) {
			t.Fatalf("%q/%q: %d %s %s", tc.lang, tc.accept, w.Code, w.Header().Get("Content-Language"), w.Body)
		}
	}
	// The same language for Application Privileges, whose text names the App.
	f, _ := newFront(t, ModeHeader, newUpstream(t, nil), nil)
	b := newBrowser(t, f)
	w := refuseWithLanguage(t, b, b.do("GET", "https://nas.example:18443/", navigate...), "", "cht", api.ErrAppPrivilegeDenied, "Accept-Language", "en")
	if w.Code != 403 || !strings.Contains(w.Body.String(), "只有管理員允許的帳號和群組才能使用「App」") || !strings.Contains(w.Body.String(), ">無法存取<") || !strings.Contains(w.Body.String(), ">回到 DSM<") {
		t.Fatal(w.Body)
	}
	// A refused redemption (membership changed after the CGI's check) uses
	// the language the sealed assertion carries.
	membership := &changingMembership{groups: []string{"administrators"}}
	f, c := newFront(t, ModeHeader, newUpstream(t, nil), func(c *FrontConfig) { c.Access = "dsm-admins"; c.Membership = membership })
	b = newBrowser(t, f)
	loc, _ := url.Parse(b.do("GET", "https://nas.example:18443/", navigate...).Header().Get("Location"))
	sealed, _ := SealAssertion(testKey, Assertion{Txn: loc.Query().Get("txn"), Origin: "https://nas.example:18443", Subject: alice, Lang: "krn", Expires: c.t.Add(AssertionTTL).Unix()})
	membership.groups = nil
	w = b.do("GET", loc.Query().Get("return")+"?"+url.Values{"txn": {loc.Query().Get("txn")}, "assertion": {sealed}}.Encode(), append(navigate, "Accept-Language", "en")...)
	if w.Code != 403 || w.Header().Get("Content-Language") != "ko" {
		t.Fatal(w.Code, w.Header(), w.Body)
	}
	// JSON keeps its codes and keys; the message is the same text.
	f, _ = newFront(t, ModeHeader, newUpstream(t, nil), func(c *FrontConfig) { c.Access = "dsm-admins" })
	r := httptest.NewRequest("GET", "/api/items", nil)
	rec := httptest.NewRecorder()
	f.writeFailure(rec, withDisplayLanguage(r, "cht"), "access_denied", "", false)
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"error":"dsm_admin_required"`) || !strings.Contains(rec.Body.String(), `"message_key":"gateway.admin_required"`) || !strings.Contains(rec.Body.String(), "僅供 administrators") {
		t.Fatal(rec.Body)
	}
}

func TestGatewayNoAccessOffersAnotherAccountOnlyOnDSMsOrigin(t *testing.T) {
	const appPath = "/synopkgland/App/"
	page := func(t *testing.T, mode Mode, ingress string, target string) *httptest.ResponseRecorder {
		f, _ := newFront(t, mode, newUpstream(t, nil), func(c *FrontConfig) { c.Access = "dsm-admins"; c.IngressPath = ingress })
		b := newBrowser(t, f)
		return refuseWithLanguage(t, b, b.do("GET", target, navigate...), ingress, "", api.ErrAdminRequired)
	}
	switchButton := regexp.MustCompile(`<button type="button" class="spl-btn spl-primary" data-synopkgland-action="switch-account" data-i18n="authorization.entry.switch_account" hidden data-logout="([^"]*)" data-return="([^"]*)">Sign in with another account</button>`)

	w := page(t, ModeHeader, appPath, "https://nas.example:5001"+appPath+"?return=https://evil.example/")
	body := w.Body.String()
	m := switchButton.FindStringSubmatch(body)
	if w.Code != 403 || m == nil || m[1] != appPath+"_sso/logout" || m[2] != appPath {
		t.Fatalf("switch-account: %d %s", w.Code, body)
	}
	if !strings.Contains(body, `<a class="spl-btn" data-synopkgland-action="dsm" data-i18n="authorization.entry.back_to_dsm" href="https://nas.example:5001/">Back to DSM</a>`) ||
		!strings.Contains(body, `hidden data-synopkgland-note`) || strings.Contains(body, "evil.example") {
		t.Fatal(body)
	}
	csp := w.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src "+cspHash(switchAccountScript)+";") || !strings.Contains(csp, "connect-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") || strings.Contains(csp, "unsafe") || strings.Contains(body, " onclick") {
		t.Fatal(csp)
	}

	// The App's own port, and the OIDC provider, offer only DSM.
	for name, w := range map[string]*httptest.ResponseRecorder{
		"port": page(t, ModeHeader, "", "https://nas.example:18443/"),
		"oidc": func() *httptest.ResponseRecorder {
			f, _ := newFront(t, ModeOIDC, newUpstream(t, nil), func(c *FrontConfig) { c.Access = "dsm-admins"; c.IngressPath = appPath })
			w := httptest.NewRecorder()
			f.writeFailure(w, httptest.NewRequest("GET", "https://nas.example:5001"+appPath+"_sso/dsm-return", nil), "access_denied", appPath, true)
			return w
		}(),
	} {
		body := w.Body.String()
		if w.Code != 403 || strings.Contains(body, "switch-account") || strings.Contains(body, "<script") || strings.Contains(w.Header().Get("Content-Security-Policy"), "script-src") ||
			!regexp.MustCompile(`<a class="spl-btn spl-primary" data-synopkgland-action="dsm"[^>]*href="https://nas.example:5001/">`).MatchString(body) {
			t.Fatalf("%s: %d %s", name, w.Code, body)
		}
	}

	// The script signs out only on a press, in order, then opens the App.
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("the sign-out script test requires Node, provided by the SDK gate")
	}
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, w.Body.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--test", "switch_account.test.mjs")
	cmd.Env = append(os.Environ(), "SPL_NOTICE_PAGE="+file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("switch-account script: %v\n%s", err, out)
	}
}

func TestGatewayStartingStoppedAndNoDSMPagesAreNoticePages(t *testing.T) {
	r := httptest.NewRequest("GET", "https://nas.example:18443/", nil)
	r.Header.Set("Sec-Fetch-Mode", "navigate")
	r.Header.Set("Accept-Language", "zh-TW")
	for name, write := range map[string]func(http.ResponseWriter){
		"starting": func(w http.ResponseWriter) { writeStarting(w, r, appBrand{name: "Reader"}) },
		"stopped":  func(w http.ResponseWriter) { writeAppStopped(w, r) },
		"no-dsm":   func(w http.ResponseWriter) { writeNoDSMOrigin(w, r, appBrand{name: "Reader"}) },
	} {
		w := httptest.NewRecorder()
		write(w)
		body, csp := w.Body.String(), w.Header().Get("Content-Security-Policy")
		if w.Code != 503 || !strings.Contains(body, `<style>`+noticeStyle+`</style>`) || !strings.Contains(body, `class="spl-notice-title"`) || !strings.Contains(csp, "style-src "+noticeStyleHash+";") || strings.Contains(body, "<script") || w.Header().Get("Content-Language") != "zh-TW" {
			t.Fatalf("%s: %d %s %s", name, w.Code, csp, body)
		}
	}
}
