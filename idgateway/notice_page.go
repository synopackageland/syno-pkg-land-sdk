package idgateway

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
)

// The gateway's failure pages are the SDK's notice page (spec/notice), the
// same look, structure and refusal wording as the entry page's own pages.

var noticeStyleHash = cspHash(noticeStyle)

var (
	noticeTemplates = mustNoticeJSON[map[string]string](noticeTemplatesJSON)
	noticeTexts     = mustNoticeJSON[map[string]map[string]string](noticeTextsJSON)
)

// mustNoticeJSON decodes generated JSON; the generator wrote it from valid JSON.
func mustNoticeJSON[T any](raw string) T {
	var v T
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		panic(err)
	}
	return v
}

var noticeSlot = regexp.MustCompile(`\{\{([a-z]+)\}\}`)

// fillNotice puts each slot's value into a template; a slot without a value
// stays empty. Values are HTML the caller escaped. The entry's fillNotice
// (ts/src/entry/notice.ts) does the same.
func fillNotice(template string, values map[string]string) string {
	return noticeSlot.ReplaceAllStringFunc(template, func(slot string) string {
		return values[slot[2:len(slot)-2]]
	})
}

// noticeAttr is one escaped attribute, with its leading space.
func noticeAttr(name, value string) string {
	return " " + name + `="` + html.EscapeString(value) + `"`
}

// noticeAction is a way out: a link, or a button that switchAccountScript runs.
type noticeAction struct {
	id, label, href, i18n string
	primary, button       bool
	attrs                 string
}

func (a noticeAction) html() string {
	values := map[string]string{"action": html.EscapeString(a.id), "label": html.EscapeString(a.label), "href": html.EscapeString(a.href), "attrs": a.attrs}
	if a.i18n != "" {
		values["attrs"] = noticeAttr("data-i18n", a.i18n) + values["attrs"]
	}
	if a.primary {
		values["kind"] = " spl-primary"
	}
	if a.button {
		return fillNotice(noticeTemplates["button"], values)
	}
	return fillNotice(noticeTemplates["link"], values)
}

// noticePage is the content of one notice page. code and i18n mark the
// message as data-error-code and data-i18n, as clients and tests read them.
type noticePage struct {
	locale, title, message string
	brand                  appBrand
	code, i18n             string
	hints                  []noticeHint
	actions                []noticeAction
	note                   noticeHint
	// script is a constant script for the page's buttons; CSP pins its hash.
	script string
	// framed allows the page in a frame of the same origin (DSM's window).
	framed  bool
	refresh int
}

type noticeHint struct{ text, attrs string }

func (h noticeHint) html() string {
	if h.text == "" {
		return ""
	}
	return fillNotice(noticeTemplates["hint"], map[string]string{"text": html.EscapeString(h.text), "attrs": h.attrs})
}

func (p noticePage) body() string {
	icon := noticeTemplates["icon"]
	if p.brand.icon != "" {
		// A data: URL of the package's own PNG (readAppBrand).
		icon = fillNotice(noticeTemplates["image"], map[string]string{"src": html.EscapeString(p.brand.icon)})
	}
	var main, text string
	if p.code != "" {
		main = noticeAttr("data-error-code", p.code)
	}
	if p.i18n != "" {
		text = noticeAttr("data-i18n", p.i18n)
	}
	var hints, actions strings.Builder
	for _, h := range p.hints {
		hints.WriteString(h.html())
	}
	for _, a := range p.actions {
		actions.WriteString(a.html())
	}
	return fillNotice(noticeTemplates["page"], map[string]string{
		"main": main, "icon": icon, "app": html.EscapeString(p.brand.name), "title": html.EscapeString(p.title),
		"text": text, "message": html.EscapeString(p.message), "hints": hints.String(), "actions": actions.String(), "note": p.note.html(),
	})
}

// write sends the page with a CSP that allows only its own style sheet, the
// data: App icon and, with a script, that script and same-origin requests.
func (p noticePage) write(w http.ResponseWriter, status int) {
	csp := "default-src 'none'; style-src " + noticeStyleHash + "; img-src data:; base-uri 'none'; form-action 'none'"
	if p.script != "" {
		csp += "; script-src " + cspHash(p.script) + "; connect-src 'self'"
	}
	if p.framed {
		csp += "; frame-ancestors 'self'"
	} else {
		csp += "; frame-ancestors 'none'"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", csp)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	refresh := ""
	if p.refresh > 0 {
		refresh = fmt.Sprintf(`<meta http-equiv="refresh" content="%d">`, p.refresh)
	}
	title := p.title
	if p.brand.name != "" {
		title = p.brand.name + " · " + title
	}
	fmt.Fprintf(w, `<!doctype html><html lang="%s"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">%s<title>%s</title><style>%s</style><body>%s`,
		html.EscapeString(p.locale), refresh, html.EscapeString(title), noticeStyle, p.body())
	if p.script != "" {
		fmt.Fprintf(w, `<script>%s</script>`, p.script)
	}
	fmt.Fprint(w, "</body></html>")
}

// switchAccountScript signs a refused account out on a user's press only:
// DSM's logout (SYNO.API.Auth logout) with the session's SynoToken in a
// header, the gateway's own sign-out (a same-origin POST), then the App's
// own address, which starts DSM's sign-in. Both requests are POSTs on this
// origin, which is DSM's own; the addresses come from the gateway's
// configuration, never from the query. A failed step still opens the App,
// which shows its refusal again rather than a sign-in.
const switchAccountScript = `(function(){var b=document.querySelector('[data-synopkgland-action="switch-account"]'),n=document.querySelector('[data-synopkgland-note]');if(!b)return;b.hidden=false;if(n)n.hidden=false;b.addEventListener('click',function(){b.disabled=true;function send(u,h,d){return fetch(u,{method:'POST',mode:'same-origin',credentials:'same-origin',cache:'no-store',redirect:'manual',referrerPolicy:'same-origin',headers:h,body:d})}fetch('/webman/login.cgi?enable_syno_token=yes',{mode:'same-origin',credentials:'same-origin',cache:'no-store',redirect:'error'}).then(function(r){return r.json()}).then(function(j){if(j&&j.SynoToken)return send('/webapi/entry.cgi',{'Content-Type':'application/x-www-form-urlencoded','X-SYNO-TOKEN':j.SynoToken},'api=SYNO.API.Auth&method=logout&version=6')}).catch(function(){}).then(function(){return send(b.getAttribute('data-logout'),{},'')}).catch(function(){}).then(function(){location.replace(b.getAttribute('data-return'))})})})();`
