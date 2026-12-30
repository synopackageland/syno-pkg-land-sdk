# Directory search

`dsm.SearchDirectory(ctx, query)` finds DSM accounts or groups whose name
contains a piece of text. For local accounts it also matches the full name. It runs DSM's own account search through the SDK's
embedded native bridge, as the package account. It needs no administrator
grant, no executor and no manifest permission.

It only searches. It does not decide who may see the result: the
[`directory`](directory.md) service does, and Apps use it rather than calling
`SearchDirectory` for a user.

```go
result, err := dsm.SearchDirectory(ctx, dsm.DirectoryQuery{
    Kind:  dsm.PrincipalUser, // or dsm.PrincipalGroup
    Text:  "ali",             // part of the name (or a local account's full name)
    Limit: 10,                // 1 to 25; 0 means 25
    // Sources: local, domain, ldap; empty means all three
})
switch {
case errors.Is(err, dsm.ErrDirectoryQuery):
    // Refused before DSM was asked: bad kind, text, limit or source.
case err != nil:
    // dsm.ErrDirectoryUnavailable; a deadline or cancellation also matches
    // context.DeadlineExceeded or context.Canceled.
default:
    for _, e := range result.Entries {
        // e.Name, e.DisplayName, e.Kind, e.ID, e.Source, e.SID,
        // e.Disabled (nil: unknown), e.Members (nil: unknown)
    }
    // result.More: the searched sources have more matches than were returned.
    // result.Unsearched(): sources that did not answer; their missing
    // results mean nothing, not "no match".
    // result.Sources[i].DisplayNames: whether full names were matched there.
}
```

## What it returns

| Field | Meaning |
| --- | --- |
| `Name` | DSM's name: `alice` for a local account, `DOMAIN\alice` for a domain account. |
| `DisplayName` | DSM's full name of a local account, or the directory display name of a domain account. Empty when there is none. Groups have none. |
| `Kind` | `user` or `group`. |
| `ID` | The uid or gid. |
| `Source` | `local`, `domain` or `ldap`: the DSM search that found it, confirmed through NSS (local accounts must be in the root-owned local files, domain accounts in winbind). |
| `SID` | Domain results only: the directory SID that winbind maps back to the same uid or gid. |
| `Disabled` | Local accounts only: whether DSM refuses the account now (disabled, or expired). `nil` for groups and for domain and LDAP accounts. Use [`dsm.LookupAccount`](native-account.md) for one domain account's state; it also checks that the domain controller answers. |
| `Members` | Local groups only: listed members plus the accounts whose primary group it is, each counted once. `nil` for domain and LDAP groups. |

Email addresses and avatars are not returned.

A result has at most 25 entries (`MaxDirectoryResults`). Whole-name matches
come first, then names that begin with the text, then the rest; within a rank,
local results come first, then domain, then LDAP. The bridge looks at up to 200
of DSM's names per source to find them. `More` is exact for the sources that answered: DSM's
search reports its total number of matches, and the bridge counts every full
name match. `Omitted` counts entries that were left out: names NSS or winbind
could not confirm (for example, a stale entry), names too long to handle, and
malformed entries. One such entry never fails the search. When DSM's expiry
check gives no answer for a local account, `Disabled` is nil.

## Sources that do not answer

Each source is searched by its own bridge run. Domain and LDAP runs get four
fifths of the remaining time, so local results still come back before the
caller's deadline when a directory server does not answer. `Sources` has one
element per requested source: `Searched` is false when that source failed or
ran out of time. Show that to the user (for example, "the domain could not be
searched") instead of an empty result. The search fails with
`ErrDirectoryUnavailable` only when no requested source answered.

## Full names

| Source | Matched |
| --- | --- |
| Local accounts | Account name and full name. `DisplayNames` is true. |
| Local groups | Group name. |
| Domain | Account or group name only. `DisplayNames` is false. |
| LDAP | Account or group name only. `DisplayNames` is false. |

DSM's own search matches names only. For local accounts the bridge also reads
the full names in the root-owned local passwd file. It keeps only accounts in
DSM's own account list, so package service accounts stay out. ASCII letters
match without regard to case; other characters (for example Chinese) must
match exactly. An account whose name and full name both match is listed once,
among the name matches. Full name matches follow DSM's name matches. If the
passwd file or DSM's list cannot be read, the local search still returns its
name matches, with `DisplayNames` false.

For domain and LDAP accounts, the package account has no supported, bounded way
to search display names: winbind can list a whole domain but not search it, and
DSM's search matches names only. On a domain controller, DSM keeps a local
copy of the domain account list in a database the package account can read,
but its format is undocumented, so the SDK does not use it. A uid or gid alone does not identify a person over time: an
account can be deleted and another one created. For a domain account, keep the
SID.

## How the search behaves

These are observations on DSM 7.4 (x86_64) and DSM 7.3.1 (armv7). Every
domain observation was made on a NAS that is itself the domain controller
(Synology Directory Server). None was made on a NAS that joined a domain (a
member server):

- DSM's search matches a case-insensitive substring of the account or group
  name, not the display name. `_`, `%` and `*` are ordinary characters, not
  wildcards.
- On DSM 7.4, searching for part of a local account's full name, in upper case,
  found the account. A local search took about 40 to 60 ms.
- Local results are DSM's own accounts and groups. Package service accounts
  are not listed.
- On the domain controller, a domain search answered in a few milliseconds
  from DSM's account database, without listing the domain. The bridge asks
  for at most the requested number of names from each source.
- On a domain controller running Synology Directory Server, NSS gave the
  directory display name as the account's full name. A domain account without a
  display name came back with its account name, which `SearchDirectory` reports
  as no display name.
- On the domain controller, winbind returned the directory SID for a domain
  name, and the SID mapped back to the same uid or gid.
- On the domain controller, NSS listed a domain group's direct members, but
  not the accounts whose primary group it is. A domain group's member count is
  therefore not reported.
- On the domain controller, disabling a domain account and removing an account
  from a domain group both took about 50 seconds to show to the package account
  (one sample each). DSM's expiry check then reported the account as disabled.
  A member server may cache differently, so `SearchDirectory` reports no
  disabled state for domain accounts.

## Limits

- **LDAP is unverified.** No test NAS was bound to an LDAP directory. The bridge
  passes DSM's LDAP search through, and NSS must resolve each name. Disabled
  state and member count stay unknown.
- **Domain member servers are not measured yet.** Search results, display
  names, SIDs, disabled state and the delay before a removed group membership
  disappears were measured only on a domain controller. On a member server the
  bridge still confirms every name through NSS and binds every SID through
  winbind, and leaves out what it cannot confirm. Disabled state stays unknown
  for domain accounts.
- **Platforms.** The bridge ships for x86_64, aarch64 and armv7. aarch64 was
  built but not run on a NAS. On other platforms, and outside Linux, every
  search returns `ErrDirectoryUnavailable`.
- Without a deadline on the context, the search uses the shared operation
  budget. A request path should set a shorter deadline. There is no SDK cache.

The bridge source is `dsm/native/directory_check.c`. It reads only the name of
each entry DSM's search returns, and then confirms it through NSS, the
root-owned local files, DSM's expiry check and winbind.

`dsm.LookupDirectoryName` confirms one exact name in one source the same way,
and `dsm.DirectoryGroups` names group ids (such as an account's groups): local
groups and domain groups bound to their SID; other ids, including LDAP groups,
are left out.
