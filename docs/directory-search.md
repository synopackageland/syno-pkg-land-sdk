# Directory search

`dsm.SearchDirectory(ctx, query)` finds DSM accounts or groups whose name
contains a piece of text. It runs DSM's own account search through the SDK's
embedded native bridge, as the package account. It needs no administrator
grant, no executor and no manifest permission.

It only searches. It does not decide who may see the result. DSM shows its user
list to non-administrators only when an administrator allows it, so an App
must not show results to a caller that DSM would not show them to. A later SDK
service adds that check. Until then, do not expose `SearchDirectory` directly to
ordinary users.

```go
result, err := dsm.SearchDirectory(ctx, dsm.DirectoryQuery{
    Kind:  dsm.PrincipalUser, // or dsm.PrincipalGroup
    Text:  "ali",             // part of the account or group name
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
    // result.More: DSM has more matches than were returned.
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

Email addresses and avatars are not returned. The package account cannot read
them.

A result has at most 25 entries (`MaxDirectoryResults`). `More` is exact: DSM's
search reports its total number of matches. `Omitted` counts names DSM's search
returned but NSS or winbind could not confirm (for example, a stale entry).
They are left out. A uid or gid alone does not identify a person over time: an
account can be deleted and another one created. For a domain account, keep the
SID.

## How the search behaves

These are observations on DSM 7.4 (x86_64) and DSM 7.3.1 (armv7). Every
domain observation was made on a NAS that is itself the domain controller
(Synology Directory Server). None was made on a NAS that joined a domain (a
member server):

- The text is a case-insensitive substring of the account or group name. The
  display name is not searched. `_`, `%` and `*` are ordinary characters, not
  wildcards.
- Local results are DSM's own accounts and groups. Package service accounts
  are not listed.
- On the domain controller, a domain search answered in a few milliseconds
  from DSM's account database, without listing the domain. The bridge asks for at most the requested number
  of names. Each further source is only counted.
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
