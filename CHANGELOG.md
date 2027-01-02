# Changelog

## 0.53.109 (2027-01-02)

- **`AppSettingsPage` and `useSettingsDraft`: a settings page for the AppShell.** The App names its tabs and fills them with sections; a section registers its draft, and its tab gets one Reset and Apply at the bottom right. After the App's tabs comes an Advanced tab by itself, with what the SDK offers this user: the executor's approval while it is needed, background saves, the Application Portal, Shared Folders and the server log details. With one tab there is no tab strip. Unsaved changes survive a tab switch.
- The portal, Shared Folder and server log panels are quieter: Apply shows beside its field only while it would change something, Control Panel is a link under what it belongs to, and a ready folder states its access once. No function is gone. `PortalSettings`, `SharedFolderSettings` and `ServerLogSettings` stay exported.
- AppShell: `session` (a `createSession` result) shows the App's own signed-in user in the account row and signs out through it, so an App builds no row of its own.
- The approval page no longer repeats the App's name above its card inside AppShell, Choose folder follows its value, and Retry sits with the other actions of its message.
- Components that listen to the executor's status stop listening when they unmount.
- Reuse the existing executor release and digests.

## 0.53.108 (2027-01-02)

- **AppShell: a settings tab taller than the window scrolls again on a wide window.** UI kit 0.25.85 and later wrap the tab panel in one more element, and the shell's scroll rule no longer reached it: the end of a long tab was cut off.
- Maintainers: the shell layout browser check scrolls the long tab to its last line, and the entry preload check says when `ts/dist` has not been built.
- Reuse the existing executor release and digests.

## 0.53.107 (2027-01-02)

- **AppShell: a phone page with page actions no longer freezes the browser tab** (regression in 0.53.106). Do not use 0.53.106 for an App with a Vue page; replace it with this release.
- The server log file a container App keeps has its own bounded queue in Python, Node and Go. When its disk does not answer, requests, the container's output and the detail switch go on, and `flush` and `stopped` keep their limits. Lines past the queue's 1 MiB are missing in the file only and are counted there once.
- The identity gateway's servers and proxy, the ipc server and the outbound probe use `serverlog.ErrorLog`, which writes nothing for an ordinary end of a connection, such as a client that leaves during the TLS handshake.
- Reuse the existing executor release and digests.

## 0.53.106 (2027-01-02)

- **A container App's server log survives an upgrade.** With the plan field `server_log_file` (the CLI passes it from 0.55.4) each service that runs as the package account also appends its lines to `target/compose/log/server.log`, at most 1 MiB and one old file. The CLI copies it to `<var>/serverlog/server.log` on an upgrade, and DSM Support Center collects both. The App changes nothing; the lines still go to the container's output.
- **The Python App SDK installs with pip** from the release tag (`synopkgland-app @ git+…#subdirectory=python`), for a container App's own image. See docs/server-log.md.
- Python: the lines of a `multiprocessing` child (fork, forkserver, spawn) are written before it ends. `flush(timeout)` writes what is open and waits at most that long; Node has `flush(ms)`. Call it before `os._exit()`.
- `started` and `stopped` can name the program (`prog=`) for an App with more than one: `started(VERSION, program="agent")`, `started(VERSION, {program: 'agent'})`, Go `serverlog.StartedAs` and `StoppedAs`.
- `failed()` without a measured duration leaves `ms` out instead of writing `ms=0`.
- The server log panel keeps the keyboard focus after Apply and "Switch off now", so Escape closes a dialog around it. `title` replaces its heading and `title=""` leaves it out.
- AppShell draws no empty top bar on a phone page with only sticky form actions, and no hidden tab bar on a wide page.
- settings.cgi shows the App's real address with path ingress, and no row when there is none (it showed port 0).
- Reuse the existing executor release and digests.

## 0.53.105 (2027-01-02)

- **Native Node, Python and Rust Apps keep a server log.** The bridge runtime writes `<var>/serverlog/server.log`, takes the App's own lines from its stderr, and passes the request's number into the App (`refOf()`, `ref_of()`), so one failure is one line with the number the browser shows. `bridge.json` accepts `server_log.categories`, served as `log.detail.status` and `log.detail.set`.
- **The server log panel is one line**: a multi-select of the categories with their descriptions, the minutes left and Apply. It follows changes made elsewhere and can link to DSM Support Center. It needs `@synopackageland/ui` 0.25.88.
- `serverlog.Category` has an optional `Description` (at most 160 bytes per locale).
- Writing detail state, usage and folds no longer happens during a request: the two-second watcher and process exit do it. **A short CGI calls `serverlog.Flush()` after `cgi.Serve` returns.** Details opened without a directory now expire too.
- `background.SubmitRequest.Kind` names the job in its server log line (`op=bg.job.<kind>`). Expected refusals of a job write no line and carry no number.
- `api.NoteHTTPError(w, err)` gives a `HandleHTTP` handler that answers in its own format the error number and its one line.
- `serverlog.FileAudit(path)` is a ready audit hook for an App without a database.
- A folded line lists each error number once.
- Reuse the existing executor release and digests.

## 0.53.104 (2027-01-02)

- The server log for Node (`serverlog` in `@synopackageland/app`) and Python (`synopkgland_app.serverlog`): the same lines, error numbers, folding and detail categories as Go. A call never waits for the output. See [Server log](docs/server-log.md#node-and-python).
- Container Apps: an administrator switches the detail categories on the DSM-origin settings page of the identity gateway; the services read the state from a read-only mount. Declare `server_log.categories` in the manifest with a CLI that supports it.
- `serverlog.Audit` has a `Reason`, and an automatic switch-off (30 minutes, size limit, restart) reaches the audit hook too. Set the hook before `Open`. With a hook, the log line no longer names the administrator.
- Reuse the existing executor release and digests.

## 0.53.103 (2027-01-01)

- `serverlog.Persist(dir)`: a CGI, whose output DSM does not keep, writes its server log lines to `<dir>/server.log` (1 MiB and one old file), and repeats of one fault fold across its processes. Call it once at the start with the directory given to `Details.Open`. See [Server log](docs/server-log.md).
- Reuse the existing executor release and digests.

## 0.53.102 (2027-01-01)

- `serverlog` and `api.WithServerLog`: one line per unexpected failure or slow request (time, operation, code, duration, phase, cause) with an error number (`error.ref`) that the browser shows through `errorRef` and `withErrorNumber`. Success and expected refusals write nothing; repeats fold into one line. See [Server log](docs/server-log.md).
- Detail categories (debug, performance, database, outbound, AI and the App's own) that an administrator switches on for 30 minutes: `serverlog.Declare`, `api.LogDetailRoutes` (`log.detail.status`, `log.detail.set`) and the `ServerLogSettings` panel.
- `serverlog.JobFailed`, `JobRecovered`, `JobFinished`, `SlowAction`, `Started` and `Stopped` for work outside a request; failed background jobs carry `errorRef`.
- The SDK's own `[redacted]` prints on the request path are replaced by these lines.
- `daemonctl` writes whole lines, keeps failure lines first when its queue is full and gives each child its own pipe.
- Reuse the existing executor release and digests.

## 0.53.101 (2027-01-01)

- v2 operation registries and descriptors accept authenticated file download declarations and cursor paging metadata for the matching CLI. Download declarations can keep the RPC available as an AI read tool.
- Reuse the existing executor release and digests.

## 0.53.100 (2027-01-01)

- AppShell fill pages preserve the spacing between `SectionTabs` and its content on phones by leaving `.contents` wrappers boxless.
- Reuse the existing executor release and digests.

## 0.53.99 (2026-12-30)

- `AppShell` passes on the sidebar of UI 0.25.77. Every field of an `AppShellPage` the shell does not use itself goes to its sidebar row unchanged (`AppShellPageItem`): `mark`, `menu` (a pick emits `itemAction(page, key)`), `busy`, `disabled`, `attrs`, and fields a later UI adds, with no SDK release. The new `groups` prop declares sections by `key` for pages whose `group` names it, with the kit's group fields passed on: `actions` (heading buttons such as "New folder"; a press emits `groupAction(group, key)`), `scroll` (only this section scrolls) and `narrow`. A declared section is drawn even without a page, so "New folder" stays with no folder yet. `sidebar-collapsible`, `sidebar-collapse-below` and `v-model:sidebar-collapsed` are forwarded to AppLayout next to `sidebar-storage-key`. The phone drawer shows a row's menu (always visible on touch) and the heading buttons; the tab bar stays as it was, without menus. Pages added, renamed and removed at run time keep the current page mounted; pages that share one `component` read which page they are with the new `useAppShellPage()`. Apps that use none of this pass the UI what they did before. With a UI older than 0.25.77 the new fields are not drawn, the sidebar is otherwise as before and the console says once which feature needs a newer UI; the peer range is unchanged. See [Sidebar rows, sections and a narrow sidebar](ts/README.md#sidebar-rows-sections-and-a-narrow-sidebar).
- `AppShell` forwards AppLayout's `#sidebar-header` slot (UI 0.25.79) with its `{collapsed, phone}` scope: the App's main action, such as an `AppSidebarButton` "New meeting", sits at the top of the sidebar, an icon in the narrow sidebar and full width at the top of the phone drawer. Only when the App fills it; an older UI draws nothing there. See [Main action at the top of the sidebar](ts/README.md#main-action-at-the-top-of-the-sidebar).
- Fix: on a phone in DSM's portal, DSM's header and the App's content parted by up to 4 px while the bars hid or showed on a recent UI, whose bars use another easing; the header now takes the UI's easing as it takes its speed.
- Development: the SDK's own tests and types build against UI 0.25.79 (was 0.25.10).
- Reuse the existing executor release and digests.

## 0.53.98 (2026-12-30)

- `directory`: share with DSM users and groups. `Search` (route `nas.directory.search`, frontend `createDirectoryProvider(ctx)` in `@synopackageland/sdk`) finds people and groups for the UI kit's PeoplePicker: its answer is `{options, truncated}` with `PeopleOption` entries, plus `unsearched` (sources that did not answer) and `displayNames` (per source, whether full names were matched). Every account that may use the App may search, checked fresh on each call: DSM must verify it now (enabled, no expiry; LDAP accounts not yet), and the search itself enforces the App's entry mode (admin-only, or Application Privileges); otherwise `directory_not_allowed`, the same for every name. Such an App shows its users the NAS's and its domain's account and display names; DSM's own sharing setting does not limit it. At least 2 characters, at most 25 results, 20 searches per minute per account, whatever spelling of the name it signed in with; whole names (and whole full names of local accounts) come first even beyond DSM's first 25 matches, then names that begin with the text, and 5 places are kept for groups when users and groups are asked for; the log has caller, result count and query length only. `Ref` is a stable, versioned reference (`dsmref1.…`): SID for domain accounts, a generation from a local ledger for local ones, so a renamed or recreated account or a reused uid never inherits shares. `Resolve` (same, changed, gone, unknown; an unreachable directory is unknown), `Memberships` (fresh on each call), `MayAccess` (the caller or one of their groups) and `Access` (whether a person may open the App; groups unknown) work on refs the App stored. `Watch` keeps the ledger current in a long-running process. The ledger reads DSM's account files under its lock and accepts a disappearance only from a complete file that a second read confirms, so a half-written file is never a deletion. Losing the ledger makes local references unknown: keep `<data dir>/directory` in the App's backup. See [Directory](docs/directory.md).
- `dsm.LookupDirectoryName` and `dsm.DirectoryGroups`: one exact name (a local name must be in DSM's own list, so package accounts are never found), and the names of group ids, through the native directory bridge. `dsm.SearchDirectory` puts whole and leading matches first, within a source by looking at up to 200 of DSM's names, and across sources; its limit counts returned entries, and unconfirmed names are counted in `Omitted` apart. `dsm.DirectoryMatchRank` is that order.
- `internal/filewatch`: the identity gateway's passwd watcher, now shared with the directory ledger; behaviour unchanged.
- `dsm.SearchDirectory`: a bounded search of DSM account or group names (local, domain, LDAP) by part of the name, as the package account. It returns at most 25 entries with name, display name, kind, uid or gid, source, the SID of a domain result, whether a local account is disabled and a local group's member count, unknown values as nil, and whether more matches exist. It is a new native bridge in `dsm/native`. Local accounts are also found by full name (domain and LDAP by name only; each result says which). A domain or LDAP source that fails or times out no longer hides local results: each source is searched on its own, with its own share of the deadline, and the result names the sources that did not answer. An entry that cannot be confirmed is left out and counted instead of failing the search. It only searches: the `directory` package decides who may. Domain results were measured only on a domain controller, not on a member server; LDAP is unverified. See [Directory search](docs/directory-search.md).
- `scripts/check-timeout-policy.mjs` is green again: the background schedule sentinel, the spool wait's poll floor, the compose availability probe cadence and jitter, the delegate worker's retry spacing, the notice page's button re-enable timer and the gateway sign-in's 1.5-second bound on its DSM language read are reviewed non-failure clocks in `scripts/timeout-allowlist.json`. A bootstrap test covers a language read that never answers: sign-in still goes on, without the language.
- Reuse the existing executor release and digests.

## 0.53.97 (2026-12-29)

- `AppShellPage.navItem`: the id of the page whose navigation item is selected while this page is current, in the sidebar, the top navigation and the phone tab bar; a press on it opens that page. `v-model`, the slots' `page` and the title stay the page's own, and such a page keeps its phone title bar. It follows `pages`, so an App switches it (and `hidden`) at run time without remounting the page or moving its scroll position: a live page that ended stays on screen under "Meetings" and drops its own item. An unknown id selects nothing. See [App pages](ts/README.md#app-pages).
- `scripts/notice-page.mjs`, `scripts/dsm-languages.mjs` and `scripts/check-timeout-policy.mjs` also run through a symlinked path; there `--check` used to pass without checking anything.
- Reuse the existing executor release and digests.

## 0.53.96 (2026-12-29)

- One no-access page for the entry and the identity gateway. Both draw the SDK's notice page from one source, `spec/notice/notice-page.html`, which `scripts/notice-page.mjs` generates into Go and TypeScript (its `--check` runs in the gates): a centred card with the App's icon and name, a title, one text and the actions, in the UI kit's DSM 7 colours, pill buttons and focus ring, dark in a page of its own when the browser prefers it, 44 px targets, full-width buttons on a phone. The entry's pages (no access, session, sign-in unavailable, could not open) were bare text at the top left; the entry now reads the App's icon from its DSM launcher. The gateway's failure pages, "App starting", "App is not running" and the missing DSM address page use it too. The CSP stays strict: style and script by hash, no inline handler, no remote source. See [The no-access page](docs/gateway-access.md#the-no-access-page).
- Same wording: the gateway's `admin_required`, `app_privilege_denied` and `group_required` say what the entry says, who may use the App and what to ask an administrator, with the App's name, in all 9 locales. The texts come from the entry's catalog `ts/i18n/authorization`; `group_required` is new there, and `admin_required` has a text with the App's name. The JSON codes, keys and statuses are unchanged; `message` is the new text.
- Fix: the gateway's no-access page spoke the browser's language. Once DSM verified the account it now speaks the account's DSM display language: the authorize CGI's bootstrap page reads it on DSM's origin as the entry does and the CGI passes it back with a refusal or in the sealed assertion. `Accept-Language` stays for pages before sign-in and when DSM's language is not known. A display hint only.
- Fix: the gateway's no-access page had only "Open DSM". It now offers "Back to DSM" and, for an App on DSM's own origin (path ingress), "Sign in with another account": DSM's logout with the session's token in a header, the gateway's sign-out, then the App's own address. An App on its own port or host name offers only "Back to DSM". See the security notes in the gateway documentation.
- Traditional Chinese texts say 您 instead of 你 everywhere the SDK ships them.
- Simplified Chinese texts say 您 instead of 你 too, in the SDK's catalogs and the gateway's, as DSM's own texts do. The glossary check (`ts/test/glossary.test.ts`) now keeps 你 out of both, the gateway's catalogs included; it had wrongly refused 您.
- The no-access texts are shorter, so they read well on the card: `app_privilege_denied` says the account may not use the App and where the administrator allows it (Control Panel > Application Privileges > Edit); `admin_required` and `group_required` lost their second sentence's extra clause. All 9 languages.
- Reuse the existing executor release and digests.

## 0.53.95 (2026-12-29)

- The entry's "No access" page has a way out and the DSM language. An account the App refuses (`app_privilege_denied`, `admin_required`) gets "Sign in with another account" and "Back to DSM". The first one sends DSM's own logout with the session's token, then opens the page's own address without its query and hash, which takes DSM's sign-in and opens the App again. The page says that this also signs out DSM in this browser. "Back to DSM" opens DSM's desktop in the same tab. It is left out in a DSM window, and where the origin root may be the App's own portal port or host name. The session and unavailable pages get "Try again" and "Back to DSM". An App whose `mount` throws now gets a "This app could not open" page with the same actions (the boot still rejects). Texts in all 9 SDK locales. See [The entry's own pages](docs/entry-page.md#the-entrys-own-pages).
- One language order for the whole entry, `entryLocale`: the locale `app.status` answered, else the account's DSM language, else DSM's default (the system language, when the session may read it), else the browser. The refusal and session pages used the browser's language even when the entry already knew the account's DSM language. `readDsmLanguages` reads the account and system languages separately; `readDsmLanguage` still gives the `app.status` hint.
- A signed-in account the App refuses gets the no-access page at once. Before, the entry sent it to DSM's sign-in. On DSM 7.4.1 that ended without a word: DSM's App start showed the desktop, and the alias showed DSM's sign-in form to an account that was already signed in.
- `PortalStatus.url` (the link `PortalSettings` shows and copies) is the short form `https://<host>/<alias>`. DSM's nginx answers it with a 301 to `/<alias>/`, and on DSM 7.4.1 both forms open the App. `PortalSettings` treats `/<alias>` and pages below `/<alias>/` as the alias page.
- Reuse the existing executor release and digests.

## 0.53.94 (2026-12-28)

- An idle App no longer wakes the NAS several times a second. Each wake-up could read program pages back from disk on a NAS with little memory.
  - The root executor waits for a change of its lifecycle mailbox (inotify) instead of reading it every 500 ms; on a small NAS its reads went from 1498 to 26 a minute. Stop, start and purge are acted on as fast as before.
  - The compose supervisor probes a healthy App about every 5 s instead of every second. From the first failed probe it is back to every second. An App that ends is still noticed at once; one that hangs is reported within 5.5 s plus the probe budget (was 1 s).
  - The background runner and the delegate worker wait for a change of the spool, the next schedule, or 30 s. A new job starts at once. `Store.TickDue` and `Store.NewWake` serve a worker with a loop of its own.
  - Where a directory cannot be watched, each of them polls every 500 ms as before.
- Ship executor 0.53.8. Rebuild Apps to get it. An App whose policy is unchanged keeps its approval: the installed executor takes the new one over under the approved policy.

## 0.53.93 (2026-12-28)

- Fix: on a first install, an administrator could not approve a package in the first five minutes after it started. The window said the App was starting and showed the password field for a moment every few seconds, losing what was typed. Now a package that was never approved asks for approval at once: the client answers `EXECUTOR_UNAVAILABLE` without the start grace when root's state and socket directories for the package are both absent. On a NAS where another package is approved already, the package account cannot read that; the administrator's window still asks at once from DSM's own task list, and other users may see "starting" for up to five minutes.
- Fix: an approval form that is open stays in the page, with what was typed, whatever a background status read answers (ExecutorApproval, ExecutorSettings, ExecutorNotice, BackgroundSaveSettings). It closes when the approval is there, or after a submit or a cancel.
- Fix: an approval made before the file scope could be read ended ready with a wrong "Approval could not be completed".
- A package that is approved is not asked again by this release. The specs name the start grace as it is: five minutes.
- Reuse the existing executor release and digests.

## 0.53.92 (2026-12-28)

- Fix: in a Vue development build, `AppShell` printed `[Vue warn] Set operation on key "value" failed: target is readonly.` on every patch. Its template ref keys had the names of the variables that hold them, so the built template wrote to a read-only ref. Production builds were not affected, and nothing changes in behaviour. `@synopackageland/ui` 0.25.72 has the same fix.
- Reuse the existing executor release and digests.

## 0.53.91 (2026-12-26)

- Fix: a fill page (one that shows a `SettingsPage`, `SectionTabs fill`, or sets `fill`) was slow with a long list. AppShell's rules asked with `:has()`, sibling and `:nth-child(of)` selectors, which Chrome tested on every element of the page: with 2000 rows, adding, removing or changing one row cost about 4 seconds of style recalculation. The rules now read marks on the elements (the UI kit's `data-ui-holds-fill`, or the shell's own where an older UI kit writes none), and a change costs under a millisecond or two however long the list is. The layout is the same; an App that split its lists or wrote CSS around this can keep or drop that. One difference: when a page sets `fill` and its only `SettingsPage` or `SectionTabs fill` is hidden, the first shown child now takes the height.
- Reuse the existing executor release and digests.

## 0.53.90 (2026-12-25)

- `compose`: `compose/control replaced` names the services whose container an upgrade's worker replaced. It compares each shipped service with the project `.env` values substituted against a record in the package's var folder (`compose-services.json`). A CLI-built package uses it to tell the administrator, after a Package Center upgrade, how to keep Container Manager's profiles.
- Docs: why an upgrade that replaces a container can lose its Container Manager profile, how to recover, and what prevents it.
- Reuse the existing executor release and digests.

## 0.53.89 (2026-12-25)

- `installsettings`: a port that another service has registered with DSM is refused with a `PortConflictError` (`INSTALL_PORT_CONFLICT`, still `errors.Is(err, ErrPort)`) that names the port, the key, DSM's service ID and its title from DSM's service definitions, and says what to do. `install/control` writes port errors to `SYNOPKG_TEMP_LOGFILE` too, so Package Center shows them instead of a bare failure. New `CheckPorts` (`install/control check`) runs the installer's selection and checks without writing anything, for a preupgrade.
- `compose`: LAN ports may declare no conflict policy (`LANPortConflictPolicy` 2), so a LAN port another service has registered is refused at install. Before, it only warned; Container Manager then registered only the container's other ports, and every later upgrade failed with 1202 (seen on DSM 7.4 with Synology Meet's 27000–30000 range). The planner still accepts `conflict: warn` from earlier CLIs, which keeps the port as before. The package's own container profile, also one an earlier installation left, is still not a conflict.
- `installsettings`: on a fresh installation over kept package data, a retained port that another service has since registered gives way to the wizard's value, so uninstalling with the data kept and installing again moves it. An upgrade keeps the retained port and stops with the conflict.
- Reuse the existing executor release and digests.

## 0.53.88 (2026-12-25)

- `compose`: a service can run an image the package ships (`ServicePolicy.ImageArchive`, `image_archive` in the request: the image's config and digest, which the CLI reads from a `docker save` archive). The planner tags it `synopkgland.local/<project>/<service>:<config digest>`, sets `pull_policy: never`, creates no registry proof and treats the config's `VOLUME`s as for registry images; the lock marks it `archive` with its digest and unpacked size. Registry diagnosis and the image record skip shipped images. `compose/control preflight` at preinst stops with `COMPOSE_IMAGE_SPACE` when the volume of Container Manager's image store lacks about twice the unpacked shipped images, and at an upgrade logs `COMPOSE_IMAGE_SUPERSEDED` with the tag of each previous shipped image Container Manager keeps. DSM's docker-project worker loads the archive (`preload-image`). See [Shipped images](docs/compose.md#shipped-images).
- Reuse the existing executor release and digests.

## 0.53.87 (2026-12-25)

- `compose`: a bridge service may publish up to 8 declared LAN ports, TCP or UDP (`ServicePolicy.LANPorts`, `lan_ports` in the request). Each must match an install port of the same default and protocol with `conflict: warn` and `container: <project>-<service>`, so the wizard and preinst's `servicetool` check cover it, and the service needs `egress: internet`. Container Manager alone registers a published port with DSM: `installsettings` leaves ports with a `container` out of the package's `.sc` (a second registration made Container Manager's profile update fail with 1202, Package Center 277, on the first upgrade on DSM 7.4.1 / Container Manager 24.0.2-1706), and `CheckPort` does not report the package's own container profile (`<container>-<n>_<protocol>`) as a conflict. The shipped document publishes `${SYNOPKGLAND_PORT_<KEY>}` on the same container port (or a fixed `target`) and sets `SYNOPKGLAND_PORT_<KEY>` in the service's environment; `Prepare` already writes the selected values into the project `.env`. The lock records them under each service's `lan_ports`. See [LAN ports](docs/compose.md#lan-ports).
- `compose`: `Plan.Notices` names upstream keys the shipped document does not carry as written: `ports:` entries that neither the Web ingress port nor a LAN port covers (`COMPOSE_PORTS_UNDECLARED`), and `container_name`, `user` and an isolated service's `dns` (`COMPOSE_KEY_REPLACED`). Before, they were dropped silently. Plans without LAN ports produce the same document and lock.
- Reuse the existing executor release and digests.

## 0.53.86 (2026-12-24)

- `sqlitestore`: a write that queues while a commit runs shares the next commit. A group took only the work of the one priority it was dispatched for and of one durability, so on a disk where a sync takes half a second a request waited for the commit in progress, then for an Urgent group of one (a lease renewal) and for each Background group in front of it, each with its own sync; one App logged groups of one with 31 writes waiting. A group now takes, within its item, byte and work limits and in each queue's order, the work of its own priority, then the waiting Urgent and Interactive work. Background work still joins only a group dispatched for Background, so a request never waits for a daemon callback it did not queue behind. Writes of different durability share a group, which commits at the strongest of them (`synchronous=FULL` when any write asked for `Full`): a `Normal` write loses nothing by a sync, and a `Full` one would sync in a commit of its own. `WriteStats.Durability` stays the write's own. See [Write safely](docs/sqlite-store.md#write-safely).
- Reuse the existing executor release and digests.

## 0.53.85 (2026-12-24)

- Add `sqlitestore.Options.WriterTempStoreMemory`: the writer's group transactions keep SQLite's temporary storage (statement journals, TEMP tables, sorts) in memory; readers keep their setting. Each callback runs in its own savepoint, so SQLite copies every page a callback changes into the statement journal; with `temp_store=FILE` a journal over 64 KiB spilled to a temporary file that was written, truncated at each savepoint release and deleted at COMMIT. In one App's 30-NAS fixture that was 41 of 80 MB/min its worker wrote. `Exclusive` work keeps `temp_store=FILE` (an in-place `VACUUM` or a migration's `CREATE INDEX`); SQLite drops the TEMP schema when the setting changes, so the Store runs `ConfigureWriter` again after each switch, which must therefore be repeatable. See [Writer temporary storage](docs/sqlite-store.md#writer-temporary-storage).
- Fix: the background checkpointer (`BackgroundCheckpoint`) paces itself by the frames the WAL gained since the previous checkpoint (`CheckpointStats.AddedFrames`, new), not by the WAL's total. While readers keep the writer from starting the WAL over, the total grows across checkpoints that each copy a few frames, so the interval fell to one group: a checkpoint with its syncs after every group, copying a page again for every group that changed it.
- Reuse the existing executor release and digests.

## 0.53.84 (2026-12-23)

- Fix: a `media` content request no longer writes the grant store. Every `.content` request ran four store transactions (two `restore`s, the grant check and the expiry extension), each writing, fsyncing and renaming `grants.json`; on a busy NAS volume that held each Range request 3.5 to 4.3 s before its first byte. The checks now read the store without writing (it is only ever replaced by an atomic rename), a transaction writes only when the records changed, and a content request slides the grant's expiry only when less than half of the TTL is left. Authentication, binding, generation, authorization, the seal cookie and the re-read after opening (a grant revoked meanwhile is still refused) are unchanged and each reads the current store. Issue, renew, revoke and a due extension still lock, replace atomically and fsync.
- Reuse the existing executor release and digests.

## 0.53.83 (2026-12-15)

- Fix: a second origin with `cookies: dsm-passthrough` now forwards the browser's `X-SYNO-TOKEN` header to its upstream. The gateway removed it on every route, so a DSM web UI proxied through that origin (Syngle's DSM relay) signed in and showed its desktop, but every DSM App with an SDK backend opened in it answered `credential_not_ready` ("DSM's sign-in credential is not ready"): the App's CGI received the session cookie without the SynoToken DSM's page sent. The token on that origin comes only from the proxied DSM's own pages. The path gateway and an origin without `dsm-passthrough` still remove the header. See [Second origin port](docs/path-ingress.md#second-origin-port).
- Reuse the existing executor release and digests.

## 0.53.82 (2026-12-08)

- Add `@synopackageland/sdk/vue/file-station` (`FilesPage`, `FileBrowser`, `NasPicker`), `@synopackageland/sdk/vue/shared-folder` (`SharedFolderSettings`, `SharedFolderPermissionDialog`), `@synopackageland/sdk/vue/background` (`BackgroundPanel`, `DelegatePanel`, `BackgroundSavePanel`, `BackgroundSaveSettings`) and `@synopackageland/sdk/vue/executor` (`ExecutorSettings`, `ExecutorApproval`): each is its own module with types, so an App can load the component on demand with `defineAsyncComponent(() => import('@synopackageland/sdk/vue/file-station').then(m => m.FilesPage))`. `import('@synopackageland/sdk/vue')` could not split a component off, because that module is already in the App's first chunk for `AppShell`. `@synopackageland/sdk/vue` still exports every component, and a bundler still leaves out the ones an App does not use. In a test App with `AppShell`, `LoginPage`, `PortalSettings` and `ExecutorSettings` (`@synopackageland/ui` 0.25.10), loading `FilesPage` on demand instead of statically takes the first chunks from 1297 KiB (334 KiB gzip) to 1208 KiB (307 KiB gzip), all of the SDK's File Station code; the UI kit is one module, so its grid, tree view and file picker stay in the first chunk. See [Loading components on demand](ts/README.md#loading-components-on-demand).
- Reuse the existing executor release and digests.

## 0.53.81 (2026-12-08)

- Fix: on a short path (`shortPath`), the entry page no longer lets the App's own history writes leave it. The page has a `<base>` on the App's folder (the CLI's in-place page at `/<path>` since CLI 0.54.30, or the one the boot adds to `launch.html`), and the browser resolves a URL passed to `history.pushState`/`replaceState` against it, so a hash router writing `#/devices` moved the tab to `/webman/3rdparty/<package>/app/#/devices`, which DSM answers with 404 on reload; after a DSM sign-in it moved to `launch.html#/…`. While the App is mounted on its short path, `bootEntryPage` resolves a fragment against the page's own address and gives a URL that resolves to the App's folder or entry page (`?view=x`, `''`, `launch.html#/x`) the short path; other URLs are unchanged. A same-page `<a href="#…">` the App did not handle sets `location.hash` instead of following the `<base>`. `ctx.host.dispose` releases both. See [Short paths](docs/entry-page.md).
- Reuse the existing executor release and digests.

## 0.53.80 (2026-12-07)

- Add the optional `X-Synopkgland-On-Behalf` request header, `{"via","actor","ref"}`, for a system that calls an App with a DSM administrator's session after a person confirmed the action elsewhere. The server reads it only for a request it authenticated as an administrator, after every access decision, and only as audit data: `Caller.OnBehalf()` (also through `api.HTTPCaller`), `Outcome.OnBehalf` for `api.WithObserver`, `OnBehalf.String()` ("via controller, confirmed by alice, ref op_123") and `OnBehalf.Fields()` for the App's audit entry, and the optional bridge `ctx.on_behalf` (Node `ctx.onBehalf`, Python `ctx.on_behalf`, Rust `ctx.on_behalf`). It never grants or changes a permission, entry rule or the caller's identity. Any other caller's header is ignored and not parsed; an administrator's malformed or repeated header refuses the request with `bad_request`. Older App libraries ignore the new `ctx` member. See [On-behalf attribution](api/REQUESTS.md#on-behalf-attribution).
- Add the optional `Idempotency-Key` header for write and destructive methods. `Server.EnableIdempotency(api.NewIdempotencyStore(dir))`, on a server from `NewServerWithOperations`, stores the reply of each keyed call (success or refusal) with the caller, method and SHA-256 of the canonical params for 24 hours, at most 1024 keys and 64 KiB per reply (a larger reply is kept as its size and digest). A repeat with the same key and params answers the stored reply with `Idempotent-Replayed: true` without running the handler; the same key with other params is `idempotency_conflict`; a repeat while the first call runs is `idempotency_in_progress`. Read methods, public calls and Apps that do not enable it ignore the key, as before. The bridge runtime enables it in `<data>/idempotency` when the App ships its operation registry (`ctl.registry`). See [Idempotency keys](api/REQUESTS.md#idempotency-keys).
- Add `api.ValidateDescriptor(raw, packageID, version)`, which checks a `synopkgland.api` v1 or v2 description (from `synopkgland.describe` or `generated/synopkgland-api.json`) with the CLI's ctl discovery rules: format and version, the bundled JSON schema, package id and version, `transport.path` as the package's own fixed CGI, ingress, the operation registry, commands equal to what the registry derives, bindings, flows, schemas and the JCS sha256. It returns the parsed `*api.Descriptor`, or a `*api.DescriptorError` whose message is the CLI's. The SDK and the CLI run the same cases from `api/testdata/descriptor-conformance.json`. Native HTTP (v3) descriptions stay with the `nativehttp` package.
- `synopkgland.describe` accepts optional params `{"if_none_match":"<sha256>"}` and answers `{"not_modified":true,"sha256":"<sha256>"}` when the installed description has that sha256; otherwise it answers the full description as before. `{}` is unchanged, and any other params are still `bad_request`. See [API description v1](spec/api/v1/README.md).
- Add the optional operation field `subject`: `caller` (the signed-in caller's own data) or `app` (the App as a whole). `caller` needs an `authenticated` or `administrators` permission. See [AI operation semantics](docs/ai-operation-semantics.md#fields).
- The v1 and v2 descriptor schemas describe the optional `payload.ingress` `{"path","serves":"rpc"}`, which declares that the daemon ingress at `ingressPath` serves the App's JSON RPC routes; `path` must equal `ingressPath`. The v1 schema in `spec/api/v1` now matches the CLI's, including `external`. The identity gateway and the validator share one ingress path check.
- Reuse the existing executor release and digests.

## 0.53.79 (2026-12-07)

- Fix: the entry page (`bootEntryPage`) no longer sends a non-administrator of an App with `entry: app-privilege` to DSM when `app.status` answers `admin_required`. That entry gate never refuses with `admin_required`, so the code means `app.status` is reserved for administrators; the page mounts without the status fields (`ctx.user` unset), as a DSM window does. DSM opened the entry page again, so every such user looped between DSM and the page. Add `EntryPageOptions.entry`, which CLI 0.54.28 or later fills from the manifest; without it, and with `entry: admin-only`, `admin_required` stays a refusal. See [Sign-in hand-off](docs/entry-page.md#sign-in-hand-off).
- Fix: when DSM sends the tab straight back to the entry page with the same sign-in, within `ENTRY_BOUNCE_WINDOW_MS` (60 s), the page shows why the App cannot open instead of leaving for DSM again. A one-shot mark in `sessionStorage` records the trip; a reload or a new sign-in goes to DSM once more.
- Reuse the existing executor release and digests.

## 0.53.78 (2026-12-07)

- Security: `api.ServeIngress` now listens on `/var/packages/<package>/var/ingress/ingress.sock` instead of `/tmp/synopkgland-ingress-<package>.sock`. While the daemon was not listening, for example at App start, during an upgrade or after a crash, another package or local account could bind the /tmp path first. The package account could not remove that socket from sticky /tmp, and DSM's nginx then sent users' requests there, with the `id` cookie and `X-SYNO-TOKEN`. `var/ingress` is owned by the package account with mode 0711, so nginx can still connect but no other account can create, replace or remove the socket. The socket keeps mode 0666, and nginx still answers 502 while the daemon is down. Build with CLI 0.54.27 or later, which writes the new path into the daemon environment and nginx; this SDK refuses the old /tmp path. See [`api.ServeIngress`](docs/http-boundaries.md).
- Add `api.ServeIngressListener` for App tests: it runs a handler behind the same ingress handling on a listener the test opens, with the prefix from `SYNOPKGLAND_INGRESS_PATH`. Tests that pointed `SYNOPKGLAND_INGRESS_SOCKET` at a /tmp socket and called `api.ServeIngress` now fail; switch them to this.
- Add `ipc.IngressSocket`, `ipc.PrepareIngress` and `ipc.ListenIngress`. They use the package peer socket rules: a stale socket of the package's own account is replaced only after a refused connection, and a live listener or any other file is refused. The daemon supervisor creates the directory before it starts a daemon of any language that declares `daemon.ingress`.
- Security: the identity gateway's `unix:/var/packages/<Package>/var/run/<name>.sock` upstream is now the default for new builds (CLI 0.54.27 and templates generate it). A TCP loopback port is open to every local process: another package or local account can connect to it directly, skip the gateway and, in header mode, send its own identity headers to act as any App user. The unix socket sits in the package's mode-0700 `var/run`, so only the package account reaches it. A header-mode gateway with an `http://127.0.0.1:<port>` upstream still starts and logs a warning that names the unix form. OIDC, token and none modes and Compose ingress upstreams are unchanged. See [Unix socket upstream](docs/path-ingress.md#unix-socket-upstream).
- Reuse the existing executor release and digests.

## 0.53.77 (2026-12-07)

- With a declared `daemonIngress`, browser `ctx.call`, `ctx.batch` and `ctx.files.endpoint` go to the App's daemon ingress, with the same cookie, `X-SYNO-TOKEN` header, deadline, session recovery and error envelope. The CGI is the fallback only when nginx has no location or no daemon to reach (HTTP 404, 502 or 503 without a JSON reply); a 504 or broken connection rejects instead of running a write twice. `synopkgland.describe` and the SDK's identity, executor, delegate and portal status stay on the CGI, as in CLI 0.54.16's `ctl`. The decision is in the plain `ts/src/ingress-route.js` for CLI-generated DSM windows to embed. See [Calls through the daemon ingress](docs/entry-page.md#calls-through-the-daemon-ingress).
- Describe the optional `payload.ingressPath` in the v1 API descriptor schema, matching v2.
- Reuse the existing executor release and digests.

## 0.53.76 (2026-12-07)

- Clean up `launchParam` from `location.search` via `history.replaceState` in `bootEntryPage` after resolving `ctx.launchParams` (including when `own.link` is already decoded from DSM's character-indexed `0=…&1=…` form), while keeping the URL hash and other query parameters. `portalSignIn` continues sending `launchParam` in `dsmLaunchParamText` format for non-`url` DSM windows. See [Sign-in hand-off](docs/entry-page.md#sign-in-hand-off).
- Reuse the existing executor release and digests.

## 0.53.75 (2026-12-06)

- The only runtime change is backward-compatible bounded LRU eviction in the verified DSM session cache. At capacity, one least-recently-used entry is evicted; existing callers retain the same verification keys, expiration and fresh authorization behavior. ([#283](https://github.com/synopackageland/syno-pkg-land-sdk/pull/283))
- Reuse the existing executor release and digests.

## 0.53.74 (2026-12-04)

- Add opt-in `sqlitestore.Options.PreferInteractive` so waiting interactive writes can run before queued background groups at a transaction boundary. Urgent priority and dispatch-count aging still apply. ([#281](https://github.com/synopackageland/syno-pkg-land-sdk/pull/281))
- Reuse the existing executor release and digests.

## 0.53.73 (2026-12-03)

- Retry temporary DSM verification failures during sign-in, including access checks and account lookup. DSM gets up to four attempts within the existing timeout. Explicit denials take effect immediately.
- Show a localized “Try again” link when DSM verification remains unavailable so users can restart sign-in. Record the stage and failure category in the authorize CGI logs.
- Reuse the existing executor release and digests.

## 0.53.72 (2026-12-03)

- Keep successful Compose installs free of unverified project-conflict guidance.
- Keep the Compose App launcher on DSM until its same-origin ingress path answers for that package. Retry temporary connection errors and 404 responses.
- Reuse the existing executor release and digests.

## 0.53.71 (2026-12-01)

- `sqlitestore` aging now counts the dispatches that passed over a waiting priority instead of the age of its queue head. A burst of Background writes queued before a request was always older than it, so aging ran the whole backlog first, together with Urgent writes such as lease renewals. A request that arrives during a Background backlog now waits for at most the group running and one Background group. Background writes still take every other dispatch and never starve, and a stream of Urgent work yields to the other priorities every eight dispatches. See [SQLite store](docs/sqlite-store.md#choose-priority-and-durability-per-write).
- Add `sqlitestore.Options.BackgroundCheckpoint`. The writer runs with `wal_autocheckpoint=0`, and an SDK-owned `query_only` connection checkpoints main (PASSIVE, and TRUNCATE for an idle WAL file over `JournalSizeLimit`) between writer groups, so no COMMIT includes a checkpoint. `Options.ObserveCheckpoint` receives `CheckpointStats`. Opt-in; the default is unchanged. See [Checkpoint off the writer](docs/sqlite-store.md#checkpoint-off-the-writer).
- Reuse the existing executor release and digests.

## 0.53.70 (2026-11-30)

- Send WebAPI params and request lines without HTML escaping. `<`, `>` and `&` in a value such as an HTML mail body reach DSM as single bytes instead of six-byte `\u003c` escapes; the JSON values are unchanged.
- Raise the WebAPI params limit from 32 KiB to 128 KiB, measured as synowebapi receives them. `webapi.call` request frames may grow by the same amount; the 20 MiB reply limit is unchanged. The Go client exports the limit as `delegate.MaxWebAPIParams`. See [WebAPI JSON](docs/webapi-json.md).
- Ship executor 0.53.7. Rebuild Apps that use `webapi.call` for the new executor digest; administrators approve the new digest.

## 0.53.69 (2026-11-29)

- The entry's default sign-out now reloads the page's address instead of replacing the page with it. With a hash route (`entry.html#/notes/42`), `location.replace` to the same address only moved to the fragment, so the page stayed as it was and sign-out looked like it did nothing. The App's route is kept. The entry boot's default navigation does the same for its own address; a custom `AppContextOptions.navigate` or `EntryPageOptions.navigate` is called as before. See [entry pages](docs/entry-page.md#sign-out).
- Reuse the existing executor release and digests.

## 0.53.68 (2026-11-28)

- Add `HandleIntegration(...).AllowCrossSiteNavigation()`. A route that opts in accepts top-level cross-site navigations (GET/HEAD and form POST), such as payment returns and links opened from mail or chat, and strips Cookie, X-SYNO-TOKEN and SynoToken before the handler runs. Routes without the opt-in and ordinary RPC keep refusing cross-site requests.
- Reuse the existing executor release and digests.

## 0.53.67 (2026-11-25)

- Support static prefix pages declared as ui.path_pages by the CLI. A matching SDK entry uses the prefix for sharing, the HTML asset base for relative resources, and the DSM origin for API calls.
- Resume the full path, query and fragment once in the same tab after DSM sign-in.
- Include installed prefix pages in custom ingress ownership checks. Reuse the existing executor release and digests.

## 0.53.66

- `AppShell` offers Sign out on the entry page that `ui.launch: new-page` opens, a portal alias and a short path (`host` `standalone-web` with `dsmStandalone: true`), as it already did in a DSM window. A page outside DSM and a native shell show the account without it.
- The entry host's `ctx.host.signOut()` ends the DSM session and reopens the page's address signed out, so each entry takes its own sign-in hand-off and keeps the App's route, instead of leaving the user on DSM's desktop. `AppContextOptions.navigate` overrides where it goes. See [entry pages](docs/entry-page.md#sign-out).
- `datamigrate`: a run with work to do takes an exclusive `flock` on `.data-version.lock` in the data directory and reads the state again under it, so concurrent CGI requests, the daemon and lifecycle scripts apply each migration once. The wait has no time limit; the new `RunContext` ends it on cancellation and stops before the next migration. An up-to-date run reads `data-version` only and takes no lock.
- Reuse the existing executor release and digests.

## 0.53.65

- `ctx.uiUpdate.check()` reports a replaced UI only when the page's build and the installed `entry.json` (or legacy entry page) build are both CLI build hashes and differ. Any other build, a gateway reply, a sign-in page, an error or a missing package is unknown, so `UiUpdateNotice` no longer shows "updated, reload" on every load of a DSM window whose build another tool rendered.
- Reuse the existing executor release and digests.

## 0.53.64

- `sqlitestore`: an idle writer lets callers already running queue before it forms its first group, so a simultaneous burst usually shares one commit instead of paying one per arrival. No clock is involved; a lone caller costs one scheduler yield. See [SQLite stores for Go Apps](docs/sqlite-store.md).
- Reuse the existing executor release and digests.

## 0.53.63

- `sqlitestore`: opt in to caller-bound native transactions with `WriteOptions.BindCallerContext`. Set `Options.MaxBatchWork` to limit shared transactions by the sum of declared `WriteOptions.Work` counts. See [SQLite stores for Go Apps](docs/sqlite-store.md).
- Reuse the existing executor release and digests.

## 0.53.62

- `sqlitestore`: preserve connection initialization across `Exclusive` and open reader connections lazily after migrations. Add `MustExist`, `WriteGroupedTx`, dispatch-based priority aging and `PendingByPriority`, `AutoCheckpointPages`, `OverflowCacheKiB`, `VacuumInto`, and cancellation-aware retry for both BEGIN IMMEDIATE and COMMIT. See [SQLite stores for Go Apps](docs/sqlite-store.md).
- Reuse the existing executor release and digests.

## 0.53.61

- `sqlitestore`: write priorities and per-write durability (`WriteWith`), `WriteTx` for `*sql.Tx` code, interruptible writes, `AfterCommit`, `Exclusive`, `MaintainWith`, `Pending`, `OpenReader`, `OverflowReaders`, `ConnectionInit`, `DSNParams`, `JournalSizeLimit`, `BusyRetry`, `Observe` and `Turn`. BEGIN IMMEDIATE and COMMIT wait out other processes' locks without replay. See [SQLite stores for Go Apps](docs/sqlite-store.md).
- `sqlitefile`: `ConfigureWith` and `MaintainConnWith`; `PrepareDir` is needed only when creating the database directory.
- Reuse the existing executor release and digests.

## 0.53.60

- Add the Go `sqlitestore` package for WAL reader pools, single-writer group commit by work, and scheduled SQLite maintenance.
- Reuse the existing executor release and digests.

## 0.53.59 (2026-11-24)

- Add the driver-independent Go `sqlitefile` package for Btrfs NoCOW directory preparation, one-time SQLite database conversion, and scheduled maintenance. Conversion preserves persistent WAL mode, so reopening a converted database keeps WAL even without an explicit journal-mode setting. See [SQLite file layout and maintenance](docs/sqlite-file-layout.md).
- Executor 0.53.6 is unchanged.

## 0.53.58 (2026-11-23)

- SDK-managed daemons default to a 100 MiB active log and seven rotated gzip archives, from `daemon/daemon.log.1.gz` through `daemon/daemon.log.7.gz`. Apps can override both limits in the manifest. Low-priority background compression migrates legacy archives and keeps the source available until gzip publication succeeds. See [Daemon diagnostics](docs/native-daemon-restart.md#diagnostics).

- Executor 0.53.6 is unchanged.

## 0.53.57 (2026-11-23)

- SDK-managed daemons now rotate `daemon/daemon.log` at up to 4 MiB and keep one previous file, `daemon/daemon.log.1`, for up to 8 MiB across both files. On the next daemon start, oversized existing logs keep their most recent 4 MiB. See [Daemon diagnostics](docs/native-daemon-restart.md#diagnostics).
- When the log queue fills or a log write fails, the daemon supervisor drops output and reports the number of dropped bytes in `DAEMON_LOG_DROPPED` when writes resume.
- Executor 0.53.6 is unchanged.

## 0.53.56 (2026-11-23)

- Raw HTTP routes (`api.HandleHTTP`) work when the App is opened through its DSM Application Portal alias. DSM's nginx rewrites `/<alias>/webman/...` to `/webman/...` for the CGI but keeps the alias in the request URI, so every raw download and upload under `/<alias>/` was answered by the JSON dispatcher ("use POST"). The route now also matches when exactly one alias segment precedes `SCRIPT_NAME` and nginx's `PATH_INFO` names the same path. A longer prefix, an alias that is not one path segment, or a `PATH_INFO` that differs is still not a raw route; origin, entry, identity and permission checks are unchanged. Apps that removed the alias from raw URLs in the browser can drop that workaround. See [Fixed browser routes](docs/http-boundaries.md#fixed-browser-routes).
- `api.HTTPPath(ctx)` returns the path below the CGI inside a `HandleHTTP` handler (`/files/a.txt`), with or without the alias. Use it instead of trimming `SCRIPT_NAME` from `r.URL.Path`, which keeps the alias.
- Executor 0.53.6 is unchanged.

## 0.53.55 (2026-11-20)

- A signed-out visitor who opens an entry page link now lands on the App's route after DSM's sign-in, not on its start page. After the Portal alias sign-in, DSM opens the App on the alias page as a DSM window, and that window reads only DSM's `launchParam`, so the route kept as `?link=` was lost. The boot now adds the launch to the alias URL as `launchParam` too, in the form `dsmLaunchURL` uses, and keeps `?link=` for the entry page. DSM's App start, used when the alias is off, also carries a hash route (`#/a/notes/42`) as `route` now. On DSM 7.3.2, both sign-ins kept `launchParam`, and the App's window opened at the route. See [Sign-in hand-off](docs/entry-page.md#sign-in-hand-off).
- Sign-in redirects carry only what is safe to carry. Both sign-in URLs stay on the entry's origin at a fixed path (`/<alias>/` or `/?launchApp=…`). A `route` or `link` that `launchRoute` refuses is dropped from both `launchParam` and the query, and so is a hash that is not an App route. Query values named like a session or secret (`SynoToken`, `_sid`, `sid`, `did`, `token`, `access_token`, `id_token`, `refresh_token`, `password`, `passwd`, `otp_code`, `secret`) are never carried.
- `launchRoute` also refuses a route that leaves the App once percent-decoded: `/%2Fevil.example`, `/%5Cevil` and double-encoded `/%252F%252F…` give undefined, like `//evil.example` and `/\evil` already did. Encoded characters later in a route (`/files/a%2Fb`, `?next=%2F%2Fx`) and malformed escapes stay valid. An App that relied on such a route now gets no launch route.
- Executor 0.53.6 is unchanged.

## 0.53.54 (2026-11-19)

- `installsettings.ChangePorts` saves ports for the next installation or upgrade without rewriting the running daemon inventory, nginx resources or installed runtime settings. Stops and starts keep the effective ports; no restart is requested. In Package Center, use Manual Install to reinstall the same SPK or install an upgrade; if DSM rejects the same version, wait for the next upgrade. See [Installer-selected ports](docs/install-ports.md).
- `ReadPortStatus` exposes configured, effective and pending ports. `PortsPendingMessage` provides an English installation hint for Apps to translate. Effective configuration must be combined with the App's listener health before labeling a port as listening.
- Installation applies pending ports before DSM acquires resources and regenerates nginx configuration. Retained gateway HTTPS origins adopt the installer-selected port in the incoming payload; explicit wizard input and independent external origins keep their validation.
- Executor 0.53.6 is unchanged.

## 0.53.53 (2026-11-18)

- Installer ports may rewrite the identity gateway's second-origin nginx server block (`sso/native-origin-nginx.conf`). Since 0.53.51 every install and upgrade of an App that declares `identity_gateway.origin` failed in preinst with `INSTALL_PORT_INVALID` (on an upgrade DSM had already removed the installed version), and `installsettings.ChangePorts` refused the same configuration. Rebuild such an App with this SDK.
- A port template allowlist test that also runs under root, where the installer port preparation tests skip.
- Executor 0.53.6 is unchanged.

## 0.53.52 (2026-11-18)

- No AI write runs without a person's click. **`Tool.Gate` never returns `run` for a `local` write on the AI or MCP channel**: an AI turn gets `card` with or without Allow changes, and MCP gets `card` with Allow changes (else `refuse`). Allow changes only unlocks `propose`. ctl, a person, still runs a `local` change with `AllowChanges`. An App that ran local changes directly when Allow changes was on now gets `card`: drop that branch and return the card. See [Gate decisions](docs/ai-operation-semantics.md#gate-decisions).
- Shared AI write approval: `Tool.Propose` makes an `api.AIProposal` for every `card`, `propose` or `preview` decision (random ID, principal, method, params and preview digests, turn attribution, `expires_at`, state). `Confirm` checks the person's click on the server (state, expiry at the server's clock, principal, digests) and moves it to `uncertain`; `Finish`, `Cancel`, `Supersede` and `Expire` record the rest. `AIReceipt.ForModel` gives the outcome an App may report back to the model; `Removable` drives the App's retention cleanup (`DefaultProposalRetention`, 30 days). `DigestJSON` and `DigestValue` give canonical SHA-256 digests. Default lifetime 10 minutes, at most 15. See [Write approval](docs/ai-operation-semantics.md#write-approval).
- Shared AI audit format: `api.AIAuditEvent` with `proposed_by: "ai"`, `allow_changes`, conversation, turn and tool call IDs, `proposal_id` and `params_digest`. `Tool.AuditCall` describes a model call; `AIProposal.AuditEvent` a proposal's state. Storage stays in the App. `api.Turn` gains `ConversationID`, `TurnID` and `ToolCallID`. See [AI audit events](docs/ai-operation-semantics.md#ai-audit-events).
- Executor 0.53.6 is unchanged.

## 0.53.51 (2026-11-18)

- A path-ingress identity gateway can serve a second origin on its own HTTPS port. `Config.Origin` (`origin` in gateway JSON: `https`, a package Unix socket `upstream`, optional `cookies` and `headers`) runs a second `Front` on `/tmp/synopkgland-gateway-<package>-origin.sock` behind DSM nginx: no ingress path, administrators only, its own cookie `synopkgland_sso_<package>_origin`, only that port's authority and no response-header timeout (long polls and WebSocket). The authorize CGI accepts that origin's return (`AuthorizeCGI.OriginPort`); a cold sign-in there returns `login_required`. Capability: `idgateway.OriginVersion = 1`. See [Second origin port](docs/path-ingress.md#second-origin-port).
- Cookie mode `dsm-passthrough` (`OriginCookiesDSMPassthrough`) forwards DSM's own `_SSID`, `_CrPoSt` and `stay_login` in both directions and leaves response `Set-Cookie` to the upstream; it strips only the gateway's cookies and DSM's `id` and `did`.
- Installer ports may declare `"conflict": "warn"`: a port DSM lists as in use is kept with an `INSTALL_PORT_CONFLICT_WARNING`; format, range, reserved and duplicate values are still refused. `installsettings.ChangePorts` saves port selections from an App's settings page and keeps them across upgrades. See [Change ports after installation](docs/install-ports.md#change-ports-after-installation) for when saved ports take effect.
- Executor 0.53.6 is unchanged.

## 0.53.50 (2026-11-18)

- An entry page opened through its short path keeps the short path in the address bar. When DSM's short-path redirect marks the page (`?spl-short=<path>` first in the query, from CLI with short-path landings) and the path is the boot's `shortPath`, `bootEntryPage` removes the marker, adds `<base href>` with the entry page's URL and shows the short path with the rest of the query and the hash. A DSM sign-in in the same tab keeps it through the launch hand-off. Package, CGI and WebAPI URLs stay anchored to the entry page; the short path wins over `rewriteToAlias`. Pages opened without the marker keep their URL. See [Links and DSM Apps](docs/entry-page.md#links-and-dsm-apps).

## 0.53.49 (2026-11-16)

- Rust Apps answer `app.status` in the caller's DSM display language. `syno-pkg-land-app` adds `app_status(ctx, params, package, version)`, which returns the fields of Go's `api.AppStatus`, and `app_language(ctx, params)`, which returns `(lang, locale)` for an `app.status` with fields of its own. Both decide as `api.AppStatusHandler` with a nil language: the entry page's `dsmLanguage` hint, else the user's last hint in this process, else the first `Accept-Language` tag (`ctx.locale`). `def`, an empty or unknown code and no hint follow the browser. Before, a Rust App had only the browser's language. See [Rust status handlers](docs/entry-page.md#rust-status-handlers).
- One DSM display-language table, `spec/language/dsm-languages.json`. `scripts/dsm-languages.mjs` generates the Go, Rust and TypeScript tables; its `--check` in the gates fails a stale or hand-edited copy. `spec/language/app-status-cases.json` holds the language decisions that Go and Rust both test.
- Executor 0.53.6 is unchanged.

## 0.53.48 (2026-11-16)

- `bootEntryPage` sends the DSM display-language hint for a sign-in already in the entry cache too. Before, a cached sign-in skipped the DSM read and `app.status`, so a user whose cache predated 0.53.47, or who changed DSM's display language, kept the old language. The cached screen still mounts at once; the DSM read and the hinted `app.status` run in the background. A different language updates the cache and reloads the page once into it (once per language in a tab, and not after the user pressed a key or pointer: then the next open shows it); the new `reload` option overrides that reload. An unreadable language or a failed status keeps the cached language (#230). See [Display language](docs/entry-page.md#display-language).
- Executor 0.53.6 is unchanged.

## 0.53.47 (2026-11-16)

- `app.status` answers in the caller's DSM display language. `bootEntryPage` reads the user's language on DSM's own origin with the page's own session (`SYNO.Core.UserSettings`, else `SYNO.Core.Region.Language` when the user follows the system) and sends it as the `dsmLanguage` parameter. `api.AppStatusHandler` with a nil language uses that hint, else the user's last hint in this process (up to 256 users), else the browser's Accept-Language; `def`, an unknown code or no hint use the browser. The backend never reads DSM with the browser's session. **`api.AppLanguage` now also receives the `*http.Request`** (`func(ctx, caller, r)`); update a custom callback's signature. A custom callback's error uses the browser's language instead of failing. An App whose `operations.json` describes `app.status` params should declare the optional `dsmLanguage` string (#228). See [Display language](docs/entry-page.md#display-language).
- Executor 0.53.6 is unchanged.

## 0.53.46 (2026-11-15)

- `ctx.entryURL` names `launch.html`, the fixed entry page that the CLI's url launcher, `app` short path and mobile registration open (with a short path or an explicit `entryURL` it is unchanged). Browsers keep DSM's package files for years without asking, and older CLIs wrote the build into `entry.html`; `entry.html` stays as the same fixed page for older links, and `ctx.uiUpdate` still reads `entry.json`, then `entry.html`'s meta (#225). Use it with a CLI that writes `launch.html`.
- `bootEntryPage` downloads the App's first screen while the token and `app.status` reads run: `appScript` preloads a classic App script (`<link rel="preload" as="script">`, reused by the `<script>` that `mount` adds) and `preload` lists more ES modules for `modulepreload`, such as the App's main chunk. Every URL follows the `appBundle` rules and all are checked before any download starts; App code still runs only after the identity is verified. Under `api.ServeIngress`, `api.AcceptTime(ctx)` returns when the daemon accepted the connection from nginx, before net/http read the request header; `IngressTime` minus `AcceptTime` is the wait outside the App's handler. Zero under CGI (#226). See [Entry pages](docs/entry-page.md) and [Request ingress time](docs/http-boundaries.md#request-ingress-time).
- Executor 0.53.6 is unchanged.

## 0.53.45 (2026-11-15)

- The identity gateway's ingress ownership check also reads a stopped package's `etc/short-paths-nginx.conf` (CLI `ui.short_paths`), for other packages and for the package's own upgrade, so a gateway install cannot take a short path that package claims again on start (#220).
- `bootEntryPage` retries an `app.status` failure that is not a refusal (`busy`, `request_timeout`, an unreadable reply or a network error) after 250, 500, 1000 and 2000 ms (`ENTRY_STATUS_RETRY_DELAYS_MS`); attempts, not a clock, bound the retries. Only an EntryGate refusal, a status without an identity, a missing token or exhausted attempts hand off to DSM, and that hand-off prefers an active portal alias's branded sign-in (probe bounded by `PORTAL_FALLBACK_PROBE_MS`, 4 s) with the entry's query and route, else DSM's App start (#221).
- The entry page is the App's default full-page address: `bootEntryPage` no longer rewrites the address bar to the portal alias (`rewriteToAlias: true` restores it). `ctx.entryURL` is the link to share or bookmark (the short path, else the entry page). **The page URL option is renamed `pageURL`** (it was `entryURL`; `entryURL` now overrides `ctx.entryURL`). Outside DSM's desktop the browser host opens DSM launch links in a new tab for `openApp`, `openFileManager`, `revealFile` and `portal.openControlPanel`; `portal.mountPanel` works on an entry page; the sign-in fallback keeps `link`/`intake` across DSM's sign-in for 30 minutes; `entryLaunchParams` reads a forwarded `launchParam`; `ctx.uiUpdate` reads the build from `entry.json` first (#222). See [Entry pages](docs/entry-page.md).
- With `daemonIngress: '/synopkgland/<Package>/'` (written by the CLI when the manifest serves `daemon.backend` at `daemon.ingress`), the entry's `app.status` at boot and in the EntryGuard's background check goes to the App's daemon on the page's origin instead of a CGI process, with the same cookie, token, deadline and signal; the daemon runs the same session, EntryGate and permission checks. Only a daemon that did not answer (network failure, 502–504) sends that read to the CGI, and a 404 keeps the page's later status reads on the CGI. Other calls, files and transfers keep the CGI. See [Status through the daemon ingress](docs/entry-page.md#status-through-the-daemon-ingress) (#223).
- Executor 0.53.6 is unchanged.

## 0.53.44 (2026-11-14)

- The identity gateway `upstream` can be `unix:/var/packages/<Package>/var/run/<name>.sock`, the App's own private SDK IPC socket, so an App behind path ingress needs no TCP port, including for WebSocket `upstream_auth_paths`. `idgateway.UnixUpstreamVersion = 1` identifies it; other packages' paths, nested or relative paths, non-`.sock` names and `compose_ingress` are refused at configuration load. Upgraded connections have no gateway deadline. `ipc.DialPackageUnix` is `ipc.DialUnix` with an explicit package for binaries without a bound identity. See [Unix socket upstream](docs/path-ingress.md#unix-socket-upstream).
- Executor 0.53.6 is unchanged.

## 0.53.43 (2026-11-14)

- `openControlPanel(page, options?)` opens a page of DSM Control Panel from a DSM window, and `controlPanelTarget(page)` returns the same target for `dsmAppLaunchURL`. `{page: 'shared-folder', select: 'Media'}` opens Shared Folder with that share selected and expanded, whether Control Panel is already open or not; `{page: 'login-portal', tab: 'applications'}` opens Login Portal's Applications tab. An invalid share name, page or tab returns `invalid-input` without opening anything. Launch parameters cannot open a share's Edit dialog, so the administrator clicks Edit and ticks the setting. See [Control Panel pages](docs/dsm-app-launcher.md#control-panel-pages).
- `sharedFolderAccessFor(ctx).openControlPanel()` opens Control Panel's Shared Folder page; it opened Control Panel's home page before.
- Executor 0.53.6 is unchanged.

## 0.53.42 (2026-11-14)

- Add controlled self-package restarts with Go `selfrestart` and `createSelfRestart` from `@synopackageland/sdk/native`. An App pins its installed package and version, requires fresh administrator confirmation, and asks DSM to stop and start that same package. Durable owner-bound records support readback after the connection drops; uncertain outcomes require reconciliation instead of an automatic retry. See [Safe self-package restart](docs/self-package-restart.md).
- Trusted background worker assembly can set `Runner.NoTimeout = true` to run work without a total time limit. Job cancellation and package shutdown still propagate through the context; the default remains time-limited. See [Background results](docs/background-results.md).
- Executor 0.53.6 is unchanged.

## 0.53.41 (2026-11-14)

- `api.IngressTime(ctx)` returns when the request reached the SDK. The outermost SDK handler (`ServeIngress`, `WithRequestDeadline`, `WithObserver`, `WithDescription` or the `Server`) records it before it reads the body, checks the origin or authenticates the session. Authenticators, route handlers, raw `HandleHTTP` handlers and the observer all see the same time, also for refused requests. Outside an SDK handler, for example in a test, it is the zero time. No App code runs before authentication, and there is no new option to register. See [Request ingress time](docs/http-boundaries.md#request-ingress-time).
- `Outcome.Duration` runs from that ingress time.
- Executor 0.53.6 is unchanged.

## 0.53.40 (2026-11-13)

- `appbackup` skips a detected SQLite database it cannot read, or one that vanishes during the export, with a per-file warning, and keeps exporting the healthy files. It opens sources through escaped read-only SQLite URIs and never creates empty files for vanished ones.
- `ipc.ServeUnix`/`StartUnix` replace a stale socket left by a crash, SIGKILL or an upgrade that skipped cleanup, instead of failing with "socket path already exists". Only a socket owned by this account that refuses connections is unlinked, after an unchanged inode/device check; a live listener, another file type or a foreign owner is still refused and kept.
- `ipc.StartPeerUnix` (executor-tier builds) recovers a stale socket the same way while keeping its root-owned 0660 contract: live, foreign-owned, wrong-mode and non-socket paths are refused and kept.
- Executor 0.53.6 is unchanged: its sources and build inputs did not change, and it does not use `ipc`.

## 0.53.39 (2026-11-13)

- `PageMeta` puts a page's own controls, such as a volume or device picker, at the start of `AppShell`'s page bar (on the title line with `header: true`), before the page's `PageInfo` and the App's `#meta`. They leave with the page; outside an `AppShell` it renders nothing. `PageMetaTarget` lets a page be tested without the shell. `PageInfo` and `PageActions` are unchanged. See [App pages](ts/README.md#app-pages).
- In the mobile layout, a `PageMeta` with `menu` (`DropdownMenuEntry` items) shows those entries first in the phone bar's "…", before the App's `header-actions`, in place of its controls, and emits `select` with the chosen key; the App's `headerAction` does not see it. Without `menu` the controls stay in the page bar.
- Native v1 adds the `close` page message and the bridge's optional `features` list. See [Native v1](spec/native/v1/README.md).
- Built and tested against UI 0.25.10. The UI peer range is unchanged.
- Executor 0.53.6 is unchanged.

## 0.53.38 (2026-11-12)

- `AppShell` forwards the UI's aside: an `#aside` slot (an `AsidePanel`) on every page, `v-model:aside` and `v-model:aside-width`, and `aside-dock` (`'wide'` docks an open aside beside the page in a DSM window at least 960px wide, with UI 0.25.10 or later). Without the slot nothing changes. See [Aside](ts/README.md#aside).
- Built and tested against UI 0.25.10. The UI peer range is unchanged.
- Executor 0.53.6 is unchanged.

## 0.53.37 (2026-11-12)

- `AppShell` draws a bottom tab bar on a phone outside a DSM window by default: the UI's `AppTabBar` with the sidebar's pages (icon only, hidden pages left out, the current page from `v-model`, the same `update:modelValue` on a press). Pages it cannot hold go under its More tab, which also opens the navigation drawer in place of the phone bar's menu button. Fewer than two listed pages draw no tab bar. Desktop widths and DSM windows are unchanged. See [Phone tab bar](ts/README.md#phone-tab-bar).
- `phone-tabs="none"` keeps the earlier phone navigation (the drawer behind the menu button). An App's own `#tabbar` slot still replaces the default bar.
- Executor 0.53.6 is unchanged.

## 0.53.36 (2026-11-12)

- Online application backup no longer fails when the App removes or renames a file while the export walks its data folder, such as a temporary file it renames into place: the file is left out. A file the App replaces is archived as the export opened it, and one it shortens during the read is padded with zeros. Permission, I/O and SQLite errors still fail the export.
- A failed `backup/control export` or `import` writes one line tagged `synopkgland-backup` to the system log, with the package, the path it stopped at and the error, because Hyper Backup discards the scripts' output.
- Executor 0.53.6 is unchanged.

## 0.53.35 (2026-11-11)

- Online application backup no longer copies SQLite databases. Each database is streamed into the archive in place while a `sqlite3` read transaction is open; for a WAL-mode database only its WAL is copied, and copied again if a writer restarted it meanwhile, and writers keep committing. Writers of a rollback-journal database wait until its file has been read. A 979 MiB database exported in 0.36 s with no extra disk write, against 4.4 s and 979 MiB written for the earlier `sqlite3 .backup` copy alone. See [Online SQLite](docs/app-backup.md#online-sqlite). `appbackup.Options.SnapshotSQLite` is removed.
- `backup.exclude` (`appbackup.Config.Exclude`) lists glob patterns of files and folders, relative to the data folder, left out of the archive, such as scratch folders and SQLite files still being written. See [Excluded paths](docs/app-backup.md#excluded-paths).
- Apps that declare `backup.exclude` need CLI 0.53.13 or later.
- Executor 0.53.6 is unchanged.

## 0.53.34 (2026-11-11)

- The v2 operation registry adds two optional fields. `ctl: hidden` keeps an operation off ctl; like `mcp` it can only narrow. `gateway: "<method>"` names a dedicated hidden `invoke` operation that ctl and external callers reach the operation through, for Apps that run ctl through an audited tool engine. `ValidateOperationRegistry` and `NewToolCatalog` require the gateway to have the same permission and audit class, at least the same effect, no gateway of its own, and to serve one operation. See [AI operation semantics](docs/ai-operation-semantics.md#ctl-gateways).
- `Operation.CtlExposure()` returns the declared or default ctl exposure. `Tool.Gate` refuses `ViaCtl` for `ctl: hidden`; nothing else in the gate changes. `Tool.Gateway` carries the gateway (runtime tools inherit their carrier's), and `ToolCatalog.ForGateway(method)` returns the tool a gateway route serves, so its handler takes gate, consent, audit class and undo from the served operation.
- `audit: sensitive-read` is accepted on write and destructive operations, for exports and reveals that keep a write execution floor but write their own access record. `read` and `none` stay refused for changes.
- A registry may declare shared top-level `$defs`. Operation schema references resolve to the schema's own `$defs` first, then the shared ones; every reference must resolve, and `NewToolCatalog` gives self-contained tool parameter schemas.
- Registries without the new fields validate unchanged and give the same tool catalog. Apps that declare them need CLI 0.53.9 or later.
- Executor 0.53.6 is unchanged.

## 0.53.33 (2026-11-11)

- The v2 operation registry describes how AI assistants, external MCP clients and ctl may use each operation. New `ai` classes: `propose` (stores a proposal when the turn allows changes), `local` (a reversible App-local change that runs only with the turn's Allow changes, otherwise a card the person presses) and `one-click` (always a card). New optional fields: `consent`, `targets`, `risk`, `tier`, `undo`, `audit`, `mcp`, `dynamicProvider` and `labels`. See [AI operation semantics](docs/ai-operation-semantics.md).
- `ValidateOperationRegistry` checks the new fields with errors that name the field. Registries without them validate and generate unchanged.
- `api.NewToolCatalog` lists an App's static AI tools together with runtime namespaces the App builds per turn. A runtime tool binds to a `dynamicProvider` operation with fixed parameters and inherits its gate, consent, audit and undo; `Tool.Gate` gives the same decision for static and runtime tools.
- Apps using the new fields need CLI 0.53.7 or later to generate and to read their descriptions with ctl.
- Executor 0.53.6 is unchanged.

## 0.53.32 (2026-11-10)

- SDK documentation and setup hints recommend pnpm for installation and development.

- The identity gateway waits and retries transient DSM session, account, group and privilege verification failures with jittered backoff inside the shared five-minute operation allowance. Concurrent checks of the same session share the active retry stream; disconnecting the last waiter cancels the work. Slow attempts retain the remaining allowance.
- Definitive sign-in, administrator, group, App privilege and assertion denials keep their existing responses. Retry logs contain only the attempt number and a fixed error class.
- Executor 0.53.6 is unchanged.

## 0.53.30 (2026-11-10)

- The shared-folder permission message for a subfolder now comes from the translation catalogs in all nine languages instead of English text built in code, and stays within the 160-character limit: it names the missing access, the File Station path and the system internal user to grant, then Retry. The access names (Read and Traverse, Write, Read, Write and Traverse) are translated too.
- `SharedFolderConfig.require` in Node and Python and the console `sudo` check in Compose wait as long as other work (the shared 300-second operation allowance) instead of failing after 30 or 10 seconds; a slow controller, PAM or NSS lookup is no longer reported as unavailable.
- The English `access-read` WebAPI permission description is shorter; its meaning is unchanged.
- Executor 0.53.6 is unchanged.

## 0.53.29 (2026-11-10)

- AppShell fill pages no longer make Chrome restyle the whole page on a local change. The rule that keeps later top-level children at their own size picks each child after the first one that draws something (`:nth-child(n + 2 of …)`) instead of a later-sibling rule, and the rule for the nodes beside a `SettingsPage` or `SectionTabs fill` asks each child about its siblings instead of `.app-page-content:has(…)`. Computed styles are unchanged across the tested layouts (fill first, middle, last, nested, hidden, two fills, empty and hidden nodes); in a Chromium trace of a 253-element fill page, inserting one row inside the `SettingsPage` restyles 46 elements instead of 248. Apps that rewrote these two rules in their own build can drop that rewrite.
- The Vue entry is built and tested against `@synopackageland/ui` 0.25.4; the peer range stays `>=0.23.5 <0.26.0`.
- Executor 0.53.6 is unchanged.

## 0.53.28 (2026-11-10)

- `synopkgland container fix-permissions` and the console start now cap credential files at 0600 (the exec bit and special bits are removed; a narrower mode such as 0400 stays) and credential directories at 0700. Before, only group/other bits were cleared, so a key that a folder ACL created as 0777 ended at 0700. HOME, the mounted folder, `*.pub` and `known_hosts` are not changed; paths are still never created, symlinks never followed and other owners' files left with one log line.
- Refuse, for a nonroot service, a `storage_init` directory whose base is a memory tmpfs or that lies on a tmpfs below its base, and a `console.home` on a tmpfs (`COMPOSE_STORAGE_ON_TMPFS`, pointing to disk `scratch`). DSM's Docker recreates a tmpfs as root 0755 on restart and ignores its declared mode, so such a service crash-looped after a restart. The behaviour is documented in the container storage guide.
- Decode the SDK's built-in API policy once per process instead of on every route lookup. Building an App's API server with a few hundred routes drops from about 58 ms and 8 MB allocated to about 1 ms and 0.1 MB in the SDK benchmark, which every CGI start saves. Results and errors are unchanged.
- Executor 0.53.6 is unchanged.

## 0.53.27 (2026-11-09)

- Keep quoted numeric-looking strings in Compose as strings after DSM rewrites the worker file without quotes. Values such as `"10"`, `"0755"`, `"true"`, `"yes"`, `"null"`, `"1e3"` or `"0x1F"` in `command`, `entrypoint`, `healthcheck.test`, environment values, labels and other string positions are written as `${SYNOPKGLAND_GID:+<value>}`, which Compose interpolates back to the exact text. Exec-form healthchecks such as `["CMD", "curl", "--max-time", "10", …]` no longer fail with `healthcheck.test.N must be a string`.
- Canonical integers and `true`/`false` stay unchanged where the Compose schema accepts a number or boolean. Apps without numeric-looking strings keep byte-identical `docker-compose.yml`, override and lock.
- Executor 0.53.6 is unchanged.

## 0.53.26 (2026-11-09)

- Add the container init for interactive console services (`compose.services.<service>.console`): account entry for the package UID (nss_wrapper, or `/etc/passwd` with sudo), HOME, `TMPDIR` on disk scratch, `/synopkgland/bin` on `PATH`, and owner-only modes for existing credential paths owned by the package UID (no creation, no symlinks, one log line for other owners). Ordinary Apps are unchanged.
- Add `synopkgland container fix-permissions` inside console containers to re-apply those modes without a restart. The SDK links exec into the App argv, so an image `tini` stays PID 1.
- Add the explicit sudo opt-in `run_as: {mode: package, sudo: {reason}}`: the service starts as the package UID, keeps its Shares, drops `no-new-privileges` only there and adds only AUDIT_WRITE, CHOWN, DAC_OVERRIDE, FOWNER, FSETID, SETGID and SETUID. The inventory shows `sudo` with the reason. Requires `console`; refuses host networking, extra capabilities, GPU and scratch at `/tmp`.
- Executor 0.53.6 is unchanged.

## 0.53.25 (2026-11-09)

- Compose temporary files go to disk: `compose.services.<service>.scratch: [/tmp]` binds an SDK-created directory from the installed package files (package UID, mode 0700), emptied on every container start before the App and removed with the package. It works with `read_only: true`, replaces a Compose tmpfs at the same target, and pairs with `TMPDIR`.
- Refuse Compose tmpfs mounts that the package does not declare in `compose.services.<service>.tmpfs` (`COMPOSE_TMPFS_UNDECLARED`, naming the service, target and the scratch option). Every declared tmpfs reaching Docker has a size: the declared size, else the Compose size, else 64 MiB. Size 0 (unlimited) is refused (`COMPOSE_TMPFS_UNBOUNDED`).
- `storage_init` works with a selected Shared Folder owned by DSM or an administrator: it creates missing subdirectories as the package UID, never changes the folder root, and requires a real write instead of ownership, private modes or a sticky bit. Runtime files stay on package storage.
- `storage_init` may declare only `runtime` without `directories`.
- Executor 0.53.6 is unchanged.

## 0.53.24 (2026-11-09)

- Pass WebAPI params such as `account`, `user`, `username`, `uid`, `password` and `token` to DSM unchanged (for example `SYNO.SecureSignIn.Method.Admin` `get` with `account`). Authorization remains the approved API/method/version tuple and the grant checks; the call always runs as the grant owner.
- Refuse only synowebapi's own argument keys (`api`, `method`, `version`, `runner`, `outfile`, `custom_event`, in any case) and `SYNO.Entry.Request`'s `compound`, with `INVALID_REQUEST`.
- Ship executor 0.53.6. Rebuild Apps that use `webapi.call` for the new executor digest; administrators approve the new digest.

## 0.53.23 (2026-11-09)

- Reuse installer folder selection and permission Dialog/Retry in native packages.
- Resolve native folders through the existing Go Config API and new Node/Python bindings.
- Check native selections before daemon startup and recovery; support dedicated folder roots.
- Preserve share-only legacy records as explicit root selections during native and Compose upgrades, including preinst before DSM recreates package data symlinks.

## 0.53.22 (2026-11-09)

- Add opt-in installer-selected child folders for native Compose share mounts, paired with CLI 0.52.14.
- Validate folder metadata before DSM data-share acquisition and defer package RO/RW checks until postinst/start; pending access does not fail installation or upgrade.
- Reuse the existing startup permission Dialog and read-only Retry, preserving child-folder causes and exact repair instructions even while the gateway is stopped.
- Follow installer child selections in existing sharedfolder status/Require APIs without App changes; reject known unsupported network/read-only mounts.

## 0.53.21 (2026-11-09)

- Share in-progress admission for concurrent requests from the same gateway
  session, including resource and WebSocket revalidation. Keep completed results
  uncached, queue without a new wait deadline, and cancel work when no waiter remains.
- Recheck account identity, session expiry and revocation after admission waits;
  never forward a request whose session was revoked during native verification.
- Queue asset reads behind resource and upstream-header capacity instead of
  returning a busy 503; retain active-work bounds and revalidate queued sessions.
- Identify admission refusals with `X-Synopkgland-Error-Stage: admission` while
  retaining stable JSON codes and explicit content types for asset failures.
- Reuse the immutable executor/v0.53.5 release and its six digests.

## 0.53.20 (2026-11-09)

- Pass a mutable ordinary launch configuration to DSM AppLaunch, keeping validated
  prototype-free parameters internal. Fix App launches that returned requested but
  failed asynchronously when DSM called config.hasOwnProperty.
- Refuse hasOwnProperty as an App launch parameter so it cannot shadow DSM's method.
- Preserve shared File Station dispatch, parameter validation and requested-only status.
- Reuse the immutable executor/v0.53.5 release and its six digests.

## 0.53.19 (2026-11-09)

- Export Go `delegate.NotSent(err)` to distinguish definitely unexecuted calls
  from uncertain outcomes, preserving existing error codes and wrapped errors.
  Generate pre-execution refusal evidence from the protocol error catalog.
- Add opt-in `Client.WorkBudget`: start each call's clock after shared local
  admission, retain earlier caller deadlines and reply reserves, and share the
  budget across busy retries. Budgeted API batch steps use fresh connections.
- Document mutation readback after unknown outcomes and removal of App-owned
  admission semaphores. Keep existing behavior when no work budget is set.
- Reuse the immutable executor/v0.53.5 release and its six digests.

## 0.53.18 (2026-11-09)

- Share Go delegate root/WebAPI admission across clients for the same executor socket
  in each process, using capacity generated from the executor slot definition.
- Retry explicit pre-execution `ROOT_BUSY` refusals with caller cancellation/deadline
  and backoff; never replay uncertain outcomes, transport failures or lost replies.
  Status and job inspection/cancellation remain available while work is queued.
- Retry a refused root batch step through a fresh authenticated socket request,
  preserving earlier results and the batch step budget.
- Pin exact per-hop deadline reserves and explain minute-scale App deadlines,
  busy-NAS overhead and how to budget for DSM command work.
- Reuse the immutable executor/v0.53.5 release and its six digests.

## 0.53.17 (2026-11-09)

- Fix: a failed `identity.status` probe (timeout, 5xx, network, `business_unavailable`,
  package restarting) no longer turns on the App's own sign-in. `createSession` keeps
  `enabled` false, sets the new `unavailable` flag and re-probes with bounded backoff
  (2/5/15/30 s, `retryDelays` overrides). Only a successful `{enabled: true}` enables
  the App login; `unknown_method`, `session_required` and entry refusals are unchanged.
- Add `session.retry()` and `createSession(ctx, {identity: false})` so DSM-session-only
  Apps skip the probe entirely.
- LoginPage never renders the account/password form unless identity is enabled, and
  offers Retry while the probe is unavailable.
- Reuse the immutable executor/v0.53.5 release and its six digests.

## 0.53.16 (2026-11-09)

- Add `window-activated` to HostEvent; standalone and native WebView hosts coalesce
  adjacent visible/focus signals, and disposal cancels queued delivery.
- Support per-App DSM window activation through the matching CLI host adapter;
  older generated hosts keep returning unsupported for this event.
- Recheck wizard handoff state on host activation and retain the manual check.
- Resolve packed HostEvent and standalone host declarations in NodeNext consumers.
- Reuse the immutable executor/v0.53.5 release and its six digests.

## 0.53.15 (2026-11-09)

- Read executor status immediately when the lifecycle mailbox says the app is
  starting and its socket is not listening. Status probes, including authenticated
  batches and delegate capability checks, no longer consume the startup work
  allowance. Actual work retains its existing startup wait and operation budget.
- Show stopped or starting status when an executor status provider or scope read
  throws a lifecycle refusal. Settings, approval and notice retry these checks in
  the background and update automatically once ready, without asking for approval.
- Show localized loading text in the settings status row while its first answer
  is unknown. Reuse the existing immutable executor release and approval policy.

## 0.53.14

- Add typed DSM application targets, `openApp`, an injectable `DsmAppLauncher` and `dsmAppLaunchURL` for verified application IDs, alongside the existing package-based `dsmLaunchURL` and CLI host methods
- Share current-page desktop dispatch with File Station, preserve its existing path bounds, and report `requested` only as dispatch acknowledgment; missing capability, explicit unavailability, validation failures and host exceptions remain distinct
- Validate bounded launch parameters and explicit DSM origins, refuse desktop override and common credential keys, and avoid parent globals or implicit Portal-origin navigation
- Document MailPlus Server metadata provenance, manual fallback and a WizardStep handoff that rechecks actual state instead of inferring completion from focus or dispatch
- Reuse the immutable executor/v0.53.5 release and its six digests; Go sources, canonical tasks and permission policy bytes are unchanged

## 0.53.13

- Use the manifest file-delegate declaration in executor approval, skip file scope reads for WebAPI-only Apps and treat unknown_method as absent file scope in initial and approval readback paths
- Translate standard WebAPI purpose descriptions in all nine UI languages, accept App purpose_i18n metadata with English fallback and keep custom purposes tied to their own text
- Reuse the immutable executor release and its six digests; Go sources, canonical tasks and permission policy bytes are unchanged

## 0.53.12

- The Vue entry accepts `@synopackageland/ui` 0.23.5 or a later 0.23, 0.24 or 0.25 (peer `>=0.23.5 <0.26.0`) so an App can adopt the UI phone refresh; the SDK is still built and tested against 0.23.5, and the refresh changes no component API the SDK uses
- Write the Korean HTTPS sign-in instructions in DSM's formal register (`-십시오`), which 0.53.9 missed
- No SDK code, protocol or behaviour change; align SDK and App adapter metadata
- Reuse the immutable executor/v0.53.5 release and its six digests

## 0.53.11

- Add administrator-side owned-container reconciliation for missing or stale Container Manager profiles and pre-upgrade/uninstall cleanup; validate package ownership, project path, full container IDs and Compose labels before each action, and preserve volumes and images. CLI lifecycle integration is still required; package-account hooks cannot repair DSM worker state
- Wait for static assets through transient App readiness and connection failures with 64 resource slots and browser cancellation; revalidate protected sessions before forwarding and never replay a delivered request
- Remove the default upstream response-header deadline, retain explicit configuration, and bound pending header work to 64 requests without holding streaming bodies in those slots
- Cancel pending supervisor status reads when their browser request ends
- Reuse the immutable executor/v0.53.5 release and its six digests

## 0.53.9

- Declare AppShell `colorScheme` and forward it to AppRoot with `app-root`; leave it unset in DSM windows, and follow system colour preferences only on the App's own full page
- Draw the denied page and LoginPage with the theme background and text
- Explain HTTPS-only standalone sign-in in a dismissible warning in every SDK locale, with an explicit HTTPS action when the administrator's DSM context supplies a verified port
- Keep password sign-in and Continue with DSM disabled on HTTP, and document HTTPS-only DSM-cookie reuse and standalone identity's full-page scope
- Align SDK and App adapter metadata and reuse the immutable executor release and its six digests

## 0.53.8

- Preserve the SDK-owned runtime owner UID placeholder through Compose worker YAML serialization so Container Manager resolves it to the host package UID rather than a literal string
- Keep application environment values escaped against host-side reinterpolation
- Add a regression that loads generated worker YAML with a concrete host package environment, and rebuild the Compose helper inventory
- Reuse the immutable executor/v0.53.5 release and its six digests

## 0.53.7

- Let explicitly opted-in container-root services load declared runtime environment values through the SDK initializer; retain package-UID defaults, source ownership validation and read-only SDK mounts
- Permit explicit DAC_OVERRIDE for access to retained private package-UID data without recursive ownership changes; root filesystem, bridge networking and host-mount restrictions remain in force
- Keep root storage initialization, runtime file generation, preparation and periodic commands refused
- Record reproducible Compose planner and storage-init helper digests for both supported container architectures
- Reuse the immutable executor/v0.53.5 release and its six digests

## 0.53.6

- In DSM's Application Portal on a phone, DSM's banner is drawn over the App again. DSM stacks the window's header row and body row at the same `z-index: 1` with the body row later, so since 0.53.4 the banner lay under the App's room: an empty band at the top of every tab page at rest. The banner row is now raised above the body row (`z-index: 2`) while it lies over it, shown, while it slides out and back, and hidden. Nothing else changes: the body is still sized once, the banner still moves by transform and opacity only, and nothing writes `scrollTop`
- A phone page in DSM's Application Portal no longer freezes when the banner comes back after a scroll (since 0.53.4). While the banner faded back in, the shell read DSM's account as hidden, moved it into the App's bar, let that bar take the banner's place, then read the account as shown and emptied the bar again, without ever yielding the main thread. The shell now reads DSM's banner as DSM shows it, whatever the SDK does to the row, and decides whether the banner gives way from the bar the page declares (a title, actions, Back, page actions that claim the phone bar, or the account), not from whether the App's bar is drawn at that moment. The first change in a frame is answered at once and later ones in that frame once, in the next frame; the shell's own writes to the page are not read back as news
- A tab page whose page actions claim the phone bar (a section-list settings page whose actions draw nothing on a phone) has the App's bar in the banner's place with the account in it, not an empty bar
- After a flick DSM's banner comes back at the UI's bar speed with the App's content: the speed is read before the banner's marks change, which had started the banner's transition at the default 200ms while the content took 120ms (a band of up to 13px for about 150ms)
- A new browser check (`portal-phone-cycles.mjs`, motion on) drags Home, Meetings, a page with actions and a sub-page down until the banner hides and back up five times, then flings both ways, and checks that every frame keeps coming (no gap over 200ms, the page answers), that on every frame the App's content starts at the banner's bottom, and the end state at the top
- The browser check's DSM window stacks the rows as DSM does and checks, at rest and on every frame of the hide and show, that the banner is on top and the App's content starts at its bottom
- Reuse the immutable executor/v0.53.5 release and its six digests

## 0.53.5

- Buffer classified read-only delegated WebAPI audit in a bounded memory ring; overflow drops the oldest events without touching disk and emits one `dropped:N` marker on the next real flush
- Flush reads only when every system-array disk is known awake, before durable audit, or on graceful stop; keep mutations synchronous and synchronize the audit directory only on creation or rotation
- Keep file reads on their original persistent staging path; bound read-only raw output in memory/tmpfs to 1 MiB and use persistent staging above that cap or when tmpfs is unavailable, full or fails
- Prepare native identity bridge descriptors once at startup; legacy kernels require executable tmpfs and never stage these checks to persistent storage
- Document crash loss of unflushed read audit and the need to rebuild both the executor and App runtime

## 0.53.4

- In DSM's Application Portal on a phone, the window body is sized once and DSM's banner hides and shows by transform and opacity only: no margin, height or `top` change, no page scroller resize and no `scrollTop` write while scrolling, so a momentum fling (iOS Safari) keeps going when the banner goes
- The banner follows the UI's own hide-on-scroll decision (UI 0.23.5's shared `VelocityEstimator` and `GESTURE_THRESHOLDS`: distance hysteresis for slow scrolls, flicks at once) and moves at the UI's bar speed; reduced motion moves it at once
- The App keeps the banner's height as room above its content (`--synopkgland-portal-room`, counted in `--ui-bars-room`) and its content moves into the room by translate, as under the UI's own top bar. A page whose end is a docked bar or a settings footer keeps the banner on a phone
- The Vue entry needs `@synopackageland/ui` 0.23.5 or a later 0.23 (peer `>=0.23.5 <0.24.0`) and is built and tested against 0.23.5. An App moves its UI to 0.23.5 with the SDK
- Reuse the immutable executor/v0.53.3 release and its six digests

## 0.53.3

- `AppShellPage.phoneTitle: true` keeps a tab page's title bar on a phone (a recording or live screen shown as a tab). Omitted, a tab page still has no title row
- A fill page whose last element is a docked bar (a UI footer bar such as `AppActionBar`, or an element marked `data-ui-page-bar`) has no end space under it, as a page with a `SettingsPage` footer; a scrolling page keeps it
- Keep the UI 0.23.2 dependency and peer range `>=0.23.2 <0.24.0`
- Raise JSON WebAPI replies from 48 KiB to 20 MiB of compact JSON across the executor socket, Go client, App bridge, TypeScript, Node and Python clients, using one generated protocol limit
- Stream and compact DSM stdout with bounded memory, validate without decoding the data tree, and write the validated reply directly to the socket without staging or a second full-frame buffer
- Return the nonretryable typed `WEBAPI_REPLY_TOO_LARGE` refusal with the observed minimum size and limit; preserve the existing operation budgets and mutation reconciliation rules
- Bound simultaneous JSON reply transfers with the two shared output slots, held until socket delivery completes; keep root/raw inline and staging limits separate
- Record new executor digests and align the SDK and App adapters for the combined patch release

## 0.53.2

- Raw TCP listeners default to `tcp4` on `127.0.0.1` when `scope` is omitted or `loopback`; explicit `scope: all` binds `tcp4` on `0.0.0.0` on every IPv4 interface. Use the DSM firewall to restrict access
- Keep `RawTCPPolicyVersion` at 1, the UI 0.23.2 dependency and peer range, and `packageCenterUrl()`
- Align the SDK and App adapter versions and reuse the immutable executor release and its six digests

## 0.53.1

- The Vue entry needs `@synopackageland/ui` 0.23.2 or a later 0.23 (peer `>=0.23.2 <0.24.0`) and is built and tested against 0.23.2. An App moves its UI to 0.23.2 with the SDK
- On a phone, `header-actions` follow UI 0.23.0: they share the page's one "…" in the bar, and an entry is a bar button of its own only with `primary: true` (or as the only entry with an icon, such as the account). An App that relied on its first entry being a button marks that entry `primary: true`
- On a phone, only a page whose own tab is current in the `#tabbar` is a tab page. A page outside the tab bar (a hidden detail or live page) keeps its title bar and Back, even while the App keeps its parent tab marked current
- A phone tab page's bar draws no title, App icon or brand (UI `phone-bar-title="none"`), while the shell always passes the real page title and App brand: the navigation drawer shows the App's whole name and icon, screen readers keep the page title, and a bar left with nothing to show is hidden (DSM's portal header stays)
- `AppShell` pads a page's end with the UI's `--ui-page-end-space`: only the safe area while the phone bars are hidden on a fill page
- Raw TCP listeners bind only loopback (127.0.0.1): a policy's `scope` is `loopback` or absent, and `ipc.ListenTCP` refuses a policy with `scope: "all"` with an error naming the listener. Use a CLI that no longer emits `all`
- Add `packageCenterUrl(origin?)`, the DSM link that opens Package Center, and docs/install-another-package.md on offering another Package Land package (package source, administrator install, detect → open → act → re-check)

## 0.53.0

- Add `ipc.ListenTCP(ctx, id, port)` for declared raw IPv4 TCP protocols, with package identity and listener policy bound at build time
- Enforce declared listener IDs, loopback or all-interface scope, and fixed ports or explicit unprivileged port ranges
- Reuse loopback port reservations and close listeners when their context is canceled
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.52.4

- On a phone, `AppShell` draws no title row on the tab bar's pages: no repeated App icon or page name under DSM's portal banner or above the page. The one top bar holds only the account and the App's `header-actions`, and is not drawn without them
- In DSM's Application Portal on a phone, the App's own top bar (a sub-page with Back, `header-actions`, or an App without a tab bar) takes the place of DSM's banner instead of stacking under it, and the App gets the banner's height. The banner also hides on scroll with the App's bars. Wider layouts, a mouse and DSM windows keep the banner
- The account joins that single bar on a phone (an account icon, or an entry after the App's actions under "…") with the user and Sign out, instead of a second account control; DSM's Help item is not offered while the banner is hidden
- Add `accessory-desktop="notices"` to show `#accessory` at the top of the page, after `#notices`, off a phone, so an App declares its task bar once

## 0.52.3

- Mark SynoPkgNative protocol 1 and the mobile manifest stable with an immutable compatibility baseline checked during generation, build and gate
- Accept optional receiver extensions while validating known wire fields and preserving strict outgoing messages
- Document capability degradation, prompt queued transfer acknowledgement, shell filename sanitization and cold-launch splash fallback
- Reuse the immutable executor release and its six digests

## 0.52.2

- Widen the UI peer range to `>=0.20.5 <0.23.0` and build against published UI 0.22.0
- Forward AppShell's `#accessory` slot with `{page, phone}` for running task bars and mini players
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.52.1

- Add `AppShellPage.hideOnScroll` so a page can keep the phone bars visible, restoring the default on navigation
- Forward `AppShell`'s `hideOnScroll` prop to `AppLayout` for App-wide control
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.52.0

- Let DSM recreate Compose worker profiles on START; stop the gateway before releasing lifecycle state and report unconfirmed local teardown

- Widen the UI peer range to `>=0.20.5 <0.22.0` for the additive native phone shell API; keep release tests pinned to UI 0.20.20

- Add native HTTP v3 registries, descriptors and inventories for Compose and native backends, with shared Go/TypeScript types and JSON schemas
- Export canonical metadata and serve authenticated metadata descriptions through the existing DSM CGI entry
- Enforce authored effects, entry policy, upstream path coverage, auth declarations, digests and capability compatibility
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.51.1

- Sanitize `saveBlob` and `saveUrl` filenames in both native and browser downloads: replace separators/control characters, normalize whitespace/dots, preserve Unicode and the final extension, cap at 255 UTF-8 bytes and use `download` for an empty result
- Add `bootEntryPage({appBundle})` to preload a declared same-origin module while token/identity requests run; App execution still waits for successful identity verification
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.51.0

- Add `@synopackageland/sdk/mobile` and `./mobile/shell` for the native shell v1 contract: downloads, external links, read-once intake and launch events, with browser fallbacks when native capabilities are unavailable
- Add `@synopackageland/sdk/entry` for full-page boot without DSM desktop scripts, shared App context and package/sign-in-scoped display caches that never authorize requests
- Add Go `api.AppStatusHandler` and `api.AppLanguage` for authenticated `app.status` identity and `lang`/`locale` fields, using a trusted DSM language preference with browser-language fallback
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.16

- At desktop and tablet widths, `AppShell` keeps the App name in DSM's standalone header clear of the account button: a name that would run under it ends with an ellipsis 12px before the button, on DSM 7.3 and 7.4. Apps can drop their own header workaround
- With less than an icon's width free the name shows no text, only the App icon; the full name stays the window's accessible name and, while cut, its tooltip
- The fit follows window resizes and DSM filling in the account button late, measured once per animation frame without timers
- Names that fit, windows without the account button and the mobile layout keep DSM's header exactly as before
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.15

- On mobile, tapping the account icon in DSM's standalone header now shows the signed-in DSM user name as a small non-interactive heading above Help, on DSM 7.3 and 7.4; DSM's menu shows no user name by itself
- The heading keeps the menu's width and place beside the button and wraps a long name so it shows in full; the account button keeps its accessible name
- Keep DSM's standalone header and account menu unchanged at desktop widths
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.14

- In the UI's mobile layout (app root 640px or narrower), `AppShell` shows DSM's standalone header with the App icon only, without the App name, and the account as an icon; the account menu names the account at its top. Long App and account names no longer run under each other on phones
- Keep DSM's standalone header unchanged at desktop widths, without the account button and outside a standalone main window
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.13

- An approval check no longer waits on an executor that is paused for administrator approval
- Keep the password field usable while the approval status reloads

## 0.50.12

- Forward `AppShell`'s `#tabbar` to `AppLayout` so `AppTabBar` More opens the mobile drawer without a duplicate menu button
- Expose `title`, `headerActions` and `@header-action` for the phone bar, keeping the current page title by default
- Add the reactive `phone` slot parameter from the UI's `usePhone()`, including callers outside the shell's `AppRoot`
- Keep desktop and DSM window layouts unchanged and reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.11

- Add actionable repair guidance to package hook logs when a same-name Compose project registration remains from an earlier failed installation, preserving volumes, data and images
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.10

- Discover the DSM HTTPS guidance port from native `DSM.json` before falling back to `synoinfo.conf`, including default and customized ports
- Keep text guidance when HTTPS discovery fails or the listener is absent; distinguish HTTPS availability from automatic HTTP redirection
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.9

- Invoke DSM `servicetool` through `/usr/syno/bin/servicetool` and report tool failures separately from port conflicts, preserving exit code, bounded stderr and elapsed diagnostics
- Wait for Container Manager profile metadata before explicit Compose START, with cancellation and no total timeout; preserve INSTALL/UPGRADE profile generation
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.8

- Add opt-in `identity_gateway.secure_context: required` for Compose and standalone Apps that need HTTPS, without changing upstream App code
- Show localized DSM light HTTPS guidance for HTTP document navigations and return `https_required` for other HTTP App requests, without automatic redirects
- Use the authenticated browser scheme and declared HTTPS ports only; show instructions when the port is unknown, preserving HTTPS and default HTTP behavior
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.7

- Keep DSM path-ingress HTTP sign-in working after HTTPS visits by using separate HTTP session and transaction cookies; HTTPS cookies remain Secure
- Use the authenticated ingress scheme consistently for cookies, origins, return URLs and upstream forwarding, while direct listeners continue to use their own TLS state
- Automatically restart expired or mismatched browser sign-in once, then show a localized reason and an explicit sign-in link; HTTP remains available with an encryption warning

## 0.50.6

- Add session-bound media grants (Go `media` package, `dsm.NewMediaAuthenticator`, frontend `mediaUrl`) so native audio and video elements can play and seek private App media with GET, HEAD and Range, without a SynoToken in the URL or a public route. See docs/media.md
- Grants bind the DSM session, subject, App entry, install generation and asset owner revision, default to 5 minutes, renew while in use and can be revoked
- Redact `media_grant` values and `Set-Cookie` headers in logs only; client responses are unchanged
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.5

- Executor approval keeps the DSM Task Scheduler denial and rollback outcome visible instead of replacing them with a generic unavailable state
- Show recovery guidance with a read-only Retry when Task Scheduler access is denied or a previous approval cannot be restored or withdrawn
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.4

- Keep the current DSM desktop session carrier when refresh fails or returns the same token, so later writes and streams still send credentials
- Add the `unknown` sessionRetry operation kind, which never retries; use the CLI-generated `sessionRetryOperations`
- `readDsmHttpsURL` accepts `{keepLaunchApp: true}` to carry `launchApp` and `launchParam` to the HTTPS DSM desktop
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.3

- Preserve complete client results and public error codes, messages and details for RPC, batch and stream responses, including opt-in request-only routes; frontend transport errors retain their original content
- Keep request-only secrets out of background storage and notification journals, consume their frontend wrappers once and prevent session-recovery replay
- Match diagnostic credential fields by exact name, including explicitly declared application fields; preserve fields such as `sidebar`, `tokenCount`, `secretName` and `otpEnabled`
- Keep Node, Python and Rust stderr diagnostics redacted without changing their client error responses
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.2

- Add request-only secrets: Go `secret.Value` and `api.WithRequestSecrets`, and frontend `requestSecret` sent through `createClient`. Declared credentials are redacted in JSON, logs, debug output and errors, are never written by the SDK background store or notification recorder, and are never replayed by session recovery
- Redact credentials and session headers or cookies from SDK errors, panics and observer copies in Go, Node, Python and Rust (`secret.Redact`, `redactSecrets`)
- `api.CheckOrigin` without `Sec-Fetch-Site` checks the full Origin or Referer host and port; a scheme difference only logs a warning, so HTTP keeps working
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.1

- Add opt-in DSM session recovery with `createDsmSession.refresh` and `createClient.sessionRetry`: retry a declared read RPC once after `session_required`, sharing refresh and preserving cancellation and the total request allowance; writes, destructive calls, AI, streams and batches never retry
- Add the opt-in Go `api.RequireSecureOrigin` guard and `readDsmHttpsURL` for HTTPS guidance; only administrators discover the declared DSM HTTPS port, with no guessed port or automatic redirect
- Reuse the immutable executor/v0.49.5 release and its six digests

## 0.50.0

- `AppShell` pages show no visible title by default: the sidebar names the page and a visually hidden `h1` names it for screen readers. The `#actions` and `#meta` slots, `PageActions` and `PageInfo` sit in a page bar above the page, which stays while the page scrolls and shows only while it holds something. `header: true` keeps the shell's `PageHeader`; `header: false` still means the page draws its own
- Pages carry no subtitle: a page's `description` is no longer shown
- Only the content scrolls. A page that shows a `SettingsPage` or a `SectionTabs fill` fills the height by itself, through the App's own wrappers with no CSS: the tab strip and the settings footer stay and only the settings body scrolls; a tab that is not a `SettingsPage` scrolls under the strip. `fill: false` keeps a page scrolling as a whole
- A page that shows a settings footer has no space under it, whether or not the `SettingsPage` sits in tabs
- The Vue entry accepts UI 0.20 (`@synopackageland/ui` peer `>=0.10.1 <0.21.0`)
- Add a real-browser AppShell layout check (`test/browser/shell-layout.mjs`, desktop and 390px)
- Reuse the immutable executor/v0.49.5 release and its six digests; executor sources, policies and task definitions are unchanged
- Remove request-body byte caps from trusted App operation registries and installed description files; keep DSM authentication, regular-file validation, exact route binding and incoming request limits
- Cover 556 routes and 228 exposed operations with metadata above the former 1 MiB threshold

## 0.49.5

- Use one five-minute operation default across DSM identity, File Station, WebAPI, commands, bridge startup, cleanup, notifications and transfers; preserve explicit caller cancellation
- Keep Compose gateways starting through slow readiness and listener gaps; authority and lifecycle failures still refuse ingress
- Keep live root jobs and asynchronous moves running until completion or cancellation; never kill them by total elapsed time
- Keep slow WebSocket identity lookups within the original session authority lifetime
- Let background journal admission and rollback use the shared budget through slow lock contention
- Make descriptor job timeoutMs optional and add a gate rejecting unreviewed literal operation clocks
- Pin the executor to the matching DSM budget fixes and rebuild its protected runtime inventory; no publication or NAS acceptance is implied

- Add `dsm.LookupAccount` with complete local/domain account snapshots, numeric group IDs, verified source and distinct not-found/timeout/unavailable errors; retain conservative expiry admission and refuse unverified LDAP status
- Use the shared five-minute default for native account lookups without a caller deadline; preserve explicit per-call deadlines and cancellation
- Rebuild all three account bridges, retain full executor decoding and refresh the six protected executor digests
- Support optional non-root daemon NOFILE inheritance: raise the soft limit only within the inherited hard ceiling, refuse insufficient ceilings and keep low-limit status/stop available

## 0.49.4

- DSM window WebAPI: `createDsmFileStation` (and so `createNasProvider`, executor scope selection and the folder picker) passes WebAPI values, not JSON text, to `ctx.webApi`. DSM's `sendWebAPI` JSON-encodes every value itself, so a list such as `path` reached DSM 7.4 as a string and File Station answered 401: folder lists, the picker and Open in File Station failed in every CLI-generated window
- Session token: where the SDK calls DSM WebAPI itself (File Station JSON calls and uploads, `readDsmPorts`) it sends SynoToken only in `X-SYNO-TOKEN`; DSM refuses a SynoToken in a POST body (119), on 7.1.1 as on 7.4.1, so that placement never worked. Native downloads, whose form cannot set a header, put it in the query of the isolated same-origin form action
- Test both against a DSM 7.4 model: a `sendWebAPI` that encodes as DSM's `SYNO.API.EncodeParams` does, and an `entry.cgi` that refuses a body token
- `AppShell` no longer takes a shell-wide `description`, which every page without its own showed as a subtitle. A page that needs one still sets `description` on its own entry
- Reuse the immutable executor/v0.48.0 release and its six digests; executor sources, policies and task definitions are unchanged

## 0.49.3

- Preserve the requested App URL across explicit DSM sign-in retries, including external origins and OIDC requests
- Show a branded DSM-style failure card with one action, CSP-pinned inline styles and nine locales
- Cover cold external navigation, cancelled login, clean retries, callback replay and JSON API denials

## 0.49.2

- Add `outbound.StartProbeProxy`: one SDK-owned, authenticated proxy for a package-account HTTP(S) subprocess probe with a bounded number of clients and no App handler, listener, resolver or dialer ([outbound probe proxy](docs/outbound-probe-proxy.md))
- Files page: drop the "Operations use your own DSM session…" subtitle under the title. `nasCopy().ownPermissions` stays in the catalogs for Apps that read it
- Reuse the immutable executor/v0.48.0 release and its six digests; executor sources, policies and task definitions are unchanged

## 0.49.1

- NAS folder picker: loading no longer inserts a text row or moves the dialog; a spinner overlays the list, the tree shows its own spinner beside an expanding folder, and the refresh icon turns while a shown listing is checked again
- Show folders the picker already listed at once and list them again in the background; a highlighted folder is listed ahead, opening a folder while another loads replaces that load, and requests that start together share one App admission check (a refused App still asks DSM nothing)
- Drop the picker's default DSM session subtitle and the consent paragraph: the lasting save grant is an info tip in the footer that also describes Confirm, and the selected path moves to the footer, cut with its full path in a tooltip
- The picker keeps one size (800×600, capped to the window) with the toolbar and breadcrumb in one row and the tree and list filling the rest; long names are cut in their cells and nothing scrolls sideways
- Reuse the immutable executor/v0.48.0 release and its six digests; executor sources, policies and task definitions are unchanged

## 0.49.0

- Raise the explicit package-peer ceiling to `ipc.MaxPackagePeerConnections` (16384) so one listener can retain thousands of peers plus handshake and probe headroom; zero and the original entry point still retain the default eight, and every explicit bound still counts authorization callbacks, handlers and retained connections together without an overflow queue
- Keep peer listeners and their retained connections open when accept(2) reports descriptor or buffer exhaustion (`EMFILE`, `ENFILE`, `ENOBUFS`, `ENOMEM`, `ECONNABORTED`); admission retries with a 5 ms to 1 s backoff and resumes once resources return, while close and cancellation still end the loop
- Verify 3200 retained package peers with immediate overflow refusal and slot reuse, and descriptor exhaustion with retained peers still serving
- Reuse the immutable executor/v0.48.0 release and its six digests; executor sources, policies and task definitions are unchanged

## 0.48.0

- Add explicit bounded package-peer capacity with `ipc.StartPackagePeerUnixWithOptions` and `PackagePeerOptions.MaxConnections` (1–1024); zero and the original entry point retain the default eight
- Count authorization callbacks, handlers and retained connections against the same bound; refuse overflow without queuing and retain kernel peer identity, ownership, deadlines and cancellation
- Verify 316 retained peers, overflow and cancellation alongside existing default-capacity cases; reserve consumer capacity for health and protocol probes
- Publish executor/v0.48.0 and its reproducible lifecycle inventory for the existing Go 1.26.10 module requirement; retain executor policies, task definitions and root SDK dependency
- Register account-change watching before startup deletion reconciliation so a deletion during an external action is not lost
- Align SDK package version metadata; do not publish a Rust crate as part of this release

## 0.47.1

- Require Go 1.26.10 in the root, executor and conformance modules and align compiled-linker test fixtures
- Retain the immutable executor/v0.39.0 release and its existing Go 1.26.10 payload inventory

## 0.47.0

- Validate synopkgland.api v2 operation registries, required AI classes, handler/spec equality and preview/job safety before dispatch
- Export actual bridge routes at build time and verify generated registry digests in Python, Node and Rust runtimes
- Provide the hidden SDK capability catalog while preserving immutable permissions and the unchanged executor/v0.39.0 inventory

## 0.46.2

- Use the supplied DSM window WebAPI channel for File Station JSON requests in NAS browsing and executor scope selection, retaining admission, validation, cancellation, deadlines and mutation uncertainty
- Retain standalone token fallback and binary upload/download transports; never fall back to fetch after a window channel refusal
- Check the optional Context.webApi signature and readDsmPorts channel preference; reuse the unchanged executor/v0.39.0 inventory

## 0.46.1

- Bring the gateway command-dispatch fix to the 0.46 release line: explicit commands take priority over inherited CGI environment variables, preventing Package Center and WebAPI upgrade hooks from loading the installed CGI policy.
- Retain package-account peer IPC and the unchanged executor/v0.39.0 inventory. The gateway command regression covers installer, lifecycle, daemon, account and malformed commands while preserving argument-free CGI behavior.

## 0.46.0

- Add `ipc.StartPackagePeerUnix` for nonroot package-account protocols with SO_PEERCRED callback authorization, default denial and bounded peer lifecycle
- Verify owned 0711 directories and 0666 sockets, refuse unsafe/live paths and clean only verified stale or owned socket inodes
- Preserve the executor peer API restrictions and reuse the unchanged executor/v0.39.0 inventory

## 0.44.1

- Explicit gateway commands take priority over inherited CGI environment variables. Package Center and WebAPI upgrade hooks now run the ingress preflight instead of loading the installed package's CGI policy.
- Cover installer preflight, lifecycle exec, daemon and account command dispatch with a linked-binary regression. CGI requests without command arguments retain their existing behavior.
- The command-dispatch defect exists since 0.19.0; the custom-ingress preflight that exposes it during upgrades was introduced in 0.44.0. Packages built with 0.43.x do not contain that preflight and do not require rebuilding for this upgrade failure.

## 0.44.0

- Accept explicit lowercase custom DSM gateway paths while keeping the package namespace default.
- Add read-only install-time checks for DSM routes, Portal aliases and installed gateway declarations.
- Preserve scoped DSM authentication, OIDC redirects, cookies, App privileges and WebSocket admission.
- Reuse the unchanged executor/v0.39.0 inventory.

## Unreleased

## 0.43.1

- `PortalSettings`: Apply is the alias form's only button; Disable, Open
  Control Panel and Remove entry act at once, so they are the section's tool
  buttons in its footer. The section keeps one main action.
- `AppShell`: a fill page holding a `SettingsPage` with a footer drops the
  space under it, so the footer sits at the bottom of the window as in DSM.
- SDK text in every locale ends without a closing period (`.`, `。`); periods
  between sentences stay. The bridge and DSM session error messages
  (`app_unavailable`, `limit_exceeded`, `read_failed`, `identity_unavailable`,
  `credential_not_ready`) match. A test keeps the catalogs this way.
- Add `joinSentences(parts, locale)`: sentences written without a closing
  period read as one paragraph (`. ` between them, `。` in Chinese and
  Japanese). `ExecutorConsent` joins its reason with the App's purpose and
  `SharedFolderSettings` its pending note this way.
- Reuse the unchanged executor/v0.39.0 inventory.

## 0.43.0

- Add opt-in DSM package-path gateway ingress, with package-scoped policies,
  cookies, OIDC callbacks and cold-login resume on the DSM origin.
- Preserve the private mutually authenticated nginx-to-gateway connection and
  existing dedicated-port behavior. Upstreams must support their native base path.
- Reuse the unchanged executor/v0.39.0 inventory.

## 0.42.0

- Add `api.WithObserver(next, observe)`: after each request it reports the
  SDK's `api.Outcome` (method or batch methods, verified account, admission,
  error code, HTTP status, duration), also for refusals before any route
  (`session_required`, `admin_required`, `app_privilege_denied`,
  `unknown_method`). Apps use it to audit their CGI root without their own
  HTTP middleware; the matching CLI release accepts it at the CGI root.
- Add `api.ObserveIdentity`; `dsm.EntryGate` uses it so an observer learns
  which verified account an entry rule refused. Admission is unchanged.
- Reuse the unchanged executor/v0.39.0 inventory.

## 0.41.2

- Correct the committed Node SDK payload so Apps copied from the Go module
  report the matching SDK release at runtime and in declaration literals.
- Regenerate Node build output with version sources and reject committed
  payload drift before either fast gate can rebuild it.
- Reuse the unchanged executor/v0.39.0 inventory.

## 0.41.1

- The Vue entry accepts UI 0.19 (`@synopackageland/ui` peer `>=0.10.1 <0.20.0`)
  and is tested against UI 0.19.0.

## 0.41.0

- Bind backend daemon ingress to `/synopkgland/<package>/`, with the exact
  package ID from the CLI-provided Unix socket, before opening the listener
- Require the fixed package namespace; arbitrary top-level ingress aliases are rejected
- Reuse the unchanged executor/v0.39.0 inventory

## 0.40.1

- Restart resident children after every unrequested exit, including exit zero
  and signals, with the shared jitter, backoff and restart intensity limit
- Default native daemon supervision to `always`; retain explicit `on-failure`
  and `off` task semantics and terminal permanent errors
- Fence requested stops against late exit and readiness events until an explicit trigger

## 0.40.0

- Add one Go supervision policy for package daemons and provider children: full
  jitter, stable-run reset, restart intensity limits and explicit re-arming
- Recover native daemon early exits, expose waiting/backoff/failed diagnostics,
  and support actual network/DNS/local-origin dependencies without a total wait timeout
- Clean owned Linux process groups before reaping; coordinate two concurrent
  starts across package accounts with kernel-owned slots
- Include the public-network outbound transport, caller admission and owner-bound
  staging security fixes from SDK 0.39.0; reuse its executor/v0.39.0 inventory
- Device acceptance must check waiting/backoff/failed, explicit Retry in consuming
  Apps, saved provider recovery after boot, disabled-provider footprint and group
  cleanup during stop. Local fixtures do not establish a real DSM reboot result

## 0.39.0

- Restrict delegated URL downloads and Compose registry HTTP requests to public
  networks with the reusable `outbound` transport, including DNS and redirects.
- Bound executor admission to four active requests per verified account and
  sixteen overall, including batches and offline grants.
- Isolate gateway pre-auth transaction locking and bound per-client/account
  sign-in state without evicting other live sessions.
- Require owner-and-grant staging prefixes and job-ID suffixes for HTTP/bridge
  moves. Producers use `OwnerStagingPrefix` and `OwnerJobSuffix`; templates ship
  the matching producer contract. Trusted daemon producers stay explicit.
- Publish a new executor/v0.39.0 inventory; rebuilt Apps carry the new pins.


- Preserve `http.ErrAbortHandler` panics so aborted HTTP responses do not log
  handler panics or transfer failures; keep logging real handler panics.

## 0.38.7

- The Vue entry accepts UI 0.18 (`@synopackageland/ui` peer `>=0.10.1 <0.19.0`)
  and is tested against UI 0.18.2.
- The shared-folder notice that tells an administrator to grant access, or to
  pick a share again, has no close button: UI 0.17.13 made `Callout`
  dismissible by default, and the notice stays until the folder is fixed.
- Align SDK/App versions at 0.38.7; reuse the unchanged executor/v0.38.6 inventory.

繁中摘要：Vue 入口接受 UI 0.18（peer `>=0.10.1 <0.19.0`），以 UI 0.18.2 測試；共用資料夾待處理提示不再能關閉。executor 沿用 executor/v0.38.6。

## 0.38.6

- Remove delegated WebAPI API-segment and method-part name blocklists in JSON
  and raw execution. Keep name format validation, exact API/method/version
  profiles, administrator approval/digests, account/UID/Application Privileges
  checks, reserved parameters and raw-mode bounds. Access follows the consenting
  user's DSM permissions. Rebuilt executor binaries have new digests; existing
  Apps may need administrator re-approval unless an INFO-anchored executor
  upgrade preserves their approved policy.

繁中摘要：移除 JSON 與 raw WebAPI 對 API 名稱片段及 method 字詞的封鎖，改由核准的精確 profile 與授權使用者的 DSM 權限決定存取。保留名稱格式、管理員核准與 digest、帳號／UID／AppPriv、保留參數及 raw 模式限制。重建 executor 後 digest 會改變；既有 App 可能需要管理員重新核准，符合 INFO anchor 且核准政策不變的升級可沿用原核准。

## 0.38.5

- A fill page (`AppShell` page `fill`) gives its height to the first child of
  the content that draws something; an empty or `hidden` node anywhere in the
  slot (a toast host, an anchor) keeps its own size instead of taking the
  page's only row. The content is a flex column now, not a one-row grid. A
  positioned node that has content counts as drawing: render it after the
  page or teleport it.
- `AppShell` clips only AppLayout's own `<main>`. A `<main>` inside an App's
  page (an editor's middle column, say) no longer gets `overflow: hidden` and
  keeps its own scroll.
- `AppShell`'s sidebar account is one row again: the user, then sign out as an
  icon button named "Sign out", beside the collapse button. 0.38.0 stacked a
  text sign-out under a user that shrank to its content, so the footer pushed
  both to the right and sign out wrapped onto its own line. A collapsed
  sidebar stacks the user, sign out and the collapse button.
- Align SDK/App versions at 0.38.5; reuse the unchanged executor/v0.38.3 inventory.

## 0.38.4

- Fix packaged Python, Node/TypeScript and Rust bridge startup with real App
  policy linker pins. Validate method names against the immutable SDK table
  directly; compare only the original build-pinned policy bytes. Apps no longer
  need to sort/compact administrator policy JSON or strip its trailing newline
  to match a temporary SDK policy. Authenticated/public policies work too.
  Post-build whitespace edits and semantic changes still fail closed.
- Align SDK/App versions at 0.38.4; reuse the unchanged executor/v0.38.3 inventory.

## 0.38.3

- Raise delegated raw WebAPI downloads to 10 GiB (10737418240 bytes). Reserve
  staging from Content-Length or the pinned source's optional `expected_size`
  (Go `RawWebAPIOptions{ExpectedSize}`),
  falling back to the approved profile ceiling only for unknown sizes. Check
  filesystem space before body writes and file destination copies; insufficient
  space returns `NO_SPACE`. Known-size file destinations sharing the
  staging filesystem account for both copies before dispatch.
- Scale raw execution to 18 minutes per started GiB, with a 30-minute floor
  and a three-hour ceiling; earlier parent deadlines and grant expiry still
  win. Revocation/disable still cancel and drain. Protect active staging from
  one-hour orphan cleanup. CLI validators and consuming App profile limits,
  background job budgets and SDK/executor pins must be updated together;
  profile changes require administrator approval and fresh user consent.

## 0.38.2

- Default shared data to DSM-managed dedicated folders; check package access before Compose startup and localize recovery. Resume cold DSM sign-in in every gateway mode, report stopped gateways accurately, and keep registry probes out of native operation failures.

- Select and validate host ports in the DSM wizard; materialize gateway, ingress, service definitions and app environment from one retained selection.

- Replace Go `JobWebAPI.CallRaw` and its buffered `Body` result with
  `CallRawTo(..., io.Writer)`. Approved raw profiles can allow up to 2 GiB;
  executor staging and client copying use bounded memory and verify size/hash.
  Raw transfers allow 30 minutes, honor earlier parent/grant deadlines, and
  cancel/drain on revoke or disable. JSON limits and root.run quotas stay the
  same. Existing raw consumers must migrate; see `docs/webapi-raw.md`.

## 0.38.1 (2026-10-29)

- Republish with clean registry metadata

## 0.38.0 (2026-10-29)

- background: `Store.RemoveFor` drops a finished job the caller sees, with the
  copy of its input kept since it succeeded. An App calls it when it removes
  the job's result, so `inputs/` no longer holds files of removed jobs until
  they leave the 64-job history. Unfinished jobs answer `ErrNotFinished`.
- `ctx.host.signOut()` signs out of DSM the way DSM's banner menu does, for an
  App that hides the banner with the CLI's `ui.banner: hidden` (CLIs before it
  leave the method out; outside DSM it answers `unsupported`). On a DSM full
  page where DSM draws no account, `AppShell` shows a Sign out button under the
  sidebar account. Its Simplified Chinese label follows DSM's glossary.
- daemonctl: supervisor lines in daemon.log (`DAEMON_RESTART_*`,
  `DAEMON_CHILD_EXIT`) start with the UTC time. `attempt=` is the count in the
  restart window, the one the delay and the limit use, so it drops as
  reservations expire; `restarts=` keeps the lifetime count.
- Allow five minutes by default for cooperative API requests and unconfigured
  runtime work, with the TS client waiting 302 seconds and the identity gateway
  waiting 310 seconds for upstream headers. Keep explicit App budgets and earlier
  parent deadlines. Bridge hello shares the actual default request allowance.
- Allow 30 minutes for package-account background jobs and delegated downloads;
  download response headers allow five minutes. Direct browser File Station
  reads use the same default wait as the TS client; upload budgets are unchanged.
- Document the request deadline audit, observed DSM CGI/nginx limits and the
  existing background admission/progress/status pattern. Queued/running means
  still working; a slow NAS or lost status request alone does not fail a job.
  Executor batch caps, approved root budgets and credential lifetimes are unchanged.
- Align SDK/App versions at 0.38.0. The executor 0.32.0 payload inventory
  is unchanged. Rust consumers use the SDK git tag; the crate is not published.

## 0.37.0 (2026-10-29)

- Add `api.ServeIngress` for a resident daemon that declares `daemon.ingress`
  (CLI 0.40.0 or later). It serves the App's usual handler, normally its
  `api.Server` in the same middleware as the CGI, on the CLI's ingress socket:
  every request still passes origin, App entry, DSM session and route
  permission checks. The ingress path is stripped so `api.HandleHTTP` prefixes
  match as under CGI; the client address is nginx's `X-Real-IP`; JSON calls get
  the request deadline and raw HTTP routes a longer stream deadline
  (`api.IngressTimeouts`).
- Add `dsm.CacheSessions` for daemons: remembers a verified DSM session (the
  Cookie header, SynoToken and client address together) and its administrator
  flag for an App-chosen TTL of at most one hour. Sign-out, a disabled account
  or a lost administrator role take effect only after that TTL. Wrap the
  session authenticator inside `dsm.NewEntryGate`.
- `daemonctl` runs the App's own backend (`ui/cgi/api.cgi`) as the daemon when
  the CLI writes `"backend": true`, so the daemon is the same audited binary,
  with the same build-time route and permission digests, as the CGI.
- Align SDK/App versions at 0.37.0; use CLI 0.40.0 for `daemon.backend` and
  `daemon.ingress`. The executor 0.32.0 payload inventory is unchanged. Rust
  consumers use the SDK git tag; the crate is not published.

## 0.36.0 (2026-10-29)

- Add `ipc.StartPeerUnix` and `PeerServer.StopAccepting`, `Close` and `Wait`.
  Admission can stop and remove the protected socket while verified peers
  remain open beyond callback return, including a supervisor final ACK before
  process exit. Cancellation/Close still close all peers. Retained connections
  and running callbacks both occupy the eight admission slots.
- Keep `ServePeerUnix` as the blocking form that closes peers on callback return.
  Use CLI 0.38.0, whose audit rejects constructor aliases.
- Align SDK/App versions at 0.36.0. The executor 0.32.0 payload inventory
  is unchanged. Rust consumers use the SDK git tag; the crate is not published.

## 0.35.0 (2026-10-29)

- Add `appbackup` and `appbackup/cmd/control` for Hyper Backup application
  backup. The control runs as the package account only: it archives the whole
  data folder (`var`) to standard output and restores it from standard input.
  Offline mode copies files while Hyper Backup has the App stopped; online
  mode snapshots SQLite databases through `sqlite3 .backup` and leaves out
  their journals. An optional hook runs as `freeze` and `thaw` around an
  export. The archive records the package and its `major.minor` data version;
  a restore accepts the same package and major version with an equal or lower
  minor version, unpacks into a private folder first and leaves the current
  data unchanged when it refuses. The root side is a fixed script that the
  matching CLI generates; see [docs/app-backup.md](docs/app-backup.md).
- Native Apps rebuilt with CLI 0.37.0 gain a fixed `scripts/backup/` shim
  that Hyper Backup runs as root. It only switches to the package account and
  moves one archive it never reads; the App itself still runs as the package
  user and its privilege tier is unchanged. Opt out with
  `backup: { hyper_backup: false }` in `dsm-package.yaml`.

## 0.34.0 (2026-10-29)

- Add `ipc.ReserveLoopback` and `ProbeLoopback` for official supervised
  children, without exposing an App listener.
- Add named `ipc.StartUnix` server handles with Close, Shutdown and Wait;
  stop/revoke also closes hijacked connections and active streams.
- Add `ipc.ServePeerUnix` and `DialPeerUnix` with protected root-owned 0660
  sockets and SO_PEERCRED. Servers require a separately approved executor
  build and root identity; ordinary CGI/workers retain the package account.
- Align SDK/App versions at 0.34.0 for CLI 0.36.0. The executor 0.32.0 payload
  inventory is unchanged. No publication or device acceptance is claimed.

- Add `(*api.Server).InvokeAsAdministrator(ctx, user, method, params)` for
  package-account commands outside CGI, such as a helper daemon's subcommand,
  that already authenticated the person asking. It runs one App JSON route in
  process with an administrator `Caller` only after the entry authenticator's
  `AdmitAdministrator` confirms the account: `dsm.EntryGate` asks DSM's native
  role provider and requires the account to be enabled and unexpired. It
  refuses under CGI (`GATEWAY_INTERFACE`), inside any request the server
  dispatches, and for integration, HTTP, stream, SDK and unknown routes. This
  replaces building a private server and calling `ServeHTTP` in process, which
  the CLI route audit rejects. Add `api.AdministratorAdmitter` and
  `api.ErrInsideDispatch`.
- Add `api.HandleIntegration` for fixed service callbacks that arrive without
  a DSM session, such as Chat buttons and webhooks. It is a raw HTTP route
  selected by exactly one `?method=` value and declared with the new
  `"integration"` permission. Only these methods skip the DSM session and App
  entry gate; JSON, batch and transfer calls cannot reach them. Browser
  requests still pass `CheckOrigin`. The handler must verify its caller
  (token, HMAC, key or signed locator) itself. Integration selectors join the
  HTTP route inventory digest, so CLI builds bind the audited list.
- Add `api.ActAs(ctx, r, user)` for integration handlers. It returns a
  non-administrator `Caller` only after `dsm.EntryGate.AdmitPrincipal` admits
  the account: it must exist, be enabled with no expiry date, and DSM
  Application Privileges must allow it from 127.0.0.1. Admin-only Apps admit no
  account this way. Add `dsm.AccountEnabled`, `api.ErrAccountDisabled` and
  `api.PrincipalAdmitter`. The account bridge run as the package account is
  not yet verified on a device; an unavailable bridge refuses.
- Standalone identity passes integration callbacks to the SDK server without
  an App session check. Requires the matching CLI release, which requires
  each integration method in `dsm-package.yaml` and lists them for approval.

## 0.33.0 (2026-10-29)

- Add `api.HandleHTTP` for fixed HTTP prefixes with centralized permissions,
  entry and identity checks, raw bodies, streaming and HTTP upgrade support.
  CLI 0.35.0 binds the registration inventory into the packaged binary.
- Add `ipc.ServeUnix` and `ipc.DialUnix` for Linux package-private HTTP on
  owned mode-0600 Unix sockets beneath the package's private `var/run`.
- Audit only the Linux import graphs of configured Go binaries; unshipped
  development commands remain outside the package entry boundary.
- Align App SDK identifiers at 0.33.0 and retain the unchanged executor 0.32.0
  payload inventory. No device acceptance or Rust crate publication is claimed.

## 0.32.0 (2026-10-29)

- Enforce the App entry gate before App handlers across JSON, batches, HTTP
  transfers, streamed responses, bridge dispatch and gateway requests. Bind
  entry and permission digests into packaged runtimes. Every App method must
  appear in the permissions table; dynamic names and custom HTTP dispatchers
  are rejected by CLI 0.34.0. Use fixed SDK route constructors.
- Delegate fixed client API/share paths to upstream authentication with
  `identity_gateway.upstream_auth_paths`. Other paths retain DSM entry admission.
  SDK RPC authorization remains independent. Upstream authentication, CSRF,
  WebSocket policy and token revocation remain the upstream's responsibility.
- Add background frontend entry checks through `EntryGuard` and
  `createEntryCheck`, and define notification delivery results without delaying
  page rendering.
- Document `app.module.js` ES module bundles and relative lazy chunks with
  templates 0.32.0 and CLI 0.34.0. The CLI snapshots the complete UI tree and
  `inspect` verifies it. Reload an open page after an upgrade if an old lazy
  chunk is no longer available.
- Keep `webapi.call` request parameters JSON-only, with JSON or raw responses.
  Use streaming `files.write` for file uploads.
- Add `delegate.MaxWriteBytes` (100 MiB) as the limit for `JobFiles.Write` and the
  executor's `files.write`, separate from `MaxDownloadBytes` (64 MiB, `files.read`
  and URL downloads), which is unchanged. A larger file is refused as
  `limit-exceeded`: the client before reading or staging anything, the executor
  before it creates a destination or child. Both already stream (fixed buffers; at
  most 1 MiB in the executor), so the file is never held in memory. This changes
  executor behaviour (a new refusal above 100 MiB), so a package using
  `files.write` needs the new executor payload.
- Align SDK/App runtime identifiers at 0.32.0, with executor/v0.32.0 and refreshed
  reproducible payload digests. Rebuild Apps with CLI 0.34.0 and obtain fresh
  administrator approval for changed protected payloads. Rust crate publication
  is outside this release. No device acceptance is claimed.

## 0.31.5

- Show a one-line, non-blocking notice with a **Reload** button above every
  `AppShell` page once the installed package has replaced the UI the page
  loaded (an open page keeps running the old UI after an upgrade until it reloads).
  The CLI's DSM window answers through the new optional `ctx.uiUpdate.check()`;
  `UiUpdateNotice` is exported for Apps without `AppShell`. Older windows show
  nothing. Reuse the unchanged executor inventory.
- Keep the legacy delegate form usable over HTTP DSM by reusing the shared
  `requestKey()` helper based on `crypto.getRandomValues`. Preserve the same
  submission key after a lost reply. No executor or protocol change.

## 0.31.4

- Add public Go `dsmservices` discovery and strict port-declaration parsing,
  moved from Connect with its fixtures. Preserve single TCP ports for web
  suggestions and retain UDP and inclusive ranges for other Apps.
- Export headless `readDsmPorts` for localized DSM PortInfo in the signed-in
  administrator session; missing sessions and failed reads return an empty list.
- Reuse the unchanged executor inventory. No Rust crate publication.

## 0.31.3 (2026-10-26)

- Accept UI 0.17.x with the optional UI peer range `>=0.10.1 <0.18.0`; build the Vue SDK against UI 0.17.0 (the redesigned `Wizard` and `WizardDialog`). Apps no longer need a UI peer override for this combination.
- Include the launcher's **Open Package Center** offer and its test cleanup, committed after the v0.31.2 tag.
- Align SDK/App and runtime identifiers at 0.31.3. Reuse immutable executor/v0.31.0 and its existing payload digests; CLI/templates remain at 0.31.0. No Rust crate publication is included.

## 0.31.2 (2026-10-25)

- Redesign the DSM menu launcher page (`open.cgi`) as one DSM-style card: a text-free inline illustration of the browser, the hop that reached DSM and the NAS marks the broken, paused or sign-in hop, animates while `/_spl/ping` is checked and shows success briefly before opening. Light and dark themes, reduced motion and narrow screens are supported. The style is now pinned by hash instead of `unsafe-inline`; no-store, no-referrer, no frames, the hashed probe script and the single `connect-src` origin are unchanged. See [launcher page](docs/external-access.md#launcher-page).
- Check the DSM hostname and App port before opening them when DSM was reached from outside the local network (a domain, DDNS name or global IPv4 address), where a router often forwards only DSM's port. On failure administrators read why and get **Set up this App in Connect**, or **Open Package Center** to install Connect; other users are asked to contact their administrator. Private, loopback, link-local and other non-global addresses, IPv6 literals, single-label names and local suffixes keep the plain `302`. See [DSM menu destination](docs/external-access.md#dsm-menu-destination).
- Align SDK/App and runtime identifiers at 0.31.2. Reuse immutable executor/v0.31.0 and its existing payload digests; CLI/templates remain at 0.31.0. Apps must rebuild with SDK/gateway 0.31.2 to ship the new page. No Rust crate publication is included.

## 0.31.1 (2026-10-25)

- Accept UI 0.16.x with the optional UI peer range `>=0.10.1 <0.17.0`; build the Vue SDK against UI 0.16.0. Apps no longer need a UI peer override for this combination.
- Align SDK/App and runtime identifiers at 0.31.1. Reuse immutable executor/v0.31.0 and its existing payload digests; CLI/templates remain at 0.31.0. No Go module tag or Rust crate publication is included.

## 0.31.0 (2026-10-25)

- Restart native daemons after an unexpected exit by default, with bounded backoff; `restart.mode: never` opts out. Registry checks honor configured Docker mirrors and retain actionable pull errors.
- Preserve SPA route fragments through DSM authorization, so menu launches return to the requested App screen after sign-in.
- Reject ambiguous Compose paths containing `$`, excessive include fan-out and image volume inventories before package admission. Strip identity header aliases, bound OIDC parameters, enforce proxy idle timeouts and validate batch request envelopes. Refused DSM status output no longer discloses response details.
- Disabling a delegated grant stops its scheduled tasks before returning. System-access approval explanations now describe the changed protection consistently.
- Align SDK/App and runtime identifiers with CLI/templates 0.31.0. Ship executor/v0.31.0 with refreshed reproducible payload digests; rebuilt Apps require administrator reapproval for changed protected payloads. Rust crate publication remains deferred. No NAS acceptance is claimed.

## 0.30.2 (2026-10-25)

- Fix DSM main-menu launches reached through an external provider when the top-level navigation carries the DSM session cookie without a SynoToken. The launcher obtains a token from the same-origin DSM endpoint and submits a bounded, origin-checked form before the existing session and App-access checks. Expired sessions remain refused; LAN GET behavior is unchanged.
- Keep CLI/templates 0.30.0 and immutable executor/v0.27.0. Apps must rebuild with SDK/gateway 0.30.2 to ship the fix. No Rust crate publication is included.

## 0.30.1 (2026-10-24)

- Restore the intended Compose `external_origin` + `setting` fallback. The host selects an external origin first, otherwise a validated installation value; with neither, the container environment key stays unset. All services share one snapshot and one fallback policy. Installed preflight revalidates that policy and refreshes the snapshot on restart.
- Keep CLI/templates 0.30.0 and immutable executor/v0.27.0. App rebuilding and DSM acceptance remain separate; no Rust crate publication is included.

## 0.30.0 (2026-10-24)

- `/_spl/ping` answers any origin (`Access-Control-Allow-Origin: *`, no credentials), so the DSM menu launcher can check that an external App address is reachable before opening it. The response is unchanged: only the package name.
- The DSM launcher (`open.cgi`) opens an App at the address that matches the provider the browser used to reach DSM. A small page checks `/_spl/ping` for up to 8 seconds before opening it and otherwise explains the failure with **Open anyway**. When the App is not enabled, paused, behind a QuickConnect relay or single-origin without an external origin, administrators get the reason and a link to the App in NAS Remote Connect; other users are told to ask an administrator. LAN behavior is unchanged. Single-origin Apps now open through the same page instead of a direct `302`. See [launcher page](docs/external-access.md#launcher-page).
- Add `MenuDestination` and `LoadMenuSources`: the DSM menu destination for the host the browser used to reach DSM, from the App's own `dsm_origin`/`manual_origin` pair and Connect's new menu-only launch map (`spl/launch.json`). LAN and unknown hosts keep the DSM hostname and App port. Add `externalorigin.CanonicalWithPort` for private network addresses. See [DSM menu destination](docs/external-access.md#dsm-menu-destination).
- Add `identity_gateway.external_access.single_origin` for Apps whose upstream sign-in works on one fixed URL. While an external origin is set, the DSM launcher opens the primary origin, top-level browser navigations on other hosts are redirected to it, and the settings page states that only that address can sign in, with a tailnet reachability note for `*.ts.net` addresses. Its `manual_origin` may carry an explicit HTTPS port, such as the tailnet address on the App port (`https://<name>.ts.net:<App port>`), so Vaultwarden can use Tailscale; other Apps and the `external-origin` installation setting keep `https://<DNS hostname>` on 443. Without an external origin, behavior is unchanged. See [single-origin Apps](docs/external-access.md#single-origin-apps).

## 0.29.1 (2026-10-24)

- Accept UI 0.15.x with the optional UI peer range `>=0.10.1 <0.16.0` and validate the Vue SDK against UI 0.15.0. Apps can install this combination without `--legacy-peer-deps`.
- Align SDK/App and generated runtime identifiers at 0.29.1. Reuse immutable executor/v0.27.0 and its existing payload digests; executor, lifecycle and canonical task definitions are unchanged. Rust crate publication remains deferred.

## 0.29.0 (2026-10-24)

- Reuse immutable executor/v0.27.0 and its six verified payload digests; executor sources are unchanged since 0.27.0.

- Add external access to the identity gateway. An optional `identity_gateway.external_access` policy (`connect: optional|none`, `origin_change: none|confirm`) lets an App serve a public `https://<DNS hostname>` origin from a manually configured value or a read-only Connect projection. The App keeps its dedicated HTTPS listener and DSM admission policy; the gateway creates no tunnels and changes no DSM settings. See [external access](docs/external-access.md).
- Admit configured external authorities and resume public sign-in with durable revision tokens, so a sign-in started on the public origin returns there after DSM authentication.
- Add a DSM-origin settings page (`sso/settings.cgi`) for `manual_origin` and `dsm_origin`, checked against the DSM session, SynoToken and administrator role on every request, and stored privately in `<StateDir>/external.json`. Add the `external-origin` installation setting type and Compose origin snapshots. See [external access settings](docs/external-access-settings.md).
- With no manual origin and no Connect projection, the gateway behaves as in 0.28.0; this absent-input baseline is covered by tests.

## 0.28.0 (2026-10-24)

- Reuse immutable executor/v0.27.0 and its six verified payload digests; executor sources are unchanged since 0.27.0. Compose Apps should rebuild to pick up the startup and readiness changes below.
- Rebuild the committed Node App SDK `dist/` so its version identifiers match the package (they still read 0.25.0).

- Let slow NAS devices start Apps. The default `compose.startup_timeout_seconds` is now 900 (was 120), and one readiness probe may take 30 seconds instead of the 5-second DSM status budget.
- Do not stop an admitted App after one minute of failed health checks. The supervisor waits as long as the startup budget; meanwhile the gateway shows a localized, self-refreshing starting page (`app_starting` for API clients) and DSM status stays running. A failure after that budget names the phase and duration in `daemon/daemon.log`.
- Raise stricter Compose healthcheck timing, including inherited image healthchecks, to a slow-NAS floor: timeout 30s, retries 3, start_period equal to the startup budget. Health commands and more tolerant values are kept.
- Skip registry checks for images this package already ran, recorded after readiness in `pkgvar/daemon/compose-images.json`. Offline NAS devices no longer show `COMPOSE_IMAGE_UNREACHABLE` on Start or same-image upgrades.
- Add `GET`/`HEAD /_spl/ping` (SDK_PING) to the identity gateway and native ingress. It answers `{"package":"<package id>"}` with `Cache-Control: no-store` before HTTP authority checks, so external-access routing can be diagnosed. It is public metadata, not proof of ownership.

## 0.27.1 (2026-10-23)

- Reuse immutable executor/v0.27.0 and its six verified payload digests; the SDK/App patch changes release metadata and manifest distribution without replacing the protected executor.

- Carry a generated executor manifest in the Go module and frontend npm package. Release checks compare both copies with reproducible executor/lifecycle build pins; compatible SDK minors no longer need a CLI release.

## 0.27.0 (2026-10-23)

- Keep background worker liveness in package-private tmpfs with process identity and freshness checks; stop clears the observation and idle polling leaves durable jobs untouched.
- Preserve exact executor scheduler verification without idle persistence: unchanged verified task inventories stay in place, and DSM scheduler initialization runs over a fresh SQLite backup in a private mount namespace. Unavailable backup or isolation fails verification without a live-write fallback.

- Retire backend HTTP replay of browser DSM sessions. NAS file pickers and transfers use typed same-origin browser WebAPI calls; native authentication retains the original client address.
- Keep destination grants authorized by the existing executor and add owner-bound permission rechecks for an already granted destination. Browser-only Apps do not need an executor. Rebuilt protected executors remain subject to normal approval.
- Migration required for custom file handlers and unused server-only file services. See [DSM session transport](docs/dsm-session-transport.md); App acceptance remains separate from SDK fixture verification.

- Align SDK/App and generated runtime identifiers at 0.27.0 and validate with UI 0.14.8; retain the optional UI peer range `>=0.10.1 <0.15.0`. Publish a new executor/v0.27.0 with refreshed executor/lifecycle digests; Apps using protected executors must rebuild and follow normal administrator approval. Rust crate publication remains deferred.
- Runtime evidence for idle storage is bounded to the DSM 7.4/x86_64 fixture described in [idle storage](docs/idle-storage.md); other supported architectures receive build and ARM qemu checks, not NAS upgrade certification.

## 0.26.0 (2026-10-22)

- Check the package account's selected shared-folder access before Compose startup and show actionable permission guidance in the App dialog. Recheck access when retrying startup.
- Add bounded native daemon restart policies with backoff, restart limits and health reporting; intentional stops do not restart the daemon.
- Align SDK/App and runtime identifiers at 0.26.0, validating against UI 0.14.3 while retaining the optional UI peer range `>=0.10.1 <0.15.0`. Reuse executor/v0.24.0: executor, lifecycle and canonical task definitions are unchanged.
- Known limitations: approval retention still requires unchanged policy, protected programs and task definitions. Rust crate publication remains deferred. No NAS upgrade certification is claimed.

## 0.25.0 (2026-10-22)

- Resume cold DSM sign-in from the classless `open.cgi` URL launcher for OIDC Apps using `oidc.browser`, including native UI entries with a separate admin console. Retain the transaction and declared-port checks.
- Let `AppShell` select the first declared page from the app brand. Apps can override this with `@brand.prevent`; observing `@brand` preserves the default. Requires UI 0.14.3+ for interactive branding.
- Align SDK/App and runtime identifiers at 0.25.0, validating against UI 0.14.3 while retaining the optional UI peer range `>=0.10.1 <0.15.0`. Reuse executor/v0.24.0; no new executor approval is required solely by this release. Approval retention still requires unchanged policy, protected programs and task definitions. Rust crate publication remains deferred.

## 0.24.1 (2026-10-22)

- `AppShell` handles the UI layout’s `brand` action by selecting the first declared page. Apps can override it with `@brand.prevent`; observing `@brand` alone keeps the default. Requires UI 0.14.3+; older supported UI versions retain their static branding.

- Validate with UI 0.14.3 while keeping the optional UI peer range `>=0.10.1 <0.15.0`. Align SDK/App and generated runtime identifiers at 0.24.1; reuse executor/v0.24.0. Rust crate publication remains deferred.

## 0.24.0 (2026-10-22)

- Rebuild Go SDK runtimes, executor and lifecycle with Go 1.26.10, fixing crypto/x509 GO-2026-6809. Pin the same toolchain in all Go modules and build environments.
- Update build and frontend test containers to Node.js 24.22.1 LTS. Raise the Node App SDK runtime requirement to Node.js 22 and replace the EOL Node.js 18 compatibility gate with Node.js 22.23.4. New native-node templates use DSM Node.js_v22.
- Retain optional UI peer support for `>=0.10.1 <0.15.0`, verified with UI 0.14.0. Align SDK/App and generated runtime metadata at 0.24.0; Rust crate publication remains deferred.
- Known limitations: the rebuilt executor and lifecycle payload digests change. Apps upgraded with this release require administrator reapproval of system access. Refresh the CLI digest inventory; previous release digest records remain immutable. No NAS upgrade certification is claimed.

## 0.23.2 (2026-10-22)

- Accept UI 0.14.x with the optional UI peer range `>=0.10.1 <0.15.0` and validate the Vue SDK against UI 0.14.0. Existing SDK component APIs remain unchanged.
- Align SDK/App and generated runtime identifiers at 0.23.2. Reuse executor/v0.20.0 without executor, lifecycle or canonical task changes. Rust crate publication remains deferred.

## 0.23.1 (2026-10-22)

- Return HTTP error statuses for refused HTTP transfers, including origin/session/permission guards, while preserving JSON error envelopes and details. JSON API calls retain their existing HTTP 200 envelopes.
- Remove prepared attachment headers on refusal; never append JSON after a transfer has started. Node, Python and Rust transfers share the same Go runtime behavior and cross-language contract tests.
- Align SDK/App runtime identifiers at 0.23.1. Reuse executor/v0.20.0; executor, lifecycle and canonical task definitions are unchanged. Rust crate publication remains deferred.

## 0.23.0 (2026-10-21)

- Resolve the OIDC browser redirect origin from each verified DSM launch request so IP and alias entry URLs can share one installed App.
- Preserve origin validation and the fixed callback path; no installation-time public-origin override is required for the native browser bridge.
- Align SDK/App and generated runtime identifiers at 0.23.0. Reuse executor/v0.20.0: executor, lifecycle and canonical task definitions are unchanged. Rust crate publication remains deferred.

## 0.22.0 (2026-10-21)

- Add provider-only OIDC with `identity_gateway.upstream_access: public`: protect the issuer through DSM while allowing direct access to the upstream application.
- Add declared `compose.host_udp` listeners for host-network Apps, and a fixed local `identity_gateway.launch_path` for DSM menu entry.
- Add native installation settings and bounded runtime setting environment values for Compose Apps.
- Align SDK/App and generated runtime identifiers at 0.22.0. Reuse executor/v0.20.0: executor, lifecycle and canonical task definitions are unchanged. Approval retention still requires matching policy, root programs and protected runtime readback. Rust crate publication remains deferred.

## 0.21.1 (2026-10-21)

- Add typed AppShell `navigation` forwarding to AppLayout. `top` places App pages in a horizontal bar with UI 0.13.1+, while mobile keeps its drawer; omission preserves the installed UI sidebar default. Keep the optional UI peer range `>=0.10.1 <0.14.0` and test against UI 0.13.1.
- Let the UI size the top navigation bar and page separately instead of applying the SDK's sidebar-only grid row override.
- Align SDK/App metadata and generated runtime identifiers at 0.21.1. Reuse executor/v0.20.0: executor, lifecycle and canonical task definitions are unchanged from 0.21.0. Rust crate publication remains deferred.

## 0.21.0 (2026-10-21)

- Add optional Intel GPU render-node access through `compose.devices.gpu`, using the DSM native video-driver resource and videodriver supplementary GID. Retain nonroot execution, no-new-privileges and cap_drop ALL.
- Fall back to software when no supported GPU is available; never map card nodes or broaden device access.
- Document DSM provider NET_BIND_SERVICE bounding-set behavior and align current installation guidance at 0.21.0.
- Align SDK/App runtime identifiers at 0.21.0. Reuse executor/v0.20.0: executor, lifecycle and canonical task definitions are unchanged. Approval retention still depends on policy, root programs and protected runtime readback. Rust crate publication remains deferred.

## 0.20.0 (2026-10-21)

- Explain executor upgrades using protected runtime readback: distinguish policy permissions, root program bytes and task template changes before administrator reapproval.
- Support native Compose bind mounts selected at installation with `select: install`, including measured shared-folder access and path refresh without changing the upstream image.
- Keep the gateway pending until host health readiness succeeds; return HTTP 403 with actionable guidance when the DSM App privilege denies access.
- Align SDK/App and generated runtime identifiers at 0.20.0; retain compatibility with published UI versions. Rust crate publication remains deferred.
- Known limitations: executor payload bytes change. Executor Apps rebuilt with this SDK require one administrator reapproval after upgrade; refresh the CLI executor/lifecycle digest inventory. Approval explanations are diagnostics and do not grant permission. No NAS upgrade certification is claimed.

## 0.19.1 (2026-10-20)

- Fix delegated `webapi.call` from any caller with a deadline. Since 0.17.5 the Go `delegate.Client` adds `deadline_ms` when its context has a deadline, which every CGI request has, but the executor's `webapi.call` envelope allowlist omitted it, so the call was refused with `INVALID_REQUEST` before admission and audit. The executor now accepts `deadline_ms` on `webapi.call` and bounds the call by it within the approved operation budget and the 10-second WebAPI limit, as for every other op. A contract test drives the production executor through the real Go client under a deadline.
- Widen the frontend SDK's optional `@synopackageland/ui` peer to `>=0.10.1 <0.14.0` and test against UI 0.13.0. No SDK component change was needed; UI 0.13.0's visible default changes apply to Apps that upgrade UI.
- Align SDK/App metadata and generated runtime identifiers at 0.19.1. The executor keeps its root Go SDK dependency at v0.19.0. The executor payload changes: refresh the CLI executor/lifecycle digest inventory before release, and executor Apps rebuilt with this SDK require one administrator reapproval after upgrade. Rust crate publication remains deferred.

## 0.19.0 (2026-10-20)

- Add bounded nonroot OIDC runtime configuration for Compose Apps, listener host-port routing, forwarded-port validation, and reliable readiness admission.
- Align SDK/App and generated runtime identifiers at 0.19.0; Rust crate publication remains deferred.
- Stage policy-pinned root programs before publishing them, and share identical binaries through protected hard links. Preserve each program name, digest, lifecycle/session restrictions and descriptor-based execution; replace inodes safely on upgrade.
- Known limitations: canonical executor boot/control task definitions change. Executor Apps rebuilt with this SDK require one administrator reapproval after upgrade, even with an unchanged policy. Refresh the CLI executor/lifecycle digest inventory before releasing this SDK; neither payload is interchangeable with an App root program. Deduplication covers protected runtime binaries only, within one App; package-volume payloads remain separate, and a start temporarily needs space to stage the new inventory.

## 0.18.0 (2026-10-20)

- Add explicitly enabled native-client passthrough routes with package-private switches and same-UID SIGHUP reload. Disabling a route rejects new requests and cancels its active streams.
- Add bounded structured background-job results, localized phases, and atomic singleton admission through `SubmitSingleton`, with owner-bound access and ctl integration.
- Add the native OIDC browser bridge for DSM App windows, including SPA logout reauthentication and cold-launch resume.
- Align SDK/App metadata and generated runtime identifiers at 0.18.0. Retain the executor's root SDK dependency at v0.17.5 for the unchanged shared administrator provider; executor and lifecycle payloads are unchanged from 0.17.7. Rust crate publication remains deferred.

## 0.17.7 (2026-10-20)

- Use the shared DSM administrator provider for executor roles and gateway admin admission/revalidation, including directory principals; preserve unknown verification results as unavailable.
- Let verified administrators use executor Apps without depending on Application Privileges registration, matching the CGI entry gate.
- Clarify in all nine authorization locales that a DSM administrators group member must open the App and click Authorize in its dialog.
- Pin the root Go SDK at v0.17.5 in the executor module to reuse the unchanged `dsm.IsAdministrator` implementation without a self-referential release dependency. Refresh executor/lifecycle digest inventory and rebuild consumer Apps to ship this fix.
- Include the shared-folder permission API and dialog from main, alongside the AppShell page-surface forwarding prepared in 0.17.6.
- Align SDK/App metadata at 0.17.7. Rust crate metadata remains aligned; no crate publication is part of this patch release.

## 0.17.6 (2026-10-20)

- Add typed AppShell `pageSurface` forwarding to normal and denied PageContent, preserving the installed UI default when omitted. `none` removes page surfaces and horizontal gutters with UI 0.12.5+; older supported UI peers remain accepted and the UI development dependency stays at 0.12.0 until 0.12.5 is published.
- Align SDK/App release metadata and generated runtime version identifiers at 0.17.6. This patch changes no executor or lifecycle sources; release digest verification remains required before publication.

## 0.17.5 (2026-10-20)

- Record exact Compose App data volume names in the planner and lock for honest uninstall reporting without adding executor or root requirements.

- Support DSM-managed HTTPS through a mutually authenticated private Unix socket, preserving gateway admission, client address binding, secure cookies and WebSocket checks without granting the App root access.
- Explain direct gateway connections before opening a port that may show a certificate warning or use unencrypted HTTP, in all nine gateway locales.
- Keep a running App alive through transient Compose health failures while closing new ingress until readiness is confirmed; policy and generation failures still stop immediately.
- Share monotonic lifecycle deadlines across supervisor startup, handoff and shutdown; derive gateway and executor work from generated operation and approved lifecycle budgets.
- Bound bridge interpreter detection and hello within the request allowance, and propagate remaining executor work time with reply reserve.
- Retain pending cleanup state when portal or application privilege cleanup cannot be confirmed, and distinguish accepted lifecycle requests from completed cleanup.
- Increase DSM session recovery to 15 seconds, internal delivery/reap reserve to five seconds where the outer budget permits, and schedule lateness tolerance to 60 seconds without recovery catch-up.

- Align SDK/App metadata at 0.17.5. Executor and lifecycle payloads change; existing executor approvals require one administrator reapproval after upgrading an App rebuilt with this SDK.

## 0.17.4 (2026-10-19)

- Add container `compose.startup_timeout_seconds` (default 120, integer 2–900) to the planner and generated bootstrap environment. The daemon waits the full declared readiness budget before starting the gateway, with a separate five-second handoff margin; native daemon, stop and uninstall limits stay unchanged.
- Report readiness timeout and the last allowlisted phase without upstream URLs, response bodies or credentials.

- Diagnose image-pull failures with bounded, credential-free image and registry checks so Apps can show actionable Repair guidance.
- Align Node, Python and Rust runtime SDK identifiers with release metadata at 0.17.4.

## 0.17.3 (2026-10-19)

- Generate Node and Python runtime SDK identifiers from release metadata, and reject stale generated constants or mixed language versions before the release gate. Node builds and tests regenerate the constants automatically.
- Align Rust package metadata at 0.17.3 so its compile-time SDK identifier matches the released git tag. Rust crate publication remains deferred.
- Keep the executor and lifecycle protocol version independent of SDK release versions.

## 0.17.2 (2026-10-19)

- Rename password labels and approval instructions to “User password” across all nine locales.

## 0.17.1 (2026-10-19)

- Remove environment-specific release notes and source comments from distributed content.
- Prepare npm releases from a clean package directory without local archive references.

## 0.17.0 (2026-10-19)

- Add AppShell `loading` so the application chrome is visible while its first reads run.

- Fix directory users being rejected by the executor when Core.User omits `expired`. Read native NSS identity, account expiry and uncached administrator membership for every request; verify name/UID in both directions and require a live AD domain controller. Unknown providers and lookup failures refuse.
- Batch up to eight independent JSON methods in one api.cgi request, with per-method authorization/results, one bridged App process, and a bounded executor verification scope for root operations. Add Context.batch and createClient().batch; preserve single calls and existing root concurrency.

- Align TypeScript, Node, Python and Rust SDK versions at 0.17.0. Executor payloads change; rebuild Apps to ship the corrected executor. Rust crate publication remains deferred.

## 0.16.0 (2026-10-19)

- Add `sharedfolder` (Go): the install-time Shared Folder's resolved path and the package account's measured access (none, read, write) against the access the App declared, as `ready` or `pending` (waiting for an administrator's grant); `Require` gives a daemon the path or a `PermissionError` that names what to grant, `Sync` applies a changed path (share moved, another folder chosen) to the App's own storage once, and `APIError` maps these to stable API error codes. Nothing runs as root.
- Add `SharedFolderSettings` (Vue), `createSharedFolderAccess` and `sharedFolderAccessFor` (TS): per-folder state, a notice only when a folder needs attention, the Control Panel steps and a button opening it, and a one-click grant that sets the package account in the administrator's own DSM session where the window provides `ctx.webApi`; only the backend's readback proves a grant. The one-click path has not been run on a NAS. Document the end-to-end flow in docs/shared-folder.md.
- Add Container Manager preflight and structured readiness errors before preparing Compose applications.
- Add `compose.storage_init`: initialize declared writable paths as the package UID while keeping the official image unchanged; the CLI packages the matching architecture initializer.
- Recheck gateway WebSocket admission and close revoked sessions; provide clear gateway denial pages and document trusted HTTPS ingress.
- Remove internal identifiers from source, documentation and published content; gates scan source and actual npm tarballs, with optional external denylist rules.
- Include the built Node adapter in the Go release source so the CLI can package Node Apps from a tagged SDK.
- Align the TypeScript, Node, Python and Rust SDK versions at 0.16.0. All six executor/lifecycle digests match 0.15.2 (Go 1.26.9); this release adds no administrator reapproval requirement for an unchanged policy.

繁中摘要：新增 Go `sharedfolder`：回報安裝時所選共用資料夾的實際路徑與套件帳號的實測權限（無／唯讀／讀寫），與 App 宣告需求比對成「就緒／待授權」；daemon 用 `Require` 取得路徑或得到說明要授權什麼的 `PermissionError`，`Sync` 在改選或搬移 volume 後只套用一次新路徑到 App 自己的儲存設定。全程不使用 root。新增 Vue `SharedFolderSettings` 與 TS `createSharedFolderAccess`／`sharedFolderAccessFor`：逐資料夾顯示狀態、僅在有問題時提示、控制台步驟與開啟按鈕；視窗提供 `ctx.webApi` 時，管理員可在自己的 DSM session 一鍵授權，並以後端實測結果為準（一鍵授權尚未在真機執行）。Container Manager 預檢會先回報可操作的拒絕原因；Compose 可宣告儲存初始化，保持官方 image 不變。gateway 加入 WebSocket 撤權處理與更清楚的拒絕頁面。四語言 SDK 同步 0.16.0；三架構 executor／lifecycle digest 均與 0.15.2 相同；policy 不變時不新增管理員重新核准要求。

## 0.15.2 (2026-10-18)

- Use UI tokens for SDK components and shorten built-in copy across nine locales (SDK-6).
- Accept UI `>=0.10.1 <0.13.0`, test against UI 0.12.0, and update jsdom to 29.1.1 for CSSStyleDeclaration iteration (SDK-7).
- Generate Go and TypeScript delegate DTOs from one schema; reject incompatible Go overrides and detect contract drift (SDK-5).
- Keep TypeScript, Node, Python and Rust SDK versions aligned at 0.15.2. All three executor and all three lifecycle digests match 0.15.1 (Go 1.26.9); this release adds no administrator reapproval requirement when upgrading from 0.15.1. Apps upgrading from 0.15.0 still require the one-time approval introduced in 0.15.1.

繁中摘要：元件改用 UI token，精簡九語系文字；UI peer 接受 0.12.x，並以 UI 0.12.0 測試。Go／TS delegate DTO 改由共用 schema 生成，加入契約漂移與不相容型別檢查。四語言 SDK 同步 0.15.2；Go 1.26.9 下三架構 executor／lifecycle digest 均與 0.15.1 相同，從 0.15.1 升級不新增重新核准要求；從 0.15.0 升級仍需完成 0.15.1 引入的一次管理員核准。

## 0.15.1 (2026-10-18)

- Include the package name in control.sh refusal logs and remove staged `.executor` / `.policy.json` copies after a refusal.
- Document ctl writeOnly privacy and resource/verb naming recommendations; effects remain explicitly declared.
- Keep TypeScript, Node, Python and Rust SDK versions aligned at 0.15.1. Executor task definitions change: Apps rebuilt with SDK 0.15.1 require one administrator reapproval after upgrade. The release record contains the three-architecture executor/lifecycle digests.

繁中摘要：control.sh 拒絕執行時，log 帶套件名並清除 runtime 的 `.executor`／`.policy.json`；補充 ctl writeOnly 隱私與 resource／verb 命名文件。四語言 SDK 同步 0.15.1。**task 定義改變：App 使用新 SDK 重建並升級後，管理員需重新核准一次。** 三架構 executor／lifecycle digest 與重現性結果記錄於 release metadata。

## 0.15.0 (2026-10-18)

- Add the shared Compose planner, no-publish fixed-IP ingress and package-account lifecycle/readiness contract. Upstream Compose bytes remain unchanged; DSM compatibility remains fixture-specific.
- Add the authenticated Syno Package Land API description v1 (`synopkgland-api.json`) and explicit command metadata for Go, Node, Python and Rust Apps, consumed by `synopkgland ctl`.
- Breaking: remove the legacy Compose packaging route and bridge publish mode. Migrate to schema 2 `dsm-package.yaml`, ordered `compose.files`, `compose.web` with container port/health and pinned `identity_gateway.sdk: 0.15.0`; remove `integration.compose`/`integration.identity_gateway`. `web.host_port` is accepted but ignored. Rebuild with CLI/templates 0.15.0 and test install/upgrade; historical `.sc` registrations need separately authorized cleanup. Subnet candidate changes require a clean installation; automatic network migration is unavailable.
- Keep TypeScript, Node, Python and Rust SDK versions aligned at 0.15.0. Executor/lifecycle compatibility is recorded after the full release gate.

繁中摘要：新增統一 Compose planner、不 publish port 的固定 IP ingress，以及四語言共用的「Syno Package Land API 描述」v1。**不相容變更**：移除舊 Compose 打包路線與 bridge publish 模式；遷移至 schema 2 `dsm-package.yaml` 的 `compose.files`、`compose.web`（container port／health）與 `identity_gateway.sdk: 0.15.0`，移除舊 `integration.compose`／`integration.identity_gateway`，以同版 CLI／templates 重建並驗證安裝與升級。`web.host_port` 僅解析相容、會忽略；歷史 `.sc` 不會自動清除，子網 candidate 變更僅供全新安裝。Shared Folder／private bind 等未支援範圍維持明確拒絕。

## 0.14.1

- 同步 0.14.1 發版；API 與 executor/lifecycle 程式不變。

## 0.14.0

- 配合 CLI 的 ui.launch 與模板新分頁預設同步發版；SDK API 與 executor/lifecycle 程式不變。

## 0.13.1 (2026-10-17)

- Accept UI `>=0.10.1 <0.12.0` and test the Vue SDK against UI 0.11.0, including its DataGrid flex columns, filler column and local paging behavior.
- Keep TypeScript, Node, Python and Rust SDK versions aligned at 0.13.1. Executor/lifecycle compatibility is verified by the full release gate.

繁中摘要：Vue SDK 的 UI peer 放寬為 `>=0.10.1 <0.12.0`，允許 App 升級 UI 0.11.0，並以新版 DataGrid 驗證既有檔案瀏覽流程。多語言版本同步至 0.13.1；executor／lifecycle digest 由完整發版 gate 核對。

## 0.13.0 (2026-10-17)

- Add `idgateway`, a package-local DSM identity gateway for existing web applications: embedded OpenID Connect, header and token modes, DSM-origin authorization, supervised application processes and HTTP/HTTPS listeners.
- Track signed-in DSM UIDs, revoke account sessions and run declared account-delete actions. Watch local account deletion through `/etc/passwd` without root; list domain accounts for explicit purge. Account status reports pending deletion retries with bounded backoff; completed deletions are logged.
- The Vue SDK is tested against UI 0.10.5; its peer range remains `^0.10.1`. UI choices use 18 px boxes, a 9 px label gap and 28 px vertical rows; horizontal RadioGroup spacing is 34 px.
- SDK language versions move together to 0.13.0. Executor/lifecycle digest compatibility is recorded in the release artifact after the full gate.

繁中摘要：新增每包自帶的 `idgateway`，讓既有 Web App 以 DSM 身分登入，支援內嵌 OIDC、header／token 模式、DSM-origin 授權、HTTP／HTTPS 與 App 行程監督。以 UID 記錄登入帳號、撤銷 session 並執行宣告的帳號刪除動作；無 root 監看本機 passwd 刪除，網域帳號由管理員明確 purge。狀態可查待重試刪除與退避時間，完成後留紀錄。多語言版本同步至 0.13.0，Vue 以 UI 0.10.5 測試（peer 維持 ^0.10.1），選項框 18px、文字間距 9px、直向列距 28px、橫向 RadioGroup 間距 34px。

## 0.12.2 (2026-10-16)

- `Context.launchParams` and `Context.onLaunch(fn)` type the launch parameters the CLI's DSM window forwards: the App's string values from a desktop URL's `launchParam` or `SYNO.SDS.AppLaunch`, for the launch that opened the window and for each later launch of the open window. Both are optional; older CLIs and `createStandaloneContext` leave them out.
- `launchRoute(params)` reads the `route` convention, an App path such as `/a/notes/42` (one leading `/`, no backslash or control character, at most 2048 characters). `followLaunchRoute(ctx, navigate)` navigates to the opening launch's route and to each later one's, so a DSM link and a portal `#` link reach the same router. `dsmLaunchURL(origin, packageId, params)` builds the desktop link with the double encoding DSM decodes.
- The Vue SDK is tested against UI 0.10.3; its peer range stays `^0.10.1`.
- Executor and lifecycle digests are unchanged from 0.12.1 for all three architectures.

繁中摘要：`Context` 新增選用的 `launchParams` 與 `onLaunch(fn)`，對應 CLI DSM 視窗轉來的啟動參數（桌面 URL `launchParam` 或 `SYNO.SDS.AppLaunch`）。`launchRoute` 讀取 `route` 慣例（以單一 `/` 開頭、無反斜線與控制字元、最多 2048 字元），`followLaunchRoute` 讓 DSM 連結與 portal `#` 連結導向同一個 router，`dsmLaunchURL` 依 DSM 解碼方式產生桌面連結。Vue SDK 以 UI 0.10.3 測試，peer 範圍維持 `^0.10.1`；三架構 executor／lifecycle digest 與 0.12.1 相同。

## 0.12.1 (2026-10-16)

- Profiles explicitly opt into raw WebAPI with `raw_max_bytes` (up to 64 MiB). `response_type:"raw"` streams a bounded CGI response as the consenting user's runner, strips headers, refuses redirects, and returns content type, size and SHA-256. Up to 32 KiB stays inline as base64; larger bodies use App-private staging. Over-limit responses fail without truncated content.
- Go `JobContext.WebAPI().CallRaw` verifies and consumes both transports, deleting staged output. The MailPlus v10 adapter captures original MIME through a fixed inherited body FD, separately from the runner JSON control reply. Caller-supplied outfile is refused. Bridge Apps use the same raw wire result through `webapi.call`. Profile changes require administrator approval and fresh consent; existing JSON profiles preserve their digest and behavior. Approval details show the raw byte limit.
- Executor digests change on all three architectures; lifecycle digests stay unchanged. CLI 0.12.1 is required for raw profiles and released executor digests. UI compatibility stays on the 0.12 line.

繁中摘要：具名 profile 以 raw_max_bytes 明確啟用原始回應；小內容使用 base64，大內容使用 App 私有 staging，保留 content-type、大小與 SHA-256。限制 CGI headers、拒絕 redirect，超限不回截斷內容。Go CallRaw 驗證後立即刪除 staging；既有 JSON profile digest 不變，啟用／變更 raw 上限須重新核准及授權。三架構 executor digest 更新，lifecycle 不變；保留 0.12 的 UI 相容性。

## 0.12.0 (2026-10-16)

- The Vue SDK requires UI `^0.10.1` and is tested against UI 0.10.1.
- `AuthorizationGate`, `AuthorizationSettings`, `PortalSettings` and the executor notice dialog size to their content between the UI Dialog minimum and maximum widths. `NasPicker` keeps its 800px width.
- `AppShell` notices and the executor notice leave their spacing to `PageContent`, which stacks its children at the UI section gap.
- Executor and lifecycle digests are unchanged from 0.11.0 for all three architectures.

繁中摘要：Vue SDK 的 UI peer 改為 `^0.10.1`，並以 0.10.1 測試。授權、入口設定與 executor 通知對話框改依內容決定寬度（介於 UI Dialog 最小與最大寬度之間），NasPicker 維持 800px。AppShell 通知與 executor 通知不再自帶外距，改由 PageContent 的 section gap 排列。三架構 executor／lifecycle digest 與 0.11.0 相同。

## 0.11.0 (2026-10-16)

- Executor `webapi.call` runs exact, named policy profiles as a consenting user's runner, with job-bound or until-revoked grants. Profiles carry purpose text and API/method/version lists in the existing policy digest and administrator approval. Each call checks the profile pin, current account/UID, AppPriv and original client address; revoke and the integration disable switch fence admission and drain active calls.
- Refuse reserved runner/session/routing params. Bound JSON params to 32 KiB, replies to 48 KiB and execution/revalidation to 10 seconds. Audit selectors and results without recording payloads. Return full DSM envelopes; `WEBAPI_UNCERTAIN` is nonretryable and requires outcome reconciliation.
- Go adds `delegate.CreateWebAPIGrant` and `JobContext.WebAPI().Call`. The protocol and generated TypeScript interface include profile grants and `webapi.call`. Node/TypeScript, Python and Rust Apps use the bridge's `webapi.grant/grants/revoke/call` services with capability `webapi:true`. The approval panel shows supplied profile purposes and exact API versions.
- DSM 7.3.2 verified Calendar own-event CRUD and cross-user denial through a real executor socket from the package account with no session, plus grant ownership and revocation. Runner probes also verified MailPlus reads and Drive metadata; Office streaming exports are excluded from this JSON operation. Other package APIs require their own compatibility probe.
- All three executor digests change; lifecycle digests are unchanged. Existing policies retain approval through the INFO anchor. Adding/changing profiles changes policy and requires administrator approval and user profile consent. CLI 0.11.0 adds manifest profiles and the digest table; downstream apps upgrade backend/frontend together.

繁中摘要：新增以使用者授權身分在背景呼叫 DSM JSON WebAPI 的具名 profile；用途、API／method／version 清單納入管理員核准與 digest，每次重驗帳號、AppPriv、原始 IP 與授權。支援限時或撤銷前有效、撤銷及全域整合停用；拒絕 runner／session／routing 保留參數，限制參數／回覆大小與逾時並記錄稽核。不自動重試，結果不確定回 WEBAPI_UNCERTAIN。Go 與多語言 bridge 介面、協定／文件同步。已驗證套件帳號無 session 背景執行 Calendar 與跨使用者拒絕；Office 串流匯出不在首版 JSON 範圍。三架構 executor digest 更新，lifecycle 不變；新增／修改 profile 須重核准，搭配 CLI 0.11.0。

## 0.10.12 (2026-10-15)

- `PageInfo` places a page's notes behind an information button beside the `AppShell` title. It supports `inline`, an accessible `label`, custom slot content and localized note counts. `PageInfoTarget` is available for custom shells and fixtures.
- `PortalSettings` confirms before removing the entry serving the current Portal page, then shows how to reopen the App from the DSM desktop and enable the entry again.
- The Vue SDK requires UI `^0.9.10` and is tested against UI 0.9.10, including InfoTip alignment, the info icon and App window collision boundaries.
- Gate scripts install locked dependencies before an unpublished UI tarball and preserve a caller's `VITEST_MAX_WORKERS` setting.
- Executor and lifecycle digests are unchanged from 0.10.11 for all three architectures.

繁中摘要：PageInfo 在標題旁提供附註入口，支援 inline、label、自訂 slot 與多語系；提供 PageInfoTarget。從入口頁移除自己的入口前先確認，移除後指引從 DSM 桌面重新開啟與啟用。UI peer 與測試版本更新至 0.9.10，修正 gate 安裝順序與 worker 設定；三架構 executor／lifecycle digest 不變。

## 0.10.11 (2026-10-15)

- `AppShell` hides its duplicate brand and default account controls while DSM's Application Portal banner is visible. The fallback shell follows banner visibility through the shell lifecycle; custom account slots and supported web-layout footers retain their behavior.
- Bridge App runtimes expose the fixed `portal.register` and `portal.unregister` routes for executor-managed entries. Entry registration rollback uses its own bounded deadline so cleanup can finish after the registration request expires.
- Executor digests change for all three architectures. An unchanged policy and a matching root-owned INFO anchor preserve an existing approval; policy or capability changes require administrator approval.

繁中摘要：DSM Application Portal banner 顯示時，AppShell 隱藏重複的品牌與預設帳號區；保留自訂帳號 slot 與 web layout footer 的契約。bridge App 提供固定的入口註冊／移除路由，註冊失敗後以獨立期限完成 rollback。三架構 executor digest 更新；policy 不變且符合 root-owned INFO anchor 時沿用核准。

## 0.10.10 (2026-10-15)

- Executor and standalone identity session validation use DSM's native `authenticate.cgi`, with the browser's original client address, cookie and SynoToken. The executor requires all three carriers; session checks do not replay the browser cookie through a loopback HTTP request.
- Portal windows without a JavaScript SynoToken obtain it through one shared same-origin `GET webman/login.cgi?enable_syno_token=yes` request. The helper has a five-second deadline, rejects redirects and invalid responses, keeps the token in memory and reads updated desktop tokens. API and executor validation remain enforced. The CLI integrates the helper before backend and DSM WebAPI calls.
- `ExecutorApproval`, `ExecutorNotice` and `ExecutorSettings` accept `purpose` to explain the app's use of system privileges. Approval uses a single consent card: an administrator sees the reason, password field and Approve button on one row, with details in a collapsed “About this approval” section. Ordinary users see instructions to ask an administrator. Password errors appear at the field and retain the entered value for retry. Approval details explain declared tasks and removal through uninstall. `AppShell`'s built-in notice uses the default purpose; custom purposes require an explicitly rendered notice or approval component.
- `BackgroundSaveSettings` shows one save-folder row per destination key. For install-selected scopes, an administrator confirms the scope and grants the same root as their destination in one submission; ordinary users pick their own folder inside the approved scope. The settings component exposes destination selection and revocation. Applications manage save history, cancellation and app-wide disable operations through the existing headless API. `BackgroundSavePanel` offers an opt-in sample producer with `sampleSave`; `BackgroundSaveSettings` exposes its default slot and removes the `operations` slot.
- Entry refusals give concrete instructions in nine locales: `app_privilege_denied` directs an administrator to Control Panel > Application Privileges > Edit for the app; `admin_required` asks for an administrator account. Other refusal codes retain their own messages.
- i18n catalogs remove `hintPassword`, `statusNeeds`, `executorNeeds`, `scopeNeeds`, `consentOnce` and `statusScope`. Save `approveHelp` describes the folder field. Unused save-history and disable-control keys are removed from the bundled catalogs; consumers with custom catalogs must use the current component keys.
- The Vue SDK is tested against UI 0.9.9; its UI peer range is `^0.9.5`. Executor digests are pinned for all three architectures. An unchanged policy and a matching root-owned INFO anchor preserve an existing approval; policy or capability changes require administrator approval.

繁中摘要：executor 與獨立登入以 DSM 原生 authenticate.cgi 驗證並保留瀏覽器 IP；portal 缺少 SynoToken 時，前端先以同源請求取得並暫存於記憶體，維持 API／executor 驗證。核准畫面以一次性 consent 卡片說明用途，細節收合；`ExecutorApproval`、`ExecutorNotice`、`ExecutorSettings` 提供 `purpose`，密碼錯誤在欄位下顯示並保留輸入供重試。背景存檔每個 key 使用一列存放資料夾，管理員一次完成範圍核准與自己的目的地授權；工作紀錄、取消與全 App 停用由 App 經 headless API 管理。`operations` slot 與上述舊 i18n key 移除。入口拒絕提供具體處理步驟，UI 測試版本為 0.9.9。

## 0.10.9 (2026-10-15)

With no `ExecutorSetup` provided, `ExecutorApproval` shows the App's pages
alone, with or without `preload` (Reclaim's P2 tests). The executor
and lifecycle digests equal 0.10.8. An executor upgrade keeps the
existing approval when the policy is unchanged and the new executor matches
its root-owned INFO anchor. A policy or capability change requires an
administrator's approval again.

ts/README.md adds: when the status is not ready, `useExecutorPreload()` turns
`false` before the pages unmount, so `false` does not mean they show; open a
teleported dialog from `watchPostEffect` (or after the next render).

繁中摘要：沒有 ExecutorSetup 時，只顯示 App 頁面，不保留「載入中」文字。executor 與 lifecycle
digest 與 0.10.8 相同；policy 不變且新 executor 符合 root-owned INFO anchor 時，升級沿用原核准；
policy／能力改變才需管理員重新核准。README 補充：status 不是 ready 時，`useExecutorPreload()` 會在頁面卸載前就變
false，要開 teleport 對話框請用 `watchPostEffect`。

## 0.10.8 (2026-10-15)

The executor reports its own scheduler readback for the first open.
Its digests differ from 0.10.7; the lifecycle digests match 0.10.7. An
executor upgrade keeps the existing approval when the policy is unchanged
and the new executor matches its root-owned INFO anchor. A policy or
capability change requires an administrator's approval again. The Vue entry is tested
against UI 0.9.8; its peer range stays `^0.9.5`.

Incompatible: none in the API. `status` gains the field `tasks`; every
reader in the SDK and the CLI parses `status` leniently, and Go
`delegate.ExecutorRoutes` passes it on as raw JSON. Mixed versions open as
they did before (measured in the test harness: 11.4 s on a loaded NAS, three
scheduler API calls): CLI 0.10.8 ignores `tasks` from a 0.10.8 executor, and
a DSM window from a newer CLI does its full readback for a 0.10.7 executor,
which answers no `tasks`. Only a 0.10.8 executor with a CLI that reads `tasks`
skips the window's scheduler readback. `preload` is opt-in: without it,
`ExecutorApproval` renders as in 0.10.7.

繁中摘要：executor digest 改變（lifecycle digest 不變）；policy 不變且新 executor 符合 root-owned
INFO anchor 時，升級沿用原核准；policy／能力改變才需管理員重新核准。`status` 新增 `tasks` 欄位，SDK 與 CLI 都以寬鬆方式解析：舊 CLI＋新 executor、
新 CLI＋舊 executor 都和改前一樣（完整核對）。`preload` 是 opt-in，不加則行為不變。

Additions:

- `ExecutorApproval` takes `preload`: the App's pages mount, hidden and inert,
  while the first executor status is read, so their reads run alongside it.
  A ready status shows them with what they loaded; any other discards them.
  Without `preload` nothing changes. `useExecutorPreload()` says whether the
  pages are being preloaded; `AuthorizationGate` opens its dialog only after.
  繁中：`ExecutorApproval` 新增 `preload`：核對期間先隱藏掛載 App 頁面並預讀資料，
  通過才顯示，失敗就丟棄。

Behavior changes:

- The executor reads its approval tasks back every 10 minutes while it runs
  (every minute after a failure), not only at start, and `status` reports the
  verdict as `tasks: {state, checked_at}` (`checking`, `ready`, `stale`,
  `failed`). A DSM window from a CLI that reads it shows an administrator the
  App without its own scheduler readback (spec/scheduler/v1). The existing
  approval covers an INFO-anchored executor upgrade under the unchanged policy.
  繁中：executor 每 10 分鐘重新核對排程任務，`status` 回報 `tasks`；policy 不變且
  新 executor 符合 root-owned INFO anchor 時，升級沿用原核准。
- The protocol spec says what CLI 0.10.8's DSM window does with a refusal
  that sent nothing: it shows `APP_STOPPED` at once and repeats `APP_STARTING`
  and `EXECUTOR_STARTING` for 4 s. No SDK code changed: the SDK's panels and
  Gate already show a stopped or starting package and check again on their own.
  繁中：協定規格更新：瀏覽器端立即顯示 `APP_STOPPED`，啟動中的碼只短暫重試。

## 0.10.7 (2026-10-15)

Fixes from the nas.example runs of Reclaim 1562 and Download Hub 0031.
The executor source did not change, so the executor and lifecycle
digests stay as in 0.10.6. `delegate` changed, but it runs in the package
account (the App's backend and background worker), not in the executor or a
root program; an App rebuilt on 0.10.7 is approved again only when its
executor or its policy (which names each root program's digest) changes, as
in 0.10.6. The Vue entry is tested against UI 0.9.8; its peer range stays
`^0.9.5`.

Incompatible: none in the API. Behavior that an App's own tests may see:
`ExecutorApproval` and `ExecutorSettings` show the lifecycle text instead of
the approval form while the package is stopped or starting; `BackgroundPanel`,
`FilesPage` and `SaveOperations` show it instead of an error with a refresh
button; an action a stopped or starting package refuses reads "This app is
stopped. Start it in Package Center, then try again." An App that turns a
lifecycle code into text on its own error path should use
`lifecycleRefusal(error, locale)` (or `lifecycleCopy(l, locale, {for:
'action'})`) for an action and `lifecycleCopy` for a page that polls.
`PortalSettings` starts without placeholder rows only in a window whose
`ctx.portal` has `lastStatus()`, which CLI 0.10.7 generates.

繁中摘要：executor 原始碼未改，executor 與 lifecycle digest 與 0.10.6 相同；`delegate`
有改，但它只在套件帳號（App 後端、background worker）執行，不在 executor 或 root 程式內，
所以只有 executor 或 policy（含 root 程式 digest）改變的 App 才要重新核准。套件停止或啟動中時，
`ExecutorApproval`／`ExecutorSettings` 不再顯示核准表單，改顯示「已停止／啟動中」並自行重試；
`BackgroundPanel`、`FilesPage`、`SaveOperations` 的載入也一樣。動作被拒時用
`lifecycleRefusal` 或 `lifecycleCopy(..., {for: 'action'})` 的「請啟動後再試一次」文案。
`PortalSettings` 需要 CLI 0.10.7 產生的視窗（`ctx.portal.lastStatus()`）才不畫佔位列。

Additions:

- `lifecycleCopy(lifecycle, locale, {for: 'action'})` words an action that a
  stopped or starting package refused, which nothing sends again: "This app
  is stopped. Start it in Package Center, then try again." and "This app is
  starting. Wait a moment, then try again." (9 locales; `LifecycleCopyOptions`).
  The default (`for: 'page'`) keeps "this page updates by itself", for a view
  that polls again; ts/README.md says when to use which (a download
  refused while stopped stayed in the dialog under the page text).
- `lifecycleRefusal(error, locale)`: the action text for a refusal that names
  a stopped or starting package, else `undefined`. `saveError`,
  `nasErrorCopy` and `backgroundErrorCopy` take an optional last `locale`;
  with it, such a refusal reads as that action text instead of the generic
  error. The SDK's own panels (`DelegatePanel`, `BackgroundPanel`,
  `BackgroundSaveSettings`, `SaveOperations`, `NasPicker`, `FilesPage`,
  `FileBrowser`) pass it.
- `LIFECYCLE_STARTING_RETRY_MAX_MS` and `lifecycleRetryDelay(attempt,
  lifecycle)`; see below.
- `PortalAccess.lastStatus()` (optional): the newest status the access read.
  `createPortalAccess` reads the status once when it is created, and a
  `status()` asked for while a read runs shares it.

Behavior changes:

- `delegate.Client` with a `Mailbox` (so `delegate.Local` and the bridge
  runtime's client) refuses with `APP_STOPPED` before it dials when the
  mailbox asks the package to stop. While a package stops, its executor can
  hold the socket without answering, and a call waited out its timeout:
  Download Hub showed its stop text 28 s after the stop.
- `ExecutorApproval` and `ExecutorSettings` show "This app is stopped" or
  "This app is starting" for a status whose code or reason names
  `APP_STOPPED`, `APP_STARTING`, `EXECUTOR_STARTING` or `executor_starting`,
  with no password form, and check again on their own until the executor
  answers. They showed the approval form with "APP_STOPPED: the executor
  status request failed." and never checked again. A status read
  that ends in the window's `executor_starting` now says the package is
  starting instead of "still running its start step"; an approval that ends
  there still explains it in its alert.
- A panel that shows a stopped or starting package checks a starting one at
  most 4 s apart (`lifecycleRetryDelay(attempt, 'starting')`,
  `LIFECYCLE_STARTING_RETRY_MAX_MS`), and starts its checks over when
  stopped turns to starting. A package stopped for a minute, whose start step
  takes 15.5 s, shows again within 20 s of its start, wherever the start falls
  between two checks; the checks had stayed 15 s apart (up to 28 s).
  `AuthorizationGate`, `ExecutorNotice`, `ExecutorApproval`,
  `ExecutorSettings`, `DelegatePanel` and `BackgroundSaveSettings` check this
  way. A stopped package is still checked after 2, 4, 8 and then every 15 s.
- `BackgroundPanel`, `FilesPage` and `SaveOperations` say "This app is
  stopped" or "This app is starting" when a stopped or starting package
  refuses their load, and load again the same way until it answers; they
  showed the refusal as an error with a refresh button. An action such a
  package refuses still reads as the action text.
- `PortalSettings` starts as the access's `lastStatus()` and reads the
  status again; with none it keeps the placeholder rows. Reclaim's settings
  page moved 100 px when the three placeholder rows became the Control Panel
  button DSM leaves an administrator whose App it does not list. On
  the SDK fixture of that page the content under the section now moves 0 px.

## 0.10.6 (2026-10-15)

Fixes from Reclaim's NAS e2e run and the settings-page CLS checks.
The executor source did not change, so the executor and lifecycle
digests stay as in 0.10.5. An App rebuilt on 0.10.6 is approved again only
when its executor or its policy (which names each root program's digest)
changes; an App whose root programs do not embed this SDK keeps its
approval. The Vue entry is tested against UI 0.9.8; its peer range stays
`^0.9.5`.

Incompatible: none in the API. Behavior that an App's own tests may see:
`credential_not_ready` (a new code) where `session_required` was, for a DSM
session without a SynoToken; `executor.status` and `delegate.status` refuse
with `APP_STOPPED` or `APP_STARTING` while the package is stopped or
starting; `delegate.Local` reads the lifecycle mailbox by default; every SDK
settings section loads with `[data-placeholder-row]` rows, not
`[data-ui-skeleton-line]`.

Correction to 0.10.4 and 0.10.5: those notes said a root program built with
this SDK (naming Reclaim's) gets a new digest and is approved again after the
upgrade. Approval pins the executor digest and the policy digest; the policy
names each root program's digest, and the executor checks a root program's
bytes against it before every run. So an App is approved again exactly when
its executor (outside the INFO anchor) or a root program's bytes change, and
a changed root program can never run under the old approval. Reclaim's root
program does not use `syno-pkg-land-app` (its package-account `app` binary
does), so its bytes, and the policy, were the same in 1560 and 1561, and
Reclaim kept its approval.

繁中摘要：更正 0.10.4、0.10.5 的說明：核准綁 executor digest 與 policy digest，policy
內含每個 root 程式的 digest，executor 每次執行 root 程式前都比對；所以只有 executor（INFO
anchor 以外）或 root 程式位元組改變才要重新核准，換掉的 root 程式不能沿用舊核准執行。
Reclaim 的 root 程式不含 `syno-pkg-land-app`（只有套件帳號的 `app` 用），1560／1561
位元組與 policy 相同，因此不需重新核准。`ExecutorSettings` 首次載入改顯示最終的狀態列，不再是三條
skeleton line（設定頁 CLS）；`DelegatePanel`、`BackgroundPanel` 也一樣，SDK 所有設定區塊首次載入都畫最終列（`[data-placeholder-row]`）。`DelegatePanel` 收到 `APP_STOPPED`／`APP_STARTING`／
`EXECUTOR_STARTING` 時顯示「App 已停止／啟動中」並自行重試，不再顯示錯誤。`@synopackageland/sdk` 匯出
`appLifecycle`、`lifecycleCopy`（9 語系）與重試間隔，App 自己的輪詢錯誤可交給 SDK 判斷與顯示。Go 的 `delegate.Local` 預設讀套件 lifecycle mailbox，bridge runtime
的 executor client 也都讀，App 不必自己設 `Mailbox`；直接建 `&delegate.Client{}` 的仍不讀。套件停止時 `executor.status` 改回 `APP_STOPPED`、剛啟動 10 秒內回
`APP_STARTING`（與 `root.*` 相同），DSM 視窗與 SDK 面板因此顯示「已停止／啟動中」並
自行重試，不再顯示核准表單。有 DSM session cookie 卻沒有 SynoToken 的請求（從 profile
還原的 session、Application Portal 頁面）改回新的 `credential_not_ready`（9 種語系文案），
不再是 `session_required`；AuthorizationGate 收到時顯示「請以密碼重新登入」，不重試、
不說「通常是暫時的」。App 自己包裝 `authorization.status` 時，要把此碼轉成 reason
`credential_not_ready`（例如 Reclaim 目前歸為 `service_unavailable`）。「請以密碼重新登入」文案改為同時適用
portal 頁：「無法取得 DSM 的驗證資訊。請以密碼重新登入 DSM，再從 DSM 桌面開啟 {package}。」

Behavior changes:

- `executor.status` (`delegate.ExecutorRoutes`, and the bridge runtime's
  route) refuses with `APP_STOPPED` while the lifecycle mailbox says the
  package is stopped, and with `APP_STARTING` in the 10 seconds after a
  start, as the `root.*` services do. It answered a paused status
  (`executor_not_listening`), which the CLI's root window read as
  `executor_status_mismatch` and answered with the approval form, without
  checking again once the package ran. A paused executor whose
  start is older still answers `paused`.
- `api.DSMSession` refuses a request whose single DSM session cookie came
  without a SynoToken with the new `credential_not_ready` (`api.CredentialNotReady`)
  instead of `session_required`. Every service that acts with the request's
  DSM session (`root.*`, `files.*`, `delegate.*`, File Station) answers it.
  It is a `service` code of `spec/bridge/v1/errors.json` with text in every
  UI locale, which an App may pass on. A malformed token, or no cookie,
  stays `session_required`. On an Application Portal page and in a DSM
  session restored without a password the page has no SynoToken, and Apps
  said "this is usually temporary". An App whose own
  `authorization.status` reports the executor's answer should map this code
  to reason `credential_not_ready`.
- `AuthorizationGate` words a check refused with `credential_not_ready` as
  the credential case (`authorization.credential.*`: sign in to DSM again
  with a password), without the retry note, and does not retry it in the
  background, as an expired session.
- `ExecutorSettings` shows, while its first status loads, the status row it
  will show (`[data-placeholder-row]`) instead of the section's three
  skeleton lines, as `PortalSettings` and `BackgroundSaveSettings` do since
  0.10.5. The three lines gave way to one row and moved Reclaim's settings
  below them (CLS: 136px with `PortalSettings`' rows).
- `DelegatePanel` and `BackgroundPanel` no longer pass `loading` to
  `SettingsSection` either: while their first answer loads, `DelegatePanel`
  shows its form (fields off) and its two lists as waiting rows, and
  `BackgroundPanel` its status lines as waiting rows and its two buttons off
  (`[data-placeholder-row]`), not three skeleton lines. No SDK section draws
  the section skeleton now; `AuthorizationSettings` already showed its
  status row ("Checking"). An App test that waited for
  `[data-ui-skeleton-line]` in these panels should wait for
  `[data-placeholder-row]`.
- `DelegatePanel` reads a refusal with `APP_STOPPED`, `APP_STARTING` or
  `EXECUTOR_STARTING` (which `delegate.status` answers since 0.10.5) as a
  stopped or starting package: it says so (`appStopped`, `appStarting`)
  instead of showing an error, and checks again on its own after 2 s,
  doubling to at most 15 s, as `ExecutorNotice`, `AuthorizationGate` and
  `BackgroundSaveSettings` do.
- The headless entry exports `appLifecycle(error)`, which reads a refusal
  or status naming a stopped or starting package, and `lifecycleCopy(lifecycle,
  locale)`, the panels' text for it (9 locales), with `lifecycleRetryDelay`
  and `LIFECYCLE_RETRY_MAX_MS`: an App's own polling hands these codes to the
  SDK instead of keeping a code table and text of its own.
- `delegate.Local(packageID)` reads the package's lifecycle mailbox
  (`/var/packages/<id>/var/executor`) by default, as `LocalRoot` did, and the
  bridge runtime's executor clients read `<data dir>/executor`: a stopped or
  starting package answers `APP_STOPPED` or `APP_STARTING` on every executor
  call (such as `delegate.status` and a Go App's own `delegate.Service`),
  where an App that did not set `Mailbox` got `EXECUTOR_UNAVAILABLE`.
A call in the 10 s after a start now waits for the executor to
  listen (`StartGrace`). A client built as `&delegate.Client{Socket: …}`
  still reads no mailbox.
- `authorization.credential.body` (9 locales) no longer says the DSM session
  was restored: it reads "DSM's sign-in information could not be obtained.
  Sign in to DSM again with your password, then open {package} from the DSM
  desktop.", which also fits an Application Portal page.

## 0.10.5 (2026-10-14)

Fixes from the 0.10.4 acceptance run. The executor source did not
change, so the executor and lifecycle digests equal 0.10.4: an App rebuilt on
0.10.5 keeps its approval unless its own root programs change. (Corrected
after release: Reclaim's root program does not use `syno-pkg-land-app`, so
its digest did not change and Reclaim 1561 kept its approval; see
0.10.6.) The
Vue entry is tested against UI 0.9.7; its peer range stays `^0.9.5`.

Incompatible: none in the API. Behavior that an App's own tests may see:
`delegate.status` refuses with `APP_STOPPED`, `APP_STARTING` or
`EXECUTOR_STARTING` while the package is stopped or starting instead of
answering `blocked`; the saves list is "Save history" (「存檔紀錄」, was
「我的存檔」) and pages five saves instead of ten; settings sections show
their final rows while loading, marked `[data-placeholder-row]`, instead of
`[data-ui-skeleton-line]` skeletons; `AuthorizationGate` words a refused
check (HTTP 401 or 403) as denied, not as temporary. A DSM window whose
`ctx.call` repeats these codes for 30 s (CLI 0.10.4) delays the panels'
own "starting" state; CLI 0.10.5 answers the status reads at once.

繁中摘要：executor 原始碼未變，executor／lifecycle digest 與 0.10.4 相同，App 用 0.10.5
重建不需重新核准；只有 App 自己的 root 程式位元組改變時才要重新核准（發版後更正：Reclaim
的 root 程式不含本 SDK，1561 不需重新核准，見 Unreleased）。App 自己的測試可能受影響：`delegate.status` 改回拒絕碼、「存檔紀錄」每頁
5 筆、載入佔位改 `[data-placeholder-row]`、Gate 403 文案。套件停止或啟動中時，ExecutorNotice、BackgroundSaveSettings、
AuthorizationGate 不再顯示「需要核准」，改顯示「App 已停止／啟動中」並自行重試
（2 s 起倍增，上限 15 s）；AuthorizationGate 依原因顯示文案（403、設定錯誤不再說
「通常是暫時的」）；設定頁區塊載入時先顯示最終的列、清單高度與頁尾（CLS）；核准表單
沿用視窗已讀到的狀態，不再讀第二次；「我的存檔」改名「存檔紀錄」並說明檔案之後可能
已被移動或刪除，每頁 5 筆；開啟按鈕在 File Station 中選取該檔案；ExecutorSettings
改用 SettingsRow；AppShell 的 notices 沒有實際內容時不佔位。

Behavior changes:

- `delegate.status` (Go `delegate.Service`) refuses with `APP_STOPPED`,
  `APP_STARTING` or `EXECUTOR_STARTING` while the package is stopped or
  starting, as `delegate.destination` does, instead of answering a blocked
  status that the browser read as "needs approval".
- `ExecutorNotice`, `BackgroundSaveSettings` and `AuthorizationGate` say the
  app is stopped or starting (new `delegate.appStopped`/`appStarting` and
  `authorization.stopped`/`starting`, 9 locales) and check again on their
  own after 2 s, doubling to at most 15 s, until the package answers. An
  administrator no longer sees the approval notice for a status that cannot
  be read.
- `AuthorizationGate` names why a check failed: a refused check (HTTP 401 or
  403, `admin_required`, `APP_DENIED`, …) and a misconfigured one no longer
  say "this is usually temporary" (`authorization.denied`/`config`, 9
  locales), and only a temporary failure adds "You can try again".
- `BackgroundSaveSettings` shows, while its first status loads, the scope and
  folder rows, the saves list's height and the administrator's footer; it
  reads the saves list together with the status. The saves list keeps a
  page's height whatever it holds and pages five saves instead of ten; the
  pager's room follows the count this tab last showed. `PortalSettings` shows
  its link, alias and actions rows in place of a three-line skeleton. In
  Chromium the content below moved 3 times (527px in all) and now moves 2px,
  or 36px for the pager on a tab's first open with more than five saves.
- `ExecutorApproval` passes the status it read to `ExecutorSettings`, whose
  first load no longer reads it again.
- The saves list is "Save history" (`save.operations`, new
  `save.operationsHelp`, 9 locales): it records how each save ended, and a
  file moved or deleted since keeps its "Saved" row.
- The saves list's File Station button selects the saved file
  (`openFileInFileStation`) instead of only opening its folder.
- `ExecutorSettings` lays its status, details and scope out in `SettingsRow`,
  as `AuthorizationSettings` and the other settings sections, so they stack
  alike at a narrow width.
- `AppShell` hides its notices block while the notices render nothing, such
  as a notice component whose own condition is false; it left a 16px gap
  under the page header.

## 0.10.4 (2026-10-14)

Retryable codes for a stopped or starting package, the bridge passing the
executor client's codes on, and fixes from the 0.10.3 acceptance run.
The executor source did not change, so the executor and lifecycle digests
equal 0.10.3: an App rebuilt on 0.10.4 keeps its approval unless its own
root programs change. (Corrected after release: a root program changes
only when its own bytes change; see Unreleased.) The Vue entry is tested against UI 0.9.6; its peer range stays
`^0.9.5`, since it uses nothing new in 0.9.6.

Incompatible: none in the API. Behavior that an App's own tests may see:
`BackgroundSavePanel` no longer renders a saves list of its own (the list is
in `BackgroundSaveSettings`, and the sample save moved to its `operations`
slot); a bridge App's `EXECUTOR_UNAVAILABLE`, `APP_STOPPED` and the other
client codes reach the browser with their code instead of `internal`.

繁中摘要：新增可重試碼 `APP_STOPPED`／`APP_STARTING`；bridge 轉送 executor client
碼；0.10.3 驗收修正（「我的存檔」清單、停用前確認、核准中按鈕、設定頁佔位、zh-CN
注销、非 admin 不顯示待核准）。executor 原始碼未變，executor／lifecycle digest 與
0.10.3 相同，App 用 0.10.4 重建不需重新核准；只有 App 自己的 root 程式位元組改變時才
要重新核准（發版後更正，見 Unreleased）。測試用 UI 0.9.6，
peer 仍為 `^0.9.5`。

Behavior changes:

- New retryable client codes `APP_STOPPED` (the package is stopped) and
  `APP_STARTING` (the package was just started and its executor does not
  listen yet). Neither sends anything to the executor.
- A bridge App (Rust, Python, Node) may pass on the executor client's codes
  (`EXECUTOR_UNAVAILABLE`, `APP_STOPPED`, …) as it passes on a refusal; the
  runtime used to report them as `internal`, so the browser showed an
  unknown error while the package was stopped or starting.
- The root client (`delegate.LocalRoot`, the bridge's `root.*` services)
  reads the package's lifecycle mailbox: a stopped package answers
  `APP_STOPPED`, and a call in the 10 seconds after a start waits for the
  executor to listen instead of failing (`delegate.Client.Mailbox`,
  `delegate.StartGrace`).
- `bridgeErrorCopy` translates `APP_STOPPED` and `APP_STARTING` in every UI
  locale (spec/bridge/v1/errors.json).
- `BackgroundSaveSettings` lists each user's own saves (queued, copying,
  failed, done) in a nested "My saves" section, so an App that lays out only
  the settings still shows them. `BackgroundSavePanel` no longer adds
  a list of its own; its sample save sits in the settings' new `operations`
  slot.
- `AppShell` passes `PageHeader`'s `meta` slot on as its own `meta` slot, and
  the Vue entry exports `PageActionsTarget`, so a page that uses
  `PageActions` can be mounted and tested without the shell.

Fixed:

- `ExecutorNotice` no longer tells a user who is not an administrator that
  the App waits for approval when the executor status cannot be read; it
  shows nothing.
- `BackgroundSaveSettings` asks before it turns background saves off, which
  revokes every folder and cancels pending saves (new save copy
  `disableConfirm`).
- `PortalSettings` keeps its place with a skeleton while its status loads,
  so the settings page no longer moves when it arrives.
- `BackgroundSaveSettings` shows the scope's change button at once, disabled
  until the scope is read, instead of adding it seconds later.
- The approval's confirm button (`ExecutorSettings`, `BackgroundSaveSettings`)
  shows its loading state while the approval runs.
- zh-CN background copy says 注销, as DSM does, instead of 退出登录; the
  glossary test refuses 退出登录, 帐号 and 帐户.

Docs:

- spec/protocol/v1 says what `EXECUTOR_UNAVAILABLE` means once `APP_STOPPED`
  and `APP_STARTING` are told apart: the package runs but its executor does
  not listen (not approved, awaiting approval after an upgrade, or failed).
  A browser client repeats `APP_STOPPED`, `APP_STARTING` and
  `EXECUTOR_STARTING` on its own and shows `EXECUTOR_UNAVAILABLE` as the
  approval state; the SDK's panels already do so.

## 0.10.3 (2026-10-14)

Approval: the executor changed, so its digest changes:
`scripts/executor-digests.sh 0.10.3` gives x86_64 `4ba70407…26ba`, aarch64
`ba80b389…b3d5` and armv7 `49474467…a299` (0.10.2: `bb7aebb1…3fae`,
`2fd8365a…bb89`, `6f757614…3979`). The lifecycle digests are those of
0.10.2. An App whose policy digest does not change puts the new executor
in place by itself when it upgrades and needs no approval (CLI 0.7.1 and
later); an App that declares the new start step (`root.start`, CLI 0.10.3)
changes its policy and waits for an administrator, as does a first install.

Behavior changes:

- The executor digest of every App changes (Approval, above).
- While a start step runs, the executor refuses every request but `status`
  with the new retryable code `EXECUTOR_STARTING`; `status` answers
  `ready: false` with `state: "starting"`. It is retryable, as
  `EXECUTOR_PAUSED` is: an App that calls the executor itself retries it.
  Without a start step the executor never answers it.
- The executor listens as soon as the package pins match; the approval
  tasks are read back after it listens.
- The Go client waits 40 seconds by default instead of 20, and the bridge's
  `root.start` and `root.jobs.*` 40 seconds instead of 140 (Changed, below).
- The executor creates its package staging folder when a large `root.run`
  output needs it, instead of answering `ROOT_FAILED`.
- New entry `@synopackageland/sdk/native` (`ROOT_RUNTIME`,
  `AUTHORIZATION_RUNTIME`), which the CLI's
  `@synopackageland/cli/authorization-sdk` used to carry.
- The Vue entry needs `@synopackageland/ui` 0.9.5.

Incompatible (details under Changed):

- `BackgroundSavePanel` loses its status badges, scope row and destination
  list, and the copy keys only they used are removed.
- `ExecutorSettings` no longer offers a scope change for an approved
  executor; `BackgroundSaveSettings` does.
- `@synopackageland/sdk/vue` needs `@synopackageland/ui` `^0.9.5`.

### Added

- `BackgroundSaveSettings` (`@synopackageland/sdk/vue`): background saves as
  one section of the App's settings page. A user sees the save folder and
  a button to choose another, with no password; an administrator also sees
  the allowed scope, with Change. A `Callout` shows only when something
  needs attention. `@destinations` reports each key's state after every
  read, so the App needs no `destination(key)` of its own.
- `AppShellPage.placement: 'bottom'`: the sidebar lists the page last,
  after every group, for an App's settings.

- `@synopackageland/sdk/native`: `ROOT_RUNTIME` and `AUTHORIZATION_RUNTIME`,
  the DSM window runtimes a native product with its own pinned root tasks
  renders into its window. They move unchanged from the CLI's
  `@synopackageland/cli/authorization-sdk`, which the CLI drops.

- `PageActions` (`@synopackageland/sdk/vue`): a page that `AppShell` renders
  as a `component` puts its own header buttons, such as its refresh, in the
  page header, before the App's `#actions`, and they leave with the page.
  Apps no longer teleport into a target of their own.
- A policy may name a root entry as its start step, `"start": "<name>"`.
  The executor runs it as root once after each install or upgrade, at the
  first start of a package version, with
  `install`, or `upgrade` and the previous version, for at most 60 seconds
  and only while the approval is live. While it runs, `status` answers
  `ready: false` with `state: "starting"` and every other request is refused
  with the new retryable code `EXECUTOR_STARTING`, so no session reaches the
  App's root work first. A failure is logged and never blocks
  the start; `status` reports the result as `start_step`. The entry cannot
  declare `run` or `job`. Every start now records the package version in the
  executor's protected state, so the executor digest changes; a policy
  without the step keeps its digest.

- `spec/scheduler/v1`: how an approval task is read back from DSM and
  judged, the DSM behavior that rests on (measured on DSM 7.4), and
  `readback.json`, the vectors the executor and the CLI's window approval
  both run in their tests, so their rules cannot drift apart.

### Changed

- The Vue entry needs `@synopackageland/ui` 0.9.5 (peer `^0.9.5`, was
  `^0.9.4`) and is tested against it: the settings panels use its shared
  label column, and `BackgroundSaveSettings` its button and callout styles.
  An App moves its `@synopackageland/ui` to 0.9.5 with the SDK.
- **Incompatible:** `BackgroundSavePanel` is `BackgroundSaveSettings` plus
  the user's saves. Its status badges, scope row and destination list are
  gone, and so are the copy keys only they used (`save.empty`,
  `untilRevoked`, `statusEnabled`, `statusDisabled`, `statusNeedsScope`,
  `delegations`, `scope`, `scopeNeeds`, `scopeMismatch`, `enabled`,
  `revoked`, `loading`; `delegate.scopeChangeHelp`, `confirmScope`,
  `hintUnchanged`). An App that merges its background and settings pages
  places `BackgroundSaveSettings` on its settings page instead (README,
  "Background saves in the settings page").
- **Incompatible:** `ExecutorSettings` no longer offers a scope change once
  the executor is approved with its scope, so an approved executor asks for
  no password; the scope changes in `BackgroundSaveSettings`. The DSM
  password is still asked for a scope change: the App backend sees the
  administrator's session on every request and could replay it, and the
  password is the one proof it never sees.
- A scope change whose root task lands after the DSM window stops waiting
  is read back from `delegate.status` for 60 seconds before the approval
  reports it failed, in `ExecutorSettings` and `BackgroundSaveSettings`.

  繁中摘要：背景存檔與設定合成一個區塊 `BackgroundSaveSettings`：使用者只看到「存放資料夾」與「選擇資料夾」，
  不需密碼；管理員多一列「允許的範圍」。首次核准同時選範圍，只輸入一次密碼；之後只有變更範圍才需要密碼
  （App 後端每次請求都拿得到管理員的 DSM session，密碼是它唯一看不到的證明）。`AppShellPage` 新增
  `placement: 'bottom'`，把設定頁放在側欄最底。`BackgroundSavePanel` 的狀態徽章、範圍列與授權清單移除。

- `ROOT_RUNTIME` (`@synopackageland/sdk/native`) reads Task Scheduler as
  `spec/scheduler/v1` says and runs its readback vectors: a step lists once
  and gets the task by that id; `state`, a `run` and the readback after a
  run get the id an earlier list showed, and list again when DSM answers
  4801 or another task. `authorize` and `remove` still list before they
  delete or create. A task is judged by `get` alone: a duplicate name and
  any difference from the exact definition and script stay not ready.

  繁中摘要：native root runtime 依 spec/scheduler/v1 讀 Task Scheduler 並跑共用向量：
  每步驟 list 一次，之後用快取 id get，4801 或 id／名稱不符就重新 list；
  會刪除或建立的步驟仍先 list。重複名稱與逐字比對照舊。

- Executor timeouts have one source, `spec/protocol/v1` Timeouts and its
  `timeouts.json`: every layer waits longer than the layer it calls. The Go
  client (`delegate.Local`, a `delegate.Client` without `Timeout`) waits 40
  seconds (`delegate.ExecutorTimeout`), past the executor's 30, instead of
  20; `root.run` still waits 140. The bridge runtime's `root.start` and
  `root.jobs.*` wait 40 seconds instead of 140; `bridge.RootTimeout` is
  `delegate.RootRunTimeout`. An App whose backend awaits `root.run` needs a
  request deadline of at least the program's `run.timeout_s` + 20 seconds.

  繁中摘要：executor 呼叫鏈的逾時改由 spec/protocol/v1 Timeouts 與 timeouts.json 統一定義，
  每層都比內層多等。Go client 預設等 40 秒（原 20）；bridge 的 root job 操作等 40 秒（原 140）。
  後端會等 root.run 的 App，request 逾時至少要是程式 timeout_s + 20 秒。

- A root step's approval check gets the control task by the id the
  executor's startup readback just listed, instead of listing Task Scheduler
  again; an id that is gone or names another task is listed again. Purge still
  lists. This removes one Task Scheduler list (0.5-15 s measured, slower
  under concurrent scheduler calls) before a due start step. The executor
  digest changes.

  繁中摘要：root 步驟的核准檢查改用 executor 啟動回讀時 list 到的 id 直接 get control 任務，
  不再重新 list；id 不見或指向別的任務就重新 list。purge 仍然 list。executor digest 改變。
- The settings panels follow the UI settings-page layout. `BackgroundSavePanel`
  and `ExecutorSettings` drop their own `10rem` label column and share the
  page's `--ui-label-width` from UI 0.9.5, so their rows line up
  with the App's `SettingsRow` and `FormItem` rows. The sub-groups of
  `BackgroundSavePanel`, `DelegatePanel` and `BackgroundPanel` are nested
  `SettingsSection`s instead of hand-drawn `<h3>` headings; the background
  schedules heading no longer reads larger than its section title.
  `BackgroundSavePanel` takes `title`: an App whose page header already says
  "Background saving" passes `title=""` to drop the repeated heading.
- The executor opens its socket as soon as the package pins match. Reading
  the two approval tasks back from DSM for the cleanup inventory, recording
  the package version and a due start step now follow while it listens;
  before, they ran first. The two tasks are read back at once. The pins
  check still precedes the socket, and the approval check still precedes
  every root step. Measured on a DSM 7.4 x86_64 NAS with a fresh install
  and the CLI's DSM window approval: without a start step the executor
  listened about 1 s after the boot task ran instead of 6.3 s, and the
  approval reached ready in 14.9 s instead of 17.0 s (DSM's own scheduler
  calls vary by several seconds between runs); with a 5 s start step it
  reached ready in 25.4 s instead of 33.2 s.
- The executor digests change (`scripts/executor-digests.sh`): executor
  x86_64 `4ba7040761a719e74d6b047ef68b9415e658ebb8b373b69555b8c307524e26ba`,
  aarch64 `ba80b389e3291419389b66be7b0a0e1085d3dfec55c9c651fecae427279bb3d5`,
  armv7 `49474467b9c9a7f31b30b5053b70eb4f71a95f2c06fbf3566e8de8f16972a299`;
  lifecycle x86_64
  `d65500c4f04713a32b45d360059281391acfa5e00ee24895fdd2de7b82735372`,
  aarch64 `94f6cd119186ff482b8aea56541dd1f9d53c147566bc1efdca6f5a1c86198331`,
  armv7 `cafc97c89f5645c14a8cf31d6d9f258394ed6f2d086478a7aebd04d57c274b4e`
  (go1.26.9). An App whose policy digest does not change needs no new
  approval (Approval, above).

  繁中摘要：executor 在 pins 驗證通過後就開始 listen，任務回讀、版本紀錄與啟動步驟移到 listen 之後；
  啟動步驟執行中只回應 status（`state: "starting"`），其他請求回 `EXECUTOR_STARTING`。
  executor digest 改變；policy digest 不變的 App 升級時自動換上，不需重新核准。

### Fixed

- `openFolderInFileStation` and `openFileInFileStation` launch only one
  canonical shared-folder path: a relative path, a volume root, `.`, `..`,
  an empty segment, a backslash or a control character returns false.
  `fileStationPath` strips only `/volumeN`, `/volumeUSBN` and
  `/volumeSATAN`, so a shared folder named like `volumes2` stays as it is.

  繁中摘要：File Station 只開啟單一標準共用資料夾路徑；相對路徑、volume 根目錄、`.`、`..`、
  空段、反斜線或控制字元一律不開啟。只去掉 DSM volume 掛載前綴。
- A delegate move the executor refuses with `EXECUTOR_STARTING` releases
  its admission and stays recoverable, as with `EXECUTOR_PAUSED`, instead of
  failing the job.
- `ExecutorSettings` explains the CLI window's `executor_starting` result,
  an executor whose start step outlasted the approval's wait, in every SDK
  language instead of showing only the English reason.
- `ExecutorSettings`, `ExecutorApproval` and `ExecutorNotice` read the
  `code` the DSM window's access now reports with a failed approval (CLI
  `root-window`), so the App shows its own language instead of the English
  reason. A refused, missing or unconfirmed administrator password
  (`password_rejected`, `password_required`, `password_confirm_failed`) keeps
  the approval form with its own text in every SDK language; `session_ended`
  asks to sign in to DSM again. An older CLI's `dsm_3121` reason still reads
  as a refused password. `CapabilityStatus` declares `code` and `outcome`.
- Simplified Chinese: the sign-in page writes account as 账户, not 帐户,
  and the background jobs read 系统繁忙 for busy and 运行 for a scheduled
  run, as DSM does in zh-CN. `ts/test/glossary.test.ts` refuses 帐户 and
  忙碌 outside DSM glossary strings.

  繁中摘要：簡中登入頁「帐户」改為「账户」，背景工作改用 DSM 簡中用語。

- The executor creates the package staging folder
  (`/var/packages/<package>/var/executor-staging`, owned by the package
  account, mode 0700) when a `root.run` output passes 64 KiB and the folder
  is missing. Before, every such run answered `ROOT_FAILED` and logged
  nothing. A staging folder the executor still cannot use is `ROOT_FAILED`
  with the message `root output staging unavailable`, and executor.log
  names the program and the cause. The executor digest changes (Approval,
  above).
- The spec states that a `root.run` result's `staging` is a bare file name
  (`root-<32 hex>`), never a path: the App joins it to its
  `executor-staging` folder (`$SYNOPKGLAND_DATA_DIR/executor-staging` behind
  the bridge). Go's `delegate.Root` already does.
- The executor logs each `ROOT_BUSY` refusal of `root.run` with the program
  name. A client that stops waiting does not stop its program, which keeps
  one of the two slots until it ends.
- `executor check-policy` and the executor refuse a policy whose `stop` or
  `purge` entry declares `run` or `job`, naming the entry. The executor
  always denied sessions that entry, so such a policy passed the check and
  then answered every `root.run` and `root.start` to it with
  `POLICY_DENIED`. Give the session work its own entry; it may pin the same
  digest. A shorthand-digest step stays valid.
- `executor check-policy` and the executor refuse a policy with a `files.*`
  operation but no `delegate.create`: every files op acts through a
  delegation only `delegate.create` makes, so each call would be denied.
- `ExecutorApproval`, `ExecutorSettings` and `ExecutorNotice` keep a failed
  approval on screen until the administrator submits again, refreshes or
  closes the dialog; a status read no longer clears it. A password DSM
  refuses (`dsm_3121`) reads "The DSM password is incorrect" in every SDK
  language, instead of DSM's English reason, "Unavailable" and a hint to
  check the App setup.
- `ExecutorSettings` (and so `ExecutorApproval` and `ExecutorNotice`)
  explains a failed executor status request (`<code>: the executor status
  request failed.`) in every SDK language with its likely causes: an
  Application Portal alias with an App built by an older CLI, an expired
  DSM sign-in, or a service that has not started or has stopped. The code
  stays below it as detail. The portal cause itself is fixed in the CLI's
  generated window; rebuild the App with that CLI.

## 0.10.2 (2026-10-14)

First release of the changelog. The SDK is the App-side code of a
synopkgland package:

- Go module `github.com/synopackageland/syno-pkg-land-sdk`: the API server
  with DSM session and permission checks (`api`), background jobs, data
  migration, delegated operations, DSM and File Station access, identity,
  JSON limits and the Application Portal.
- `executor/`: the delegated executor that runs an App's approved root and
  delegate operations, standard library only. `executor check-policy`
  validates a policy before approval. `scripts/executor-digests.sh 0.10.2`
  gives the digests the CLI ships.
- `spec/protocol/v1/`: the executor protocol, its op schemas, `errors.json`
  and test vectors.
- `bridge/cmd/runtime` and `spec/bridge/v1/`: the package CGI that hands
  verified calls to a Python, Node.js or Rust App, one process per request.
- App SDKs for the bridge: `syno-pkg-land-app` (Rust), `@synopackageland/app`
  (Node.js 18 or later) and `synopkgland_app` (Python 3.8 or later).
- npm package `@synopackageland/sdk`: the headless client and Vue components
  (`@synopackageland/sdk/vue`).
