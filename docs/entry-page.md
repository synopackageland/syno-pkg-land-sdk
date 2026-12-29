# Entry pages

`@synopackageland/sdk/entry` supplies a cookie-backed full-page boot without
loading DSM's desktop scripts. The CLI bundles it into the package; no runtime
registry or CDN is needed.

```ts
import {bootEntryPage} from '@synopackageland/sdk/entry'

await bootEntryPage({
 packageId: 'ExampleApp',
 build: 'the-cli-build-hash',
 root: document.querySelector<HTMLElement>('.dsmapp-root')!,
 displayName: 'Example App',
 appBundle: './app.module.js?v=the-cli-build-hash',
 mount: async (root, ctx) => {
  const app = await import('./app.module.js?v=the-cli-build-hash')
  return app.mount(root, ctx)
 },
 // Omit portal when this App has no Application Portal alias.
 portal: {defaultAlias: 'example-app'},
})
```

`appBundle` declares the same module URL imported by `mount`, including its
build query. The SDK resolves it against the original entry URL and starts a
`modulepreload` before waiting for the token or identity. Only HTTP(S) URLs at
the entry origin without embedded credentials are allowed. Preloading fetches
the module and may parse its dependencies; it does not execute them. `mount`
still runs only after successful token and identity verification, and imports
the already requested module. Failed identity never invokes `mount`.

Pass this option from the App entry or generator to enable early loading. It
is optional for existing callers; the SDK cannot infer a module URL hidden in
a mount callback. A missing or failed preload keeps the ordinary import path.

A classic App script (an `app.js` that reads `document.currentScript`) is named
by `appScript` instead: the SDK adds `<link rel="preload" as="script">`, and the
`<script>` that `mount` adds later reuses the download. `preload` lists more ES
modules the first screen imports, such as the App's main chunk; each gets a
`modulepreload`. Every URL follows the `appBundle` rules and must be exactly
the URL the App later loads (a chunk an `app.js?v=…` resolves relative to
itself has no query). All URLs are checked before any download starts; one
invalid URL refuses the boot. The CLI fills these from the build and from the
App's `entry-preload.json` (see the CLI's entry page documentation).

DSM serves package files without `Cache-Control` and with a 1970
`Last-Modified`, so browsers keep them for years and open them without asking
DSM, even after an upgrade. The CLI's entry page is therefore the same bytes
in every build, `launch.html`, and its url launcher,
`app` short path and mobile registration open it. Older CLIs wrote the page
as `entry.html` with the build in it; a browser that opened it keeps that
build, so `entry.html` stays only as the same fixed page for older links, and
`ctx.entryURL` names `launch.html`. Use this SDK with a CLI that writes
`launch.html`.

The CLI names the build in the entry's `entry.json` (`{"v": 1, "build": …}`);
older entry pages carry `<meta name="synopkgland-build" content="…">` instead.
The same hash stamps the entry module, App script, CSS and icons with `?v=`,
and the mobile registration's `build`. `ctx.uiUpdate.check()` reads
`entry.json` with `cache: 'no-store'`, then the entry HTML's meta when there is
no pointer, and compares the exact value. An unavailable page or missing
metadata does not announce an update.

The token read uses same-origin cookies, forbids redirects and keeps tokens out
of URLs and storage. After four seconds it sends one parallel token read and
takes the first completed answer. Neither request is aborted; if both stay
pending, boot keeps waiting.

Identity/language display hints are cached for the package and sign-in. A miss
reads the user's DSM display language on the page's own origin (see
[Display language](#display-language)), then calls `app.status` and mounts
directly once it answers. A failure that is not
a refusal (`busy`, `request_timeout`, an unreadable reply or a network error)
is retried after each wait in `ENTRY_STATUS_RETRY_DELAYS_MS` (250, 500, 1000
and 2000 ms, so at most five attempts). The number of attempts bounds the
retries; no clock fails a slow attempt, which keeps the client's own request
deadline.

### Sign-in hand-off

The boot hands off to a DSM sign-in only when the caller cannot be verified:
no token, an EntryGate refusal (`session_required`, `admin_required`,
`app_privilege_denied`), a status without an identity, or every attempt
failing.

An `admin_required` from `app.status` is a refusal only when the App's entry
rule can refuse that way. The CLI writes the manifest's `entry` into the
generated entry. Under `entry: app-privilege` the entry gate refuses a
signed-in account only with `app_privilege_denied`, and it runs before route
permissions, so `admin_required` there means `app.status` itself is reserved
for administrators in `permissions.json`. The boot then mounts the App without
the status fields, as a DSM window does: `ctx.user` is unset, `ctx.lang` is the
DSM display language when DSM answered it, and nothing is cached. With
`entry: admin-only`, or without `entry`, `admin_required` stays a refusal and
non-administrators are not mounted.

A signed-in account the App refuses (`app_privilege_denied`, or
`admin_required` where it is a refusal) does not go to DSM: DSM's sign-in
cannot change that account, and on DSM 7.4.1 DSM's App start shows such an
account the desktop and the alias shows it DSM's sign-in form, both without a
reason. The entry shows its no-access page at once instead (see
[The entry's own pages](#the-entrys-own-pages)).

DSM may send the tab straight back to the entry page, for example for a
session the App does not accept while DSM still does. The boot keeps a
one-shot mark in `sessionStorage` when it leaves for DSM; a return with the
same sign-in (or still none) within `ENTRY_BOUNCE_WINDOW_MS` (60 s) shows why
the App cannot open (the App's refusal copy, or the session or unavailable
message) instead of leaving again. A reload, a new sign-in or a later return
goes to DSM once more.

### The entry's own pages

Instead of the App the entry can show one page of its own, in the language
`entryLocale` picks (see [Display language](#display-language)). It is the
SDK's notice page, the identity gateway's too (one source,
`spec/notice/notice-page.html`; see
[The no-access page](gateway-access.md#the-no-access-page)): a centred card
with the App's icon and name, a title, one text and the actions, in the UI
kit's DSM 7 look, dark when the browser prefers it in a page of its own and
light in a DSM window. The App's icon is the 72 px icon of its DSM launcher,
read from the package's `config` on the page's origin after the page shows
(only a relative PNG path inside the package); without it the page shows the
SDK's App symbol. The style sheet is a constructed sheet, which a page's
`style-src` does not restrict, else one `<style>` element; the page has no
`style` attribute and no inline handler. Each page has a way out, as native
buttons in a row that wraps on a phone (44 px targets, the kit's focus ring,
the browser's own keys):

| Page | `data-synopkgland-entry` | Actions |
| --- | --- | --- |
| No access (`app_privilege_denied`), Administrator account required (`admin_required`): who may use the App and what to ask an administrator, with its name | the code | Sign in with another account, Back to DSM |
| Sign in to DSM (`session_required`), sign-in unavailable (`auth_unavailable`) | the code | Try again, Back to DSM |
| This app could not open (`mount` threw; the boot still rejects) | `mount_failed` | Try again, Back to DSM |

- **Sign in with another account** sends DSM's own logout (`SYNO.API.Auth`
  `logout`, POST to the page's `webapi/entry.cgi` with the session's token in
  `X-SYNO-TOKEN`, never in a URL), clears the package's sign-in cache and the
  launch kept for DSM's sign-in, and then opens the page's own address
  without its query and hash. That page has no session, so it takes DSM's
  sign-in as on a first open (the portal alias or DSM's App start) and opens
  the App after it. The return address is built from the page's own URL;
  nothing in the query, the hash or another site can choose it. DSM's logout
  ends the session this browser holds for the address, so DSM's desktop in
  other tabs on the same address is signed out too; the page says so under
  the button. It opens the page even when DSM does not answer the logout.
- **Back to DSM** opens DSM's desktop, this origin's root, in the same tab.
  The page offers it only where the root is surely DSM: no `portal` declared,
  a page below the alias, a short path or a path page, or DSM's own ports
  5000 and 5001. An App with `portal` opened at the origin root on another
  port or host name may be on its own Application Portal port or host name,
  whose root opens the App again; there the action is left out.
- **Try again** reloads the page, which tries DSM once more.
- In a DSM window (a frame), DSM's desktop is around the page: it offers
  neither action for a refused account. DSM's account menu signs out, and the
  window's close button closes it.

The loading state draws nothing (the App mounts into an empty root), so it
has no text to translate. The fixed entry page the CLI writes says "This
page needs JavaScript" and "This page is not available. Reload to try
again" in English before the SDK runs; its bytes never change under the same
file name.

With `portal`, it first probes the alias (`/<alias>/`, or the
entry's own alias prefix). An active alias shows the App's branded DSM sign-in
and keeps the query across it, so the boot goes there with the entry's query
(without `launch`) and hash; a hash route such as `#/a/notes/42` also becomes
`?link=/a/notes/42` when `link` is absent, because DSM's sign-in replaces the
hash. An inactive (404) or unreachable alias, or one that has not answered
within `PORTAL_FALLBACK_PROBE_MS` (4 s), sends the visitor to DSM's App start
instead, with the App's launch intent preserved. Without `portal` the boot
goes straight to DSM's App start.

After the alias sign-in, DSM opens the App on the alias page as a DSM window,
not as the entry page, and that window's `ctx.launchParams` come only from
DSM's `launchParam`. So the boot also puts the launch on the alias URL as
`launchParam` (encoded as `dsmLaunchURL` encodes it); `?link=` stays for an
entry page that opens there. DSM's App start (`/?launchApp=…&launchParam=…`)
carries the same launch. Both carry the page's launch params, plus a hash
route as `route` when the query names none. On DSM 7.3.2, both sign-ins kept
`launchParam`, and the window opened at the route; an App following
`followLaunchRoute` needs nothing of its own.

### Sign-out

Without a host of its own, the entry's `ctx.host.signOut()` clears this
package's sign-in cache, signs out of DSM (`SYNO.API.Auth` `logout`) and then
opens the address the page shows, now without a session, through the
`navigate` option. The default reloads the page when the address is the one
it shows, hash route included, and otherwise uses `location.replace`;
replacing a page with its own address and a fragment would only move to the
fragment and leave the App signed in on screen. That page takes the same
sign-in hand-off as a first open without a session: the entry page
(`ui.launch: new-page`) and a short path go to DSM's App start, whose sign-in
opens the App again; a portal alias shows the App's branded sign-in. The App's
route survives either way. It opens the page even when DSM does not answer the
logout, so a sign-out that did not happen shows the App again rather than a
sign-in. `AppShell` offers this sign-out on the account wherever DSM draws no
account: a DSM window, and a page of its own on DSM's origin (`host` is
`standalone-web` and `dsmStandalone` is `true`). A page outside DSM and a native
shell, which keeps its own sign-in, show the account without it.

What a sign-in URL may carry:

- It stays on the entry's origin, at `/<alias>/` or `/`; no launch value
  chooses the host or the path, so a link cannot redirect off the NAS.
- `route`, `link` and the hash are kept only when `launchRoute` accepts them:
  one leading `/`, no `//`, `\` or control character, and the same once
  percent-decoded (`/%2F…`, `/%5C…`, `/%252F…` are refused). Anything else is
  dropped, not rewritten.
- A query value named like a session or secret (`SynoToken`, `_sid`, `sid`,
  `did`, `token`, `access_token`, `id_token`, `refresh_token`, `password`,
  `passwd`, `otp_code`, `secret`) is never carried.
- The route only picks the page the App shows. The App's router must treat
  it as navigation only: a launch route never confirms, saves or runs
  anything, and the next request still meets the CGI's session, entry policy
  and method checks. The status may return `lang` (DSM's
code, for example `cht`) and `locale` (for example `zh-TW`); missing language
falls back to the browser. These hints never authorize requests: the App CGI
checks the session, entry policy and method permissions each time.

The page keeps its entry URL: a reload opens the entry again, without DSM's
desktop. `rewriteToAlias: true` (with `portal`) restores the earlier
behaviour: after mounting, the SDK probes the alias and shows it in the
address bar only on success; a 404 or failed probe leaves the entry URL, and a
slow probe does not delay mounting. CGI, WebAPI and update URLs stay anchored
to the original entry URL either way.

DSM's sign-in, and DSM's redirect from an alias or a launch link to a url
launcher, drop the entry's query and hash. Before handing off to a sign-in,
the boot keeps the App's route (`link`, or a `#/…` hash route) and `intake`
in this tab's sessionStorage. The next entry boot in the tab that carries
neither restores them once, as `?link=`/`?intake=` in the address and in
`ctx.launchParams`; a hand-off older than `LAUNCH_HANDOFF_MAX_AGE_MS` (30
minutes) or malformed is dropped. A launch DSM forwards to the entry as
`launchParam` (including the per-character form a `type: "url"` launcher sends
via `WindowLauncher`) is read into `ctx.launchParams` too; the page's own
query wins, and `bootEntryPage` removes `launchParam` from `location.search`
via `history.replaceState` once resolved while keeping the hash and other
query parameters.

## Links and DSM Apps

`ctx.entryURL` is the App's address to share or bookmark, without a hash: the
short path on DSM's origin (`https://<nas>/<path>`) when the CLI passes
`shortPath` (a `ui.short_paths` entry, DSM 7.2 and later), otherwise the entry
page `/webman/3rdparty/<package>/app/launch.html`, below the alias prefix when
the page is. Add the App's route as `?link=/…`: DSM's sign-in keeps the query
but replaces the hash. An explicit same-origin `entryURL` option wins. The
short path exists on DSM's own server (5000/5001 and DSM's custom domain), not
on an Application Portal's own domain or port.

A page opened through that short path keeps it in the address bar. DSM's
redirect puts `spl-short=<path>` first in the query; when it names
`shortPath`, the boot removes it, adds `<base href>` with the entry page's
URL (unless the page has a `<base>`), and replaces the address with the short
path, the rest of the query and the hash before signing in. If the boot hands
off to DSM's sign-in, the tab's launch hand-off keeps the short path, and the
entry page DSM opens afterwards shows it again. A reload then opens the short
path. Package, CGI, WebAPI and update URLs stay anchored to the entry page,
and the App's relative URLs resolve through the `<base>`; code that reads
`location.pathname` sees the short path. While the App is mounted on its
short path (since 0.53.81), a URL it writes with `history.pushState` or
`history.replaceState` keeps the page's own path: a fragment (`#/devices`)
keeps the path and query, and a URL that the `<base>` would resolve to the
App's folder or entry page (`?view=x`, `''`, `launch.html#/x`) gets the short
path instead, so hash routers and router pushes stay on `/<path>` and a reload
works. A same-page link whose `href` is a fragment, and that the App did not
handle itself, sets `location.hash` instead of following the `<base>`. Code
that assigns `location.href` or calls `location.assign` with a relative URL
still resolves it against the `<base>`; set `location.hash` instead. The
short path wins over `rewriteToAlias`.
A page opened without the marker, or with another path's, keeps its URL.

### Prefix pages

A CLI declaration such as `ui.path_pages: {/reader/: reader}` can serve
the same HTML at `/reader/` and at a deep address such as
`/reader/book/chapter`. On the DSM origin, boot that HTML with
`bootEntryPage({ …, pathPages: ['/reader/'] })`. Set `ui.launch: new-page`
so the DSM App launcher uses the generated entry page. The CLI supplies the
declared prefixes to that launcher.

On a matching path, `ctx.entryURL` is the prefix, unless overridden by an
explicit same-origin `entryURL`. Use the browser's pathname to read the
current route. Preloads resolve against the HTML's asset base. CGI, WebAPI
and update URLs resolve against the DSM origin. The page keeps its address
after boot, even with `rewriteToAlias` enabled.

If the visitor needs to sign in, the boot opens the DSM App launcher and
keeps the full path, query and fragment in that tab's session storage.
After verifying the identity, the generated entry page opens that exact
URL once. The hand-off uses the same expiry as the other launch data and
only accepts a prefix in the package's current declaration.

A full page outside DSM's desktop has no `SYNO.SDS.AppLaunch`. Its browser
host opens DSM's launch link (`/?launchApp=…&launchParam=…`) in a new tab for
`ctx.host.openApp(appId)`, `openFileManager(path)` and `revealFile(path)`
(File Station's `opendir`/`openfile`, with the DSM window's shared-folder path
rule), and for `ctx.portal.openControlPanel()`. A native shell keeps its own
host. `ctx.portal.mountPanel(element)` renders the plain portal panel for UIs
without their own, as in a DSM window.

<a id="status-through-the-daemon-ingress"></a>
## Calls through the daemon ingress

An App whose manifest declares `daemon.ingress` gets
`daemonIngress: '/synopkgland/<Package>/'` in its generated entry options.
Its `app.status` reads, the first one at boot and the EntryGuard's background
checks through `ctx.call`, then go to the App's daemon at that path on the
entry's origin instead of starting a CGI process. A CGI process reserves its
whole fallback memory budget from the daemon, so on a NAS whose budget is
already held by running workers the CGI can answer `busy` to every status
read, while the daemon answers at once.

The request is the same JSON POST with the same cookie, `X-SYNO-TOKEN`,
same-origin mode, request deadline and abort signal. The daemon runs the same
SDK session, EntryGate and permission checks as the CGI; a reachable daemon
does not make a caller signed in. Its decoded reply is final: a refusal hands
off to DSM, and `busy` is retried at the ingress like a CGI `busy`.

Only a daemon that did not answer sends that read to the CGI: a network
failure, or HTTP 502, 503 or 504 from nginx. A 404 means DSM's nginx has no
such path (an older package, or an address whose server block lacks it), and
keeps every later call of the page on the CGI.

Business calls follow the same ingress: `ctx.call`, `ctx.batch` (one
envelope) and `ctx.files.endpoint`, the address an App's own uploads and
downloads use. They carry the same cookie and `X-SYNO-TOKEN` header (never a
query token) and get the daemon's checks and error envelope, so a refusal such
as a non-administrator call rejects with the same `{code, message}` as from
the CGI. A call that may write is sent to the CGI only when the daemon cannot
have seen it: HTTP 404, 502 or 503 from nginx (not a JSON reply). A 504 or a
broken connection may follow a run, so it rejects instead of running twice.
After a 502 or 503, `ctx.files.endpoint` names the CGI until the ingress
answers again; read it at each transfer. `synopkgland.describe` and the SDK's
`identity.*`, `executor.status`, `delegate.status` and `portal.status` stay on
the CGI, the same split as the CLI's `ctl`. The decision lives in the SDK's
plain `ingress-route.js`, which a CLI-generated DSM window can embed like
`batch.js`.

The path must be exactly `/synopkgland/<packageId>/` with the case-sensitive
package ID; anything else, a full URL included, throws before any request.
DSM serves it at the origin root, so a portal alias prefix is not added. The
value comes only from the generated options, never from the page URL. Without
`daemonIngress`, every call, batch and transfer uses the CGI as before.

## A shared context

`createAppContext(options)` is also available to a generated DSM window. Pass
the window's `host`, `appWindow`, `session`, `daemonIngress`, `fullPage`, `reopen`, `onLaunch`,
`launchParams`, `user`, `executor`, `portalAccess` and `webApi` when present.
Pass `uiUpdate` to retain a window's existing config/hash check when it does
not generate an entry page. `packageId` and `build` are required. `pageURL` is the original absolute URL
of the page; it defaults to `location.href`. `shortPath` and `entryURL` set
`ctx.entryURL` (see above). `requestTimeout` matches
the backend's request deadline in milliseconds. `messages` holds the App's
catalogs by locale, with English fallback and `{name}`/plural formatting.

The builder supplies the JSON client, batch, File Station session carrier,
translations and update check. It remembers a supplied signed-in user's
language hints. Without a supplied host it uses the native host when a valid
main-frame bridge exists, otherwise a browser host. Native cold URL values
are normalized with `nativeLaunchParams`; warm launch events are composed
with the supplied window subscription. Dispose subscriptions on unmount;
`ctx.host.dispose()` also removes all outstanding native/window subscriptions.
Entry boot reports an observed first contentful paint to the native shell.

## Go status handlers

Apps own `app.status`; adding the SDK does not replace an existing handler.
Use the SDK's request-aware helper when registering that route:

```go
api.HandleRequest("app.status", api.AppStatusHandler(packageID, version, nil))
```

Keep `app.status` authenticated in `permissions.json`. The helper reports the
verified caller, package/version and `lang`/`locale`. An App with additional
status fields can return `api.AppStatus` embedded in its own response,
preserving its existing fields; call the helper with the route's request and
params so the language hint below reaches it.

### Rust status handlers

A Rust App (`syno-pkg-land-app`) makes the same decision with
`app_status(ctx, params, package, version)`, which returns the same fields as
`api.AppStatus`:

```rust
app.method("app.status", |ctx, p| syno_pkg_land_app::app_status(ctx, p, ID, VERSION));
```

An App with status fields of its own adds `app_language(ctx, params)`'s
`(lang, locale)` to them. Both take the request's `params`, so the hint below
reaches them; there is no custom-language callback. A Rust App answers one call
per process, so step 2 below starts empty on every request, as a CGI does.

### Display language

With a nil `language`, `app.status` answers in the caller's DSM display
language (Personal > Display language), mapped to the SDK locales (`cht` →
`zh-TW`, `chs` → `zh-CN`, `enu` → `en`, `jpn` → `ja`, `krn` → `ko`, `ger` →
`de`, `fre` → `fr`, `spn` → `es`, `ita` → `it`). That table lives in
`spec/language/dsm-languages.json`; `scripts/dsm-languages.mjs` generates the
Go, Rust and TypeScript copies and its `--check` fails a stale one. Go and Rust
run the same decisions from `spec/language/app-status-cases.json`:

1. The entry page reads `SYNO.Core.UserSettings` and `SYNO.Core.Region.Language`
   from DSM on its own origin, with its own session, in one compound request,
   and sends the result as `app.status` `{"dsmLanguage": "cht"}`. A personal
   `def` uses the system language; only administrators can read it (others
   get DSM error 105), so their `def` sends `""`.
2. Without a hint, the backend answers the hint it last stored for that user
   in this process (at most 256 users). A CGI process starts empty on every
   request. The backend never reads DSM with the browser's session: DSM can
   revoke a session that another address replays (see
   [DSM session transport](dsm-session-transport.md)).
3. `def` with no readable system language, no hint, a language without an
   SDK locale, and every failure use the browser's first `Accept-Language`
   tag.

The values are display information; they never authorize a request.

A sign-in already in the entry cache mounts at once in its cached language and
reads the DSM language meanwhile; when DSM answered, it sends that hint to
`app.status` in the background. A different language replaces the cached one
and reloads the page once into it (at most once per language in a tab;
`reload` overrides the reload). After the user has pressed a key or pointer,
the open page stays and the next open shows the new language. An unreadable
DSM language or a failed status keeps the cached language and fails nothing.
So a cache written before the hint existed, or before the user changed DSM's
display language, follows DSM on the next open.

In the browser, `entryLocale` (in `ts/src/entry/language.ts`) makes the one
decision for the App's `ctx.locale` and for every page of the entry itself:
the locale `app.status` answered, else the account's DSM language (the
status's `lang`, or the account's own DSM setting read in step 1), else DSM's
default (the system language, when the page could read it: with a session
and for administrators; DSM shows nothing of it without a session), else the
browser. A DSM language without an SDK locale is skipped. So a refused
account sees the no-access page in its DSM language, and a page without any
session in the browser's.

A non-nil `api.AppLanguage` replaces steps 1–2 with the App's own preference
(a DSM code or a BCP 47 tag). It receives the request; an empty result or an
error uses the browser's language. `app.status` never fails because a
language could not be read.

## Sign-in caches

`createSignInCache(namespace)` stores optional display hints in localStorage.
Use a package-specific namespace. Its API is:

```ts
const cache = createSignInCache('ExampleApp')
cache.set('home', token, {label: 'Example'}, user)
const value = cache.get('home', token, isHomeSnapshot, user)
cache.remove('home')
cache.clear()
```

The validator is a type predicate. A different sign-in/account, invalid data,
or unavailable storage reads as a miss. `clear()` removes only this namespace.
Only a non-cryptographic fingerprint of the token is kept, for display-cache
separation on both HTTP and HTTPS. It must never establish identity or access.
Do not cache credentials or sensitive record contents. The default entry
host's sign-out clears this package's cache; a custom window host must clear
its own cache when signing out.
