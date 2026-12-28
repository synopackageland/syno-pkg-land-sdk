import {appRefusal} from '../authorization/refusal'
import {authorizationCopy} from '../authorization/i18n'
import {identityCopy} from '../identity/i18n'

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

const BUTTON = 'min-height:44px;padding:0 16px;border-radius:6px;font:inherit;font-weight:600;cursor:pointer;border:1px solid '
const PRIMARY = `${BUTTON}#0b6bcb;background:#0b6bcb;color:#fff`
const SECONDARY = `${BUTTON}#c4c9d0;background:transparent;color:inherit`

/** The page the entry shows instead of the App: its title, why, and the ways
 * out as native buttons (keyboard and touch work as anywhere else). */
export function showEntryNotice(root: HTMLElement, notice: EntryNotice): void {
 const {code, locale, displayName} = notice
 const refusal = appRefusal({code}, locale, displayName)
 const identity = identityCopy(locale)
 const text = authorizationCopy(locale, displayName?.trim() ?? '')
 const failed = code === 'mount_failed'
 const box = document.createElement('section')
 box.setAttribute('role', 'alert')
 box.dataset.synopkglandEntry = code ?? 'auth_unavailable'
 box.style.cssText = 'max-width:32rem;margin:0 auto;padding:15vh 16px 24px;font:14px/1.5 system-ui,sans-serif'
 const title = document.createElement('h1')
 title.style.cssText = 'font-size:20px;margin:0 0 8px'
 title.textContent = refusal?.title ?? (failed ? text('entry.failed.title') : identity.failedTitle)
 const message = document.createElement('p')
 message.style.cssText = 'margin:0'
 message.textContent = refusal?.message ?? (failed ? text('entry.failed.body') : code === 'session_required' ? identity.errors.session_required : identity.errors.auth_unavailable)
 box.append(title, message)
 if(notice.actions.length) {
  const row = document.createElement('div')
  row.style.cssText = 'display:flex;flex-wrap:wrap;gap:8px;margin-top:20px'
  const buttons = notice.actions.map((action, index) => {
   const button = document.createElement('button')
   button.type = 'button'
   button.dataset.synopkglandAction = action
   button.style.cssText = index === 0 ? PRIMARY : SECONDARY
   button.textContent = action === 'switch-account' ? text('entry.switch_account') : action === 'retry' ? text('retry') : text('entry.back_to_dsm')
   button.addEventListener('click', () => {
    for(const each of buttons) each.disabled = true
    box.setAttribute('aria-busy', 'true')
    void Promise.resolve().then(() => notice.run(action)).catch(() => {}).finally(() => {
     // A navigation normally replaces the page; one that did not lets the user choose again.
     setTimeout(() => {for(const each of buttons) each.disabled = false; box.removeAttribute('aria-busy')}, 3000)
    })
   })
   return button
  })
  row.append(...buttons)
  box.append(row)
  if(notice.actions.includes('switch-account')) {
   const note = document.createElement('p')
   note.style.cssText = 'margin:8px 0 0;font-size:13px;opacity:.75'
   note.textContent = text('entry.switch_account_note')
   box.append(note)
  }
 }
 root.lang = locale
 root.replaceChildren(box)
}
