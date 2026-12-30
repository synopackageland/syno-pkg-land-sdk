// The pages an AppShell lays out. An App lists its own pages; the built-in
// 'status' and 'background' ids stay available as ready-made entries.
import type {Component} from 'vue'
import type {AppSidebarGroup, AppSidebarItem, AppTabBarItem} from '@synopackageland/ui'
import {Info, Timer} from '@lucide/vue'
import type {ShellCopy} from './i18n'
import type {ShellPage} from './pages'

/**
 * The fields of the UI kit's sidebar item the page does not name itself (with
 * UI 0.25.77: `mark`, `menu`, `busy`, `disabled`, `attrs`). They reach the
 * sidebar row unchanged, so a field a later UI adds needs no SDK release; an
 * older UI has none of them in its type and draws the row as before.
 */
export type AppShellPageItem = Omit<AppSidebarItem, 'key' | 'label' | 'children' | 'selectable' | keyof AppShellPageFields>

export interface AppShellPage extends AppShellPageFields, AppShellPageItem {}

/** What a page is to the shell; any other field is the sidebar row's (AppShellPageItem). */
export interface AppShellPageFields {
  id: string
  /** Sidebar label and page title, already in the App's language. */
  title: string
  icon?: Component
  /**
   * Pages that share a label sit together under it, in first-seen order. The
   * key of an entry in AppShell's `groups` puts the page in that section.
   */
  group?: string
  badge?: string | number
  /** Rendered for this page; without one the default slot renders it. */
  component?: Component
  /** Reachable through v-model but not listed in the sidebar. */
  hidden?: boolean
  /**
   * The id of the page whose navigation item is selected while this page is
   * current (a detail page under its list, a live page that ended under its
   * list). Omitted: this page's own item. An id no listed page has selects
   * nothing. Pressing that item opens its page.
   */
  navItem?: string
  /** 'bottom': listed after every other page, in a group of its own (an App's settings). */
  placement?: 'bottom'
  /** @deprecated Not shown: a page has no subtitle. */
  description?: string
  /**
   * Omitted: no visible title (the sidebar names the page) and a visually
   * hidden h1; the page's actions and notes sit in a bar above it.
   * true: the shell's PageHeader with the title, its notes and actions.
   * false: the page draws its own header; the shell adds no title.
   */
  header?: boolean
  /**
   * The body fills the height under the notices and the page does not scroll:
   * the content scrolls itself (a treemap, a table paged by height, a log).
   * Omitted: a page that shows a SettingsPage or a SectionTabs fill fills,
   * any other page scrolls as a whole. false: the page always scrolls.
   */
  fill?: boolean
  /** false keeps the phone bars visible on this page; omitted uses the layout default. */
  hideOnScroll?: boolean
  /**
   * true keeps the phone's title bar on this page while it is a tab page (a
   * recording or live screen shown as a tab). Omitted: a tab page has no title
   * row on a phone, since the tab bar already names it.
   */
  phoneTitle?: boolean
}
export type AppShellPageEntry = ShellPage | AppShellPage

/**
 * A sidebar section the App declares (AppShell's `groups`): the UI kit's group
 * without its items, which are the pages whose `group` is this `key`. Every
 * other field (with UI 0.25.77: `label`, `actions`, `scroll`, `narrow`) reaches
 * the sidebar unchanged. A declared section is drawn even while it has no page,
 * so its heading buttons ("New folder") stay.
 */
export interface AppShellGroup extends Omit<AppSidebarGroup, 'items' | 'key'> {
  key: string
}

/** PageContent surface for both the current page and the denied page. */
export type AppShellPageSurface = 'auto' | 'flat' | 'card' | 'none'

/** The page a denied shell shows; each field falls back to the shell's own words. */
export interface AppShellDenied {
  /** Backend entry refusal code; other codes keep the generic denial copy. */
  code?: string
  title?: string
  /** The default body; the denied slot replaces it. */
  message?: string
  /** false: the denied slot draws its own header. */
  header?: boolean
}

const builtInIcons: Record<ShellPage, Component> = {status:Info,background:Timer}

export function resolvePages(entries: readonly AppShellPageEntry[], copy: ShellCopy): AppShellPage[] {
  return entries.map(entry => typeof entry === 'string' ? {id:entry,title:copy[entry],icon:builtInIcons[entry]} : entry)
}

// The sidebar row of a page: the page's own fields named, the rest passed on.
function sidebarItem(page: AppShellPage): AppSidebarItem {
  const {id, title, icon, badge, group: _group, component: _component, hidden: _hidden, navItem: _navItem, placement: _placement,
    description: _description, header: _header, fill: _fill, hideOnScroll: _hideOnScroll, phoneTitle: _phoneTitle, ...row} = page
  return {...row, key:id, label:title, icon, badge}
}

export function sidebarGroups(pages: readonly AppShellPage[], declared: readonly AppShellGroup[] = []): AppSidebarGroup[] {
  const known = new Map(declared.map(group => [group.key, group]))
  // Sections by first-seen page. A declared one is keyed 'd:' + key, a label 'l:' + label.
  const groups = new Map<string, AppSidebarGroup>()
  const bottom: AppSidebarGroup = {items:[]}
  for(const page of pages) {
    if(page.hidden) continue
    const own = page.group === undefined ? undefined : known.get(page.group)
    const id = own ? `d:${own.key}` : page.group === undefined ? '' : `l:${page.group}`
    let group = page.placement === 'bottom' ? bottom : groups.get(id)
    if(!group) groups.set(id, group = own ? {...own, items:[]} : page.group === undefined ? {items:[]} : {label:page.group,items:[]})
    group.items.push(sidebarItem(page))
  }
  // A declared section without a page follows the declared one before it (in
  // `groups` order), or precedes the first declared one drawn, or comes last.
  const order = [...groups.keys()]
  declared.forEach((group, index) => {
    const id = `d:${group.key}`
    if(groups.has(id)) return
    groups.set(id, {...group, items:[]})
    const before = index > 0 ? order.indexOf(`d:${declared[index - 1].key}`) : -1
    const after = before < 0 ? order.findIndex(other => other.startsWith('d:')) : -1
    order.splice(before >= 0 ? before + 1 : after >= 0 ? after : order.length, 0, id)
  })
  const drawn = order.map(id => groups.get(id)!)
  return bottom.items.length ? [...drawn, bottom] : drawn
}

/**
 * The phone's bottom tabs: the sidebar's items in its order, so the same pages
 * are listed (hidden pages are not). A numeric badge stays a count; any other
 * badge text, which the tab bar cannot show, becomes a dot.
 */
export function phoneTabItems(groups: readonly AppSidebarGroup[]): AppTabBarItem[] {
  return groups.flatMap(group => group.items).map(item => ({key:item.key,label:item.label,icon:item.icon,badge:tabBadge(item.badge)}))
}

function tabBadge(badge: string | number | boolean | undefined): number | boolean | undefined {
  if(typeof badge === 'number') return badge
  if(badge === undefined || badge === '' || typeof badge === 'boolean') return badge || undefined
  return /^\d+$/.test(badge) ? Number(badge) : true
}
