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

### Errors from a custom HTTP handler

A `HandleHTTP` handler that writes its own error response calls
`api.NoteHTTPError` before sending the status and body. Include the returned
number when it is nonempty. The request observer carries that same number and
the SDK writes one failure line. An expected refusal returns an empty number
and keeps the log quiet.

```go
func answerStorageError(w http.ResponseWriter, err error) {
	ref := api.NoteHTTPError(w, err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusServiceUnavailable)
	_ = json.NewEncoder(w).Encode(struct {
		Code string        `json:"code"`
		Ref  serverlog.Ref `json:"ref,omitempty"`
	}{Code: "unavailable", Ref: ref})
}
```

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
line lists up to four distinct numbers in `refs=` and counts additional
occurrences with unlisted numbers in
`more=`. When the window ends, one line with `n=` (how many were folded) and
`ms=` (the longest duration among them; left out when none was measured)
follows, written by a timer even when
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

  The lines, detail lines included (they count toward the byte limit), go
  to `<dir>/server.log`: a private file (0600), never opened
  through a link, one write per line, moved to `server.log.1` at 1 MiB (one
  old file). The open folds live in `<dir>/folds.json`, changed under a
  lock during background work and process exit. Each process loads the
  open folds in the background and uses the numbers it already knows when
  a request fails. If the cache is cold, the request writes its own line and
  returns its number. The two-second watcher in a long-running process writes
  due summaries. A short CGI calls `serverlog.Flush()` after `cgi.Serve`
  returns and before exiting, so it publishes its fold updates and detail
  usage after the response has been flushed. When the log directory cannot
  be written, lines go to `log.Writer()`.
- **Native Node, Python or Rust App** (the bridge runtime): the runtime CGI
  and its `--worker` call `Persist(<var>/serverlog)` themselves, and the
  App process's own lines reach the same file through its stderr (see
  [Node and Python Apps in a package](#node-and-python-apps-in-a-package)).
- **Container App**: each process writes to its stdout/stderr as before,
  and its Go, Node or Python serverlog package also appends every line to
  the package's `target/compose/log/server.log`, which outlives the
  container and, at an upgrade, moves to `<var>/serverlog/server.log` (see
  [Container Apps: the lines in server.log](#container-apps-the-lines-in-serverlog)).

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

Pass the App's registered job kind as `background.SubmitRequest.Kind`. The
runner uses that token in `op=bg.job.<kind>`, and folds repeat failures
within each kind. A schedule keeps the source job's kind. Job failures
follow `api.IsUnexpected`: an expected refusal carries no number and writes
no line.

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
	serverlog.Category{ID: "sync", Label: map[string]string{"en": "Sync", "de": "Synchronisierung"},
		Description: map[string]string{"en": "Each sync run with its counts and time"}},
)
var dbLog = logDetails.Category(serverlog.Database)

// main: before serving
logDetails.SetAudit(func(ctx context.Context, a serverlog.Audit) error { return audit.Write(ctx, a) }) // every process, before Open
logDetails.Open(filepath.Join(varDir, "serverlog"))
logDetails.Restarted()                   // long-running service only
routes = append(routes, api.LogDetailRoutes(logDetails)...)

// at a place worth it
if dbLog.On() { dbLog.Line(ctx, "query", "table", table, "rows", n, "ms", ms) }
```

- Standard ids: `debug`, `perf`, `db`, `outbound`, `ai` (the SDK panel
  labels them). An App's own id needs an `en` label and may bring the other
  UI locales (`en`, `zh-TW`, `zh-CN`, `ja`, `ko`, `de`, `fr`, `es`, `it`).
  At most 16; ids match `[a-z][a-z0-9_]{0,23}`.
- `Description` (optional, same locales, at most 160 bytes each) is one
  short line under the name that says what the category writes. The SDK
  describes the standard ids in its languages (for `db`: "Slow queries,
  waits and retries, without the query's content"); an App's own
  description wins.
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
  it on its two-second check. `Open("")` keeps the state in memory and runs
  the same time and byte checks. A detail line reserves its bytes in memory
  and switches off its process at the byte limit. The watcher publishes usage
  and records automatic switch-off. Each process accounts for the shared usage
  it has observed, so concurrent processes can cross the shared limit before
  their next reconciliation.
- `Stopped` flushes usage on orderly shutdown. A short CGI may finish before
  its first watcher tick, so it calls `serverlog.Flush()` once after
  `cgi.Serve` has flushed the response, even if it never called `Persist`.
  Abrupt termination can lose usage since the last successful publication.
- Detail lines carry the request's number: `DETAIL db.query ref=… rows=…`.
- Values: counts, durations, ids and codes only (rule 4).

### Administrator routes

| Method | Permission | Params | Result |
| --- | --- | --- | --- |
| `log.detail.status` | administrators | `{}` | `Status` |
| `log.detail.set` | administrators | `{"categories": ["db"]}` (`[]`: all off now) | `Status` |

`Status` is `{"categories": [{"id", "label"?, "description"?, "standard", "on"}], "until"?,
"remaining_seconds", "byte_limit", "bytes_used"}`; `label` and `description`
are the App's own, absent where it declared none. Both routes are in the SDK
policy (`api/sdk-permissions.json`, group `serverLog`) and catalog
(`api/operations.json`), like `gateway.passthrough.*`; each also refuses a
caller who is not an administrator (`admin_required`).

### Audit

`SetAudit` sets the hook. Every process that opens the details sets it,
before `Open`, because any of them may be the one that switches off. An App
without a database of its own takes the ready hook
`serverlog.FileAudit(path)`: one line per change in a private file (0600,
never through a link), moved to `<path>.1` at 256 KiB (one old file); the
identity gateway and the bridge runtime use it:

```go
details.SetAudit(serverlog.FileAudit(filepath.Join(varDir, "serverlog-audit.log")))
```

`serverlog.Audit` carries `User`, `At`, `Categories` (on after the change,
empty for off), `Until` and `Reason`:

- `"admin"`: a person's change through `log.detail.set` (`Set`). The hook
  runs first; if it fails the change is refused with `audit_unavailable` and
  nothing changes.
- `"expired"`, `"bytes"`, `"restart"`: the categories switched off by
  themselves (the 30 minutes ended, the byte limit, `Restarted` or a machine
  restart). `User` is empty and `Categories` empty. The hook runs once, in
  the process that switched off, after the state is written and without a
  lock held. It cannot refuse: an error never turns the categories back on,
  and writes one folded failure line (`ERROR job op=detail.audit`).

Every change also writes `INFO detail event=on|off … reason=<reason>`. The
line names the person (`by=<user>`) only when the App has no audit hook;
with a hook the audit trail names them and the server log does not:

```
2027-01-01T09:00:00.000Z INFO detail event=on cats=db until=2027-01-01T09:30:00Z reason=admin
2027-01-01T09:30:01.000Z INFO detail event=off reason=expired
```

### Container Apps: the switch

A container App has no SDK Server of its own, and its processes never learn
who the administrator is. The package's own Go side serves the switch:
`sso/settings.cgi` (the gateway executable, DSM origin), the page where an
administrator already manages external access. It authenticates the DSM
session with its token and checks administrator membership before it reads
any state, as for the external origins.

- **Declare** the categories in the App manifest (the CLI copies them into
  `target/sso/gateway.json`):

  ```yaml
  server_log:
    categories:
      - id: ai
      - id: calls
        label: {en: Calls, de: Anrufe}
        description: {en: Each call with its length}
  ```

  ```json
  "server_log": {
    "dir": "/var/packages/<package>/target/compose/serverlog",
    "categories": [{"id": "ai"}, {"id": "calls", "label": {"en": "Calls", "de": "Anrufe"}, "description": {"en": "Each call with its length"}}]
  }
  ```

  Same ids, labels, descriptions and limits as `serverlog.Declare`.
- **Status and set** (`log.detail.status`, `log.detail.set`) are actions of
  the same token-bearing POST: `action=log.detail.set` with one `categories`
  field per id (none: all off now). The page shows a checkbox per
  category with its description on the line below, the minutes left, Apply and "Switch off now"; with `format=json` the answer is
  the `Status` of the administrator routes above.
- **Audit**: the gateway's hook (`serverlog.FileAudit`) appends one line
  per change to the private `<state_dir>/serverlog-audit.log` (kept at most
  256 KiB, one previous file): time, on or off, categories, until, reason and, for a person's
  change, `by=<user>`. If it cannot be written a person's change is refused
  and nothing changes. The gateway daemon sets the same hook, so the
  switch-off after 30 minutes, at the byte limit or at a restart is in the
  file too:

  ```
  2027-01-01T09:00:00.000Z INFO detail event=on cats=calls until=2027-01-01T09:30:00Z reason=admin by=admin
  2027-01-01T09:30:01.000Z INFO detail event=off reason=expired
  ```
- **State**: `<dir>/detail.json`, the same file and format. The package
  account creates `<dir>` (0700) before the containers start; every service
  mounts it read-only at `/synopkgland/serverlog` and gets
  `SYNOPKGLAND_SERVERLOG_DIR=/synopkgland/serverlog`, so `details.open()` in
  Node and Python finds it. Services run as the package account (or
  container-root), which can read it.
- The gateway daemon switches the categories off when it starts
  (`reason=restart`), like `Restarted`, and follows the file afterwards, so
  it is the process that switches them off when the 30 minutes end
  (`INFO detail event=off reason=expired` in the gateway's output).
- Node and Python processes only read the file and count their own bytes
  (below), so `bytes_used` on the page stays 0 for a container App.

### Container Apps: the lines in server.log

DSM's Container Manager keeps a container's output in its own store and
drops it when the container is re-created, at each upgrade: an old error
number can no longer be found, and DSM's Support Center cannot collect it.
So a container App's processes also append their lines to a file of the
package. The App's author writes nothing:

- The SDK's Compose plan (`"server_log_file": true` in the plan request, see
  [CLI](#cli)) binds `/var/packages/<package>/target/compose/log` read-write
  at `/synopkgland/log` into every service that runs as the package account
  (`create_host_path: false`) and sets
  `SYNOPKGLAND_SERVERLOG_KEEP=/synopkgland/log`. The folder comes with the
  package payload, like `target/compose/serverlog`, so it exists before the
  containers start, on a clean install too (the var folder and
  `SYNOPKG_PKGVAR` appear only after `postinst`); the prepare step does
  nothing for it. A container-root service binds no host directory: it gets
  neither and keeps only its output. A service that already mounts
  `/synopkgland`, `/synopkgland/log` or that folder (or below it) fails with
  `COMPOSE_SERVER_LOG_INVALID`.
- Where the lines are: while a version runs, in `target/compose/log/server.log`
  and `server.log.1`. An upgrade replaces `target`, so the CLI's upgrade
  step first copies that log to `<var>/serverlog/server.log`, the file a
  native App's runtime writes and Support Center collects with
  `server.log.1`; the new version starts an empty `target/compose/log`.
- With the variable set (an absolute path), the Go package `serverlog`, Node's
  `serverlog` and Python's `synopkgland_app.serverlog` write every line to
  stdout/stderr as before and also append it to `server.log` there. Nothing
  else (a `print`, a traceback) reaches the file.
- The file follows `Persist`'s rules: private (0600), a regular file never
  opened through a link, one append per line (a process that ends in the
  middle of its queue leaves no half line), moved to `server.log.1` at
  1 MiB (one old file; a concurrent append may pass it by a line). Several processes and containers
  append at once; the one that finds the file full moves it only if it is
  still the file it found full, so two never both rotate.
- A disk that does not answer holds up only the file's copy. A blocked
  system call cannot be interrupted, so the calling thread never makes the
  file's calls while the App runs: the file has its own bounded queue
  (1 MiB) and its own writer, apart from stdout/stderr, so the container's
  output, the detail switch and the App's requests never wait for it.
  Python: a daemon thread of its own, started with the first line. Go: a
  goroutine of its own. Node: one append in flight on libuv's thread pool.
  A full queue drops only the file's copy, counted once: one
  `WARN log event=dropped n=<lines>` in the file when it takes lines again.
  A failed append loses the line in the file only.
- Every wait keeps its limit whatever the file does: `stopped()` (Go
  `Stopped`, which also waits in `Flush`) at most 2 s, `flush(timeout)` /
  `await flush(ms)` / `drained(ms)` at most that, Python's exit (`atexit`
  and the `multiprocessing` finalizer of a child) at most 1 s for the file;
  then the lines still waiting are lost there, never in the output. Python
  and Go never wait for the file's thread or goroutine at exit. Node's exit
  handler appends the rest synchronously when the file answers (the line in
  flight again, so it may be there twice but is never missing) and makes no
  call to the file when an append has been in flight longer than 1 s.
- With a disk that never answers, a Node process may not finish its exit,
  because Node waits for its thread pool at exit; the container's stop
  timeout then ends it.
- `Persist` (a CGI and the native runtime) is different: `server.log` is
  then the process's only output, so it appends in the call that writes,
  under the request, as before. Its folds file uses a bounded lock wait
  (200 ms), but an append on a disk that does not answer holds that call
  until the disk answers; DSM ends a CGI that takes too long.
- Folding stays per process; `folds.json` is not used.

### Installing the SDK in a container App

A container App puts the SDK into its own image, pinned to the SDK release
its package uses:

```sh
npm install @synopackageland/app@<sdk-version>
pip install "synopkgland-app @ git+https://github.com/synopackageland/syno-pkg-land-sdk@v<sdk-version>#subdirectory=python"
# or without git in the image:
pip install "synopkgland-app @ https://github.com/synopackageland/syno-pkg-land-sdk/archive/refs/tags/v<sdk-version>.tar.gz#subdirectory=python"
```

The Python package (`python/pyproject.toml`) is not on PyPI; it has no
dependencies, Python 3.8 or later, and brings its type information
(`py.typed`, `.pyi`). A `requirements.txt` line takes the same form. A native
App needs neither: the CLI puts the SDK into the package.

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

The administrator panel. `AppSettingsPage` shows it in its Advanced tab when
given `logDetails` and the backend serves the categories; an App that places
it itself, next to the SDK's other settings panels (`PortalSettings`,
`SharedFolderSettings`):

```vue
<ServerLogSettings :access="createLogDetailAccess({call: client.call, locale, packageId: 'MyApp'})" />
```

One line of controls under the section's description: the declared
categories in the UI kit's multi-select (`TagPicker`, in the declared order,
without a search field up to eight categories; each option shows its name
and description: standard ones from the SDK, the App's own `Label` and
`Description`), Apply while the choice differs from what is on, and
"Switch off now" while something is on; both are grey tool buttons, so a
settings page's own Apply stays its only main button. On a settings page the
controls start on the label column, level with the other panels' fields.
Below it, only while something is on, the minutes left and the bytes used.
On a phone the multi-select takes the full width and the buttons go below
it; the list opens as a bottom sheet. It works inside a kit `Dialog`: the
list is not clipped, and Escape closes the list before the dialog. In a
dialog or window that already names it, `title=""` leaves the panel's heading
out (as `ExecutorSettings` does; another `title` replaces it); the section
keeps its name for screen readers. Apply and "Switch off now" turn disabled
or go under the focus; the focus stays in the panel (on the section while
the request runs, then on the categories), so Escape still reaches a dialog
around it. A refusal shows its message with its number. The Vue entry needs the UI kit
range in this package's `peerDependencies`.

The panel re-reads the state once a minute while the page is visible, and
when the page becomes visible or focused again, so another administrator's
change and the switch-off after 30 minutes show; it sends nothing while the
page is hidden. Categories ticked and not applied stay ticked.

With `packageId` (the App's DSM package id) and inside the DSM desktop, the
panel links to DSM's Support Center, where "generate logs" builds one file
with the system's logs and the packages ticked there. It opens Support
Center (`SYNO.SDS.SupportForm.Application`) with `extra.pkg_id`, which
ticks the App in that list; Support Center opens on its contact form, and
the list is on its support services page. Outside the DSM desktop (an
Application Portal, a phone) the link is left out. Adding an App to that
list is the CLI's part.

## Moving an App off `log.Printf`

1. Wrap the Server: `api.WithServerLog(server)`.
2. Delete `log.Printf("… failed: %v", err)` before `return nil, err` in
   handlers: the SDK writes the line. Keep the code (`*api.Error`), add
   `serverlog.Cause` where a class helps.
3. Success prints go, except start/stop/version (`serverlog.Started`,
   `Stopped`), recovery and one summary per large job.
4. Diagnostic prints become detail lines behind a category guard.
5. Prints with paths, names, queries or error text go (rule 4).

## Node and Python

The same lines from `@synopackageland/app` (`serverlog`, Node 22 or later)
and `synopkgland_app.serverlog` (standard library only, Python 3.8 or
later). Names follow Go; durations are milliseconds (numbers), summary pairs
an object (Node) or keyword arguments (Python), in the order given.

| Go | Node | Python |
| --- | --- | --- |
| `Failed` / `FailedWith` | `failed(op, code, errOrCause?)` | `failed(op, code, err_or_cause=None)` |
| `SlowAction` | `slowAction(op, ms, pairs?)` | `slow_action(op, ms, **pairs)` |
| `JobFailed` | `jobFailed(job, err)` | `job_failed(job, err)` |
| `JobRecovered` | `jobRecovered(job, downMs, failures)` | `job_recovered(job, down_ms, failures)` |
| `JobFinished` | `jobFinished(job, ms, pairs?)` | `job_finished(job, ms, **pairs)` |
| `Recovered` | `recovered(what, downMs, failures)` | `recovered(what, down_ms, failures)` |
| `Started` / `Stopped` | `started(version)` / `await stopped(reason)` | `started(version)` / `stopped(reason)` |
| `StartedAs` / `StoppedAs` | `started(version, {program})` / `await stopped(reason, {program}?)` | `started(version, program=…)` / `stopped(reason, program=None)` |
| `Flush` | `flush()` / `await flush(ms)` | `flush()` / `flush(timeout=…)` |
| `NewRef` / `ParseRef` / `RefHeader` | `newRef()` / `parseRef(s)` / `REF_HEADER` | `new_ref()` / `parse_ref(s)` / `REF_HEADER` |
| `WithRef` / `RefOf` | `withRef(ref, fn)` / `refOf()` (AsyncLocalStorage) | `with with_ref(ref):` / `ref_of()` (contextvars) |
| `Cause` / `CauseOf` | `cause(err, 'db.locked')` / `causeOf(err)` | `cause(err, "db.locked")` / `cause_of(err)` |
| `Declare` / `Category` / `On` / `Line` | `declare([...])` / `.category(id)` / `.on` / `.line(event, pairs?)` | `declare(...)` / `.category(id)` / `.on` / `.line(event, **pairs)` |

`parseRef` returns the number or `undefined` (`None`); `refOf` returns the
number of the surrounding `withRef`, else `''`. Each call that writes a failure
returns the number it wrote or folded into. `failed` has no duration, so its
line has no `ms=` (Go's `Failed` outside a request neither); `ms=0` would read
as measured.

An App with more than one program (two services in one container, a daemon
and its helper) names each in its start line; the stop line names it too:

```
serverlog.started(VERSION, program="agent")       # Python
serverlog.started(VERSION, {program: 'agent'})    // Node
serverlog.StartedAs("agent", version)             // Go; Stopped then names it
2027-01-01T09:30:00.000Z INFO service event=start prog=agent version=1.4.0
2027-01-01T09:40:00.000Z INFO service event=stop prog=agent reason=signal
```

`prog` is a token (`[A-Za-z0-9._:/@+,-]`, at most 64 characters), the same
in every start of that program.

```ts
import {serverlog} from '@synopackageland/app'

const details = serverlog.declare([{id: 'ai'}, {id: 'calls', label: {en: 'Calls'}}])
const aiLog = details.category('ai')
details.open()                                   // SYNOPKGLAND_SERVERLOG_DIR, or a directory
serverlog.started(VERSION)

try { await transcribe(job) } catch (e) {
  const ref = serverlog.jobFailed('stt', serverlog.cause(e, 'stt.upstream'))   // ERROR job op=stt ref=… cause=stt.upstream
}
if (aiLog.on) aiLog.line('reply', {ms: took, tokens: n})                     // DETAIL ai.reply ms=… tokens=…
process.on('SIGTERM', async () => { await serverlog.stopped('signal'); process.exit(0) })
```

```python
from synopkgland_app import serverlog

details = serverlog.declare({"id": "ai"}, {"id": "calls", "label": {"en": "Calls"}})
ai_log = details.category("ai")
details.open()                                   # SYNOPKGLAND_SERVERLOG_DIR, or a directory
serverlog.started(VERSION)

try:
    await transcribe(job)
except Exception as e:
    ref = serverlog.job_failed("stt", serverlog.cause(e, "stt.upstream"))
if ai_log.on:
    ai_log.line("reply", ms=took, tokens=n)
# at exit: serverlog.stopped("signal")
```

The aiohttp web server behind the gateway answers a failure with the
number in its own error body and writes no second line:
`ref = serverlog.failed("call.start", "internal", e)`.

### Node and Python Apps in a package

In a native App (spec/bridge/v1, one App process per call) the Go runtime
CGI writes and keeps the log, and the App's author writes almost nothing:

- **A failure**: throw (raise). The runtime writes the one line
  (`ERROR request op=<method> code=internal ref=…`) to
  `<var>/serverlog/server.log`, and the browser gets the same number. The
  App class prints nothing (its `log` option is off by default in Node).
- **The request's number** reaches the App in the call frame (`ctx.ref`);
  inside a handler `refOf()` / `ref_of()` returns it, so the App's failure
  and detail lines carry it.
- **A failure the App logs itself**, for a cause:
  `serverlog.failed(method, 'internal', serverlog.cause(e, 'db.locked'))`,
  then rethrow. The result then carries that number (`error.ref`) and the
  runtime writes no second line.
- **The App's lines**: the runtime reads the App process's stderr. Each whole
  line of at most 1024 bytes in the line format goes to the same file, at
  most 256 KiB per process (then one `WARN log event=dropped n=<lines>`);
  anything else (a `print`, a traceback) goes to the runtime's stderr as
  before, which DSM does not keep. The App drains its queue (at most 500 ms)
  before the result, and the runtime waits at most 250 ms for the rest once
  the process ends.
- **Detail categories**: declare them in the App manifest (top-level
  `server_log.categories`, the same rules as for container Apps). The runtime
  serves `log.detail.status` and `log.detail.set` for administrators, audits
  each change in `<var>/serverlog-audit.log` (`FileAudit`) and gives the
  App process `SYNOPKGLAND_SERVERLOG_DIR=<var>/serverlog`, so
  `details.open()` follows the state. The App declares the same ids with
  `declare(...)` and opens before it serves (Node: `await details.open()`
  before `app.run()`).

```ts
const details = serverlog.declare([{id: 'db'}])
const dbLog = details.category('db')
await details.open()
app.method('files.list', async (ctx, p) => {
  const rows = await query(p)
  if (dbLog.on) dbLog.line('query', {rows: rows.length})            // DETAIL db.query ref=… rows=…
  return rows
})
```

There is no resident Node or Python process in bridge v1 (mode `socket` is
reserved), so there is no daemon to wire. The package's background worker
(`runtime --worker`) runs only the SDK's own jobs in Go; it persists its job
lines to the same file.

### Never blocking

A call formats its line in memory and hands it to a small bounded queue; it
never waits for the output.

- Python: one daemon thread drains the queue to stderr (file descriptor 2).
  The same thread follows the detail state. After `os.fork()` the child
  starts with an empty queue, free locks and no folds, and its own thread.
- Node: the SDK's own queue, written to file descriptor 2 with one
  `fs.write` in flight (libuv's thread pool, not the event loop;
  `process.stderr` on a pipe is synchronous on Linux and is not used). A
  process `exit` handler (also after `process.exit()` or a crash) closes the
  open folds and writes what is still queued synchronously.
- Bounds: 256 KiB for every level, 1 MiB for `ERROR` and `WARN`. Full:
  `DETAIL` and `INFO` lines are dropped first, `ERROR` and `WARN` are kept up
  to the larger bound; what was dropped is counted and written as one
  `WARN log event=dropped n=<lines>` line once the queue drains.
- A pipe another writer made non-blocking (the App's own `process.stderr`)
  answers `EAGAIN` when full: Node retries after 20 ms (an unref'd timer),
  Python waits with `select` (at most 30 s per batch); only a closed reader
  (`EPIPE`, `EBADF`) ends the output. A partial write continues with the rest.
- `stopped` writes the open folded lines and the stop line and waits (at
  most 2 s) until the queue is written. Exit handlers never wait longer:
  Python's waits at most 1 s, Node's retries `EAGAIN` five times.
- A process that ends without those handlers: a Python `multiprocessing`
  child (fork, forkserver or spawn) ends with `os._exit` after its target
  returns, so `atexit` never runs there. The SDK registers a
  `multiprocessing` finalizer (again in every child, whose inherited
  finalizers `multiprocessing` clears) that does what the exit handler does:
  the open folds and the queue, at most 1 s. The author writes nothing.
- `flush(timeout=…)` (Node: `await flush(ms)`) writes the open folds and
  the queue and waits, at most that long; Python's returns whether all was
  written. Call it only where nothing else runs: before `os._exit()`, or
  before a parent kills the process.
- Nothing in the log keeps a process alive, except a write that is already
  in flight on a stalled blocking pipe.

`setOutput(stream)` (`set_output(fileobj)`) replaces stderr, for tests.

### Detail state

`details.open(dir)` follows `<dir>/detail.json` exactly as Go does:
stat every two seconds (Node: `fs.promises.stat`, Python: the writer thread),
read only when its signature (inode, size, modification time) changed.
`open()` without a directory uses `SYNOPKGLAND_SERVERLOG_DIR`; without one
the categories stay off. `category.on` is one property read.

Node and Python only read the file. Each process counts the bytes of its own
detail lines, adds the `used` of the file and switches its categories off at
the byte limit (8 MiB) until the next switch-on (`gen`). A process that
switches off because the time ran out or at the limit writes one
`INFO detail event=off reason=expired|bytes|restart` line.

### A number between processes

Across HTTP: the header `X-Spl-Log-Ref` (`REF_HEADER`). Across anything else
(a job's metadata, a queue message, argv): a plain string field `ref`, read
back only through `parseRef`, never from a browser. A child process per call
(a job process of a voice agent framework) gets its number from its job's
metadata:

```python
# parent, when it dispatches the call
metadata = json.dumps({"ref": serverlog.new_ref(), ...})

# child job process
ref = serverlog.parse_ref(json.loads(job.metadata).get("ref", ""))
with serverlog.with_ref(ref):           # None: no number; the first failure makes one
    await run_call(job)                 # its failure lines carry the parent's number
```

The child calls `declare(...)` and `open()` itself and follows the same file;
nothing else passes between the processes. Folding is per process.

### Shared test vectors

`serverlog/testdata/vectors.json` holds the value, key, line, cut, ref,
cause, folding and detail state cases; the Go, Node and Python tests read the
same file.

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

The SDK builds it for Go, Node and Python; a Rust runtime follows the same
contract.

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
| bridge: an App method failed unexpectedly (unless the App wrote the line with `ctx.ref`) | `ERROR request op=<method> code=internal ref=…` |
| an observer callback panic | `code=observer cause=panic` |
| `InvokeAsAdministrator` handler panic | `code=internal cause=panic` |
| background runner: schedule tick, claim, heartbeat, a job, its outcome | `ERROR job op=bg.…`, folded |
| `http.Server.ErrorLog` of `ServeIngress`, the identity gateway (`op=gateway`, `gateway.native`, `gateway.origin`, its proxy `gateway.proxy`), `ipc` and the outbound probe proxy (`probe`) | `WARN http op=<server> cause=tls\|accept\|upstream\|http`, `ERROR … cause=panic`, folded, without net/http's text; nothing for an ordinary end of a connection (a client that leaves, times out or refuses the certificate during the TLS handshake, plain HTTP or an old TLS version on the TLS port, a query with semicolons) |
| origin scheme differs from the transport (behind a TLS proxy) | `DETAIL debug.origin_scheme`, only with the App's `debug` category on |

The supervisor's own lines in `daemonctl` (restart state, final error) keep
their format and the priority of failure lines.

## CLI

- A native Node, Python or Rust App may declare top-level
  `server_log.categories`. The CLI validates them as for a Compose App and
  copies them into `bridge.json` as
  `"server_log": {"categories": [{"id": "db"}, {"id": "calls", "label": {"en": "Calls"}, "description": {"en": "Each call with its length"}}]}`
  (`description` optional, at most 160 bytes per locale)
  (spec/bridge/v1/manifest.schema.json). The
  runtime then registers `log.detail.status` and `log.detail.set`: the
  route audit accepts them for such an App, they are not listed in its
  `permissions.json` (the SDK policy gives them to administrators), and with
  `ctl.registry` they belong in the generated
  `synopkgland-operations.json` (the specs of `api/operations.json`). No
  other key, permission or capability is needed: the runtime finds the
  directories from the package ID.
- `generate` and `check`: `log.detail.status` and `log.detail.set` are SDK
  routes like `gateway.passthrough.*` (group `serverLog` in
  `api/sdk-permissions.json`, typed specs in `api/operations.json`); an App
  registers them with `api.LogDetailRoutes` and does not list them in its own
  permissions. They belong to no capability, so no manifest change is
  needed; the route audit finds them through the App's route exporter.
- An App with its own Go Server passes its own directory to `Open` (for
  example `<var>/serverlog`); no other change.
- Every Compose App passes `"server_log_file": true` in the Compose plan
  request (from the first SDK release with this section on), with or
  without a gateway and categories, and ships the empty folder
  `target/compose/log` in the payload (owned by the package account, 0700),
  as it ships `target/compose/serverlog`. The SDK then adds the read-write
  bind of `/var/packages/<package>/target/compose/log` and the variable to
  each service that runs as the package account (above; in that service's
  `mounts` in `compose.lock.json`); the prepare step needs nothing for it.
  On an upgrade the CLI copies `target/compose/log/server.log` (and `.1`)
  to `<var>/serverlog/` before `target` is replaced. `log_whitelist`
  already lists `<var>/serverlog/server.log` and `.1`; Support Center
  collects the running version's lines only when it also lists
  `target/compose/log/server.log` and `.1`.
- A Compose App with `identity_gateway` may declare top-level
  `server_log.categories` (above). The CLI validates them like `Declare`
  (at most 16, ids `[a-z][a-z0-9_]{0,23}`, an `en` label for an id that is
  not standard, labels in the UI locales), writes `server_log` into
  `target/sso/gateway.json` with
  `dir: /var/packages/<package>/target/compose/serverlog`, and passes
  `"server_log": true` in the Compose plan request. The SDK's plan adds the
  read-only mount and the variable to every service (the mount is in each
  service's `mounts` in `compose.lock.json`), and the SDK's prepare step
  creates the directory when it finds that mount. A service that already
  mounts `/synopkgland` or `/synopkgland/serverlog` fails with
  `COMPOSE_SERVER_LOG_INVALID`. `inspect` shows the categories. Without a
  gateway the key is rejected.
