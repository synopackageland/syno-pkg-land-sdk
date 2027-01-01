// Server log: the error number (ref) on API errors and the administrator's
// detail categories. Headless; the panel is ServerLogSettings.vue.
import {format,joinSentences,uiLocale,type UiLocale} from './i18n'
import {serverLogCatalogs} from './server-log/i18n'

/** An error the App's server answered. ref is the error number of an
 * unexpected failure: the server log line carries the same number. It is
 * absent for an expected refusal (no permission, wrong input, cancelled). */
export interface ApiError {code: string; message: string; details?: unknown; ref?: string}

/** The accepted number format: two groups of four from Crockford base 32. */
export const ERROR_REF = /^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$/

/** The error number of a rejected call or a failed batch item, or undefined. */
export function errorRef(error: unknown): string | undefined {
 const ref = (error as {ref?: unknown} | null | undefined)?.ref
 return typeof ref === 'string' && ERROR_REF.test(ref) ? ref : undefined
}

/** "Error number 7K3M-Q9TD" in the locale, or '' without a number. Show it
 * after the error message wherever the App shows one. */
export function errorNumberText(error: unknown, locale: string): string {
 const ref = errorRef(error)
 return ref ? format(serverLogCatalogs[uiLocale(locale)].errorNumber, {ref}, locale) : ''
}

/** The message with its error number, one sentence after the other, joined
 * as the SDK joins sentences in the locale (joinSentences): "Could not save.
 * Error number 7K3M-Q9TD", "無法儲存。錯誤編號 7K3M-Q9TD". */
export function withErrorNumber(message: string, error: unknown, locale: string): string {
 const number = errorNumberText(error, locale)
 return number ? joinSentences([message, number], locale) : message
}

/** Standard detail category ids; the SDK labels them. */
export type StandardLogCategory = 'debug' | 'perf' | 'db' | 'outbound' | 'ai'

/** One checkbox of log.detail.status. */
export interface LogDetailCategory {
 id: string
 /** The App's labels by UI locale; absent for a standard id. */
 label?: Partial<Record<UiLocale, string>> & {en: string}
 /** The App's one-line description by UI locale; absent when it declared none. */
 description?: Partial<Record<UiLocale, string>>
 standard: boolean
 on: boolean
}

/** The result of log.detail.status and log.detail.set. */
export interface LogDetailStatus {
 categories: LogDetailCategory[]
 /** RFC 3339; absent when all are off. */
 until?: string
 remaining_seconds: number
 byte_limit: number
 bytes_used: number
}

export type LogDetailMethod = 'log.detail.status' | 'log.detail.set'

/** What the panel needs: the App's client call bound to the two SDK routes. */
export interface LogDetailAccess {
 status(): Promise<LogDetailStatus>
 /** Switch exactly these on for 30 minutes; [] switches all off now. */
 set(categories: readonly string[]): Promise<LogDetailStatus>
 locale: string
 /** The App's DSM package id: inside the DSM desktop the panel links to
  * Support Center with the package ticked for "generate logs". */
 packageId?: string
}

export function createLogDetailAccess(options: {call(method: LogDetailMethod, params: Record<string, unknown>): Promise<unknown>; locale: string; packageId?: string}): LogDetailAccess {
 return {
  status: () => options.call('log.detail.status', {}) as Promise<LogDetailStatus>,
  set: categories => options.call('log.detail.set', {categories: [...categories]}) as Promise<LogDetailStatus>,
  locale: options.locale,
  ...(options.packageId ? {packageId: options.packageId} : {}),
 }
}

/** The label of a category in the locale: the App's own, else the SDK's. */
export function logCategoryLabel(category: Pick<LogDetailCategory, 'id' | 'label'>, locale: string): string {
 const ui = uiLocale(locale)
 if(category.label) return category.label[ui] ?? category.label.en
 const m = serverLogCatalogs[ui] as Record<string, string>
 return m[`category.${category.id}`] ?? category.id
}

/** The one-line description of a category in the locale: the App's own,
 * else the SDK's for a standard id, else ''. */
export function logCategoryDescription(category: Pick<LogDetailCategory, 'id' | 'description'>, locale: string): string {
 const ui = uiLocale(locale)
 if(category.description) return category.description[ui] ?? category.description.en ?? ''
 const m = serverLogCatalogs[ui] as Record<string, string>
 return m[`categoryDescription.${category.id}`] ?? ''
}
