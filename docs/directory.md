# Directory: people and groups for sharing

The `directory` package lets an App share things with DSM users and groups:

- its frontend searches people and groups for a picker (`nas.directory.search`,
  `createDirectoryProvider`);
- its backend stores what the user chose as stable references (`Ref`), and later
  asks whether the signed-in caller may see something shared with them
  (`MayAccess`), what became of a reference (`Resolve`), and whether a person may
  open the App at all (`Access`).

It builds on the native search in [Directory search](directory-search.md) and on
DSM's own permission checks. It needs no executor, no root step and no new
manifest permission. Every call runs as the package account.

## Who may search

Searching, and looking up an exact name, follows DSM's own rule for its user
list:

- a DSM administrator may;
- any other account only when the administrator shares the DSM user list with
  non-administrators (File Station > Settings, "Share the DSM user list with
  non-admin users"), and DSM's Application Privileges let that account use File
  Station from its current address.

A setting that cannot be read, or that reads anything but yes, counts as not
shared. When the list is not shared, search and exact lookup both answer
`directory_not_shared`, the same for every name, existing or not.

`Resolve`, `Memberships`, `MayAccess` and `Access` work on references the App
stored itself. They are not a lookup by the user and need no such permission.
Call them only from the App's own backend logic.

What we observed: on DSM 7.4 and 7.3.1, File Station's user list refuses an
ordinary user unless the setting is `yes`; the setting is absent by default,
which DSM reads as `no`. How DSM writes the setting when an administrator turns
it on was not observed (no test NAS setting was changed). The SDK accepts only
the line `enable_list_usergrp="yes"` in `/etc/synoinfo.conf`.

## Limits

| Limit | Value |
| --- | --- |
| Shortest search | 2 characters (counted as characters: one Chinese character is not enough) |
| Results | at most 25, no offset |
| Searches and exact lookups | 20 per minute per caller, across the App's processes; refused ones count |
| `Resolve`, `MayAccess` | at most 256 references per call |
| `Access` | at most 64 references per call |

Each search logs the caller, the number of results and the query length, never
the query or the names. The rate limit stores only a hash of the account name.

## References

A `Ref` names a user or group over time:

| Source | Identified by |
| --- | --- |
| Local | uid or gid, name and a generation |
| Domain | the directory SID (the name may change) |
| LDAP | uid or gid and name; no stable identifier was verified |

Store a reference as one opaque value: `ref.String()` (`dsmref1.…`), or a `Ref`
field in JSON, which uses the same text. Read it back with `ParseRef`, and
compare only with `Is`. Never compare names or ids yourself.

The generation of a local account or group comes from the SDK's ledger in
`<data dir>/directory`. It changes when the account is renamed, deleted or
created again, so a new account with an old name, or one that gets an old uid,
does not inherit what was shared with the old one. The ledger compares DSM's
local account files on every call, and `Watch` also compares after every change
of those files while a long-running process runs it.

The one limit: if an account is deleted and created again with the same name
and the same uid between two comparisons (no call and no `Watch` in between),
the SDK cannot tell them apart. If the ledger is missing or damaged, it starts
over; local references from before then resolve as `unknown`, never as valid.
Processes of one App share the ledger under a file lock.

`Resolve` answers, per reference:

| State | Meaning |
| --- | --- |
| `same` | Still the same user or group. `Current` has its present name. |
| `changed` | Renamed, created again, or the name or id belongs to someone else now. |
| `gone` | A local account or group that no longer exists. |
| `unknown` | No trustworthy answer: an unreachable or silent directory, a domain or LDAP name that is not found, or a reset ledger. Never treat it as `gone`. |

## The caller and their groups

`Memberships` asks DSM, on each call, who the caller is and which groups they
are in. There is no cache. A local membership change counts on the next call.
A domain membership change counts once DSM's winbind sees it: on a domain
controller that took about 50 seconds in one test; on a member server it was
not measured.

`MayAccess(ctx, caller, refs)` answers "may this caller see something shared
with these refs": yes when one of them is the caller, or one of the caller's
groups, now. A disabled caller, or one DSM cannot verify now (an unreachable
domain controller, an LDAP account), gets no.

`Access(ctx, refs, addr)` tells, per user, whether that person may open the
App, by the App's entry mode and DSM's Application Privileges. The address
matters because DSM's rules can depend on it; pass the sharer's address. A
group is `unknown`; so is a reference that does not resolve as `same`. A
disabled account is `refused`.

## Example

A meeting recorder lets the owner share a recording with people and groups.

Backend (Go):

```go
package app

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/synopackageland/syno-pkg-land-sdk/api"
	"github.com/synopackageland/syno-pkg-land-sdk/directory"
	"github.com/synopackageland/syno-pkg-land-sdk/dsm"
)

type Recording struct {
	ID       string          `json:"id"`
	Owner    directory.Ref   `json:"owner"`
	SharedTo []directory.Ref `json:"sharedTo"` // stored as "dsmref1.…" texts
}

type Store interface {
	Get(id string) (Recording, error)
	Save(Recording) error
	All() ([]Recording, error)
}

func Routes(dataDir string, store Store) ([]api.Route, error) {
	dir, err := directory.New(directory.Config{DataDir: dataDir, PackageID: "Recorder", EntryMode: dsm.EntryAppPrivilege})
	if err != nil {
		return nil, err
	}
	share := api.HandleRequest("recordings.share", func(ctx context.Context, c api.Caller, r *http.Request, raw json.RawMessage) (any, error) {
		var in struct {
			ID   string   `json:"id"`
			Keys []string `json:"keys"` // the picker's option keys
		}
		if json.Unmarshal(raw, &in) != nil || len(in.Keys) > directory.MaxRefs {
			return nil, api.BadRequest("invalid share")
		}
		rec, err := store.Get(in.ID)
		if err != nil {
			return nil, err
		}
		if ok, err := dir.MayAccess(ctx, c, []directory.Ref{rec.Owner}); err != nil || !ok {
			return nil, &api.Error{Code: "not_owner", Message: "only the owner may share"}
		}
		refs := make([]directory.Ref, 0, len(in.Keys))
		for _, key := range in.Keys {
			ref, err := directory.ParseRef(key)
			if err != nil {
				return nil, api.BadRequest("invalid person")
			}
			refs = append(refs, ref)
		}
		rec.SharedTo = refs
		addr, _ := api.ClientAddress(r)
		access, err := dir.Access(ctx, refs, addr) // warn about people who cannot open the App
		if err != nil {
			return nil, err
		}
		return map[string]any{"saved": true, "access": access}, store.Save(rec)
	})
	list := api.Handle("recordings.list", func(ctx context.Context, c api.Caller, _ json.RawMessage) (any, error) {
		all, err := store.All()
		if err != nil {
			return nil, err
		}
		visible := []Recording{}
		for _, rec := range all {
			ok, err := dir.MayAccess(ctx, c, append([]directory.Ref{rec.Owner}, rec.SharedTo...))
			if err != nil {
				return nil, err
			}
			if ok {
				visible = append(visible, rec)
			}
		}
		return visible, nil
	})
	return append(dir.Routes(), share, list), nil
}
```

`MayAccess` asks DSM about the caller once per call. A list of many recordings
should call `Memberships` once and match each recording's refs with `Is`, as
`MayAccess` does.

A long-running process of the App (a daemon) keeps the ledger current:

```go
go func() { _ = dir.Watch(ctx) }()
```

The new owner reference at creation comes from `Memberships`:

```go
m, err := dir.Memberships(ctx, caller)
if err != nil || m.State != directory.CallerOK {
	return nil, &api.Error{Code: "account_unverified", Message: "your account could not be verified"}
}
rec := Recording{ID: newID(), Owner: m.Self}
```

Frontend (Vue, with the UI kit's PeoplePicker):

```vue
<script setup lang="ts">
import {computed, ref} from 'vue'
import {PeoplePicker} from '@synopackageland/ui'
import {createDirectoryProvider, type DirectoryAnswer, type DirectoryOption} from '@synopackageland/sdk'
import {useAppContext} from './context' // the App's own access to the SDK context

const ctx = useAppContext()
const directory = createDirectoryProvider(ctx, {access: true})
const chosen = ref<DirectoryOption[]>([])
const last = ref<DirectoryAnswer>()
const notShared = ref(false)

async function search(query: string, signal: AbortSignal) {
  try {
    last.value = await directory.search(query, signal)
    notShared.value = false
    return last.value
  } catch (error) {
    if ((error as {code?: string}).code === 'directory_not_shared') notShared.value = true
    throw error
  }
}
const hint = computed(() => {
  if (notShared.value) return 'Your administrator has not shared the DSM user list with your account.'
  if (last.value?.unsearched.includes('domain')) return 'Domain accounts could not be searched right now.'
  return last.value?.displayNames.local ? 'Search by name or account' : 'Search by account name'
})
async function save(id: string) {
  await ctx.call('recordings.share', {id, keys: chosen.value.map(option => option.key)})
}
</script>

<template>
  <PeoplePicker v-model="chosen" :search="search" :max="50" />
  <p>{{ hint }}</p>
</template>
```

The answer's `options` are the UI kit's `PeopleOption`: `key`, `kind`, `name`,
`displayName`, `disabled` (local accounts), `members` (local groups) and
`access` (with `access: true`). `truncated` says there were more matches.
`unsearched` lists sources that did not answer, and `displayNames` says per
source whether full names were searched (local accounts only).

Errors reject with `{code}`: `directory_not_shared`, `directory_rate_limited`,
`directory_query_too_short`, `directory_unavailable`, or `bad_request`.
