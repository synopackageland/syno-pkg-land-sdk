
## Upstream: unix socket by default

New builds point the gateway at `unix:/var/packages/<Package>/var/run/<name>.sock`,
the App's private SDK IPC socket. A TCP loopback upstream is reachable by every
local process, which can skip the gateway and, in header mode, send forged
identity headers. Header mode over TCP still starts but logs a warning. See
[Why unix is the default](path-ingress.md#why-unix-is-the-default).

## Provider-only OIDC

`mode: oidc` with `upstream_access: public` delegates App routes to upstream
authentication while `access` still protects DSM OIDC issuance. Native clients
need no gateway cookie or browser Origin. The issuer still requires DSM sign-in
and App Privileges; upstream must enforce its own authentication, CSRF and
WebSocket policy. See [the design and security boundaries](provider-only-oidc-design.md).
Use matching SDK and CLI releases for this field.

## Native OIDC browser navigation

`oidc.browser_redirect: {}` opts into per-request browser origins for SDK/CLI
0.24. Optional `html_paths` and `same_origin_referrer` configure HTML behavior.
No host list is accepted or stored in the SPK: users can open the same install
by IP, hostname, DDNS or a new DNS alias. Each request must use a syntactically
valid IP/DNS authority and the declared gateway scheme/port; forwarding headers
cannot select the destination. DSM native ingress uses its HTTPS port.
Host selects only this browser response's navigation URL, never an upstream
dial target or an authorization decision. DSM admission, transaction origin
and browser binding, exact redirect registration and PKCE remain required.
Gateway cookies are host-only. This does not make public upstream routes a
network security boundary; upstream retains its authentication/CSRF duties.
Use trusted DNS and TLS, as a user signing in on an attacker-controlled origin
exposes that origin's session to its owner. Rewritten responses use no-store
and remove validators/digests; issuer/discovery never depend on Host.

Location redirects and declared `rewrite_json` fields retain their existing
rewriting. Optional `html_paths: ["/auth/redirect"]` additionally rewrites only
exact upstream GET/200 HTML responses, including percent-encoded and escaped
authorization URLs in inline scripts. Only the fixed loopback `/authorize`
endpoint becomes this request's `/_sso/authorize`; query bytes are preserved.
HTML is bounded to 1 MiB, uses identity encoding and must not be a download.
Unsupported content fails explicitly. Changed responses are not cached and
stale validators/digests are removed. CSP is preserved; consumers using hashes
of rewritten inline scripts need an upstream-compatible policy.

For native forms whose upstream `no-referrer` policy makes browsers send
`Origin: null`, `same_origin_referrer: true` sets `Referrer-Policy: same-origin`
on only the declared HTML paths. Include the form page as an exact `html_paths`
entry. The default preserves the upstream policy. Referrers still never leave
the origin; null/foreign Origin requests remain rejected by the gateway.

Discovery, issuer and ID token `iss` stay fixed on loopback, as do token,
userinfo and JWKS. Server-side discovery caches remain valid. Redirect allowlists,
PKCE, client authentication and browser-bound DSM transactions are unchanged.
This requires matching SDK and CLI support.

Server-managed OIDC consumers that already redirect to their provider should
leave `browser` unset. `oidc.native_login: true` opts into #37's native DSM cold
sign-in/resume independently of HTML/SPA script injection. The matching CLI
retains bounded launch parameters; the SDK classless Compose entry also accepts
only a typed JSON `launchParam` containing `ssoResume` (with the former query
form accepted for compatibility). The value is a transaction and declared public port, or an external-origin
index with two persistent revisions (see [external access](external-access.md)). DSM URL launchers may serialize a string as contiguous character indexes;
the entry normalizes exactly one bounded ASCII layer before reconstructing the fixed
same-origin authorize CGI and gateway return path, never a caller-supplied URL.
A second absent DSM session still fails visibly rather than redirecting again.
Normal entry without a resume parameter is unchanged.

The gateway overwrites `X-Forwarded-Host`, `X-Forwarded-Proto` and
`X-Forwarded-Port` from the validated public request authority (default 80/443).
Applications can generate their native OIDC callback/logout URLs on a dedicated
nonstandard gateway port without trusting a client-provided forwarding header.

`OIDCConfig.Browser` opts into native SSO entry with fixed `start`, exact
`login_paths`, `callback_paths` and an optional `completion_query` presence
marker. The browser script observes History API transitions, invokes the native
SSO start, and restores only a bounded local destination. It never reads/writes
upstream tokens, credentials or localStorage. Upstream callbacks own their own
protocol. A callback marker value is never read. Native non-HTML responses and
downloads are unchanged; HTML must permit the same-origin script through CSP.
The gateway does not weaken CSP. Oversized/compressed/unrecognized HTML fails
explicitly. Tab sessionStorage is required for automatic navigation; otherwise
the native login remains available. Pending state expires after two minutes.

With the corresponding CLI wrapper, `AuthorizeCGI.LoginApp` resumes a cold DSM
login through a fixed App launch. The launch parameter carries only the bounded transaction ID and a declared
gateway port, or a revision-bound external-origin index. The generated window constructs the
same-origin authorize CGI URL; caller-provided URLs are never navigated. A second
missing-session response fails visibly instead of repeating the login redirect.
Gateway transactions expire in five minutes and remain browser/origin-bound.

A classless url launcher resumes the same way without a window class: DSM
forwards the launch parameter to `sso/open.cgi`, which accepts only one
`ssoResume=<transaction>:<declared port>` or
`ssoResume=<transaction>:x<n>:<r1>.<r2>` value and redirects to the
same-origin authorize CGI. External tokens are passed unchanged and checked
against the current accepted origins and both durable revisions; stale tokens
fall back to local sign-in. This applies when `oidc.native_login` is set or an
`oidc.browser` bridge is configured; any other resume request is refused.

## Fixed menu destination

`launch_path: /#/sso?identifier=fixed-organization` selects a fixed local App
URL when the DSM menu opens the classless gateway entry. Paths, queries and SPA
fragments are supported. The default remains `/`. Use matching SDK and CLI releases for matching launcher and runtime support.

The menu probe, continuation links and DSM sign-in bootstrap retain the fixed
query and fragment. The fragment stays in the browser's navigation URL; it is
never added to the token POST body, a server query parameter or the ping request.

The target is trusted package configuration, never a caller-supplied return URL.
On the LAN and any DSM address not known to the App or NAS Remote Connect, the
launcher retains the DSM hostname and declared public gateway port. From a
Connect or manual DSM address it opens the App's matching external address
instead, or explains why it cannot; see
[DSM menu destination](external-access.md#dsm-menu-destination). It rejects
absolute/network URLs, backslashes, control characters, dot segments and reserved
`/_sso` paths. Existing sign-in transaction resume continues to use the issuer
root and the exact callback, independently of this destination. OIDC client,
PKCE, App Privileges and upstream authentication are unchanged.

Use an upstream's documented native entry route. This does not inject scripts,
patch upstream UI, create an App session or unlock encrypted data. App-specific
query/fragment behavior and any App open-redirect parameters remain the App's
contract and must be tested. Ingress without native TLS still shows the existing
direct-access notice with the fixed destination as its continue link.

## Public origins

See [external access](external-access.md) for the SDK policy, file contracts,
public sign-in continuation and the heartbeat, streaming, upload and WebSocket
requirements for App authors.


## DSM sign-in and stopped services

Every protected gateway mode resumes cold DSM sign-in automatically through the
package's fixed DSM launcher and authorize CGI. Resume tokens contain only a
bounded transaction and declared port or configured-origin revision. A second
failed sign-in attempt remains a refusal rather than a redirect loop. Public
upstream paths keep their declared authentication behavior.

Concurrent requests carrying the same gateway session share verification that is
still in progress. Completed permission results are never cached: the next
request checks DSM again. Each waiter independently checks the account name,
session expiry, client address and revocation after waiting. Disconnecting one
request does not cancel other waiters; disconnecting the last cancels the shared
work. Transient verification failures (connection refused/reset, single-attempt
network or native timeouts, temporary resource/busy errors, truncated native
or NSS responses, and a native role or privilege bridge exiting without a
decision) retry automatically while the browser request waits. Retry
spacing grows from 250 ms to at most 8 seconds with equal jitter. All attempts
share the five-minute operation allowance and each attempt may use its remaining
time; no shorter attempt deadline cuts off a slow DSM check. Request cancellation
stops its waiter immediately. The authorize CGI makes at most four attempts
across session verification, admission, and UID resolution. The localized
failure page offers **Try again** to start a new authorization transaction for
the original navigation or interactive OIDC request. In-flight CGI checks with
identical session carriers and client address share work within the handler
process. Separate CGI processes have separate in-flight state.

Invalid or expired sessions, missing accounts, administrator/group/App privilege
denials and invalid assertions are definitive and never retried. Unknown errors
and invalid native protocol responses fail closed without retry. The role and
privilege bridges share one exit code for unavailable decisions, including
permanent setup problems, so that code also has a four-attempt limit during
gateway admission.
Retry and final CGI failure logs use fixed stage names and error classes.
Retry events also include the attempt number.

Resource retries and active
WebSockets retain their checks of the administrator role injected into the App.
Asset reads also wait for resource and upstream-header capacity, retaining the
existing active-work bounds. Admission is checked again after the header wait;
an expired or revoked session cannot reach the App when a busy slot becomes free.

An admission refusal includes `X-Synopkgland-Error-Stage: admission`. API and asset
requests receive the existing JSON error codes, including
`dsm_verification_failed` when DSM cannot establish permission; navigation gets
the localized error page. An error response never masquerades as JavaScript or
CSS. `app_starting` identifies readiness or upstream availability separately.

The CGI checks the local gateway listener before presenting sign-in. A stopped
service returns localized `app_not_running` with Package Center Run or Repair
instructions. Registry endpoint probes remain advisory and never write Repair
advice into DSM's package-operation result. Container Manager owns the actual pull
result, including configured mirrors and cached images.

Service workers require a certificate the browser trusts. A self-signed NAS
certificate may prevent service-worker registration even when the app itself
opens; the SDK does not weaken browser TLS checks.

### Custom DSM ingress base

`ingress_path` defaults to the package's `/synopkgland/<package>/` namespace.
The CLI may explicitly select `/my-app/` or nested lowercase segments. The SDK
validates this form with the same reserved-prefix rules as the CLI; it does not
change DSM entry, upstream authentication, OIDC callback scoping, cookies or
WebSocket admission. Root `/` is unsupported. The CLI's install checker calls
`CheckIngressOwnership` before DSM acquires the package-owned web-config resource.
No App root process or global route configuration writer is added.

### Cold sign-in and explicit retries

A signed-out browser navigation checks the DSM session on the configured DSM
origin. A missing session opens DSM sign-in with the package launcher and an
opaque resume token. Public App origins use the published external DSM origin;
the App's original local path and query stay in its browser-bound transaction.
After sign-in, the launcher resumes the transaction with `login_attempt=1`.
A failed resumed check stops on a branded, localized failure card instead of
opening DSM again. The Sign in action creates a fresh transaction and preserves
the original App destination, including an OIDC request. It never links only to
the DSM root. Permission denials offer Back to DSM and, for a path ingress
App, Sign in with another account (see
[The no-access page](gateway-access.md#the-no-access-page)).
Non-navigation API requests continue to receive JSON errors.

The standalone card is the SDK's notice page, the entry page's too, with a
CSP style hash. App identity comes from local package metadata; its PNG icon
is embedded so a signed-out page does not need to fetch protected frontend
assets. Rebuild
packages to pick up gateway changes: the SDK does not update installed helpers
at runtime.

## Apps requiring a secure context

An App that needs WebCrypto or other secure context features can declare
`identity_gateway.secure_context: required` in its package manifest. This works
for Compose and standalone gateways without changing upstream App code. Use
the latest SDK and CLI; `check` and `build` reject a selected SDK source that
lacks HTTPS guidance support. Omit the field to preserve ordinary HTTP access.

HTTP top-level GET navigations receive a localized SDK page with status 403
and an explicit HTTPS link, without an automatic redirect or sign-in attempt.
Other HTTP App requests, including resources, APIs and iframe navigations,
receive status 403 and JSON error `https_required`. HTTPS requests retain the
normal entry and upstream authentication behavior. The package health ping
remains available for launcher readiness checks.

The gateway uses its authenticated ingress scheme, or the public listener's
scheme for a direct connection. It never trusts client-supplied forwarded
scheme headers or mistakes the private ingress TLS connection for browser TLS.
A path ingress link keeps the current hostname and uses only an actual,
unambiguous DSM HTTPS port declaration, opening `/webman/` with the package's
`launchApp`. A direct gateway link uses its declared HTTPS listener. Neither
link forwards the request query or fragment. If the HTTPS port is unavailable,
the page shows instructions to reopen DSM over HTTPS and ask an administrator
for the address; it never guesses a port or calls administrator-only APIs.

For DSM path ingress, the gateway first reads the integer `ssl.port` from
`/usr/syno/etc/www/DSM.json`, including a default or customized port. If that
source is unreadable or malformed, or has no usable port, it falls back to a
unique `secure_admin_port` in `/etc/synoinfo.conf`. An absent, null or false
`ssl` section, or an explicit zero HTTPS port, suppresses the link even if
synoinfo still declares a port. `ssl.redirect: false` disables automatic HTTP
redirection only and does not suppress the HTTPS link. DSM 7's normal settings
declare an HTTPS port without a separate HTTPS enable flag; this discovery does
not probe network reachability or change DSM settings.
