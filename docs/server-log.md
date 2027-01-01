# Server log

One shared way for an App and the SDK to write the App's server log. Go:
package `serverlog` and `api.WithServerLog`; browser: `errorRef`,
`withErrorNumber` and `ServerLogSettings` in `@synopackageland/sdk`.

## Rules

1. **Normal work writes nothing.** Success lines only for a service start,
   stop and version (`serverlog.Started`, `serverlog.Stopped`), recovery
   after a fault (`serverlog.Recovered`, `serverlog.JobRecovered`) and one
   summary when a large background job ends (`serverlog.JobFinished`).
2. **A failure or a slow request writes exactly one line**, always on: time,
   level, operation, error code, duration, phase, cause and an error number.
   The browser shows the same number ("Error number 7K3M-Q9TD"), so a user's
   report leads to the line. Expected refusals (no permission, wrong input,
   sign in again, cancelled by the caller, not found, an App's own refusal)
   write nothing and carry no number. Repeats of the same fault fold into one
   line with a count.
3. **Detail categories** an administrator ticks (debug, performance,
   database, outbound, AI and the App's own): no restart, off by themselves
   after 30 minutes and at a byte limit; every change is audited. When off, each place costs one atomic load and its arguments are
   not computed.
4. **Never passwords, tokens or user content.** An error's text never reaches
   a line; only its code and a cause class. String values that are not
   tokens (`[A-Za-z0-9._:/@+,-]`, at most 64 characters) are written as `?`.
   That is a safety net, not permission: pass counts, durations, ids and
   codes only, never names, paths, addresses, search words or anything a user
   typed, although such a value may look like a token (`report.pdf`).
5. **Nothing more.** The log file, its rotation and the writer stay
   (`log.Writer()`, under a daemon `daemonctl`'s `daemon/daemon.log`; a CGI
   calls `serverlog.Persist`, see "Where the lines end up"). No log
   system, no always-on detail buffer, no line per SQL statement.

## Add the line (Go)

```go
handler := api.WithRequestDeadline(api.WithServerLog(server))          // one line per failure or slow request
serverlog.Phase(ctx, "db")                                             // optional: which phase the request is in
return nil, serverlog.Cause(err, "db.locked")                          // optional: a safe cause instead of "error"
```

Without `WithServerLog` the `api.Server` still writes the failure line and
puts the number in the response; `WithServerLog` adds the slow line, the
time before the Server and the limits:

```go
api.WithServerLog(server,
	api.SlowAfter(2*time.Second),           // default api.DefaultSlowRequest (3 s)
	api.SlowRoute("events.wait", 0),        // a long poll: never slow
	api.SlowRoute("report.build", 20*time.Second))
```

HTTP transfers (`HandleStream`, `HandleHTTP`) are never slow; a handler that
waits by design calls `serverlog.NoSlow(ctx)`. It shares its record with
`WithObserver`, whose `Outcome.Ref` is the number the response carried.

### Expected or unexpected

`api.IsUnexpected(err)` is the one place that decides. A mark decides first:
`api.Unexpected(err)` and `api.Expected(err)`. Otherwise any error that is
not an `*api.Error` (answered as `internal`) is unexpected, and an
`*api.Error` is unexpected only for `internal`, `auth_unavailable`,
`unavailable`, `service_unavailable`, `app_unavailable`, `request_timeout`,
`bad_response`, `storage_error` and `audit_unavailable`. The SDK's own early
refusals follow the same rule: DSM sign-in unavailable, a panic, a failed
batch call and a transfer that fails before its response starts carry a
number; a transfer that fails after it started writes its line with
`started=true` (the browser saw no error).

### The error number

`serverlog.Ref`: two groups of four characters from Crockford's base 32
(`0-9`, `A-Z` without `I L O U`), e.g. `7K3M-Q9TD`; 40 random bits, made by
the server, grants nothing. Every line of one request carries the same
number. `serverlog.RefOf(ctx)` returns it (and makes it on first use);
pass it to a job or another process with `serverlog.WithRef(ctx, ref)` or
the header `serverlog.RefHeader` (`X-Spl-Log-Ref`). Only a trusted internal
caller's value is taken, through `serverlog.ParseRef`, which accepts exactly
`^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$`. The SDK never reads a number
the browser sends.

A process that relays another process's error envelope (a front CGI in front
of the App's daemon) returns `api.Relay(code, message, details, ref)`: code,
message, details and number stay, and the relaying process writes no second
line.

### Folding

The first line of a fault (same level, operation, code and cause) is written
at once. Identical failures in the next `serverlog.FoldWindow` (one minute)
only count, and **take the number of the line that was written**, so the
number a user reads for a repeat leads to that line. A request whose number
existed before it failed (for example passed to a job) keeps it; the folded
line lists up to four such numbers in `refs=` and counts the rest in
`more=`. When the window ends, one line with `n=` (how many were folded) and
`ms=` (the longest duration among them) follows, written by a timer even when
the App writes nothing else. At most 128 faults fold at a time. In a CGI
(one process per request) folding works across processes with
`serverlog.Persist`, below.

### Where the lines end up

- **Daemon** under `daemonctl`: `log.Writer()`, which daemonctl writes to
  `daemon/daemon.log`.
- **CGI**: DSM keeps a CGI's stderr only in its small system journal, lost
  at a restart, and a CGI cannot append to `daemon/daemon.log` (daemonctl
  owns it). So a CGI's main calls, once at the start, with the directory it
  passes to `Details.Open`:

  ```go
  serverlog.Persist(filepath.Join(varDir, "serverlog")) // lines go to <var>/serverlog/server.log
  ```

  The lines, detail lines included (they count toward the byte limit as
  before), go to `<dir>/server.log`: a private file (0600), never opened
  through a link, one write per line, moved to `server.log.1` at 1 MiB (one
  old file). The open folds live in `<dir>/folds.json`, changed under a
  lock, so repeats fold across the CGI's processes by the same rule: the
  first line at once, the rest counted, and one summary after the window,
  written by the next process that fails or by the App's long-running
  process that opened the directory (its two-second check). A request that
  writes nothing touches neither file; a process waits at most 200 ms for
  the lock, then writes its line without folding. When the directory
  cannot be written, lines go to `log.Writer()`.

### Phases and causes

`serverlog.Phase(ctx, name)` says the request is in phase `name` from now
on; the line names the phase it ended in (`phase=`) and the one with the most
time (`top=name:ms`). Up to 8 names; without an SDK request it does nothing
and it never allocates. `serverlog.Cause(err, "db.locked")` attaches a cause;
without one `serverlog.CauseOf` reads a class from the error's type: 
`deadline`, `canceled`, an errno such as `enospc`, `not_exist`,
`permission`, `net_timeout`, `net`, `fs`, `json`, `sql_no_rows`, `eof`,
`panic`, else `error`.

A panic line carries `at=<file.go:line>`: the base file name and line of
the first frame that is not in the Go runtime, for request, batch, bridge
and `serverlog.PanicError` job panics alike; never the panic value.

## Jobs and background work

```go
serverlog.JobFailed(ctx, "sync.nightly", err)                          // ERROR, folded, returns the number
serverlog.JobRecovered(ctx, "sync.nightly", downFor, failures)         // INFO once it works again
serverlog.JobFinished(ctx, "import", took, "files", n, "bytes", size)  // one summary for a large job
serverlog.SlowAction(ctx, "search", took, "requests", 121)             // WARN action: many quick requests, slow in total
```

`SlowAction` is for an action made of many quick requests (a search of 121
requests, 131 s in total) that no single request shows as slow. The App calls
it when the whole action passed the App's own limit; it writes one always-on
`WARN action op=… ref=… ms=… <pairs>` line, folds like the slow line of a
request with the same op, uses `RefOf(ctx)` when there is one and returns the
number. It neither replaces nor suppresses the line of the request it is
called from. A flow id or start time the browser sends is only a hint: bound
the duration and the count before passing them, and never write the
browser's id to the line.

SDK background jobs keep `errorRef` beside `errorCode`, so a later status
poll shows the number; jobs stored before keep working without it.

## Detail categories

Declare once, open the App's state directory, register the routes:

```go
var logDetails = serverlog.Declare(
	serverlog.Category{ID: serverlog.Database},
	serverlog.Category{ID: serverlog.Outbound},
	serverlog.Category{ID: "sync", Label: map[string]string{"en": "Sync", "de": "Synchronisierung"}},
)
var dbLog = logDetails.Category(serverlog.Database)

// main: before serving
logDetails.Open(filepath.Join(varDir, "serverlog"))
logDetails.Restarted()                   // long-running service only
logDetails.SetAudit(func(ctx context.Context, a serverlog.Audit) error { return audit.Write(ctx, a) })
routes = append(routes, api.LogDetailRoutes(logDetails)...)

// at a place worth it
if dbLog.On() { dbLog.Line(ctx, "query", "table", table, "rows", n, "ms", ms) }
```

- Standard ids: `debug`, `perf`, `db`, `outbound`, `ai` (the SDK panel
  labels them). An App's own id needs an `en` label and may bring the other
  UI locales (`en`, `zh-TW`, `zh-CN`, `ja`, `ko`, `de`, `fr`, `es`, `it`).
  At most 16; ids match `[a-z][a-z0-9_]{0,23}`.
- `On` is one atomic load; the guard keeps the arguments from being computed.
- Switched on, categories stay on for 30 minutes (`serverlog.DetailDuration`)
  and at most `serverlog.DefaultDetailBytes` (8 MiB; `SetByteLimit`).
  The time and the byte limit switch them off, and so do `Restarted` (a
  long-running App calls it at start) and a machine restart (boot id); the
  process that does writes one `INFO detail event=off
  reason=expired|bytes|restart` line. A new switch-on starts its byte count
  from zero in every process.
- The state is the file `<dir>/detail.json`; every process of the App that
  `Open`s the same directory (a front CGI, its daemon, a child process) follows
  it within two seconds, so no parent has to pass it on. Bytes count per
  process and add up in the state file at the end of each request and every
  16 KiB. An App without a long-running process relies on the 30 minutes
  and the byte limit.
- Detail lines carry the request's number: `DETAIL db.query ref=… rows=…`.
- Values: counts, durations, ids and codes only (rule 4).

### Administrator routes

| Method | Permission | Params | Result |
| --- | --- | --- | --- |
| `log.detail.status` | administrators | `{}` | `Status` |
| `log.detail.set` | administrators | `{"categories": ["db"]}` (`[]`: all off now) | `Status` |

`Status` is `{"categories": [{"id", "label"?, "standard", "on"}], "until"?,
"remaining_seconds", "byte_limit", "bytes_used"}`. Both routes are in the SDK
policy (`api/sdk-permissions.json`, group `serverLog`) and catalog
(`api/operations.json`), like `gateway.passthrough.*`; each also refuses a
caller who is not an administrator (`admin_required`). `log.detail.set` calls
the audit hook (who, what, when, until) before the change; if it fails the
change is refused with `audit_unavailable` and nothing changes. Every change
also writes `INFO detail event=on|off … by=<user>`.

## Browser

```ts
import {withErrorNumber, errorRef} from '@synopackageland/sdk'
catch (e) { message.value = withErrorNumber(copy[e.code] ?? copy.failed, e, locale) }  // "Could not save. Error number 7K3M-Q9TD"
```

The client rejects with the server's error object as it came
(`ApiError = {code, message, details?, ref?}`); a failed batch item has
`error.ref` too, and a failed SDK background job `errorRef`. `errorRef(e)`
returns the number only when it has the accepted format;
`errorNumberText(e, locale)` is "Error number 7K3M-Q9TD" in the SDK's nine
languages.

The administrator panel, next to the SDK's other settings panels
(`PortalSettings`, `SharedFolderSettings`):

```vue
<ServerLogSettings :access="createLogDetailAccess({call: client.call, locale})" />
```

It shows the declared categories as checkboxes (standard ones labelled by
the SDK, the App's own with their `Label`), the minutes left and the bytes
used, Apply and "Switch off now". A refusal shows its message with its
number.

## Moving an App off `log.Printf`

1. Wrap the Server: `api.WithServerLog(server)`.
2. Delete `log.Printf("… failed: %v", err)` before `return nil, err` in
   handlers: the SDK writes the line. Keep the code (`*api.Error`), add
   `serverlog.Cause` where a class helps.
3. Success prints go, except start/stop/version (`serverlog.Started`,
   `Stopped`), recovery and one summary per large job.
4. Diagnostic prints become detail lines behind a category guard.
5. Prints with paths, names, queries or error text go (rule 4).

## Wire contract (all runtimes)

- **Error object** in every failed response and batch item:
  `{"code": string, "message": string, "details"?: any, "ref"?: string}`.
  `ref` is present exactly for an unexpected failure and has the format
  above.
- **Passing a number** between processes of one App or trusted peers:
  header `X-Spl-Log-Ref` (or a field `ref` in the runtime's own frame) with
  that exact format; anything else is ignored. Never from a browser.
- **Line format**, one line per `write`, at most 1024 bytes:

  ```
  line  = time SP level SP event *(SP key "=" value) LF
  time  = UTC RFC 3339 with milliseconds   e.g. 2027-01-01T09:30:00.123Z
  level = "ERROR" / "WARN" / "INFO" / "DETAIL"
  key   = [a-z][a-z0-9_]{0,23}
  value = 1*64[A-Za-z0-9._:/@+,-] ; anything else is written as "?"
  ```

  Request keys in order: `op code ref ms slow phase top cause status started at
  more n refs`. A cut line ends in `cut=1`.
- **Detail state** `<dir>/detail.json`: `{"v":1,"on":["db"],"until":"RFC
  3339","boot":"<boot id>","gen":"<switch-on id>","used":<bytes>}`; all off
  when missing, `on` empty, `until` past or `boot` not this boot's id. `used`
  counts the bytes of switch-on `gen`; a new `gen` starts from zero.
- **daemonctl** keeps `ERROR` and `WARN` lines first when its queue is full,
  then ordinary output, and drops `DETAIL` lines first; it writes whole lines
  only and reports what it dropped (`DAEMON_LOG_DROPPED bytes=…`).

Node, Python and Rust runtimes follow this contract; the SDK builds it for Go
only for now.

## What the SDK writes itself

The SDK's own `log.Print("… [redacted]")` places on the request path are
gone; each failure gives one line:

| Where | Line |
| --- | --- |
| a handler error that is not an `*api.Error` | `ERROR request … code=internal cause=<class>` |
| a handler panic, a panic in a batch call or group | `… code=internal cause=panic at=<file.go:line>` |
| DSM sign-in service unavailable | `… code=auth_unavailable cause=<class>` |
| a transfer that fails after its response started | `… started=true` (no number on screen); nothing when the browser went away (a failed write to it) |
| bridge: the App could not start, a service failed, a download broke off | `code=app_unavailable cause=app.<class>`, `op=bridge.service`, `code=transfer_interrupted` |
| an observer callback panic | `code=observer cause=panic` |
| `InvokeAsAdministrator` handler panic | `code=internal cause=panic` |
| background runner: schedule tick, claim, heartbeat, a job, its outcome | `ERROR job op=bg.…`, folded |
| `http.Server.ErrorLog` of `ServeIngress` | `WARN http op=ingress cause=tls\|accept\|http`, `ERROR … cause=panic`, folded, without net/http's text |
| origin scheme differs from the transport (behind a TLS proxy) | `DETAIL debug.origin_scheme`, only with the App's `debug` category on |

The supervisor's own lines in `daemonctl` (restart state, final error) keep
their format and the priority of failure lines.

## CLI

- `generate` and `check`: `log.detail.status` and `log.detail.set` are SDK
  routes like `gateway.passthrough.*` (group `serverLog` in
  `api/sdk-permissions.json`, typed specs in `api/operations.json`); an App
  registers them with `api.LogDetailRoutes` and does not list them in its own
  permissions. They belong to no capability, so no manifest change is
  needed; the route audit finds them through the App's route exporter.
- No other CLI change: the App passes its own directory to `Open` (for
  example `<var>/serverlog`).
