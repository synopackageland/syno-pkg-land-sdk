package idgateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/dsmverify"
	"github.com/synopackageland/syno-pkg-land-sdk/internal/runtimebudget"
)

// ReturnPath is where the authorize CGI sends the browser back to the gateway.
const ReturnPath = "/_sso/dsm-return"

// AssertionTTL bounds the CGI-to-gateway hop.
const AssertionTTL = time.Minute

// SessionVerifier checks a DSM session; dsm.Authenticator implements it.
type SessionVerifier interface {
	Authenticate(*http.Request) (api.Identity, error)
}

// Accounts resolves a verified DSM account name to its uid; Directory implements it.
type Accounts interface {
	UID(ctx context.Context, name string) (int, error)
}

// AuthorizeCGI runs on the DSM origin (/webman/3rdparty/<package>/...). A GET
// answers a bootstrap page that reads the SynoToken same-origin and posts it
// back; the POST verifies cookie, SynoToken and client address with DSM,
// resolves the account's uid and returns the browser to the gateway with a
// sealed Assertion or an OAuth-style error.
type AuthorizeCGI struct {
	checks       verificationChecks[verifiedAccount]
	IngressPath  string
	External     func() External
	AppHTTPSPort int
	// LoginApp is the CLI-generated DSM App instance used to resume a cold login.
	LoginApp string
	// Available checks the local gateway, independently of the browser session
	Available func() bool
	Key       []byte
	AppPorts  []int
	// OriginPort is Config.Origin's HTTPS port: its gateway return is accepted
	// on the same hostname, at the root path.
	OriginPort int
	Verifier   SessionVerifier
	Accounts   Accounts
	Now        func() time.Time
}

var txnPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func (h *AuthorizeCGI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "same-origin")
	external := h.external()
	if h.IngressPath != "" {
		external = External{}
	}
	var prepared bool
	r, prepared = h.prepareResume(w, r, external)
	if !prepared {
		return
	}
	txn := r.URL.Query().Get("txn")
	ret, ok := h.returnURLWithExternal(r, external)
	if !ok || !txnPattern.MatchString(txn) {
		http.Error(w, "invalid sign-in request", http.StatusBadRequest)
		return
	}
	if h.Available != nil && !h.Available() {
		writeAppStopped(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.bootstrap(w, r, ret)
	case http.MethodPost:
		if origin := r.Header.Get("Origin"); origin != "" && origin != requestOrigin(r) {
			http.Error(w, "cross-origin sign-in request", http.StatusForbidden)
			return
		}
		h.verify(w, r, ret, txn, external)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// returnURL accepts only the gateway's return path on one of its ports, on the
// hostname the browser used for DSM: DSM's cookie never reaches another host.
func (h *AuthorizeCGI) returnURL(r *http.Request) (*url.URL, bool) {
	return h.returnURLWithExternal(r, h.external())
}

func (h *AuthorizeCGI) returnURLWithExternal(r *http.Request, e External) (*url.URL, bool) {
	ret, err := url.Parse(r.URL.Query().Get("return"))
	if err == nil && h.originReturn(r, ret) {
		return ret, true
	}
	if err != nil || (ret.Scheme != "http" && ret.Scheme != "https") || !validReturnPathAt(ret, h.IngressPath) {
		return nil, false
	}
	if h.IngressPath != "" {
		return ret, ret.Scheme+"://"+ret.Host == requestOrigin(r)
	}
	if e.Index(ret.Scheme+"://"+ret.Host) >= 0 {
		return ret, true
	}
	port, err := strconv.Atoi(ret.Port())
	if err != nil || !slices.Contains(h.AppPorts, port) || !strings.EqualFold(ret.Hostname(), hostname(r.Host)) {
		return nil, false
	}
	return ret, true
}

// originReturn is the second origin's return: HTTPS only (DSM's nginx serves
// it with TLS), the configured port and the hostname the browser used for DSM.
func (h *AuthorizeCGI) originReturn(r *http.Request, ret *url.URL) bool {
	return h.OriginPort != 0 && ret.Scheme == "https" && ret.Port() == strconv.Itoa(h.OriginPort) &&
		strings.EqualFold(ret.Hostname(), hostname(r.Host)) && validReturnPathAt(ret, "")
}

func (h *AuthorizeCGI) bootstrap(w http.ResponseWriter, r *http.Request, ret *url.URL) {
	nonce := randomID(16)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", fmt.Sprintf("default-src 'none'; script-src 'nonce-%s'; connect-src 'self'; form-action 'self' %s://%s; frame-ancestors 'none'", nonce, ret.Scheme, ret.Host))
	warning := ""
	if !requestSecure(r) {
		locale, messages := denialMessages(r)
		w.Header().Set("Content-Language", locale)
		w.Header().Add("Vary", "Accept-Language")
		warning = `<p data-i18n="gateway.http_warning">` + html.EscapeString(messages["http_warning"]) + `</p>`
	}
	// Keep the normalized resume query, and carry the inherited App fragment
	// in the form's navigation URL only. It must never become a form field or
	// query parameter: the browser retains it across the return redirects.
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Signing in</title>%s
<form id="f" method="post" action="?%s"><input type="hidden" name="SynoToken" id="t"><input type="hidden" name="lang" id="l"></form>
<script nonce="%s">%s</script>`,
		warning, html.EscapeString(r.URL.RawQuery), nonce, bootstrapScript)
}

// bootstrapScript reads the SynoToken, then the account's DSM display
// language as the entry page does (the account's own setting, else DSM's
// default where the account may read it; "def" follows the browser), and
// posts both. The language read is a display hint only, but it waits the
// shared operation allowance as the entry's read does: a busy NAS answers a
// compound WebAPI read in seconds, and a shorter cut-off made the gateway's
// pages speak the browser's language. A failed or timed-out read still signs in.
var bootstrapScript = `var f=document.getElementById('f');f.action+=location.hash;fetch('/webman/login.cgi?enable_syno_token=yes',{credentials:'same-origin'}).then(function(r){return r.json()}).then(function(j){var t=j.SynoToken||'';document.getElementById('t').value=t;if(!t)return;var c=new AbortController(),k=setTimeout(function(){c.abort()},` + fmt.Sprint(runtimebudget.Operation.Milliseconds()) + `);return fetch('/webapi/entry.cgi',{method:'POST',credentials:'same-origin',redirect:'error',cache:'no-store',signal:c.signal,headers:{'Content-Type':'application/x-www-form-urlencoded','X-SYNO-TOKEN':t},body:'api=SYNO.Entry.Request&method=request&version=1&stop_when_error=false&compound='+encodeURIComponent('[{"api":"SYNO.Core.UserSettings","method":"get","version":1},{"api":"SYNO.Core.Region.Language","method":"get","version":1}]')}).then(function(r){return r.json()}).then(function(j){var p='',s='';((j&&j.data&&j.data.result)||[]).forEach(function(x){if(!x||x.success!==true||!x.data)return;if(x.api==='SYNO.Core.UserSettings')p=(x.data.Personal||{}).lang||'';if(x.api==='SYNO.Core.Region.Language')s=x.data.language||''});var l=p&&p!=='def'?p:s!=='def'?s:'';if(/^[a-z]{3}$/.test(l))document.getElementById('l').value=l}).catch(function(){}).then(function(){clearTimeout(k)})}).catch(function(){}).then(function(){f.submit()})`

func (h *AuthorizeCGI) verify(w http.ResponseWriter, r *http.Request, ret *url.URL, txn string, external External) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	token, lang := "", ""
	if r.ParseForm() == nil {
		token = r.PostForm.Get("SynoToken")
		// The account's DSM display language for the gateway's pages: only a
		// shipped one, only once DSM verified the account, never for access.
		if _, ok := dsmLocales[r.PostForm.Get("lang")]; ok {
			lang = r.PostForm.Get("lang")
		}
	}
	session := r.Clone(r.Context())
	session.Header.Set("X-SYNO-TOKEN", token)
	q := url.Values{"txn": {txn}}
	// Only identical carriers and client addresses share authority. The digest
	// is process-local, never logged or persisted; transaction assertions stay separate.
	carriers, _ := json.Marshal([3]string{session.Header.Get("Cookie"), token, remoteIP(session)})
	digest := sha256.Sum256(carriers)
	authenticate := h.Verifier.Authenticate
	// The CGI owns the retry allowance for authentication, admission and UID
	// resolution together. AccessVerifier can also run outside this flow.
	switch verifier := h.Verifier.(type) {
	case AccessVerifier:
		authenticate = verifier.authenticateOnce
	case *AccessVerifier:
		authenticate = verifier.authenticateOnce
	}
	account, err := h.checks.do(r.Context(), sessionCheckKey{id: string(digest[:])}, func(ctx context.Context) (verifiedAccount, error) {
		var account verifiedAccount
		err := retryVerificationWithLimit(ctx, verificationAttemptLimit, func(ctx context.Context) error {
			var err error
			account.id, err = authenticate(session.WithContext(ctx))
			if err != nil {
				return dsmverify.At("session_verifier", err)
			}
			account.uid, err = h.Accounts.UID(ctx, account.id.User)
			return dsmverify.At("nss_uid", err)
		})
		return account, err
	})
	id, uid := account.id, account.uid
	switch {
	case errors.Is(err, api.ErrAppPrivilegeDenied):
		q.Set("error", "access_denied")
		q.Set("error_reason", "app_privilege_denied")
		setLang(q, lang)
	case errors.Is(err, api.ErrAdminRequired) || errors.Is(err, ErrGroupRequired):
		q.Set("error", "access_denied")
		setLang(q, lang)
	case errors.Is(err, api.ErrNoSession) || errors.Is(err, ErrNoAccount):
		// The second origin has no launcher resume: it reports login_required.
		if namePattern.MatchString(h.LoginApp) && r.URL.Query().Get("login_attempt") != "1" && !h.originReturn(r, ret) {
			resume := r.URL.Query().Get("resume")
			if resume == "" {
				if index := external.Index(ret.Scheme + "://" + ret.Host); index >= 0 {
					resume = externalResume(txn, index, external)
				} else {
					resume = txn + ":" + ret.Port()
				}
			}
			http.Redirect(w, r, loginLocation(h.LoginApp, resume), http.StatusFound)
			return
		}
		q.Set("error", "login_required")
	case err != nil:
		class := dsmverify.Class(err)
		if class == "" {
			class = "unclassified"
		}
		log.Printf("idgateway: DSM authorize verification unavailable stage=%s class=%s", dsmverify.Stage(err, "verification"), class)
		q.Set("error", "temporarily_unavailable")
	default:
		sealed, err := SealAssertion(h.Key, Assertion{Txn: txn, Origin: ret.Scheme + "://" + ret.Host, Subject: Subject{UID: uid, Name: id.User, Admin: id.Admin}, Lang: lang, Expires: h.Now().Add(AssertionTTL).Unix()})
		if err != nil {
			q.Set("error", "server_error")
		} else {
			q.Set("assertion", sealed)
		}
	}
	ret.RawQuery = q.Encode()
	http.Redirect(w, r, ret.String(), http.StatusFound)
}

// setLang adds the verified account's DSM display language to a refusal's
// return, for the gateway's page. Like the error itself it is unsigned: the
// gateway accepts it only with the browser's own transaction and uses it for
// display only.
func setLang(q url.Values, lang string) {
	if lang != "" {
		q.Set("lang", lang)
	}
}

func requestOrigin(r *http.Request) string {
	return requestScheme(r) + "://" + r.Host
}

func hostname(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return strings.Trim(hostport, "[]")
}

func randomID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

type verifiedAccount struct {
	id  api.Identity
	uid int
}
