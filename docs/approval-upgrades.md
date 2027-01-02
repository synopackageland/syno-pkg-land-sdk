# Upgrade approval explanations

Before releasing an executor App, run the CLI with a previous SPK from the same
package and architecture:

```sh
synopkgland build --arch x86_64 --baseline previous.spk --json
synopkgland inspect current.spk --baseline previous.spk
```

Include the approval summary in release notes. It compares root program bytes,
policy permissions/parameters, task templates and the executor, and lists the
entries that will wait for approval. No baseline means retention is unknown. Eligibility is conditional on
the installed runtime and exact DSM task readback; the report grants nothing.
Optionally place the same summary in the manifest `metadata.changelog` for Package Center.
DSM is not assumed to open the App automatically after upgrading it.

An upgrade no longer stops an approved App. The executor serves the effective
policy (protocol v1, Approval): what the package still declares unchanged keeps
working, new or changed entries wait for an administrator and answer
`APPROVAL_PENDING` with the entry, removed entries stop at once. A different
executor in the package is one pending entry; the approved executor keeps
serving until an administrator approves. A changed global field (scope, App
ID, entry mode, destinations, lifetime, root state, portal, timeouts, step
names) still pauses the executor.

`status` answers `approval` with `state` (`current` or `partial`), `pending`,
`withdrawn` and the package pins it compared. `delegate.Service.Status` and
the DSM window accept a running executor whose `approval` names the package's
own pins, and pass `pending` on (`CapabilityStatus.pending`). The shared
`ExecutorUpgrade` lists only the pending entries, in plain words for the
executor ("the App's system component was updated"), and the number of
approved permissions that keep working; approving pins the whole declared
policy and executor, as before.

An App should check `pending` (or handle `APPROVAL_PENDING`) where a feature
depends on a new entry. Release an SDK that carries this behavior in an App
version whose policy does not change first: an executor without it still
pauses on any change, and installs the new executor only through the previous
approval's own rules. `synopkgland inspect --baseline` warns when the baseline
predates this behavior.

The root monitor also publishes `/run/synopkgland/<package>/approval.json`
while the operation socket is paused or serving, carrying the candidate
policy/executor digests. The SDK backend reads
only a regular, non-symlink file in a root-owned directory, rejects writable files,
and returns it to administrators as `approval_diff` in `executor.status`. The CLI window accepts
the explanation only when it matches the current package's pins.

This file is diagnostic data, never a grant, task inventory or handover input.
Missing, oversized or unverifiable diagnostics fall back to an explicit unknown
explanation on an outdated approval.

`permissions: unchanged` compares the entire policy except root digest values;
`expanded` identifies added operations or root programs; `review-required` covers
other changes. Root digests and JSON-pointer policy differences are included.
Diagnostics contain no passwords or session credentials and live under `/run`,
so reboot removes them. They do not cause DSM to launch a window.

Package-account lifecycle scripts are not an approval pin. A change to a
generated `start-stop-status` alone does not change root authority when the
policy, protected programs, executor and exact scheduler definitions
still match. Inspect must nevertheless recognize the entire lifecycle script;
the CLI accepts only explicitly supported, byte-exact released variants. An
arbitrary lifecycle edit still makes a baseline invalid. Packages without a
daemon retain their original lifecycle bytes when daemon stop handling changes.

An approval refusal is distinct from the unavailable executor it may leave
behind. The SDK retains the scheduler error and rollback outcome even if a
subsequent `delegate.status` reports `EXECUTOR_UNAVAILABLE`. Administrators can
select Retry to read the current state; Retry neither resends a password nor
creates or runs a task. A failed rollback is never permission to run a task.

For `dsm_105`, sign out of DSM, sign in through the DSM desktop, and check the
status before approving again. Approval uses that window's native WebAPI
transport and password confirmation, independently of the App's RPC fetch.
DSM releases can additionally require a session-bound request hash for Root
scheduler calls from non-private addresses. A password confirmation token does
not replace that hash. Keep the desktop session, its token and its native
credential together; do not replace this path with a root command or a separate
password login. A persistent denial requires administrator diagnosis, not an
automatic reboot or a fallback to another scheduler API.

New CLI windows include the refused API, method, version and numeric DSM code
in `CapabilityStatus.diagnostic`, without request parameters or credentials.
The original error remains available if rollback also fails. Rollback success
requires an exact readback of the restored tasks, and withdrawal success requires
readback of their absence.

WebAPI-only approval uses the same executor setup as file-delegate approval.
The generated desktop and mobile entries expose `ExecutorSetup.fileDelegate`
from the manifest's `capabilities.delegate` declaration. When it is false, the
settings, approval page and notice dialog do not call `delegate.status` or wait
for a file-scope readback. Older hosts without this declaration may probe the
backend; `unknown_method` means no file scope. Other errors still surface, and
`EXECUTOR_UNAVAILABLE` remains tolerated only while the executor is not ready.
File-specific job panels still require a declared file delegate.

Each WebAPI profile keeps its English `purpose`. Add `purpose_i18n` display
metadata keyed by `en`, `zh-TW`, `zh-CN`, `de`, `fr`, `ja`, `ko`, `es` and `it`.
The consent list follows the current UI language (including DSM language
aliases), then falls back to `purpose_i18n.en`, then the original purpose.
Descriptions have no trailing period. The SDK supplies nine-language catalogs
for standard update, mail, connection precheck, sign-in, clock repair, account
access, photo and storage purposes. A catalog matches the exact English text;
a custom profile name never selects an unrelated purpose. An App's explicit
translations take precedence over the catalog.

The CLI validates display metadata and warns about missing translations.
Translations travel to the consent UI, while the executor policy retains only
the original English purpose and exact API/method/version allowlist. Editing a
translation alone therefore does not change the executor policy digest.
