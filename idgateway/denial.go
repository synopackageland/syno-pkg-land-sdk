package idgateway

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
	"golang.org/x/text/language"
)

// The gateway runs without the App's frontend. Keep its catalogs self-contained
// and use the same locale names as the SDK's TypeScript catalogs.
//
//go:embed i18n/*.json
var denialCatalogs embed.FS

var denialLocales = []string{"en", "de", "es", "fr", "it", "ja", "ko", "zh-CN", "zh-TW"}
var denialMatcher = language.NewMatcher(func() []language.Tag {
	tags := make([]language.Tag, len(denialLocales))
	for i, locale := range denialLocales {
		tags[i] = language.MustParse(locale)
	}
	return tags
}())

// displayLanguageKey holds the account's DSM display language (a DSM code
// such as cht) once DSM verified the account: the authorize CGI read it on
// DSM's own origin with the browser's session.
type displayLanguageKey struct{}

// withDisplayLanguage makes the request's pages speak the account's DSM
// display language. A code without a shipped locale is ignored. It is a
// display hint only and never decides access.
func withDisplayLanguage(r *http.Request, code string) *http.Request {
	if _, ok := dsmLocales[code]; !ok {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), displayLanguageKey{}, code))
}

// denialMessages picks the account's DSM display language when DSM verified
// the account and it is known, else the browser's Accept-Language.
func denialMessages(r *http.Request) (string, map[string]string) {
	index := 0
	code, _ := r.Context().Value(displayLanguageKey{}).(string)
	if i := slices.Index(denialLocales, dsmLocales[code]); i >= 0 {
		index = i
	} else if tags, _, err := language.ParseAcceptLanguage(r.Header.Get("Accept-Language")); err == nil {
		_, matched, confidence := denialMatcher.Match(tags...)
		if confidence != language.No {
			index = matched
		}
	}
	locale := denialLocales[index]
	raw, _ := denialCatalogs.ReadFile("i18n/" + locale + ".json")
	var messages map[string]string
	// Embedded catalogs are checked for completeness and validity by the tests.
	if err := json.Unmarshal(raw, &messages); err != nil {
		panic(err)
	}
	return locale, messages
}

func admissionCode(err error) string {
	if errors.Is(err, errSessionChanged) {
		return "login_required"
	}
	if errors.Is(err, api.ErrAppPrivilegeDenied) {
		return "app_privilege_denied"
	}
	if errors.Is(err, api.ErrAdminRequired) || errors.Is(err, ErrGroupRequired) {
		return "access_denied"
	}
	return "temporarily_unavailable"
}

// writeFailure uses stable gateway codes and message keys in HTML and JSON.
// Only missing sessions and verification failures offer a user-initiated retry;
// retrying cannot repair an authenticated account's missing permissions.
func (f *Front) writeFailure(w http.ResponseWriter, r *http.Request, code, retry string, page bool, transactions ...txn) {
	status, stable, key := http.StatusServiceUnavailable, "dsm_verification_failed", "verification_failed"
	switch code {
	case "app_privilege_denied":
		status, stable, key = http.StatusForbidden, "dsm_app_privilege_denied", "app_privilege_denied"
	case "access_denied":
		status, stable, key = http.StatusForbidden, "dsm_admin_required", "admin_required"
		if f.cfg.Access == "dsm-groups" {
			stable, key = "dsm_group_required", "group_required"
		}
	case "login_required":
		status, stable, key = http.StatusUnauthorized, "dsm_sign_in_required", "sign_in_required"
	case "sign_in_expired":
		status, stable, key = http.StatusBadRequest, "dsm_sign_in_expired", "sign_in_expired"
	case "assertion_invalid":
		status, stable, key = http.StatusBadRequest, "dsm_assertion_invalid", "assertion_invalid"
	}
	locale, messages := denialMessages(r)
	notice := noticeTexts[locale]
	title, message := messages["sign_in_failed_title"], messages[key]
	switch key {
	case "admin_required", "app_privilege_denied", "group_required":
		// The entry's wording: who may use the App and what to ask.
		title, message = notice[key+".title"], strings.ReplaceAll(notice[key+".namedBody"], "{package}", f.brand.name)
	case "sign_in_required":
		title = messages["sign_in_title"]
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Language", locale)
	w.Header().Add("Vary", "Accept-Language")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !page {
		writeJSON(w, status, map[string]string{"error": stable, "message_key": "gateway." + key, "message": message})
		return
	}
	// Preserve an OIDC request as well as a local path/query across an explicit
	// retry. Never use the callback URL or an untrusted absolute return target.
	var target string
	action := "sign_in"
	if status != http.StatusForbidden {
		t := txn{returnTo: localTarget(retry)}
		if len(transactions) != 0 {
			t = transactions[0]
		}
		login := code != "temporarily_unavailable"
		if !login {
			action = "retry"
			t.recovery = false
		}
		origin, _ := r.Context().Value(originKey).(string)
		if origin == "" {
			origin = requestOrigin(r)
		}
		target, _ = f.signInTarget(w, r, t, origin, login)
	}
	p := noticePage{locale: locale, title: title, message: message, brand: f.brand, code: stable, i18n: "gateway." + key}
	if !requestSecure(r) {
		p.hints = append(p.hints, noticeHint{text: messages["http_warning"], attrs: noticeAttr("data-i18n", "gateway.http_warning")})
	}
	switch {
	case target != "":
		p.actions = append(p.actions, noticeAction{id: action, label: messages[action], href: target, i18n: "gateway." + action, primary: true})
	case status == http.StatusForbidden:
		if f.switchAccount(r) {
			// Hidden until its script runs: without the script it cannot sign out.
			p.actions = append(p.actions, noticeAction{id: "switch-account", label: notice["entry.switch_account"], i18n: "authorization.entry.switch_account", primary: true, button: true,
				attrs: " hidden" + noticeAttr("data-logout", f.route("/_sso/logout")) + noticeAttr("data-return", f.route("/"))})
			p.note = noticeHint{text: notice["entry.switch_account_note"], attrs: " hidden data-synopkgland-note" + noticeAttr("data-i18n", "authorization.entry.switch_account_note")}
			p.script = switchAccountScript
		}
		origin := f.dsmOrigin(r)
		if e := f.external(r); e.Index(requestOrigin(r)) >= 0 {
			origin = e.DSM
		}
		if origin != "" {
			p.actions = append(p.actions, noticeAction{id: "dsm", label: notice["entry.back_to_dsm"], href: origin + "/", i18n: "authorization.entry.back_to_dsm", primary: p.script == ""})
		}
	default:
		p.actions = append(p.actions, noticeAction{id: "retry", label: messages["retry"], href: localTarget(retry), i18n: "gateway.retry", primary: true})
	}
	p.write(w, status)
}

// switchAccount reports whether the no-access page can offer "Sign in with
// another account". Signing out of DSM needs DSM's origin and the session's
// SynoToken, so only a path ingress App, which DSM's own server serves on
// DSM's origin, offers it; an App on its own port or host name offers only
// "Back to DSM". The OIDC provider has no gateway sign-out.
func (f *Front) switchAccount(r *http.Request) bool {
	return f.cfg.IngressPath != "" && f.cfg.Mode != ModeOIDC && f.external(r).Index(requestOrigin(r)) < 0
}

// writeStarting answers while the App is not ready yet, for example during a
// slow start or a temporary stall on a busy NAS. The lifecycle supervisor, not
// the gateway, decides when that becomes a failure.
func writeStarting(w http.ResponseWriter, r *http.Request, brand appBrand) {
	locale, messages := denialMessages(r)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Language", locale)
	w.Header().Add("Vary", "Accept-Language")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Retry-After", "10")
	if !isNavigation(r) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "app_starting", "message_key": "gateway.starting", "message": messages["starting"]})
		return
	}
	noticePage{locale: locale, title: messages["starting_title"], message: messages["starting"], brand: brand, code: "app_starting", i18n: "gateway.starting", framed: true, refresh: 10}.write(w, http.StatusServiceUnavailable)
}
