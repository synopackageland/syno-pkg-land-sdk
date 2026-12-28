import {clientTimeout} from '../context'
import {shippedUiLocale, type UiLocale} from '../i18n'

const COMPOUND = JSON.stringify([
 {api: 'SYNO.Core.UserSettings', method: 'get', version: 1},
 {api: 'SYNO.Core.Region.Language', method: 'get', version: 1},
])
type Result = {api?: unknown; success?: unknown; data?: unknown}
const code = (value: unknown) => typeof value === 'string' && /^[a-z]{3}$/.test(value) ? value : undefined

/** The DSM display languages the page's session can read (DSM codes such as
 * cht): the account's own, absent when it is "def" (follow DSM), and DSM's
 * system default, absent when it is "def" (follow the browser) or the account
 * may not read it (users outside administrators get DSM error 105). */
export type DsmLanguages = {account?: string; system?: string}

/** The DSM languages read on DSM's own origin with the page's session in one
 * compound request; undefined when the account's own setting could not be
 * read. Display information, never an authorization. */
export async function readDsmLanguages(request: typeof globalThis.fetch, webApi: string, token: string, requestTimeout?: number): Promise<DsmLanguages | undefined> {
 const abort = new AbortController()
 const timer = setTimeout(() => abort.abort(), clientTimeout(requestTimeout))
 try {
  const response = await request(webApi, {method: 'POST', mode: 'same-origin', credentials: 'same-origin', redirect: 'error', cache: 'no-store', signal: abort.signal,
   headers: {'Content-Type': 'application/x-www-form-urlencoded', 'X-SYNO-TOKEN': token},
   body: new URLSearchParams({api: 'SYNO.Entry.Request', method: 'request', version: '1', stop_when_error: 'false', compound: COMPOUND})})
  const reply = response.ok ? await response.json() as {success?: unknown; data?: {result?: unknown}} : undefined
  const results: Result[] = reply?.success === true && Array.isArray(reply.data?.result) ? reply.data.result : []
  const found = (api: string) => results.find(result => result?.api === api && result.success === true)?.data as Record<string, unknown> | undefined
  const settings = found('SYNO.Core.UserSettings')
  if(!settings) return undefined
  const personal = code((settings.Personal as {lang?: unknown} | undefined)?.lang)
  const system = code(found('SYNO.Core.Region.Language')?.language)
  return {...(personal && personal !== 'def' ? {account: personal} : {}), ...(system && system !== 'def' ? {system} : {})}
 } catch {return undefined}
 finally {clearTimeout(timer)}
}

/** app.status's dsmLanguage hint: the account's language, else the system
 * language; '' means DSM follows the browser; undefined means unreadable. */
export function dsmLanguageHint(languages: DsmLanguages | undefined): string | undefined {
 return languages && (languages.account ?? languages.system ?? '')
}

/** The signed-in user's DSM display language as app.status's hint (see
 * readDsmLanguages and dsmLanguageHint). */
export async function readDsmLanguage(request: typeof globalThis.fetch, webApi: string, token: string, requestTimeout?: number): Promise<string | undefined> {
 return dsmLanguageHint(await readDsmLanguages(request, webApi, token, requestTimeout))
}

/**
 * The one language decision of the entry, for the App and for every page the
 * entry shows itself (no access, administrators only, session, unavailable,
 * could not open). In order:
 * 1. the account's language: the locale app.status answered (the backend's
 *    own decision, or the App's api.AppLanguage, taken as is), else the
 *    account's DSM display language (app.status's lang, or the account's own
 *    DSM setting the page read);
 * 2. DSM's default, the system language, as far as the page can read it: with
 *    a session, and only for administrators (DSM shows nothing of it without
 *    a session);
 * 3. the browser.
 * A DSM language without a locale the SDK ships is skipped, as app.status
 * skips it; English is the last resort.
 */
export function entryLocale(sources: {app?: string; account?: readonly (string | undefined)[]; dsmDefault?: string; browser?: string}): string {
 if(sources.app) return sources.app
 const browser = 'browser' in sources ? sources.browser : globalThis.navigator?.language
 for(const tag of [...sources.account ?? [], sources.dsmDefault, browser]) {
  const locale = tag ? shippedUiLocale(tag) : undefined
  if(locale) return locale
 }
 return 'en' satisfies UiLocale
}
