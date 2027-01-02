<script setup lang="ts">
// DSM-style shell: navigation and one page. The sidebar names the page, so
// the page draws no title of its own unless it asks for one (header: true); a
// visually hidden h1 still names it, and its actions sit in a bar above the
// page. The navigation, that bar, a page's tabs and a settings footer stay in
// place: only the content scrolls. A page the default slot renders stays
// mounted (v-show) so provider leases and job polling keep running while the
// user moves between pages; a page's own component is rendered only while it
// is the current page.
import {computed, getCurrentInstance, provide, ref, shallowRef, useTemplateRef, watch, watchEffect, type FunctionalComponent} from 'vue'
import {CircleUser, LogOut} from '@lucide/vue'
import {AppLayout, AppRoot, AppSidebar, AppSidebarUser, AppTabBar, AppToolbar, Button, Callout, Dialog, IconButton, ConfigProvider, LoadingArea, PageContent, PageHeader, ensureDeviceViewport, type AppSidebarItem, type DropdownMenuEntry, type WideLayout} from '@synopackageland/ui'
import {isFullPage, type ShellContext} from '../context'
import {appRefusal} from '../authorization/refusal'
import type {IdentitySession} from '../identity/session'
import {shellCopy} from './i18n'
import {collapsePortalHeader, fitPortalHeader, readPortalChrome, watchPortalName, type PortalChrome} from './portal-chrome'
import {uiLocale} from '../i18n'
import {hasContent, rendersContent, rendersOwnContent, watchContent} from './slot-content'
import type {ShellPage} from './pages'
import {phoneTabItems, resolvePages, sidebarGroups, type AppShellDenied, type AppShellGroup, type AppShellPage, type AppShellPageEntry, type AppShellPageSurface} from './app-pages'
import ExecutorNotice from '../delegate/ExecutorNotice.vue'
import UiUpdateNotice from './UiUpdateNotice.vue'
import ShellPhone from './ShellPhone.vue'
import {PageActionsTarget} from './page-actions'
import {PageInfoTarget, ShellLocale} from './page-info'
import {entryKeys, PageMetaMenu, PageMetaTarget} from './page-meta'
import {ShellPageKey} from './shell-page'
import {ExecutorNoticeHoldKey, createNoticeHolds} from './notice-hold'
import {narrowSidebarSupported, sidebarExtrasSupported, warnUnsupported} from './ui-support'

const props = withDefaults(defineProps<{
  locale: string
  modelValue: string
  pages: readonly AppShellPageEntry[]
  /**
   * Sidebar sections the App declares: a page whose `group` is one's key sits
   * in it. Its other fields (label, actions, scroll, narrow with UI 0.25.77)
   * reach AppSidebar unchanged; a declared section is drawn even without a page.
   */
  groups?: readonly AppShellGroup[]
  // A full page (Portal/standalone) takes the web layout, a device-width
  // viewport and the account from it; a DSM window keeps its own. Both take
  // the brand: a window narrowed to the mobile layout shows it in the phone
  // drawer, where AppLayout would otherwise show DSM's document.title. With
  // ctx.executor, every page shows ExecutorNotice while it is not approved;
  // with ctx.uiUpdate, UiUpdateNotice once the installed UI replaced this page's.
  ctx?: ShellContext
  wideLayout?: WideLayout
  /** Forwarded to AppLayout; omitted keeps its sidebar default. */
  navigation?: 'sidebar' | 'top'
  /** Forwarded to AppLayout; false keeps the phone bars visible throughout the App. */
  hideOnScroll?: boolean
  /** Override the phone bar title; omitted keeps the current page title. */
  title?: string
  /** Phone bar actions, forwarded to AppLayout; emits headerAction on selection. */
  headerActions?: DropdownMenuEntry[]
  sidebarStorageKey?: string
  /**
   * Forwarded to AppLayout (UI 0.25.77 or later; an older UI keeps its
   * sidebar): a DSM window's sidebar can narrow to icons, with its button at
   * the sidebar's foot. sidebarStorageKey remembers the choice.
   */
  sidebarCollapsible?: boolean
  /** Forwarded to AppLayout: a DSM window narrower than this (px) starts with the narrow sidebar. */
  sidebarCollapseBelow?: number
  /** Forwarded to AppLayout (v-model:sidebar-collapsed); unbound, AppLayout keeps it itself. */
  sidebarCollapsed?: boolean
  brandName?: string
  brandIcon?: string
  // An App's own pages start at the top; this keeps the scroll position instead.
  // A shell of only the built-in pages always keeps it, as it always did.
  keepScroll?: boolean
  pageWidth?: 'fill' | 'readable' | (string & {})
  /** Forwarded to both PageContent branches; omitted keeps the UI default. */
  pageSurface?: AppShellPageSurface
  // The account may not use the App: one page says so in place of the App's pages.
  denied?: boolean | AppShellDenied
  /**
   * The App's own standalone session (`createSession`). While it has a
   * signed-in user, the shell's account row shows that user and its sign-out
   * ends the session (`logout()`); the App's `denied` page then asks to sign in
   * again. Without it, or while nobody is signed in, the row stays as before.
   */
  session?: Pick<IdentitySession, 'subject' | 'logout'>
  // Wraps the shell in an app-local AppRoot, with the UI's locale. In a DSM window its dialogs may
  // leave the window, and a press on one brings the window to the front.
  appRoot?: boolean
  /** Forwarded to AppRoot with app-root. Leave unset in a DSM window: DSM draws it light.
   * Only the App's own full page (Portal or own tab) may follow prefers-color-scheme. */
  colorScheme?: 'light' | 'dark'
  // The App's first reads are still loading: the sidebar and page title stand,
  // the page body shows a loading area and the App's actions wait for them.
  loading?: boolean
  /** Where #accessory goes off a phone: 'bottom' (default), the layout's bottom row; 'notices', after the page's notices at its top. A phone keeps it above the tab bar. */
  accessoryDesktop?: 'bottom' | 'notices'
  /**
   * 'auto' (default): on a phone outside a DSM window, a bottom tab bar lists
   * the sidebar's pages (icon and title; More opens the drawer). 'none': no tab bar,
   * the drawer is the navigation. A tabbar slot the App fills always wins.
   */
  phoneTabs?: 'auto' | 'none'
  /**
   * Forwarded to AppLayout with the #aside slot: 'wide' also docks an open
   * aside beside the page in a DSM window at least 960px wide (UI 0.25.10 or
   * later); omitted keeps the UI default, docking in the web layout only.
   */
  asideDock?: 'web' | 'wide'
}>(), {hideOnScroll: undefined, phoneTabs: 'auto', asideDock: undefined, sidebarCollapsible: undefined, sidebarCollapsed: undefined})
/**
 * The #aside region's state and open width (AppLayout's v-model:aside and
 * v-model:aside-width); bind them to useAsidePreference to keep them.
 */
const asideState = defineModel<'open' | 'collapsed' | 'expanded'>('aside', {default: 'collapsed'})
const asideWidth = defineModel<number>('asideWidth', {default: 380})
const emit = defineEmits<{
  'update:modelValue': [value: string]; brand: [event: MouseEvent]; headerAction: [key: string]
  /** An entry of a page's sidebar `menu` was picked (UI 0.25.77 or later). */
  itemAction: [page: AppShellPage, key: string]
  /** A heading button (`actions`) of a declared section was pressed (UI 0.25.77 or later). */
  groupAction: [group: AppShellGroup, key: string]
  'update:sidebarCollapsed': [value: boolean]
}>()
// Apps can use @brand.prevent to replace the default home selection.
function onBrand(event: MouseEvent) {
  emit('brand', event)
  const first = pages.value[0]
  if(!event.defaultPrevented && first) emit('update:modelValue', first.id)
}
const copy = computed(() => shellCopy(props.locale))
const pages = computed(() => resolvePages(props.pages, copy.value))
const groups = computed(() => sidebarGroups(pages.value, props.groups))
function onItemAction(item: AppSidebarItem, key: string) {
  const target = pages.value.find(page => page.id === item.key)
  if(target) emit('itemAction', target, key)
}
function onGroupAction(id: string, key: string) {
  const group = props.groups?.find(group => group.key === id)
  if(group) emit('groupAction', group, key)
}
// The narrow sidebar's props reach AppLayout only when the App sets one (or
// listens), so a shell that uses none passes AppLayout what it always did, and
// only to an AppLayout that has them: an older UI says so once instead.
const instance = getCurrentInstance()
const narrowSupported = narrowSidebarSupported()
// Read on each render: a listener is a vnode prop, not reactive.
function sidebarLayout() {
  const forwarded: Record<string, unknown> = {}
  if(props.sidebarCollapsible !== undefined) forwarded.sidebarCollapsible = props.sidebarCollapsible
  if(props.sidebarCollapseBelow !== undefined) forwarded.sidebarCollapseBelow = props.sidebarCollapseBelow
  if(props.sidebarCollapsed !== undefined) forwarded.sidebarCollapsed = props.sidebarCollapsed
  if(Object.keys(forwarded).length || instance?.vnode.props?.['onUpdate:sidebarCollapsed']) forwarded['onUpdate:sidebarCollapsed'] = (value: boolean) => emit('update:sidebarCollapsed', value)
  if(narrowSupported || !Object.keys(forwarded).length) return forwarded
  warnUnsupported('a narrow sidebar (sidebar-collapsible, sidebar-collapse-below, v-model:sidebar-collapsed)')
  return {}
}
// Row menus, marks and heading buttons an older AppSidebar ignores (it still
// draws the rows): the App is told once.
if(!sidebarExtrasSupported()) watchEffect(() => {
  if(pages.value.some(page => page.menu !== undefined || page.mark !== undefined) || props.groups?.some(group => group.actions?.length || group.scroll || group.narrow))
    warnUnsupported('sidebar row menus and marks, and section actions, scroll and narrow')
})
const current = computed(() => pages.value.find(page => page.id === props.modelValue))
// The tab bar a phone shows when the App fills no tabbar slot: the sidebar's
// pages, at least two of them (one page needs no navigation).
const tabItems = computed(() => phoneTabItems(groups.value))
const page = current
// The navigation item the sidebar, the top navigation and the phone tab bar
// select: the page's own, or the one its navItem names. A press on it emits
// that page's id (the UI's items emit even on the selected item), so it opens.
const navKey = computed(() => current.value?.navItem ?? props.modelValue)
// 'shown': the shell's PageHeader (header: true; hidden on a phone's tab page). 'hidden', the default: a
// visually hidden title. 'own': the page draws its own header (header: false).
const headerMode = computed(() => page.value?.header === true ? (untitledTab.value ? 'hidden' : 'shown') : page.value?.header === false ? 'own' : 'hidden')
// A page fills the height when it says so, while it loads, or when it shows a
// SettingsPage or a SectionTabs fill: their tabs and footer stay and only their
// body scrolls. fill: false keeps the page scrolling as a whole.
const content = useTemplateRef<HTMLElement>('contentEl')
const detected = ref({fill: false, footer: false, bar: false})
watchEffect(onCleanup => {
  const element = content.value
  if(!element) return
  onCleanup(watchContent(element, next => {
    if(next.fill !== detected.value.fill || next.footer !== detected.value.footer || next.bar !== detected.value.bar) detected.value = next
  }))
}, {flush: 'post'})
const fill = computed(() => !!props.loading || page.value?.fill === true || (page.value?.fill !== false && detected.value.fill))
// No end space under a settings footer, nor under a fill page's own docked bar
// (its last element is a UI footer bar or marked data-ui-page-bar): the bar is
// the bottom edge. A page that scrolls as a whole keeps the space.
const flush = computed(() => detected.value.footer || (fill.value && !props.loading && detected.value.bar))
const title = computed(() => page.value?.title ?? copy.value[props.modelValue as ShellPage] ?? copy.value.status)
// The phone bar names the current page. A page that draws its own header names
// itself: AppLayout reads that PageHeader's title.
const barTitle = computed(() => headerMode.value === 'own' ? undefined : title.value)
const scroller = useTemplateRef<{$el: HTMLElement}>('scrollerEl')
const ownPages = computed(() => props.pages.some(page => typeof page !== 'string'))
watch(() => props.modelValue, () => {
  if(ownPages.value && !props.keepScroll && scroller.value) scroller.value.$el.scrollTop = 0
}, {flush:'post'})
const slots = defineSlots<{
  default?: (scope: {page: string; phone: boolean}) => unknown
  actions?: (scope: {page: string; phone: boolean}) => unknown
  // Beside the page title, such as when a page was last scanned.
  meta?: (scope: {page: string; phone: boolean}) => unknown
  toolbar?: (scope: {page: string; phone: boolean}) => unknown
  notices?: (scope: {page: string; phone: boolean}) => unknown
  /** Forwarded only when supplied, so AppLayout retains its menu fallback. */
  tabbar?: (scope: {page: string; phone: boolean}) => unknown
  /** Bottom bar forwarded to AppLayout; requires a UI that supports the accessory slot. */
  accessory?: (scope: {page: string; phone: boolean}) => unknown
  /** The right side region forwarded to AppLayout (an AsidePanel), on every page; its scope is AppLayout's. */
  aside?: (scope: {state: 'open' | 'collapsed' | 'expanded'; overlay: boolean; width: number; presentation: 'mobile' | 'window' | 'web'}) => unknown
  'sidebar-footer'?: (scope: {phone: boolean}) => unknown
  /**
   * The App's main action ("New meeting", an AppSidebarButton) at the top of
   * the sidebar, forwarded to AppLayout's slot of the same name with its
   * scope: `collapsed` in the narrow column, `phone` at the top of the phone
   * drawer. Needs a UI with that slot; without the slot nothing changes.
   */
  'sidebar-header'?: (scope: {collapsed: boolean; phone: boolean}) => unknown
  denied?: (scope: {phone: boolean}) => unknown
}>()
const denied = computed<AppShellDenied | undefined>(() => props.denied === true ? {} : props.denied || undefined)
const refusal = computed(() => appRefusal(denied.value, props.locale, props.brandName ?? props.ctx?.displayName))
const fullPage = computed(() => props.ctx !== undefined && isFullPage(props.ctx))
const pageCtx = computed(() => fullPage.value ? props.ctx : undefined)
// An account without a name (no signed-in user) shows no sidebar user.
// Without app-root the shell renders as it is, inside the App's own root.
const Bare: FunctionalComponent = (_, {slots}) => slots.default?.()
const inWindow = computed(() => props.ctx !== undefined && !fullPage.value)
function toFront() {props.ctx?.host?.activateWindow?.()}
const layout = useTemplateRef<{$el: HTMLElement}>('layoutEl')
// What AppLayout shows on a phone, read from its markup: the phone signal, the
// key of the tab bar's current tab, its own top bar (with Back on a sub-page)
// and bars hidden on scroll. A UI without the phone shell reads none.
interface PhoneShell {phone: boolean; mobile: boolean; tab: string | undefined; bar: boolean; back: boolean; pageActions: boolean; barsHidden: boolean}
const noPhoneShell: PhoneShell = {phone:false,mobile:false,tab:undefined,bar:false,back:false,pageActions:false,barsHidden:false}
const phoneShell = ref<PhoneShell>(noPhoneShell)
const currentTab = '[data-ui-tab-bar-item][aria-current="page"]'
function pageActionsRender(slot: Element | null | undefined): boolean {
  return !!slot && rendersOwnContent(slot, '.app-page-slot')
}
function readPhoneShell(root: HTMLElement): PhoneShell {
  const column = Array.from(root.children).find(child => child.hasAttribute('data-ui-layout-main'))
  const chrome = column ? Array.from(column.children).filter(child => child.tagName !== 'MAIN') : []
  // A bar AppLayout keeps hidden (an empty bar on a tab page) is not drawn.
  const navigation = chrome.find(child => child.hasAttribute('data-ui-mobile-navigation'))
  const bar = navigation && !(navigation as HTMLElement).hidden ? navigation : undefined
  return {
    phone: root.hasAttribute('data-ui-phone'),
    // The mobile layout, phone or narrow window: where PageMeta's menu takes the place of its controls.
    mobile: root.getAttribute('data-ui-layout-mode') === 'mobile',
    // Only a tab drawn in the bar counts: More (a page under it) is not a tab item.
    tab: chrome.map(child => child.matches(currentTab) ? child : child.querySelector(currentTab)).find(item => item)?.getAttribute('data-ui-tab-bar-item') ?? undefined,
    bar: !!bar,
    back: !!bar?.querySelector('[data-ui-mobile-back]'),
    // A page's actions (the App's actions slot, PageActions) claim the bar,
    // shown or not: AppLayout then draws it. Only what they render counts,
    // as for the page bar: the shell's own empty wrapper (a page with only
    // a sticky FormActions at the bottom) claims nothing. This says what the
    // bar holds (also an App's own PageHeader actions) and feeds only the bar
    // and the account; where the shell's actions go never reads it.
    pageActions: pageActionsRender(navigation?.querySelector('[data-ui-mobile-page-actions]')),
    barsHidden: root.hasAttribute('data-ui-bars-hidden'),
  }
}
watch(layout, (component, _, onCleanup) => {
  const root = component?.$el
  if(!(root instanceof HTMLElement)) {phoneShell.value = noPhoneShell;return}
  const read = () => {
    const next = readPhoneShell(root)
    const now = phoneShell.value
    if((Object.keys(next) as (keyof PhoneShell)[]).some(key => next[key] !== now[key])) phoneShell.value = next
  }
  read()
  const observer = new MutationObserver(read)
  // One observe call: observing the same node again replaces its options.
  observer.observe(root, {attributes: true, attributeFilter: ['data-ui-phone', 'data-ui-layout-mode', 'data-ui-bars-hidden', 'aria-current', 'hidden'], childList: true, subtree: true})
  onCleanup(() => observer.disconnect())
}, {flush: 'post', immediate: true})
// A phone outside a DSM window (a full page or no ctx) draws no title, App
// icon or brand in the bar on one of the tab bar's pages (phone-bar-title
// "none"): the tab bar already says where the user is. The drawer keeps the
// brand and screen readers the title; AppLayout hides the bar while it holds
// nothing. A sub-page keeps its Back, title and actions. A tab page is the page
// whose own tab is current: a page outside the tab bar (a detail or live page)
// keeps its title bar even while the App marks a tab current.
const autoTabs = computed(() => props.phoneTabs !== 'none' && !inWindow.value && tabItems.value.length > 1)
// A page shown under another page's item (navItem) is not a tab page, also
// before the tab bar's markup follows a navItem that just changed.
const phoneTab = computed(() => phoneShell.value.phone && !inWindow.value && navKey.value === props.modelValue && phoneShell.value.tab !== undefined && phoneShell.value.tab === props.modelValue)
// A tab page that opts in (phoneTitle: true, a live screen) keeps its title bar.
const untitledTab = computed(() => phoneTab.value && page.value?.phoneTitle !== true)
const portalChrome = ref<PortalChrome>({brand:false,user:false})
// Where DSM draws no account (ui.banner: hidden), the shell's account also signs
// out: in a DSM window, and on a page of its own on DSM's origin (the entry
// page, a portal alias, a short path), whose host reports dsmStandalone. A
// page outside DSM and a native shell, which keeps its own sign-in, do not.
const sessionUser = computed(() => pageCtx.value ? props.session?.subject.value : undefined)
// The account the row names: the App's own signed-in user, else the DSM one.
const accountUser = computed(() => {
  const signedIn = sessionUser.value
  if(!signedIn) return pageCtx.value?.user
  const dsm = pageCtx.value?.user
  return {name: signedIn.user, isAdmin: dsm?.name === signedIn.user && !!dsm.isAdmin}
})
const canSignOut = computed(() => {
  if(sessionUser.value) return true
  const host = pageCtx.value?.host
  if (typeof host?.signOut !== 'function') return false
  const platform = host.platform()
  return platform.host === 'dsm' || (platform.host === 'standalone-web' && platform.dsmStandalone === true)
})
// One sign-out for both: the App's own session when someone is signed in to
// it, else DSM's. A refused logout leaves the user signed in and the row there.
function signOut() {
  accountOpen.value = false
  if(sessionUser.value) void props.session!.logout().catch(() => {})
  else pageCtx.value?.host?.signOut?.()
}
// A page's PageMeta menus lead the bar's "…" in the mobile layout, before the App's actions.
interface MetaMenu {entries: () => readonly DropdownMenuEntry[]; select: (key: string) => void}
const metaMenus = shallowRef<readonly MetaMenu[]>([])
const metaShown = computed(() => phoneShell.value.mobile ? metaMenus.value.filter(menu => menu.entries().length) : [])
const metaEntries = computed<DropdownMenuEntry[]>(() => metaShown.value.flatMap((menu, index) => [
  ...(index ? [{type: 'separator', key: `synopkgland-page-meta-separator-${index}`} as const] : []),
  ...menu.entries(),
]))
const appActions = computed<DropdownMenuEntry[]>(() => {
  const own = props.headerActions ?? []
  if(!metaEntries.value.length) return own
  return own.length ? [...metaEntries.value, {type: 'separator', key: 'synopkgland-page-meta-separator'}, ...own] : metaEntries.value
})
// Whether AppLayout draws its top bar, leaving the account out of it.
const barWithoutAccount = computed(() => !untitledTab.value || appActions.value.length > 0 || phoneShell.value.back || phoneShell.value.pageActions)
// On a phone the account joins the one top bar: always where DSM shows no
// account, and in DSM's portal while the App's bar takes the place of DSM's
// header (which then shows no account). Never a second account control.
const accountMergeable = computed(() => phoneShell.value.phone && !!accountUser.value?.name && canSignOut.value)
const accountInBar = computed(() => accountMergeable.value && (!portalChrome.value.user || barWithoutAccount.value))
const accountKey = 'synopkgland-shell-account'
const accountOpen = ref(false)
// With the App's actions the account follows them in "…"; alone, it is the bar's account icon.
const barActions = computed<DropdownMenuEntry[]>(() => {
  if(!accountInBar.value) return appActions.value
  const account: DropdownMenuEntry = {key: accountKey, label: accountUser.value?.name ?? copy.value.account, icon: CircleUser}
  return appActions.value.length ? [...appActions.value, {type: 'separator', key: `${accountKey}-separator`}, account] : [account]
})
function onHeaderAction(key: string) {
  const meta = metaShown.value.find(menu => entryKeys(menu.entries()).includes(key))
  if(meta) meta.select(key)
  else if(key === accountKey && accountInBar.value) accountOpen.value = true
  else emit('headerAction', key)
}
watch(accountInBar, shown => {if(!shown) accountOpen.value = false})
// Whether the page has a phone bar: what the App gives AppLayout to draw (a
// title, actions, Back or the account), not whether the bar is drawn now. The
// header gives way to that bar; the bar's content never depends on the header
// being hidden (readPortalChrome reads DSM's header as DSM shows it), so the
// decision cannot undo itself.
const phoneBar = computed(() => barWithoutAccount.value || accountInBar.value)
// Set while the header was placed in the current frame: a run that follows in
// the same frame (this watcher again, through a ref the last run changed)
// waits for the next one.
let placed = false
// The next frame (a timer where the window draws none, as in jsdom).
function onFrame(view: Window, run: () => void): () => void {
  if(typeof view.requestAnimationFrame === 'function') {const id = view.requestAnimationFrame(run);return () => view.cancelAnimationFrame(id)}
  const id = view.setTimeout(run, 0);return () => view.clearTimeout(id)
}
watch([fullPage,layout,accountMergeable,phoneBar,flush], (_, __, onCleanup) => {
  const root=layout.value?.$el
  if(!fullPage.value || !root) {portalChrome.value={brand:false,user:false};return}
  let undoFit=()=>{}, undoCollapse=()=>{}, frame: (() => void) | undefined
  const view=root.ownerDocument.defaultView
  const apply=()=>{
    if(view && !placed) {placed=true;onFrame(view,()=>{placed=false})}
    const next=readPortalChrome(root)
    if(next.brand!==portalChrome.value.brand || next.user!==portalChrome.value.user) portalChrome.value=next
    // In the UI's mobile layout DSM's header keeps only the App icon and an account icon.
    undoFit=fitPortalHeader(root, root.getAttribute('data-ui-layout-mode')==='mobile')
    // On a phone the App's own top bar takes the header's place, and the
    // header hides with the App's bars on scroll: one top bar at a time. The
    // bar takes it only when it can hold the account DSM's header shows. The
    // UI decides when the bars hide (its gesture velocity and thresholds);
    // the header follows that decision only where the App's content moves
    // with the bars (data-ui-bars-overlay). A page whose bottom edge is a
    // docked bar or a settings footer (flush) keeps the header, so the bar
    // stays at the bottom of the page.
    const shell=readPhoneShell(root)
    const bar=phoneBar.value && (accountMergeable.value || !next.user)
    const hides=shell.barsHidden && root.hasAttribute('data-ui-bars-overlay') && !flush.value
    undoCollapse=collapsePortalHeader(root, !shell.phone ? false : bar ? 'bar' : hides ? 'scroll' : 'shown')
    // What the lines above changed in the page is not news to read again.
    mode.takeRecords();observer.takeRecords()
  }
  // The first change in a frame is answered at once, so the header moves in
  // the same frame as the App's bars. Later changes in that frame (one that
  // answers the SDK's own, from DSM or the App) are read once, in the next
  // frame: the header is placed at most once a frame and never holds the
  // main thread.
  const read=()=>{
    if(frame) return
    if(!view || !placed) {apply();return}
    frame=onFrame(view,()=>{frame=undefined;apply()})
  }
  const mode=new MutationObserver(read)
  mode.observe(root,{attributes:true,attributeFilter:['data-ui-layout-mode','data-ui-phone','data-ui-bars-hidden','data-ui-bars-overlay']})
  // The App's own top bar comes and goes as the page changes.
  const column=Array.from(root.children).find(child=>child.hasAttribute('data-ui-layout-main'))
  if(column) mode.observe(column,{childList:true})
  // DSM finishes its header after mounting the App. Watch host changes too;
  // ignore mutations inside the App to avoid observing our own rendering.
  const observer=new MutationObserver(records=>{
    if(records.some(record=>!root.contains(record.target))) read()
  })
  observer.observe(root.ownerDocument.body,{subtree:true,childList:true,attributes:true,attributeFilter:['class','style','hidden'],characterData:true})
  read()
  // At wider layouts a long App name ends before DSM's account button.
  const stopName=watchPortalName(root)
  view?.addEventListener('resize',read)
  onCleanup(()=>{frame?.();observer.disconnect();mode.disconnect();view?.removeEventListener('resize',read);undoFit();undoCollapse();stopName()})
}, {flush:'post',immediate:true})
const user = computed(() => !portalChrome.value.user && !accountInBar.value && accountUser.value?.name ? accountUser.value : undefined)
// A page component's PageActions render into the header (or the page bar), before the App's actions.
provide(PageActionsTarget, useTemplateRef<HTMLElement>('page-actions'))
// A page component's PageInfo renders on the title line (or the page bar), before the App's meta.
provide(PageInfoTarget, useTemplateRef<HTMLElement>('page-info'))
// A page component's PageMeta renders at the start of the bar (or the title line), before its PageInfo.
provide(PageMetaTarget, useTemplateRef<HTMLElement>('page-meta'))
provide(PageMetaMenu, {
  collapsed: computed(() => phoneShell.value.mobile),
  register(entries, select) {
    const menu: MetaMenu = {entries, select}
    metaMenus.value = [...metaMenus.value, menu]
    return () => {metaMenus.value = metaMenus.value.filter(other => other !== menu)}
  },
})
provide(ShellLocale, computed(() => props.locale))
provide(ShellPageKey, current)
// A page that shows the executor's approval itself (AppSettingsPage's visible
// tab) holds the shell's notice back on that page only.
const noticeHolds = createNoticeHolds()
provide(ExecutorNoticeHoldKey, noticeHolds)
const noticeHeld = computed(() => [...noticeHolds.values()].some(page => page === undefined || page === props.modelValue))
// The notices block shows by what its slot renders: a notice component that
// renders nothing passes the slot a vnode all the same.
const noticesBlock = useTemplateRef<HTMLElement>('notices')
const noticesEmpty = ref(true)
watchEffect(onCleanup => {
  const block = noticesBlock.value
  if(!block) return
  const read = () => {noticesEmpty.value = !rendersContent(block)}
  read()
  const observer = new MutationObserver(read)
  observer.observe(block, {childList: true, subtree: true, characterData: true})
  onCleanup(() => observer.disconnect())
}, {flush: 'post'})
// The page bar holds the actions and notes of a page without the shell's
// header; it shows only while one of them renders something.
const pageBar = useTemplateRef<HTMLElement>('page-bar')
// The shell's own wrapper of the page's actions (PageActions and the actions
// slot). On a phone the UI moves this one element between the page bar and
// its top bar; an observer on the element itself follows it wherever it is,
// so whether the page has actions never depends on where they are now.
const pageActionsWrap = useTemplateRef<HTMLElement>('page-bar-actions')
// Whether the page's actions render something: the shell's own empty
// wrappers (a page with only a sticky FormActions at the bottom) do not.
const pageActions = ref(false)
watchEffect(onCleanup => {
  const wrap = pageActionsWrap.value
  if(!wrap) {pageActions.value = false; return}
  const read = () => {pageActions.value = pageActionsRender(wrap)}
  read()
  const observer = new MutationObserver(read)
  observer.observe(wrap, {childList: true, subtree: true, characterData: true})
  onCleanup(() => observer.disconnect())
}, {flush: 'post'})
const pageBarMeta = ref(false)
// Whether the actions are in the page bar now. Only the bar's own visibility
// reads it: hiding the page bar never moves the actions.
const pageBarHoldsActions = ref(false)
watchEffect(onCleanup => {
  const bar = pageBar.value
  if(!bar) {pageBarMeta.value = false; pageBarHoldsActions.value = false; return}
  const read = () => {
    const meta = bar.querySelector('.app-page-meta')
    pageBarMeta.value = !!meta && rendersOwnContent(meta, '.app-page-slot')
    pageBarHoldsActions.value = !!pageActionsWrap.value && bar.contains(pageActionsWrap.value)
  }
  read()
  const observer = new MutationObserver(read)
  observer.observe(bar, {childList: true, subtree: true, characterData: true})
  onCleanup(() => observer.disconnect())
}, {flush: 'post'})
const pageBarEmpty = computed(() => !pageBarMeta.value && !(pageActions.value && pageBarHoldsActions.value))
// On a phone the UI moves the toolbar's actions into its top bar and draws
// the bar for them, even when they hold only the shell's empty wrappers. They
// stay in the page bar, hidden, until they render something. This reads only
// what the actions render, never where they are, so the move it causes
// cannot change it.
const toolbarPhoneActions = computed(() => pageActions.value ? undefined : 'inline' as const)
// Without one a phone lays a full page out ~980px wide and never reaches the mobile layout.
watchEffect(onCleanup => {if(fullPage.value) onCleanup(ensureDeviceViewport())})
</script>

<template>
  <component :is="appRoot ? AppRoot : Bare" v-bind="appRoot ? {modalScope: 'app', dialogBounds: inWindow ? 'viewport' : 'app', colorScheme, style: 'height: 100%;', onActivate: toFront} : {}">
  <component :is="appRoot ? ConfigProvider : Bare" v-bind="appRoot ? {locale: uiLocale(locale)} : {}">
  <ShellPhone v-slot="{phone}">
  <PageContent v-if="denied" class="app-denied" :width="pageWidth" :surface="pageSurface">
    <PageHeader v-if="denied.header !== false" :title="denied.title ?? refusal?.title ?? copy.deniedTitle" />
    <slot name="denied" :phone="phone"><Callout tone="danger"><span role="alert">{{ denied.message ?? refusal?.message ?? copy.deniedMessage }}</span></Callout></slot>
  </PageContent>
  <AppLayout v-else ref="layoutEl" :class="['app-shell', {'app-shell-fill': fill, 'app-shell-portal-brand': portalChrome.brand}]" min-height="0" :wide-layout="wideLayout ?? (fullPage ? 'web' : 'window')" :sidebar-storage-key="sidebarStorageKey" v-bind="sidebarLayout()"
    :navigation="navigation" :hide-on-scroll="hideOnScroll" :title="props.title ?? barTitle" :phone-bar-title="untitledTab ? 'none' : 'auto'" :header-actions="barActions" @header-action="onHeaderAction" :brand-name="brandName ?? ctx?.displayName" :brand-icon="brandIcon ?? ctx?.appIcon" @brand="onBrand"
    :aside-dock="asideDock" v-model:aside="asideState" v-model:aside-width="asideWidth">
    <template #sidebar>
      <AppSidebar :model-value="navKey" :groups="groups" @update:model-value="emit('update:modelValue', $event)" @item-action="onItemAction" @group-action="onGroupAction" />
    </template>
    <template v-if="slots['sidebar-header']" #sidebar-header="scope"><slot name="sidebar-header" v-bind="scope" /></template>
    <template v-if="slots['sidebar-footer'] || user" #sidebar-footer>
      <slot name="sidebar-footer" :phone="phone"><div v-if="user" class="app-shell-account"><AppSidebarUser :name="user.name" :detail="user.isAdmin ? copy.administrator : copy.dsmUser" /><IconButton v-if="canSignOut" class="app-shell-sign-out" variant="ghost" :label="copy.signOut" @click="signOut"><LogOut :size="16" aria-hidden="true" /></IconButton></div></slot>
    </template>
    <template v-if="slots.accessory && (phone || accessoryDesktop !== 'notices')" #accessory><slot name="accessory" :page="modelValue" :phone="phone" /></template>
    <template v-if="slots.aside" #aside="scope"><slot name="aside" v-bind="scope" /></template>
    <!-- Only in the mobile layout (a phone or a narrow window): UI 0.25.88 renders a given tabbar slot in a wide layout too, parked in a hidden element. -->
    <template v-if="slots.tabbar && (phone || phoneShell.mobile)" #tabbar><slot name="tabbar" :page="modelValue" :phone="phone" /></template>
    <template v-else-if="phone && autoTabs" #tabbar><AppTabBar :items="tabItems" :model-value="navKey" @update:model-value="emit('update:modelValue', $event)" /></template>
    <template v-if="slots.toolbar || headerMode !== 'shown'" #toolbar>
      <slot name="toolbar" :page="modelValue" :phone="phone" />
      <div v-if="headerMode !== 'shown'" ref="page-bar" class="app-page-bar" :hidden="pageBarEmpty" data-app-page-bar>
        <AppToolbar :phone-actions="toolbarPhoneActions">
          <div class="app-page-slot app-page-meta"><span ref="page-meta" class="app-page-slot app-page-lead" /><span ref="page-info" class="app-page-slot app-page-info" /><slot name="meta" :page="modelValue" :phone="phone" /></div>
          <template #actions><div ref="page-bar-actions" class="app-page-slot app-page-bar-actions"><div ref="page-actions" class="app-page-slot app-page-actions" /><slot v-if="!loading" name="actions" :page="modelValue" :phone="phone" /></div></template>
        </AppToolbar>
      </div>
    </template>
    <PageContent ref="scrollerEl" :class="['app-page', {'app-page-fill': fill, 'app-page-holds-fill': detected.fill, 'app-page-untitled': headerMode === 'hidden', 'app-page-flush': flush}]" :width="pageWidth" :surface="pageSurface" :hide-on-scroll="page?.hideOnScroll">
      <PageHeader v-if="headerMode === 'shown'" :title="title">
        <template #meta><span ref="page-meta" class="app-page-lead" /><span ref="page-info" class="app-page-info" /><slot name="meta" :page="modelValue" :phone="phone" /></template>
        <template #actions><div ref="page-actions" class="app-page-actions" /><slot v-if="!loading" name="actions" :page="modelValue" :phone="phone" /></template>
      </PageHeader>
      <h1 v-else-if="headerMode === 'hidden'" class="app-page-title">{{ title }}</h1>
      <UiUpdateNotice v-if="ctx?.uiUpdate" :ctx="ctx" :locale="locale" />
      <ExecutorNotice v-if="ctx?.executor && !noticeHeld" :ctx="ctx" :locale="locale" />
      <div v-if="hasContent(slots.notices?.({page: modelValue, phone})) || (!phone && accessoryDesktop === 'notices' && hasContent(slots.accessory?.({page: modelValue, phone})))" ref="notices" class="app-notices" :hidden="noticesEmpty"><slot name="notices" :page="modelValue" :phone="phone" /><slot v-if="!phone && accessoryDesktop === 'notices'" name="accessory" :page="modelValue" :phone="phone" /></div>
      <div ref="contentEl" class="app-page-content"><LoadingArea v-if="loading" :text="copy.loading" /><template v-else><component :is="page.component" v-if="page?.component" :key="page.id" /><slot :page="modelValue" :phone="phone" /></template></div>
    </PageContent>
  </AppLayout>
  <Dialog v-if="accountInBar && accountUser" v-model:open="accountOpen" :title="copy.account">
    <AppSidebarUser :name="accountUser.name" :detail="accountUser.isAdmin ? copy.administrator : copy.dsmUser" />
    <template #footer><Button class="app-shell-account-sign-out" @click="signOut"><LogOut :size="16" aria-hidden="true" />{{ copy.signOut }}</Button></template>
  </Dialog>
  </ShellPhone>
  </component>
  </component>
</template>

<style scoped>
/* The library clips AppLayout at window height; the page body scrolls while
   the sidebar keeps its own height. Modeled on syno-reclaim's AppShell. */
.app-shell { height: 100%; min-width: 0; }
/* Top navigation owns two rows in the UI; keep its bar above the page. */
.app-shell:not([data-ui-navigation='top']) { grid-template-rows: minmax(0, 1fr); }
/* Keep the UI's navigation and collapse controls; remove the duplicate brand block. */
.app-shell-portal-brand :deep([data-ui-sidebar-brand]) { display: none; }
.app-shell :deep(> div) { min-height: 0; }
/* Only the layout's own main: a <main> inside an App's page keeps its scroll. */
.app-shell :deep(> div > main) { display: flex; flex-direction: column; overflow: hidden; }
.app-page { flex: 1 1 auto; min-height: 0; overflow-y: auto; }
.app-denied { height: 100%; overflow-y: auto; background: var(--ui-bg); color: var(--ui-text); }
/* The account is one row beside the collapse button, as wide as the footer
   leaves: the user (its name truncates), then sign out. A collapsed sidebar
   stacks them, as the footer stacks the collapse button. */
.app-shell-account { display: flex; flex: 1 1 auto; align-items: center; gap: var(--ui-space-1, 4px); min-width: 0; }
.app-shell[data-ui-sidebar-collapsed] .app-shell-account { flex: 0 0 auto; flex-direction: column; }
/* Lays a page's own actions and notes out as the header's own items. */
.app-page-actions, .app-page-info, .app-page-lead { display: contents; }
/* A page without the shell's header: its controls (PageMeta) and notes sit at
   the start of a bar above the page and its actions at the end, as the header placed them. The bar
   stays while the page scrolls and shows only while it holds something. */
.app-page-bar[hidden] { display: none; }
.app-page-meta, .app-page-bar-actions { display: flex; align-items: center; gap: var(--ui-space-2, 8px); min-width: 0; }
.app-page-bar-actions { flex-wrap: wrap; justify-content: flex-end; }
/* The page's name for assistive technology, where the sidebar shows it. Out of
   the flow, so it takes no gap in the page. */
.app-page-title { position: absolute; width: 1px; height: 1px; margin: -1px; padding: 0; overflow: hidden; clip: rect(0 0 0 0); clip-path: inset(50%); white-space: nowrap; border: 0; }
.app-page-untitled { padding-top: var(--ui-page-padding-y, 16px); }
/* A fill page: the body takes the height under the header and notices, its
   content stretches to it and scrolls itself. 100dvh follows a phone's
   address bar, which never collapses while the page does not scroll. */
.app-shell-fill { max-height: 100dvh; }
.app-page-fill { display: flex; flex-direction: column; overflow: hidden; }
.app-page-fill > :deep([data-page-content-body]) { display: flex; flex: 1 1 auto; flex-direction: column; width: 100%; min-height: 0; }
.app-page-fill .app-notices { flex: 0 0 auto; }
.app-page-fill .app-page-content { display: flex; flex: 1 1 auto; flex-direction: column; min-width: 0; min-height: 0; }
/* The first child that draws something takes the height; other nodes in the
   slot (an empty or hidden anchor, a toast host) keep their own size. That
   child is the first one, or, after an empty or hidden node, the one
   watchContent marks data-app-page-lead. No sibling or :nth-child(of)
   selector: Chrome tests a rule whose subject is any element on every
   element of the page, and such a test makes an insert at the top of any
   list restyle the whole list. */
.app-page-fill .app-page-content > :deep(*) { flex: none; min-width: 0; }
.app-page-fill .app-page-content > :deep(:not(:empty, [hidden])) { flex: none; min-height: 0; }
.app-page-fill .app-page-content > :deep(:not(:empty, [hidden]):where(:first-child, [data-app-page-lead])) { flex: 1 1 0%; }
/* Notices share the header's padding and scroll with the page; PageContent
   spaces them from the header and the content. */
.app-notices { display: flex; flex-direction: column; gap: var(--ui-space-2, 8px); }
.app-notices[hidden] { display: none; }
/* The UI's room after a page's last row: only the safe area while the bars
   are hidden on a fill page. */
.app-page-content { padding-bottom: var(--ui-page-end-space, var(--ui-space-6, 24px)); }
/* A SettingsPage's footer is the bottom of the window, as in DSM: a page that
   shows one drops the space under it, however deeply the App wraps it. So does
   a fill page whose last element is a docked bar. */
.app-page-flush .app-page-content { padding-bottom: 0; }
/* In DSM's Application Portal on a phone, DSM's header lies over the top of
   the window body, which is sized once (collapsePortalHeader), and DSM's
   window passes the header's height down as --synopkgland-portal-room while
   the header can show. The App keeps that room above its column; its content
   reaches that much further down, as the UI's content reaches under its own
   top bar, and the room counts in --ui-bars-room (the UI's own sum plus the
   room), so the last row and a settings footer clear the bars. A page whose
   end is a docked bar keeps the bar at the bottom of the page. Outside the
   portal the room is 0 and the UI's layout is unchanged. */
.app-shell[data-ui-layout-mode='mobile'][data-ui-phone] {
  --ui-bars-room: calc(var(--ui-bars-top-box, 0px) + max(var(--ui-bars-bottom-box, 0px), var(--ui-safe-bottom, 0px)) + var(--ui-bottom-accessory-height, 0px) + var(--synopkgland-portal-room, 0px));
}
.app-shell[data-ui-layout-mode='mobile'][data-ui-phone] :deep(> [data-ui-layout-main]) { padding-top: var(--synopkgland-portal-room, 0px); }
.app-shell[data-ui-layout-mode='mobile'][data-ui-phone][data-ui-bars-overlay] :deep(> [data-ui-layout-main] > main) { margin-bottom: calc(-1 * (var(--ui-bars-top-box, 0px) + var(--synopkgland-portal-room, 0px))); }
.app-shell[data-ui-layout-mode='mobile'][data-ui-phone] .app-page-flush .app-page-content { padding-bottom: var(--synopkgland-portal-room, 0px); }
/* A fill page gives its height to a SettingsPage or a SectionTabs fill through
   the App's own wrappers: each element between the page and that component is
   a flex column taking the room its siblings leave, so the App needs no CSS to
   pass the height down. Hidden wrappers stay hidden and .contents wrappers
   leave their children in the parent's layout. The component marks its
   wrappers data-ui-holds-fill (UI 0.25.30 and later) or, where it does not,
   watchContent marks them data-app-holds-fill. The page has
   app-page-holds-fill while it shows a fill component. The other top-level
   nodes keep their own size instead of sharing the height. No :has(): with
   the subject any element, Chrome tests it on every element of the page and
   walks the rows after each one, so a long list costs seconds a change. */
.app-page-fill .app-page-content :deep([data-ui-holds-fill]:not([hidden], .contents, [data-ui-section-tabs-fill], [data-ui-settings-page])), .app-page-fill .app-page-content :deep([data-app-holds-fill]:not([hidden], .contents, [data-ui-section-tabs-fill], [data-ui-settings-page])) { display: flex; flex: 1 1 0%; flex-direction: column; min-width: 0; min-height: 0; }
.app-page-fill.app-page-holds-fill .app-page-content > :deep(:not([data-ui-section-tabs-fill], [data-ui-settings-page]):not([data-ui-holds-fill], [data-app-holds-fill])) { flex: none; }
/* A tab that is not a SettingsPage scrolls under the strip. The :has() names
   SettingsPage's class: an attribute there makes Chrome restyle the panel on
   every row added anywhere under it, at a cost that grows with the rows.
   UI 0.25.85 and later wrap the panel in a .contents
   .ui-section-tabs-inline-page (a tab's content stays mounted when the
   layout changes presentation); without that path a long tab was cut off. */
.app-page-fill .app-page-content :deep(:is(.ui-section-tabs-fill, .ui-section-tabs-fill > .ui-section-tabs-inline-page) > .ui-tab-panel:not(:has(> .ui-settings-page))) { overflow-y: auto; overscroll-behavior: contain; }
</style>

<style>
/* DSM's standalone header sits outside the App root, so these rules are not
   scoped. fitPortalHeader marks it in the UI's mobile layout only: the App
   name gives way to its icon and the account button to an account icon; the
   account name heads the account menu. Desktop widths are unchanged. */
.sds-standalone-main-window[data-synopkgland-portal-mobile] .sds-standalone-main-window-header-text > .x-window-header-text {
  display: inline-block; box-sizing: content-box; inline-size: 0; overflow: hidden; white-space: nowrap; vertical-align: top;
}
.sds-standalone-main-window[data-synopkgland-portal-mobile] .sds-standalone-main-window-header__toolbar__btn .x-btn-arrow { padding-right: 0 !important; }
.sds-standalone-main-window[data-synopkgland-portal-mobile] .sds-standalone-main-window-header__toolbar__btn .x-btn-arrow::after { display: none; }
.sds-standalone-main-window[data-synopkgland-portal-mobile] .sds-standalone-main-window-header__toolbar__btn .x-btn-text {
  box-sizing: border-box; inline-size: 32px; block-size: 32px; margin: -6px; padding: 0; overflow: hidden; white-space: nowrap; text-indent: 100%; cursor: pointer;
  /* DSM's text colour through the icon's shape: the header is not themed by the UI. */
  background: currentColor; -webkit-mask: center / 20px 20px no-repeat url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Ccircle cx='12' cy='12' r='10'/%3E%3Ccircle cx='12' cy='10' r='3'/%3E%3Cpath d='M7 20.662V19a2 2 0 0 1 2-2h6a2 2 0 0 1 2 2v1.662'/%3E%3C/svg%3E"); mask: center / 20px 20px no-repeat url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 24 24' fill='none' stroke='black' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Ccircle cx='12' cy='12' r='10'/%3E%3Ccircle cx='12' cy='10' r='3'/%3E%3Cpath d='M7 20.662V19a2 2 0 0 1 2-2h6a2 2 0 0 1 2 2v1.662'/%3E%3C/svg%3E");
}
/* Wider layouts: watchPortalName marks the window while the App name would
   run under the account button. The name ends with an ellipsis 12px before
   the button, or, with less than an icon's width left, draws no text; it
   stays the element's text and its tooltip. A name that fits is untouched. */
.sds-standalone-main-window[data-synopkgland-portal-name]:not([data-synopkgland-portal-mobile]) .sds-standalone-main-window-header-text > .x-window-header-text {
  display: inline-block; box-sizing: border-box; max-inline-size: var(--synopkgland-portal-name-room, none); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; vertical-align: top;
}
.sds-standalone-main-window[data-synopkgland-portal-name="icon"]:not([data-synopkgland-portal-mobile]) .sds-standalone-main-window-header-text > .x-window-header-text {
  box-sizing: content-box; inline-size: 0; max-inline-size: none; text-overflow: clip;
}
/* On a phone (collapsePortalHeader) the window body is sized once, at the
   page's height from where DSM's header starts, and the header lies over its
   top: nothing is laid out again while the header comes and goes, so a
   momentum scroll keeps going. The header moves by transform and opacity
   only, with the UI's bars, at their speed and on their curve
   (--synopkgland-portal-motion and --synopkgland-portal-ease, the UI's
   --ui-bars-motion and --ui-motion-sheet-ease); the App's column moves up into the header's
   room by translate, as the UI moves it under its own top bar. Where the
   App's own top bar takes the header's place ("bar") the header is hidden
   and the App has no room. DSM stacks its window rows (.x-window-tl and
   .x-window-bwrap, both position: relative and z-index: 1) and the body row
   comes later, so the header is raised one above it: at rest it is drawn
   over the App's room, and it slides out over the App's content. */
.sds-standalone-main-window[data-synopkgland-portal-overlay] > .x-window-tl {
  position: relative; z-index: 2;
  transition: transform var(--synopkgland-portal-motion, 200ms) var(--synopkgland-portal-ease, cubic-bezier(0.32, 0.72, 0, 1)), opacity var(--synopkgland-portal-motion, 200ms) var(--synopkgland-portal-ease, cubic-bezier(0.32, 0.72, 0, 1));
}
.sds-standalone-main-window[data-synopkgland-portal-overlay] > .x-window-bwrap { margin-top: calc(-1 * var(--synopkgland-portal-header, 0px)); }
.sds-standalone-main-window[data-synopkgland-portal-overlay] > .x-window-bwrap .x-window-body { height: var(--synopkgland-portal-body) !important; }
.sds-standalone-main-window[data-synopkgland-portal-collapsed] > .x-window-tl { transform: translateY(-100%); opacity: 0; pointer-events: none; }
.sds-standalone-main-window[data-synopkgland-portal-collapsed="bar"] > .x-window-tl { transition: none; }
.sds-standalone-main-window[data-synopkgland-portal-collapsed="scroll"] .app-shell[data-ui-layout-mode='mobile'][data-ui-phone][data-ui-bars-overlay] > [data-ui-layout-main] > [data-ui-mobile-navigation] { translate: 0 calc(-100% - var(--synopkgland-portal-room, 0px)); }
.sds-standalone-main-window[data-synopkgland-portal-collapsed="scroll"] .app-shell[data-ui-layout-mode='mobile'][data-ui-phone][data-ui-bars-overlay] > [data-ui-layout-main] > :is([data-ui-layout-bar], main) { translate: 0 calc(-1 * (var(--ui-bars-top-box, 0px) + var(--synopkgland-portal-room, 0px))); }
@media (prefers-reduced-motion: reduce) { .sds-standalone-main-window[data-synopkgland-portal-overlay] > .x-window-tl { transition: none; } }
/* A non-interactive heading above DSM's items (Help, Sign out). DSM measures
   and places the menu before the SDK names it: the heading takes the menu's
   width (inline-size 0, min 100%) instead of widening it past the button, and
   a long name wraps so it shows in full. */
.sds-standalone-main-window-header__toolbar__menu[data-synopkgland-portal-account]::before {
  content: attr(data-synopkgland-portal-account); display: block; box-sizing: border-box; inline-size: 0; min-inline-size: 100%; padding: 8px 16px 6px;
  white-space: normal; overflow-wrap: anywhere; font-size: var(--ui-font-size-sm, 13px); font-weight: 700; line-height: 20px;
  cursor: default; pointer-events: none; box-shadow: 0 1px 0 color-mix(in srgb, currentColor 12%, transparent);
}
</style>
