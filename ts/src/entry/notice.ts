import {appRefusal} from '../authorization/refusal'
import {authorizationCopy} from '../authorization/i18n'
import {identityCopy} from '../identity/i18n'
import {clientTimeout} from '../context'
import {noticeStyle, noticeTemplates} from './noticePage.gen'

/** What a page of the entry can offer: sign in again with another account
 * (an account the App refuses), open the page again, or open DSM's desktop. */
export type EntryNoticeAction = 'switch-account' | 'retry' | 'dsm'

export interface EntryNotice {
 /** An entry refusal (session_required, admin_required,
  * app_privilege_denied), mount_failed when the App could not open, else
  * DSM's sign-in was unavailable. */
 code?: string
 locale: string
 displayName?: string
 actions: readonly EntryNoticeAction[]
 /** In a DSM window: DSM draws its windows light, so the page stays light. */
 framed?: boolean
 /** The App's icon URL, read after the page shows; without one, or when it
  * does not load, the page shows the SDK's App symbol. */
 icon?: () => Promise<string | undefined>
 /** Runs the chosen action; the buttons stay disabled while it is pending. */
 run(action: EntryNoticeAction): unknown
}

/** The actions that fit a page: an account the App refuses can sign in with
 * another one; a page that could not open can open again. Both can go back
 * to DSM's desktop where the page knows that DSM is there. */
export function noticeActions(code: string | undefined, options: {signedIn: boolean; dsm: boolean}): EntryNoticeAction[] {
 const refused = code === 'app_privilege_denied' || code === 'admin_required'
 return [...(refused ? (options.signedIn ? ['switch-account' as const] : []) : ['retry' as const]), ...(options.dsm ? ['dsm' as const] : [])]
}

/** Puts each slot's value into a template of the SDK's notice page
 * (spec/notice/notice-page.html); a slot without a value stays empty. Values
 * are HTML the caller escaped. The identity gateway's fillNotice does the
 * same, so both pages have one structure. */
export function fillNotice(template: string, values: Readonly<Record<string, string>>): string {
 return template.replace(/\{\{([a-z]+)\}\}/g, (_slot, name: string) => values[name] ?? '')
}

const ESCAPES: Record<string, string> = {'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&#34;', '\'': '&#39;'}
const escape = (text: string) => text.replace(/[&<>"']/g, char => ESCAPES[char]!)

const styled = new WeakSet<Document>()
/** The notice page's style sheet, once per document: a constructed sheet,
 * which a page's style-src does not restrict, else a style element. */
function adoptNoticeStyle(doc: Document) {
 if(styled.has(doc)) return
 styled.add(doc)
 try {
  if(Array.isArray(doc.adoptedStyleSheets) && typeof CSSStyleSheet === 'function' && 'replaceSync' in CSSStyleSheet.prototype) {
   const sheet = new CSSStyleSheet()
   sheet.replaceSync(noticeStyle)
   doc.adoptedStyleSheets = [...doc.adoptedStyleSheets, sheet]
   return
  }
 } catch {/* a style element instead */}
 const style = doc.createElement('style')
 style.dataset.synopkglandNotice = ''
 style.textContent = noticeStyle
 doc.head.append(style)
}

/** The App's DSM icon (72 px) from the package's own DSM launcher config on
 * the page's origin: the App's launcher entry first, else the first entry
 * with an icon. Only a relative PNG path inside the package qualifies. */
export async function readAppIcon(request: typeof globalThis.fetch, packageBase: string, packageId: string, requestTimeout?: number): Promise<string | undefined> {
 const abort = new AbortController()
 const timer = setTimeout(() => abort.abort(), clientTimeout(requestTimeout))
 try {
  const response = await request(new URL('config', packageBase).href, {method: 'GET', mode: 'same-origin', credentials: 'same-origin', redirect: 'error', signal: abort.signal})
  if(!response.ok) return undefined
  const config = await response.json() as Record<string, Record<string, {icon?: unknown} | undefined> | undefined>
  const entries = Object.values(config ?? {}).flatMap(group => group && typeof group === 'object' ? Object.entries(group) : [])
  const own = entries.find(([id]) => id === `SYNO.SDS.${packageId}.Instance`) ?? entries.find(([, entry]) => typeof entry?.icon === 'string')
  const icon = own?.[1]?.icon
  if(typeof icon !== 'string' || !/^(?:[A-Za-z0-9_-]+\/)*[A-Za-z0-9_-]*\{0\}[A-Za-z0-9_-]*\.png$/.test(icon)) return undefined
  const url = new URL(icon.replace('{0}', '72'), packageBase)
  return url.origin === new URL(packageBase).origin && url.pathname.startsWith(new URL(packageBase).pathname) ? url.href : undefined
 } catch {return undefined}
 finally {clearTimeout(timer)}
}

/** The page the entry shows instead of the App: the SDK's notice page (the
 * identity gateway's too) with the App's icon and name, its title, why, and
 * the ways out as native buttons (keyboard and touch work as anywhere else). */
export function showEntryNotice(root: HTMLElement, notice: EntryNotice): void {
 const {code, locale} = notice
 const name = notice.displayName?.trim() ?? ''
 const refusal = appRefusal({code}, locale, name)
 const identity = identityCopy(locale)
 const text = authorizationCopy(locale, name)
 const failed = code === 'mount_failed'
 const title = refusal?.title ?? (failed ? text('entry.failed.title') : identity.failedTitle)
 const message = refusal?.message ?? (failed ? text('entry.failed.body') : code === 'session_required' ? identity.errors.session_required : identity.errors.auth_unavailable)
 const label = (action: EntryNoticeAction) => action === 'switch-account' ? text('entry.switch_account') : action === 'retry' ? text('retry') : text('entry.back_to_dsm')
 const doc = root.ownerDocument
 adoptNoticeStyle(doc)
 const template = doc.createElement('template')
 template.innerHTML = fillNotice(noticeTemplates.page, {
  page: notice.framed ? ' data-light' : '',
  icon: notice.icon ? '' : noticeTemplates.icon,
  app: escape(name),
  title: escape(title),
  text: ` data-synopkgland-entry="${escape(code ?? 'auth_unavailable')}"`,
  message: escape(message),
  actions: notice.actions.map((action, index) => fillNotice(noticeTemplates.button, {kind: index === 0 ? ' spl-primary' : '', action, label: escape(label(action))})).join(''),
  note: notice.actions.includes('switch-account') ? fillNotice(noticeTemplates.hint, {text: escape(text('entry.switch_account_note'))}) : '',
 })
 const page = template.content.firstElementChild as HTMLElement
 const box = page.querySelector<HTMLElement>('main')!
 const buttons = Array.from(page.querySelectorAll<HTMLButtonElement>('button[data-synopkgland-action]'))
 for(const button of buttons) {
  const action = button.dataset.synopkglandAction as EntryNoticeAction
  button.addEventListener('click', () => {
   for(const each of buttons) each.disabled = true
   box.setAttribute('aria-busy', 'true')
   void Promise.resolve().then(() => notice.run(action)).catch(() => {}).finally(() => {
    // A navigation normally replaces the page; one that did not lets the user choose again.
    setTimeout(() => {for(const each of buttons) each.disabled = false; box.removeAttribute('aria-busy')}, 3000)
   })
  })
 }
 if(notice.icon) {
  // The icon box keeps its size meanwhile, so nothing moves when it arrives.
  const slot = page.querySelector<HTMLElement>('.spl-notice-icon')!
  const symbol = () => {if(!slot.firstChild) slot.innerHTML = noticeTemplates.icon}
  void notice.icon().catch(() => undefined).then(src => {
   if(!src) return symbol()
   const holder = doc.createElement('template')
   holder.innerHTML = fillNotice(noticeTemplates.image, {src: escape(src)})
   const image = holder.content.firstElementChild as HTMLImageElement
   image.addEventListener('error', () => {image.remove(); symbol()}, {once: true})
   slot.replaceChildren(image)
  })
 }
 root.lang = locale
 root.replaceChildren(page)
}
