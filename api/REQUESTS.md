# App CGI requests

Since 0.9.9. The key words MUST, MUST NOT, SHOULD and MAY are to be
interpreted as described in RFC 2119.

The Go `api.Server` answers the App's browser page behind the package CGI,
for a Go App and, through the bridge runtime, for a Python, Node or Rust App.
Every App MUST answer each case in `../testdata/golden/api.jsonl` byte for
byte; `golden_test.go` writes the file and `../bridge/golden_test.go` replays
it through each language.

## Origin guard

App entry admission precedes route permissions, including public App routes,
batches and transfers. Only an App without an entry floor can dispatch a public
business route with an anonymous caller. The SDK's fixed identity ceremony
remains reachable for sign-in. See [App entry enforcement](../docs/app-entry-access.md)
for the packaged policy, audit and local IPC boundaries.

DSM's SynoToken does not protect the CGI against cross-site requests. It is
one value for the whole session, and with DSM's "Improve protection against
cross-site request forgery attacks" off every session shares one placeholder
token that DSM does not check. The JSON content type forces a CORS preflight,
which DSM never answers, but a form post or an upload needs none. The server
therefore asks the browser where each request came from, before it reads the
body or authenticates:

1. When `Sec-Fetch-Site` is present, only `same-origin` passes; anything else
   (`same-site`, `cross-site`, `none`) is `cross_origin`. A page cannot set
   this header, so it also decides behind a reverse proxy that rewrites
   `Host`. Another port of the NAS, such as another App's Application Portal
   entry, is `same-site` and refused: cookies do not separate ports.
2. Otherwise `Origin`, else `Referer`, MUST name the request's host: the
   `Host` the CGI received, or the first `X-Forwarded-Host` value a reverse
   proxy set. A page cannot send either header cross-site without the
   preflight. The source must use HTTP(S), without userinfo or a fragment, and
   match the complete host and port. Origin must not carry a path or query;
   Referer may. Repeated source headers and invalid ports are refused. A
   scheme difference emits a fixed warning and remains allowed because a
   TLS-terminating proxy can hide it. HTTP remains available. An opaque
   `Origin: null` or an unparsable value is `cross_origin`.
3. A request with none of the three headers is `origin_required` unless its
   method is GET or HEAD. Every current browser sends `Origin` on a POST; a
   script that calls the CGI MUST send it too. A GET download without them
   passes, as a download does not change state.

An Application Portal entry on its own port or host serves the App's page
and its CGI from that same origin, so rule 1 or 2 holds there as on DSM's own
port.

The standalone identity transport (`identity.Service.Wrap`) applies the same guard first, to its own
`identity.*` methods, to business requests and to transfers, and answers the
same codes.

## Deadline

A request has one deadline, 300 seconds unless the App sets another
(`api.WithRequestDeadline(handler, api.Timeout(d))`). The server keeps a
deadline it finds and applies 300 seconds only to a request without one. A
cooperative handler that returns its context error at the deadline answers
`request_timeout`; a request the
browser canceled answers `request_canceled`. The TS client waits two seconds
longer than the deadline (`clientTimeout(ctx.requestTimeout)`), so the
server has time to reply before the client stops waiting. These are SDK budgets,
not guarantees about a proxy outside the App.

Move NAS operations of uncertain duration to the existing package-account
background worker. Return the admitted job ID promptly and poll its authorized
status/result. A queued or running job means "still working"; elapsed time alone
does not make it failed. See [request deadlines](../docs/request-deadlines.md)
for the audited limits and [background results](../docs/background-results.md)
for submission, progress, cancellation and recovery.

## Error codes

Refusals travel as `{"success":false,"error":{"code","message"}}` with HTTP
200. Clients MUST match on `code`.

| Code | Meaning |
|---|---|
| `cross_origin` | Another site, port or opaque origin sent the request |
| `origin_required` | A request that changes state proved no origin |
| `request_timeout` | The handler passed the request deadline |
| `request_canceled` | The browser went away before the reply |
| `idempotency_conflict` | The `Idempotency-Key` was used for a different method or params |
| `idempotency_in_progress` | A call with the same `Idempotency-Key` is still running |
| `idempotency_unknown` | An earlier call with the key ended without a recorded reply |
| `idempotency_result_too_large` | The first call finished; its reply was too large to keep |
| `idempotency_unavailable` | The key store cannot be used; nothing ran |

## On-behalf attribution

Since 0.53.80. A system that calls an App with a DSM administrator's session
for someone else (a fleet controller acting after a person confirmed an
operation) MAY send

    X-Synopkgland-On-Behalf: {"via":"controller","actor":"alice","ref":"op_123"}

- `via` (required): the sending system, `^[a-z][a-z0-9-]{0,31}$`.
- `actor` (required): the person who confirmed, 1 to 128 bytes of UTF-8
  without control or bidirectional formatting characters or surrounding space.
- `ref` (optional): the sender's reference, `^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`.

The value is at most 512 bytes and one JSON object with exactly these member
names, each once.

The server reads it only after every access decision and only when the
request was authenticated as a DSM administrator. It is then audit data for
the call: `Caller.OnBehalf()` (also through `api.HTTPCaller` in raw HTTP
handlers), `Outcome.OnBehalf` for `api.WithObserver`, and `ctx.on_behalf`
for a bridge App (`ctx.onBehalf` in Node). `OnBehalf.String()` is
"via controller, confirmed by alice, ref op_123" and `OnBehalf.Fields()`
gives `on_behalf_via`, `on_behalf_actor` and `on_behalf_ref` for the App's
audit entry. The SDK does not verify `actor`; it is what the administrator's
system says.

It never grants or changes anything: permissions, entry rules, `User()` and
`Admin()` stay those of the administrator's session, and Apps MUST NOT use it
for a decision. Any other caller's header, and the header on a public route,
is ignored and not parsed. An administrator's malformed or repeated header
refuses the request with `bad_request`, so the sender learns at once that its
attribution was not recorded, rather than a write running without it.

## Idempotency keys

Since 0.53.80. A client that may need to retry a write MAY send
`Idempotency-Key: <key>`, 1 to 128 characters of `[A-Za-z0-9._:-]` starting
with a letter or digit. The server applies it only when the App enabled it
(`Server.EnableIdempotency` on a server from `NewServerWithOperations`; the
bridge runtime enables it when the App ships its operation registry) and only
to a single call of a method whose operation `effect` is `write` or
`destructive`, by a signed-in caller. Elsewhere it is ignored, as by older
SDKs: read methods, public calls, SDK methods and Apps without it.

- The first call runs. Its reply, success or refusal, is stored with the
  caller, method and the SHA-256 of the canonical params (`api.DigestJSON`)
  for 24 hours, and answered with `Idempotent-Replayed: false`.
- A repeat by the same caller with the same key, method and params does not
  run: it answers the stored reply with `Idempotent-Replayed: true`.
- The same key with another method or params is `idempotency_conflict`.
  Keys belong to the caller; another user's equal key is a different call.
- While the first call runs, a repeat is `idempotency_in_progress`. If that
  call ended without a stored reply (the process died), a repeat after its
  deadline plus one minute is `idempotency_unknown`: check the App's state
  before retrying with a new key.
- A reply over 64 KiB is kept as its size and SHA-256 only; a repeat answers
  `idempotency_result_too_large` with `details.bytes` and `details.sha256`.
- A timeout or cancellation is stored like any reply (`request_timeout`), so
  a repeat reports it instead of running the write a second time.
- A malformed or repeated header on a write is `bad_request`. A key on a
  transfer, raw HTTP or response-writing write method, or on a batch that
  includes a write, is `bad_request`. Nothing runs.

Replies live in a private 0700 directory of the App
(`<data>/idempotency` for bridge Apps), one 0600 file per caller and key.
Creating the file claims the key, so the CGI and a daemon ingress run one key
once. At most 1024 keys are kept; the oldest finished ones go first. A
directory that is a symlink, belongs to another account or is readable by
others makes keyed writes `idempotency_unavailable`.
