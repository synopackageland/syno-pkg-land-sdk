// @vitest-environment jsdom
// @vitest-environment-options {"url":"https://localhost/"}
import {afterEach, beforeEach, expect, test, vi} from 'vitest'
import type {Context} from '../context'
import {bootEntryPage} from '../entry'
import {entryLocale} from './language'
import {ownAddress} from './navigate'
import {fillNotice, noticeActions} from './notice'
import {noticeStyle, noticeTemplates} from './noticePage.gen'

const entry = 'https://localhost/webman/3rdparty/ExampleApp/app/launch.html'
const root = () => document.querySelector<HTMLElement>('.dsmapp-root')!
const json = (body: unknown) => new Response(JSON.stringify(body))
const settings = (lang: string) => ({api: 'SYNO.Core.UserSettings', success: true, data: {Personal: {lang}}})
const region = (language?: string) => language ? {api: 'SYNO.Core.Region.Language', success: true, data: {language}} : {api: 'SYNO.Core.Region.Language', success: false, error: {code: 105}}

/** DSM on the page's origin: the language compound, the logout, the App CGI
 * refusing the account, and portal probes that find no alias. */
function nas(options: {lang?: string; system?: string; refusal?: string; config?: unknown} = {}) {
 return vi.fn<typeof globalThis.fetch>(async (url, init) => {
  if(options.config && init?.method === 'GET' && String(url) === 'https://localhost/webman/3rdparty/ExampleApp/config') return json(options.config)
  const body = new URLSearchParams(typeof init?.body === 'string' ? '' : init?.body as URLSearchParams | undefined)
  if(String(url).endsWith('/webapi/entry.cgi') && body.get('api') === 'SYNO.Entry.Request')
   return json({success: true, data: {result: [settings(options.lang ?? 'cht'), region(options.system)]}})
  if(String(url).endsWith('/webapi/entry.cgi') && body.get('api') === 'SYNO.API.Auth') return json({success: true})
  if(init?.method === 'GET') return new Response('', {status: 404})
  return json({success: false, error: {code: options.refusal ?? 'app_privilege_denied'}})
 })
}
const boot = (request: typeof globalThis.fetch, extra: Record<string, unknown> = {}) => {
 const navigate = vi.fn<(url: string) => void>()
 const mount = vi.fn<(root: HTMLElement, ctx: Context) => unknown>()
 return {navigate, mount, done: bootEntryPage({packageId: 'ExampleApp', build: 'b', token: 'sign-in', root: root(), fetch: request, navigate, mount, displayName: 'Example', ...extra})}
}
/** A signed-in account the App refuses: the page shows at once, without DSM. */
async function refused(request: typeof globalThis.fetch, extra: Record<string, unknown> = {}) {
 const opened = boot(request, extra)
 expect(await opened.done).toBeUndefined()
 expect(opened.mount).not.toHaveBeenCalled()
 expect(opened.navigate).not.toHaveBeenCalled()
 return opened
}
const buttons = () => Array.from(root().querySelectorAll<HTMLButtonElement>('button'))
const action = (name: string) => root().querySelector<HTMLButtonElement>(`button[data-synopkgland-action="${name}"]`)

beforeEach(() => {
 sessionStorage.clear(); localStorage.clear()
 document.body.innerHTML = '<div class="dsmapp-root"></div>'
 history.replaceState(null, '', entry)
 vi.stubGlobal('navigator', {language: 'de-DE'})
})
afterEach(() => {vi.unstubAllGlobals(); vi.restoreAllMocks()})

test.each([
 ['the account first', {account: ['cht'], dsmDefault: 'jpn', browser: 'de-DE'}, 'zh-TW'],
 ['app.status locale before its lang', {account: ['ko', 'cht'], dsmDefault: 'jpn', browser: 'de'}, 'ko'],
 ['DSM default when the account follows DSM', {account: [undefined], dsmDefault: 'jpn', browser: 'de-DE'}, 'ja'],
 ['the browser when DSM gives nothing', {account: [''], dsmDefault: undefined, browser: 'fr-CA'}, 'fr'],
 ['an account language the SDK does not ship falls through', {account: ['rus'], dsmDefault: 'ger', browser: 'fr'}, 'de'],
 ['English last', {account: ['rus'], browser: 'pt-BR'}, 'en'],
])('entryLocale: %s', (_name, sources, want) => {
 expect(entryLocale(sources)).toBe(want)
})

test('entryLocale takes the App\'s own locale as is and reads the browser by default', () => {
 expect(entryLocale({app: 'pt-BR', account: ['cht']})).toBe('pt-BR')
 expect(entryLocale({})).toBe('de')
})

test('the no-access page is in the account\'s DSM language, not the browser\'s', async () => {
 await refused(nas({lang: 'cht'}))
 expect(root().lang).toBe('zh-TW')
 expect(root().querySelector('h1')?.textContent).toBe('無法存取')
 expect(buttons().map(button => button.textContent)).toEqual(['用其他帳號登入', '回到 DSM'])
})

test('an account that follows DSM gets DSM\'s default, and the browser when DSM does not show it', async () => {
 await refused(nas({lang: 'def', system: 'jpn'}))
 expect(root().lang).toBe('ja')
 sessionStorage.clear()
 await refused(nas({lang: 'def'}))
 expect(root().lang).toBe('de')
})

test.each([['app_privilege_denied'], ['admin_required']])('%s offers another account and DSM as keyboard buttons', async refusal => {
 await refused(nas({lang: 'enu', refusal}), {entry: 'admin-only'})
 expect(root().querySelector('[role="alert"]')?.getAttribute('data-synopkgland-entry')).toBe(refusal)
 expect(buttons().map(button => [button.type, button.dataset.synopkglandAction, button.textContent])).toEqual([
  ['button', 'switch-account', 'Sign in with another account'], ['button', 'dsm', 'Back to DSM']])
 expect(root().textContent).toContain('This also signs you out of DSM in this browser')
})

test('another account: DSM\'s logout with the session\'s token, then this page\'s own path', async () => {
 const request = nas({lang: 'enu'})
 const {navigate} = await refused(request)
 action('switch-account')!.click()
 await vi.waitFor(() => expect(navigate).toHaveBeenCalledOnce())
 const logout = request.mock.calls.find(([, init]) => init?.body instanceof URLSearchParams && init.body.get('api') === 'SYNO.API.Auth')!
 expect(logout[0]).toBe('https://localhost/webapi/entry.cgi')
 expect(logout[1]).toMatchObject({method: 'POST', mode: 'same-origin', credentials: 'same-origin', redirect: 'error', headers: {'X-SYNO-TOKEN': 'sign-in'}})
 expect(Object.fromEntries(logout[1]!.body as URLSearchParams)).toEqual({api: 'SYNO.API.Auth', method: 'logout', version: '6'})
 expect(navigate).toHaveBeenCalledWith(entry)
 expect(navigate.mock.calls[0]![0]).not.toContain('sign-in')
 expect(action('switch-account')!.disabled).toBe(true)
})

test('a hostile query or hash does not choose where the sign-in comes back to', async () => {
 const hostile = `${entry}?next=https://evil.example/&returnTo=//evil.example&link=%2F%2Fevil.example#//evil.example/x`
 history.replaceState(null, '', hostile)
 const request = nas({lang: 'enu'})
 const {navigate} = await refused(request, {pageURL: hostile})
 history.replaceState(null, '', hostile)
 action('switch-account')!.click()
 await vi.waitFor(() => expect(navigate).toHaveBeenCalledOnce())
 expect(navigate).toHaveBeenCalledWith(entry)
 // A launch kept for DSM's sign-in is dropped too: the next open starts clean.
 expect(Object.keys(sessionStorage).filter(key => key.endsWith('.launch'))).toEqual([])
})

test('a logout DSM does not answer still opens the page, which then shows the account again', async () => {
 const request = nas({lang: 'enu'})
 const {navigate} = await refused(request)
 request.mockImplementation(async () => {throw new TypeError('offline')})
 action('switch-account')!.click()
 await vi.waitFor(() => expect(navigate).toHaveBeenCalledWith(entry))
})

test.each([
 ['ownAddress keeps the path only', 'https://nas:5001/notes?x=1#/a', 'https://nas:5001/notes'],
 ['a path that looks like a host stays on the origin', 'https://nas//evil.example/x?y#z', 'https://nas//evil.example/x'],
 ['credentials are dropped', 'https://u:p@nas/a/b', 'https://nas/a/b'],
])('%s', (_name, href, want) => {
 expect(ownAddress(href)).toBe(want)
 expect(new URL(ownAddress(href)).origin).toBe(new URL(href).origin)
})

test('back to DSM opens DSM\'s desktop at this origin\'s root in the same tab', async () => {
 const {navigate} = await refused(nas({lang: 'enu'}))
 action('dsm')!.click()
 await vi.waitFor(() => expect(navigate).toHaveBeenCalledWith('https://localhost/'))
})

test('on what may be the App\'s own portal port or host name, back to DSM is left out', async () => {
 await refused(nas({lang: 'enu'}), {portal: {defaultAlias: 'example'}})
 expect(buttons().map(button => button.dataset.synopkglandAction)).toEqual(['switch-account'])
 // Below the alias, or on DSM's own port, the root is DSM's desktop.
 for(const at of ['https://localhost/example/webman/3rdparty/ExampleApp/app/launch.html', 'https://localhost:5001/webman/3rdparty/ExampleApp/app/launch.html']) {
  sessionStorage.clear()
  await refused(nas({lang: 'enu'}), {portal: {defaultAlias: 'example'}, pageURL: at})
  expect(buttons().map(button => button.dataset.synopkglandAction)).toEqual(['switch-account', 'dsm'])
 }
})

test('in a DSM window the page offers neither a sign-out nor the desktop around it', async () => {
 vi.stubGlobal('top', {})
 await refused(nas({lang: 'enu'}))
 expect(buttons()).toEqual([])
 expect(root().textContent).not.toContain('signs you out')
})

test('a session DSM keeps refusing, or a sign-in DSM cannot give, can try again or go back to DSM', async () => {
 expect(noticeActions('session_required', {signedIn: false, dsm: true})).toEqual(['retry', 'dsm'])
 expect(noticeActions(undefined, {signedIn: true, dsm: false})).toEqual(['retry'])
 expect(noticeActions('app_privilege_denied', {signedIn: false, dsm: true})).toEqual(['dsm'])
 const request = vi.fn<typeof globalThis.fetch>(async () => new Response('', {status: 502}))
 await boot(request, {token: undefined}).done
 const {navigate} = boot(request, {token: undefined})
 await vi.waitFor(() => expect(action('retry')).not.toBeNull())
 expect(root().querySelector('[role="alert"]')?.getAttribute('data-synopkgland-entry')).toBe('session_required')
 expect(root().lang).toBe('de')
 action('retry')!.click()
 await vi.waitFor(() => expect(navigate).toHaveBeenCalledWith(location.href))
})

test('an App that throws while opening shows a page in its language with a way out', async () => {
 const request = vi.fn<typeof globalThis.fetch>(async (url, init) => init?.body instanceof URLSearchParams
  ? json({success: true, data: {result: [settings('krn'), region()]}})
  : json({success: true, data: {user: 'alice', admin: false, lang: 'krn', locale: 'ko'}}))
 const navigate = vi.fn<(url: string) => void>()
 await expect(bootEntryPage({packageId: 'ExampleApp', build: 'b', token: 'sign-in', root: root(), fetch: request, navigate,
  mount() {throw new Error('broken')}})).rejects.toThrow('broken')
 expect(root().querySelector('[role="alert"]')?.getAttribute('data-synopkgland-entry')).toBe('mount_failed')
 expect(root().querySelector('h1')?.textContent).toBe('이 앱을 열 수 없습니다')
 expect(buttons().map(button => button.dataset.synopkglandAction)).toEqual(['retry', 'dsm'])
})

const launcher = (icon: unknown) => ({'.url': {'SYNO.SDS.ExampleApp.Instance': {type: 'url', title: 'Example', icon, url: '/webman/3rdparty/ExampleApp/app/launch.html'}}})

test('the page is the SDK\'s notice page: a card with the App\'s icon and name, title, text and actions', async () => {
 await refused(nas({lang: 'cht', config: launcher('images/app_0123456789ab_{0}.png')}))
 const page = root().querySelector<HTMLElement>('.spl-notice-page')!
 expect(page.hasAttribute('data-light')).toBe(false)
 expect(Array.from(page.querySelector('main')!.children).map(child => child.className)).toEqual(['spl-notice-icon', 'spl-notice-app', 'spl-notice-title', 'spl-notice-text', 'spl-notice-actions', 'spl-notice-hint'])
 expect(page.querySelector('.spl-notice-app')?.textContent).toBe('Example')
 expect(page.querySelector('.spl-notice-text')?.textContent).toBe('只有管理員允許的帳號和群組才能使用「Example」。請管理員到「控制台 > 應用程式權限」，選擇「Example」並按「編輯」，允許您的帳號或群組使用')
 expect(buttons().map(button => button.className)).toEqual(['spl-btn spl-primary', 'spl-btn'])
 await vi.waitFor(() => expect(page.querySelector<HTMLImageElement>('.spl-notice-icon img')?.src).toBe('https://localhost/webman/3rdparty/ExampleApp/images/app_0123456789ab_72.png'))
 // One style sheet for the document, the one the identity gateway's pages use too.
 expect(Array.from(document.querySelectorAll('style[data-synopkgland-notice]')).map(style => style.textContent)).toEqual([noticeStyle])
 expect(root().querySelector('[style], [onclick]')).toBeNull()
})

test.each([
 ['a path outside the package', '../../../webman/evil_{0}.png'],
 ['another site', 'https://evil.example/app_{0}.png'],
 ['markup', 'images/"><img src=x onerror=alert(1)>{0}.png'],
 ['no icon', undefined],
])('an App icon from %s stays out; the SDK\'s symbol shows', async (_name, icon) => {
 await refused(nas({lang: 'enu', config: launcher(icon)}))
 await vi.waitFor(() => expect(root().querySelector('.spl-notice-icon svg')).not.toBeNull())
 expect(root().querySelector('.spl-notice-icon img')).toBeNull()
})

test('in a DSM window the page stays light, as DSM draws its windows', async () => {
 vi.stubGlobal('top', {})
 await refused(nas({lang: 'enu'}))
 expect(root().querySelector('.spl-notice-page')?.hasAttribute('data-light')).toBe(true)
})

test('fillNotice escapes nothing itself and leaves a slot without a value empty', () => {
 expect(fillNotice(noticeTemplates.hint, {text: '&lt;b&gt;'})).toBe('<p class="spl-notice-hint">&lt;b&gt;</p>')
})
