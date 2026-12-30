import type {Context} from '../context'

/** Where a DSM user or group comes from. */
export type DirectorySource = 'local' | 'domain' | 'ldap'

/**
 * One search result. It has the shape of the UI kit's `PeopleOption`, so it can be passed to the
 * PeoplePicker unchanged. `key` is an opaque, stable reference: store it as it is, and let the
 * App's backend compare it (`directory.ParseRef`, `Ref.Is`, `MayAccess`), never by name.
 */
export interface DirectoryOption {
 key: string
 kind: 'user' | 'group'
 /** DSM's account or group name; `DOMAIN\name` for a domain account. */
 name: string
 /** Full name or directory display name, when there is one. */
 displayName?: string
 source: DirectorySource
 /** A local account DSM refuses now. Absent when unknown (domain, LDAP) and for groups. */
 disabled?: boolean
 /** A local group's member count; absent when unknown. */
 members?: number
 /** Whether the person may open this App; only when the provider asks for it. Groups are `unknown`. */
 access?: 'allowed' | 'refused' | 'unknown'
}

/**
 * A search answer: the UI kit's `{options, truncated}`, plus `unsearched`, the sources that did not
 * answer (their missing results mean nothing, not "no match"; say so, for example "Domain accounts
 * could not be searched"), and `displayNames`, per searched source, whether full names were
 * matched as well as account names (only local accounts).
 */
export interface DirectoryAnswer {
 options: DirectoryOption[]
 truncated: boolean
 unsearched: DirectorySource[]
 displayNames: Partial<Record<DirectorySource, boolean>>
}

export interface DirectoryProviderOptions {
 /** Users, groups or both (default). */
 kinds?: Array<'user' | 'group'>
 /** Default: all three. */
 sources?: DirectorySource[]
 /** 1 to 25 (default 25). */
 limit?: number
 /** Also ask whether each user may open this App; costs DSM checks on the NAS. */
 access?: boolean
}

/**
 * The App's DSM directory search. Errors reject with `{code}`: `directory_not_shared` (DSM does not
 * share its user list with this account), `directory_rate_limited`, `directory_query_too_short`
 * (fewer than 2 characters), `directory_unavailable`, `canceled`, or a transport code.
 */
export interface DirectoryProvider {
 /** The UI kit's `PeopleSearch`: pass `provider.search` to the PeoplePicker. */
 search(query: string, signal: AbortSignal): Promise<DirectoryAnswer>
 /** One whole account or group name; the same permission and limits as search. */
 lookup(name: string, signal: AbortSignal): Promise<DirectoryAnswer>
}

/** At least two characters, counted as characters, not bytes. */
export const directoryMinQueryChars = 2

const sources: readonly DirectorySource[] = ['local', 'domain', 'ldap']
function invalid(): never { throw {code: 'invalid_response'} }
function record(v: unknown): Record<string, unknown> { if (!v || typeof v !== 'object' || Array.isArray(v)) invalid(); return v as Record<string, unknown> }
const text = (v: unknown, max = 2048): v is string => typeof v === 'string' && v.length > 0 && v.length <= max

function option(value: unknown): DirectoryOption {
 const v = record(value)
 if (!text(v.key) || !v.key.startsWith('dsmref1.') || (v.kind !== 'user' && v.kind !== 'group') || !text(v.name, 511) ||
  !sources.includes(v.source as DirectorySource)) invalid()
 const out: DirectoryOption = {key: v.key, kind: v.kind, name: v.name, source: v.source as DirectorySource}
 if (v.displayName !== undefined) { if (!text(v.displayName, 511)) invalid(); out.displayName = v.displayName }
 if (v.disabled !== undefined) { if (typeof v.disabled !== 'boolean' || v.kind !== 'user') invalid(); out.disabled = v.disabled }
 if (v.members !== undefined) { if (!Number.isSafeInteger(v.members) || (v.members as number) < 0 || v.kind !== 'group') invalid(); out.members = v.members as number }
 if (v.access !== undefined) { if (v.access !== 'allowed' && v.access !== 'refused' && v.access !== 'unknown') invalid(); out.access = v.access }
 return out
}

function answer(value: unknown, limit: number): DirectoryAnswer {
 const v = record(value), names = record(v.displayNames)
 if (!Array.isArray(v.options) || v.options.length > limit || typeof v.truncated !== 'boolean' || !Array.isArray(v.unsearched) ||
  v.unsearched.some(s => !sources.includes(s)) || Object.entries(names).some(([k, b]) => !sources.includes(k as DirectorySource) || typeof b !== 'boolean')) invalid()
 return {options: v.options.map(option), truncated: v.truncated, unsearched: [...v.unsearched] as DirectorySource[], displayNames: {...names} as DirectoryAnswer['displayNames']}
}

/** A directory search on the App's `nas.directory.search` route (see the Go `directory` package). */
export function createDirectoryProvider(ctx: Pick<Context, 'call'>, options: DirectoryProviderOptions = {}): DirectoryProvider {
 const limit = options.limit ?? 25
 if (!Number.isInteger(limit) || limit < 1 || limit > 25) throw new RangeError('limit must be 1 to 25')
 async function run(query: string, exact: boolean, signal: AbortSignal): Promise<DirectoryAnswer> {
  if (signal.aborted) throw {code: 'canceled'}
  if ([...query.trim()].length < directoryMinQueryChars) throw {code: 'directory_query_too_short'}
  const params: Record<string, unknown> = {query, limit}
  if (exact) params.exact = true
  if (options.kinds) params.kinds = [...options.kinds]
  if (options.sources) params.sources = [...options.sources]
  if (options.access) params.access = true
  return answer(await ctx.call('nas.directory.search', params, {signal}), limit)
 }
 return {search: (query, signal) => run(query, false, signal), lookup: (name, signal) => run(name, true, signal)}
}
