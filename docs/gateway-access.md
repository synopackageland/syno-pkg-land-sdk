# Gateway access failures

An explicit App `entry` is the admission floor for proxied traffic, including
OIDC mode, uploads and WebSocket upgrades. Fixed `upstream_auth_paths` delegate
only the listed upstream prefixes to the App's own authentication. Public
gateway/upstream access cannot combine with explicit entry. See
[App entry enforcement](app-entry-access.md) for the access-path inventory.

## Upstream-authenticated paths

Declare prefixes in the package manifest:

```yaml
entry: admin-only
identity_gateway:
  # Keep the App's existing sdk, mode, upstream, listen and adapter fields.
  upstream_auth_paths: [/rest, /share]
  passthrough: [/rest, /share]
```

The corresponding gateway JSON field is `upstream_auth_paths`; direct Go
configurations use `Config.UpstreamAuthPaths` or `FrontConfig.UpstreamAuthPaths`.
The field accepts 1-16 nonoverlapping, case-sensitive absolute prefixes of at most
512 characters. Use URL unreserved characters and `/`. Root, empty values, dot
segments, repeated slashes, percent encodings, backslashes, query/fragment
delimiters and wildcards are rejected. `/_sso` and `/_spl` are reserved. `/rest`
and `/rest/` both match `/rest` and descendants, never `/restore` or `/REST`.
The gateway decodes requests once before matching and rejects ambiguous dot
segments, encoded separators, nested delimiter escapes and repeated slashes.

Each listed prefix directly proxies to the upstream without DSM admission,
gateway identity injection, login redirects or response rewriting. The proxy
preserves upstream credentials, request bodies, queries, conditional headers and
upstream responses. It removes DSM cookies, gateway cookies, SDK `spl_session_*`
cookies, and configured or reserved identity headers, including client-supplied
spellings. Normal reverse-proxy forwarding headers and hop-by-hop handling still
apply. Readiness, upload limits and blocked Shared Folder activation still apply.

Permanent and optional passthrough must be fully contained in the declared
prefixes when this field is present. Optional passthrough remains default-off and
retains its enable/disable checks and stream cancellation. With explicit entry,
passthrough without this declaration is rejected. All other paths retain DSM
entry admission, including WebSocket and upload paths. The OIDC issuer and SDK
RPC methods keep their independent entry policy; an upstream prefix cannot
exempt a method from `permissions.json` or the SDK registry.

**Security:** these paths are only as strong as the upstream's own authentication,
authorization, CSRF and WebSocket policy. The declaration also covers browser
requests to these paths. Upstream-public share links remain public; DSM logout
does not revoke upstream tokens, sessions or active connections.

The CLI requires SDK sources containing `UpstreamAuthPathsVersion = 1` and links
the static entry policy digest into the gateway. Editing the entry mode,
upstream-auth paths or passthrough settings without rebuilding refuses startup
and CGI loading. Build with matching SDK and CLI releases with gateway access support.

A path-ingress App can serve these paths, including a WebSocket, from its private IPC
socket instead of a TCP port; see [Unix socket upstream](path-ingress.md#unix-socket-upstream).

The identity gateway distinguishes DSM authentication from App admission. A
verified DSM session does not grant administrator or admitted-group membership.
The authorize CGI returns `access_denied` for admission refusals, including DSM
App privilege denial, and the
gateway renders a policy-specific explanation without a retry link or automatic
redirect. It checks membership again when redeeming the assertion and on each
protected App request, so demotion takes effect on the next request.

| HTTP | Gateway error code | Message key | Recovery |
| --- | --- | --- | --- |
| 403 | `dsm_admin_required` | `gateway.admin_required` | Use an account admitted as a DSM administrator |
| 403 | `dsm_group_required` | `gateway.group_required` | Ask the DSM administrator about App access |
| 403 | `dsm_app_privilege_denied` | `gateway.app_privilege_denied` | Ask the DSM administrator to grant this App's privilege |
| 401 | `dsm_sign_in_required` | `gateway.sign_in_required` | Sign in to DSM at this address, then retry |
| 503 | `dsm_verification_failed` | `gateway.verification_failed` | Choose **Try again** to start a fresh verification |

Transient DSM verification errors retry with jitter while the request waits,
within the shared five-minute operation allowance and the request context.
The authorize CGI makes at most four attempts.
Identical active session checks share a retry stream. Definitive denials never
retry. See [verification behavior](identity-gateway.md#dsm-sign-in-and-stopped-services).

A failed membership lookup is a verification failure, not evidence that the
account lacks permission. Backend error details are never returned to browsers.
The CGI carries App privilege refusal as `error=access_denied` with the fixed
`error_reason=app_privilege_denied`, so it is not mistaken for administrator or
group policy. This applies to OIDC, header, token and gateway-only modes. Silent
OIDC still returns the standard `access_denied` protocol error.

For navigations, a missing gateway session first redirects to the DSM authorize
CGI. Its result page always uses HTML. Later navigation failures use the same
HTML page; protected API requests instead receive JSON:

```json
{"error":"dsm_admin_required","message_key":"gateway.admin_required","message":"Only members of the administrators group can use Reader. Open it with an administrator account. If you do not have one, ask an administrator"}
```

HTML exposes `data-error-code` and `data-i18n` attributes. Codes and keys are
stable; applications should not parse translated text. The gateway embeds its
own catalogs because it operates before the App frontend loads. The refusal
texts (`admin_required`, `app_privilege_denied`, `group_required`: who may use
the App and what to ask an administrator, with the App's name) and the action
labels are the entry page's own, generated from `ts/i18n/authorization` (see
[The no-access page](#the-no-access-page)). It supports the SDK's nine
locales: `en`, `de`, `es`, `fr`, `it`, `ja`, `ko`, `zh-CN`, `zh-TW`.

The page speaks the account's DSM display language once DSM verified the
account, and the browser's `Accept-Language` before that or when DSM's is not
known. The authorize CGI's bootstrap page, on DSM's origin with the browser's
session, reads the language as the entry page does (the account's own
setting, else DSM's default where the account may read it; "def" follows the
browser) and posts it with the SynoToken; the read is bounded to 1.5 s and a
failed read signs in as before. The CGI keeps only a DSM code with a shipped
locale and passes it back with a refusal (`lang=`) or inside the sealed
assertion; the gateway keeps it with its session for later refusals. It is a
display hint only: it never decides access, and the backend never reads DSM
with the browser's session.

### The no-access page

The gateway's pages (no access, sign-in, App starting, App stopped, no DSM
address) are the SDK's notice page, the same page the entry shows: one
source, `spec/notice/notice-page.html`, generated into
`idgateway/notice_page.gen.go` and `ts/src/entry/noticePage.gen.ts` by
`scripts/notice-page.mjs` (its `--check` runs in the gates). A centred card
with the App's icon and name, a title, one text and the actions; the UI kit's
DSM 7 colours, pill buttons and focus ring; dark when the browser prefers it;
44 px targets and a column of full-width buttons on a phone. The CSP allows
only the page's style sheet (hash), the embedded `data:` icon and, where the
page has one, its own constant script (hash); there is no inline event handler
and no remote source.

A refused account gets:

- **Sign in with another account**, only where the App is on DSM's own origin
  (a path ingress App, `/synopkgland/<package>/`) and the gateway has a
  sign-out (not the OIDC provider). It signs out of DSM (`SYNO.API.Auth`
  `logout`, a same-origin POST with the session's SynoToken in
  `X-SYNO-TOKEN`), drops the gateway's session (`POST _sso/logout`, which
  checks `Origin`) and opens the App's own address, which starts DSM's
  sign-in; after it the App opens for the new account. The note under the
  button says that DSM in this browser is signed out too. The button is
  hidden until its script runs.
- **Back to DSM**, where the gateway knows DSM's address: DSM's port on the
  same host, or the published external DSM origin.

An App on its own port or host name is another origin than DSM: its page
cannot read DSM's SynoToken or send DSM's logout, so it offers only **Back to
DSM**.

Security notes for **Sign in with another account**:

- Only a press on the page's own button signs out. Every step is a POST:
  DSM's logout needs the session's SynoToken in a header, which only a page on
  DSM's origin can read; the gateway's sign-out refuses a request whose
  `Origin` is not the App's. No GET signs out, and another site cannot
  trigger either step; `frame-ancestors 'none'` keeps the page out of frames.
- No token is put in a URL, a form field or storage.
- The return address is the App's own root (`<ingress path>/`), written by the
  gateway from its configuration. Neither the query nor another site can
  choose it.
- Trusted: DSM's verification of the session in the authorize CGI, the
  gateway's configuration and its sealed assertion. Not trusted: the query of
  the return (`error`, `lang`), which the gateway takes only with the
  browser's own transaction and uses for display; a `lang` without a shipped
  locale is ignored.

Silent OIDC (`prompt=none`) keeps protocol redirects with the original state:
`access_denied`, `login_required`, `temporarily_unavailable`, or `server_error`.
Interactive denial displays the gateway explanation. No refusal issues a new
gateway session or OIDC code, or reaches the upstream App/token adapter.

Gateway session expiry still triggers DSM verification. This does not change
the gateway's existing DSM-session lifetime or revoke an App's independent
native sessions on explicitly configured passthrough routes.


## Optional native-client access

`optional_passthrough` declares fixed App-authenticated prefixes, separately from
permanent `passthrough`. For example, the CLI manifest can declare:

`<sdk-version>` is a placeholder, not manifest syntax. `synopkgland init` copies compatible SDK pins from the locally installed templates. For a manual configuration, query `npm view @synopackageland/sdk version`, replace the placeholder with that exact release, and keep all App SDK declarations (including Go, Rust and frontend dependencies) aligned. Run `synopkgland check` with an up-to-date CLI before building.

```yaml
identity_gateway:
  # Keep the App's other gateway fields.
  sdk: <sdk-version>
  upstream_auth_paths: [/dav, /api/mobile]
  optional_passthrough:
    mobile:
      prefixes: [/dav, /api/mobile]
```

Every entry defaults off; there is no manifest switch to enable it. Prefixes
match whole segments, cannot include the root or `/_sso`, and cannot overlap
other optional or permanent passthrough prefixes. The gateway rejects ambiguous
paths (dot segments, encoded separators, nested delimiter escapes, repeated
slashes and backslashes). WebDAV `Destination` must stay on the same origin and
inside the same declared entry. Ordinary spaces, Unicode and literal percent
file names are supported. Other paths retain the existing DSM admission policy.

Apps register `cfg.OptionalPassthroughRoutes()` on their existing SDK API/CGI,
where `cfg` is the same loaded gateway `Config`. Both
`gateway.passthrough.status` and `gateway.passthrough.set` are immutable
administrator-only SDK methods. `status` takes no parameters; `set` takes only
`{"id":"mobile","enabled":true}`. Do not expose an unprotected alternate control
endpoint. Show the switch only to administrators. Before enabling it, explicitly
warn that these paths bypass DSM sign-in, rely solely on the App's own account
credentials, and let external clients read/write files authorized by that App.
The App account also needs its native WebDAV/API permission. Users can disable
access at any time. Do not inject a shared credential or claim DSM logout revokes
the App's native credentials.

The SDK atomically replaces a private 0600 `passthrough-<id>.json` boolean in the
existing 0700 `state_dir`, then sends SIGHUP to `gateway.pid`, checking that the
Linux process has the same nonroot UID. No new port, root helper, socket or
process restart is needed. Each reload replaces a context and cancels active
optional requests (including streams); switching any entry interrupts all
optional requests. Permanent passthrough is unaffected. State survives gateway
restarts; uninstall retention follows the package's existing data policy.

Closing blocks the next optional request with 403 **before DSM authentication**,
even for an administrator session and before SIGHUP is handled: admission also
checks the private state file. Missing, malformed, symlink or nonprivate state
files fail closed. Opening requires a successful reload. A failed signal returns
an error and writes disabled state. Responses report `configured_enabled` and
`reload_requested`, not a reload acknowledgement. After enabling, a client may
briefly receive 403 until the signal is handled. Changes to the fixed manifest
prefixes require rebuilding/restarting the gateway; changing the boolean does not.

Build with matching SDK and CLI releases with gateway access support. With explicit App entry, contain all
optional and permanent passthrough in `upstream_auth_paths`.
