# Synology Package Land SDK

Use pnpm for JavaScript dependencies and scripts; enable it with `corepack enable pnpm`.

SDK for DSM packages built with [synopkgland](https://github.com/synopackageland/syno-pkg-land-cli).

| Path | Contents |
|---|---|
| `/` | Go module `github.com/synopackageland/syno-pkg-land-sdk`: `api`, `appbackup`, `background`, `datamigrate`, `delegate`, `dsm`, `filestation`, `identity`, `ipc`, `jsonlimits`, `portal`, `selfrestart`, `sharedfolder` |
| `executor/` | Go module `github.com/synopackageland/syno-pkg-land-sdk/executor`: the delegated executor; pins the root Go SDK for the shared DSM role provider |
| `ts/` | npm package `@synopackageland/sdk` (`.` headless, `./vue` components, `./native`, `./entry`, `./mobile`, `./mobile/shell`) |
| `spec/protocol/v1/` | Executor protocol: rules (RFC 2119), op schemas, `errors.json`, vectors |
| `spec/delegate/v1/` | App backend delegate DTOs: single schema generating Go and TypeScript wire types |
| `bridge/`, `spec/bridge/v1/` | `bridge/cmd/runtime`, the package CGI that hands verified calls to a Python, Node or Rust App, one process per request; the channel and the App manifest (`bridge.json`) are frozen ([spec/bridge/v1](spec/bridge/v1/README.md), [docs/multilang/design.md](docs/multilang/design.md)). Each request starts the App: Node adds about 0.5 s on an ARM NAS, so latency-sensitive Apps should use Python or Rust |
| `rust/app/` | Crate `syno-pkg-land-app`: thin SDK for Rust Apps behind the bridge runtime ([rust/app/README.md](rust/app/README.md)) |
| `node/` | npm package `@synopackageland/app`: the Node App SDK for the bridge, TypeScript with ESM and `.d.ts`, Node 22 or later, no runtime dependencies ([node/README.md](node/README.md)) |
| `python/` | Package `synopkgland_app`: the Python App SDK for the bridge, standard library only, Python 3.8 or later ([python/README.md](python/README.md)) |
| `testdata/golden/` | `api.Server` replies every bridge App must reproduce byte for byte (repository check, not published) |
| `supervision/` | Shared bounded restart policy, dependency waits and Linux process-group ownership |
| `conformance/` | Runs the vectors against the executor over a Unix socket (repository check, not published) |
| `scripts/` | `gate.sh` (local gate), `executor-digests.sh` (reproducible SDK payload inventory) |

`<sdk-version>` is a placeholder, not manifest syntax. `synopkgland init` copies compatible SDK pins from the locally installed templates. For a manual configuration, query `npm view @synopackageland/sdk version`, replace the placeholder with that exact release, and keep all App SDK declarations (including Go, Rust and frontend dependencies) aligned. Run `synopkgland check` with an up-to-date CLI before building.

An app depends on the SDK through `backend/go.mod`:

```
require github.com/synopackageland/syno-pkg-land-sdk v<sdk-version>
```

A Rust App depends on `syno-pkg-land-app` (`rust/app/`) and runs behind the
Go runtime:

```
syno-pkg-land-app = { git = "https://github.com/synopackageland/syno-pkg-land-sdk", tag = "v<sdk-version>" }
```

The `go.mod` line is the only source of the SDK version. The CLI builds the executor
from `github.com/synopackageland/syno-pkg-land-sdk/executor` at the immutable
release declared by the SDK executor manifest and verifies its six payload digests. The manifest ships in both the Go module
and npm package. Use a CLI that supports executor manifest format 1 and
templates that produce the owner-and-grant staging/job namespaces required by
`delegate.OwnerStagingPrefix` and `delegate.OwnerJobSuffix`. The CLI builds the
Hyper Backup control from `appbackup`.

Apps build their API server with
`api.NewServerWithPermissions(auth, permissionsJSON, routes...)`; it refuses
an SDK policy that differs from the digest the CLI binds with
`-X github.com/synopackageland/syno-pkg-land-sdk/api.expectedSDKPermissionsDigest=…`.

For bounded public HTTP(S) subprocess probes, see [Outbound probe proxy](docs/outbound-probe-proxy.md).

For optional HTTPS requirements, administrator-only HTTPS links and opt-in
read RPC recovery after a stale DSM token, see
[HTTPS and session recovery](docs/https-and-session-recovery.md).
Ordinary HTTP Apps remain supported. Standalone identity (`identity: standalone`
or `init --with login`) requires HTTPS, including DSM-cookie reuse, and is for
Apps opened outside a DSM window (Portal or their own tab). DSM-window Apps
should not add it. Writes, AI and streams never auto-replay.

For owner-bound asynchronous Go work, structured results and ctl integration, see
[Structured background jobs](docs/background-results.md).

[Server log](docs/server-log.md): one line per unexpected failure or slow
request with an error number the browser shows, and detail categories an
administrator switches on for 30 minutes.

[Safe self-package restart](docs/self-package-restart.md) provides a pinned
native DSM stop/start flow with protected confirmation and durable references.

For shared executor admission, per-call `delegate.Client.WorkBudget` after
queueing, and `delegate.NotSent(err)` with mutation readback after an unknown
outcome, see [request deadlines](docs/request-deadlines.md).

Native Apps appear in Hyper Backup as applications by default; see
[Hyper Backup application backup](docs/app-backup.md) for what is archived,
offline and online modes, the data version check, and the fixed root script
Hyper Backup runs.

For App-owned databases, see [SQLite file layout and maintenance](docs/sqlite-file-layout.md)
for Btrfs NoCOW setup, existing database conversion and scheduled upkeep.
Use [SQLite stores for Go Apps](docs/sqlite-store.md) for a read pool, a
single writer and work-bounded group commit.

## Testing an App with the executor

An App behind the bridge runtime reaches its executor at
`/run/synopkgland/<package>/executor.sock`, which only root can create. A Go
end-to-end test serves a fake executor instead, without root and on macOS
too:

```go
e := delegatetest.NewExecutor(t, func(q delegate.Request) string {
	if q.Op == "root.run" {
		return delegatetest.OK(`{"request_id":"r1","exit_code":0,"stderr":"","output":"{}"}`)
	}
	return delegatetest.Refused("EXECUTOR_PAUSED")
})
h, err := bridge.NewRuntime(bridge.Config{PackageID: "MyApp", AppDir: appDir,
	DataDir: t.TempDir(), Auth: auth, ExecutorSocket: e.Socket})
// serve requests with h, then check e.Requests()
```

The fake speaks protocol v1's framing only: it checks no session and no
policy. `ExecutorSocket` is for tests: the package CGI and worker
(`bridge/cmd/runtime`) never set it, so no request can choose the socket.

Read DSM service and port definitions without root with [dsmservices](docs/dsm-service-ports.md).

## Development

For ES module frontends and lazy routes in DSM windows, see
[frontend bundles](docs/frontend-bundles.md).

Native foreground daemons can opt into bounded crash recovery in their generated
runtime config; see [native daemon restart policy](docs/native-daemon-restart.md)
for defaults, status diagnostics and the required CLI/templates integration.

```sh
pnpm run gates                  # basic checks for development and release
pnpm run gates:full             # extended checks, only when explicitly requested
bash scripts/gate.sh --plan    # print the default workloads without running them
go generate ./...              # after editing protocol or delegate specs
```

Basic checks cover core unit tests, native builds, static policy and manifest
validation, npm packing and tarball content scans. Full adds target matrices,
runtime containers, daemon/gateway integration, Rust target checks, cold
executor reproducibility and registry integration. Full is optional for releases.
See [release checks](docs/release-checks.md) for all entry points.
A configured `SYNOPKGLAND_DOCKER_SSH` supplies build isolation for frontend checks;
it does not enable extended integrations. Rust runs only in Linux containers.

### Contributor checks

Local release checks and private CI share the basic gate. From a clone with
dependencies accessible, install Git, Bash and the Go toolchain declared in
`go.mod`, then run:

```sh
git fetch origin
pnpm run gates
```

Basic checks need Node.js/pnpm, Go and Python. Extended checks additionally use
`uv`, Rust/rustup and Docker for supported runtime and target checks. Rust runs
inside a Linux container. A release uses basic checks; extended checks require
`pnpm run gates:full`.
Neither gate requires a NAS or DSM login.
The root module's Compose prepare tests read Linux kernel routes from `/proc`;
run those checks on Linux or in a Linux container. Docker SSH redirects the
Rust/TS segments; root Go checks still run on the machine invoking the gate.

Docker SSH is optional. Contributors can use their own local tools and Docker
engine with `SYNOPKGLAND_DOCKER_SSH` unset, or an SSH-accessible Docker host:

```sh
SYNOPKGLAND_DOCKER_SSH=builder.example pnpm run gates
```

`builder.example` is a placeholder; supply your own host. Set
`SYNOPKGLAND_GATE_BASE` to another fetched ref when comparing a different base.
On a shared host, keep the `synopkgland-` gate images and cache volumes; remove
only containers and temporary files created by your run.

Executor source or build-input changes require a matching immutable inventory.
Build it only as `executor-digests.sh` specifies; other build inputs can change
the resulting digests. Unrelated patches reuse the committed inventory.

License: MIT for SDK code; retained upstream Compose fixtures have separate
[licenses and notices](compose/testdata/README.md).

## Notifications and App entry

Use [`notify`](docs/notifications.md) for stable notification delivery identities,
event/key throttling and App-owned webhook/SMTP attempts. The App retains its
durable outbox and retry policy.

[`App entry policy`](docs/app-entry.md) covers the centralized CGI admin gate
and the non-blocking frontend `EntryGuard`.

Use [`dsm.LookupAccount`](docs/native-account.md) for a complete single-account
snapshot, provider source, numeric groups and distinct lookup errors.
Use [`dsm.SearchDirectory`](docs/directory-search.md) for a bounded search of
DSM account and group names, and the [`directory`](docs/directory.md) service to
let users pick people and groups and to share with them by stable reference.

## Identity gateway

See [gateway access failures](docs/gateway-access.md) for admission errors and
localization, and [DSM-managed HTTPS ingress](docs/gateway-ingress-design.md) for the
native transport, certificate trust requirements and direct fallback.

## Upstream Compose

See [Compose packages](docs/compose.md) for schema-2 planning, identity gateway transport, immutable artifacts and explicit DSM acceptance blockers.

## Described commands

[Syno Package Land API 描述 v1](spec/api/v1/README.md) defines authenticated discovery, explicit task-level commands, fixed workflow adapters, and the public JSON Schema. `api.WithDescription` serves the private build artifact using DSM authentication; `api.DescribeRoutes` exports the actual registry to the build tool.

See [runtime storage and NAS idle periods](docs/idle-storage.md) for volatile worker liveness and durable job/approval state.

For public-network URL downloads and registry access, see [outbound HTTP policy](docs/outbound-http.md).

For credential-authorized IPC between package accounts, use
[`ipc.StartPackagePeerUnix`](docs/package-peer-ipc.md).

## Single operation registry

Native RPC Apps declare operation metadata in a `synopkgland.api` v2 JSON registry.
The CLI generates permissions, runtime bindings, the private API descriptor,
ctl commands, AI/MCP tools and the App reference from that one source. English
summaries are not maintained in a second skill or document. Each operation needs
an explicit `ai` class: read, preview, draft, propose, local, one-click,
human-only or hidden. Reads and previews cannot mutate; drafts require a
non-mutating preview and human confirmation; no AI write runs without a
person's click, and Allow changes only lets the model propose. The shared
proposal, receipt and AI audit formats are in the same document. Long operations use a fixed job flow. Optional consent, targets,
risk, tier, undo, audit, MCP and ctl exposure, ctl gateways, runtime-tool
carriers, labels, subject (caller or App data) and shared schema `$defs` are described in
[AI operation semantics](docs/ai-operation-semantics.md), together with
`api.NewToolCatalog` for runtime namespaces.

Go Apps embed the generated full registry and construct the server with
`api.NewServerWithOperations`; `ValidateOperationRegistry` checks exact handler,
spec and permission equality before handlers or migrations run. Only the fixed
describe and identity ceremony routes are infrastructure exceptions. SDK-owned
capability metadata lives in `api/operations.json` and defaults to hidden.

A Go consumer of another App's description (`synopkgland.describe` or
`generated/synopkgland-api.json`) checks it with
`api.ValidateDescriptor(raw, packageID, version)`, the same rules as the CLI's
ctl discovery; both run the cases in `api/testdata/descriptor-conformance.json`.
`synopkgland.describe` also accepts `{"if_none_match":"<sha256>"}` and then
answers `{"not_modified":true,"sha256":...}` when the description is unchanged
(see [API description v1](spec/api/v1/README.md)).

The bridge exporter `bridge/cmd/describe` constructs its actual route set without
starting an App. Python, Node and Rust share the existing bridge runtime: the
CLI binds the digest of generated `synopkgland-operations.json`, and startup
refuses altered metadata or route/spec inequality before dispatch. No new
transport, proxy or service is introduced.

Run `synopkgland generate`, `synopkgland generate --check` and
`synopkgland check` before building with matching SDK/CLI/templates releases.
OpenAPI imports use the same v2 format; every imported operation is hidden until
reviewed per API. Wrapper-owned specs and adapters stay under `synology/`.

External-service passwords and tokens should use the [request-only Secret contract](docs/request-secrets.md), including its persistence and diagnostic boundaries.

Private native audio/video playback is available through the Go `media` service
and TypeScript `mediaUrl` helper; see [media grants](docs/media.md) for owner hooks,
session binding, renewal, and Range handling.

Full-page Apps use [`@synopackageland/sdk/entry`](docs/entry-page.md) for boot,
shared context and sign-in display caches; Go Apps answer `app.status` in the
user's DSM display language with `api.AppStatusHandler`. Native mobile Apps use
[`@synopackageland/sdk/mobile`](spec/native/v1/README.md) for actions and browser
fallbacks; shell implementations use the DOM-free `./mobile/shell` contract.
SynoPkgNative protocol 1 and the `mobile:` manifest are stable, with optional
additions and capability-based degradation under the documented compatibility policy.

Native HTTP Apps declare a `synopkgland.api` v3 registry with
`ctl.transport: native-http`. The SDK exports validated descriptors and HTTP
inventories, shared Go/TypeScript types and JSON schemas, and serves authenticated
metadata through the existing DSM CGI entry. The CLI handles upstream credentials,
HTTP execution and bounded file transfers. See the [native HTTP contract](api/nativehttp/README.md).

### Offering another package

An App can offer another Package Land package: detect it, open it, or send an
administrator to Package Center with `packageCenterUrl()`. See [offering
another package](docs/install-another-package.md).

### Raw TCP protocols

Use manifest-declared `ipc.ListenTCP` for raw TCP services; bind scope and allowed
ports are compiled by the CLI. Omitted or `loopback` scope binds `127.0.0.1`;
explicit `scope: all` binds `0.0.0.0` on every IPv4 interface.
Use the DSM firewall to restrict access to an all-interface port.
See [declared TCP listeners](docs/raw-tcp-listeners.md)
for policy, lifetime, audit and authentication boundaries.
