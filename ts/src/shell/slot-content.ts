import {Comment, Fragment, Text, type VNode} from 'vue'

/** Whether a slot's vnodes show anything: not only v-if comments and whitespace, also inside fragments. */
export function hasContent(nodes: unknown): boolean {
 return Array.isArray(nodes) && nodes.some(node => {
  const vnode = node as VNode
  if(vnode.type === Comment) return false
  if(vnode.type === Text) return String(vnode.children).trim() !== ''
  if(vnode.type === Fragment) return hasContent(vnode.children)
  return true
 })
}

/** Whether an element shows anything: an element, or text that is not blank, among its children. */
export function rendersContent(element: Node): boolean {
 // From the first child on, without a copy of them all: a list's own element is asked this on every change at its end.
 for(let node = element.firstChild; node; node = node.nextSibling) {
  if(node.nodeType === Node.ELEMENT_NODE || node.nodeType === Node.TEXT_NODE && node.textContent!.trim() !== '') return true
 }
 return false
}

/**
 * Whether an element shows anything besides the shell's own empty containers
 * (matching `own`): those count only through what they hold.
 */
export function rendersOwnContent(element: Element, own: string): boolean {
 return Array.from(element.childNodes).some(node => {
  if(node.nodeType === Node.TEXT_NODE) return node.textContent!.trim() !== ''
  if(node.nodeType !== Node.ELEMENT_NODE) return false
  return (node as Element).matches(own) ? rendersOwnContent(node as Element, own) : true
 })
}

/** A SettingsPage or a SectionTabs fill: a page that shows one fills the height. */
const FILLS = '[data-ui-settings-page], [data-ui-section-tabs-fill]'

function shown(element: Element, root: Element): boolean {
 for(let node: Element | null = element; node && node !== root; node = node.parentElement) {
  if((node as HTMLElement).hidden || getComputedStyle(node).display === 'none') return false
 }
 return true
}

/**
 * A bar docked at the bottom of the page: a UI footer bar (an AppActionBar) or
 * an App's own bar marked `data-ui-page-bar`.
 */
export const DOCKED_BAR = '[data-ui-footer-bar], [data-ui-page-bar]'

function drawn(element: Element, root: Element): boolean {
 return shown(element, root) && rendersContent(element)
}

/**
 * Whether the content ends with a docked bar: its last element that draws
 * something is one, or ends with one, however the App wraps it. `chain` is
 * the path from the root to that element, each the last that draws in its
 * parent: only a change to one of them, or to one of their children, can
 * change the answer.
 */
function endsWithBar(root: Element): {bar: boolean; chain: Element[]} {
 const chain = [root]
 for(let parent = root;;) {
  let last = parent.lastElementChild
  while(last && !drawn(last, root)) last = last.previousElementSibling
  if(!last) return {bar: false, chain}
  chain.push(last)
  if(last.matches(DOCKED_BAR)) return {bar: true, chain}
  parent = last
 }
}

const FOOTER = '[data-ui-settings-page-footer]'

/** The shown SettingsPages and SectionTabs fills, and whether a settings footer shows. */
function fills(root: Element): {state: {fill: boolean; footer: boolean}; shownFills: Element[]} {
 const shownFills = Array.from(root.querySelectorAll(FILLS)).filter(element => shown(element, root))
 const footer = Array.from(root.querySelectorAll(FOOTER)).some(element => shown(element, root))
 return {state: {fill: shownFills.length > 0, footer}, shownFills}
}

/**
 * What the page's content shows: a SettingsPage or a SectionTabs fill (the
 * page fills the height), a settings footer (the page drops the space under
 * it, so the footer is the window's bottom edge) and a docked bar as the
 * content's last element (on a fill page the bar is the bottom edge too).
 * Hidden pages, by v-show or `hidden`, do not count.
 */
export type FillState = {fill: boolean; footer: boolean; bar: boolean}

/**
 * The page's first child that draws something, as CSS reads it
 * (`:not(:empty, [hidden])`): not hidden, and holding an element or text,
 * however short; comments do not count.
 */
export function leadChild(root: Element): Element | null {
 for(let at = root.firstElementChild; at; at = at.nextElementSibling) {
  if(at.hasAttribute('hidden')) continue
  for(let node = at.firstChild; node; node = node.nextSibling) {
   if(node.nodeType === Node.ELEMENT_NODE || node.nodeType === Node.TEXT_NODE && (node as Text).data !== '') return at
  }
 }
 return null
}

/** On the page's first child that draws something when an empty or hidden node comes before it (`:first-child` covers the rest). */
export const LEAD_MARK = 'data-app-page-lead'
/** The UI kit's mark on each ancestor of a shown SettingsPage or SectionTabs fill (UI 0.25.30 and later). */
export const UI_HOLDS_FILL = 'data-ui-holds-fill'
/** The shell's mark on the elements between the page and a shown fill that the UI kit has not marked (an older UI kit). */
export const HOLDS_FILL_MARK = 'data-app-holds-fill'
const WATCHED = `${FILLS}, ${FOOTER}`

/**
 * Follows what the page's content shows (FillState) and keeps the shell's
 * marks on it, for AppShell's fill rules to read instead of `:has()` and
 * sibling selectors, whose cost in Chrome grows with every row of a long list:
 * - LEAD_MARK on the child that takes the height;
 * - HOLDS_FILL_MARK on the wrappers between the page and a shown fill that
 *   the UI kit does not mark itself.
 * One observer over the content, as before, but a change is read again only
 * where it can matter: a fill or footer added, removed, shown or hidden; the
 * content's own children; the last elements, for the docked bar. A row
 * inserted into or changed in a long list costs the same however long it is.
 */
export function watchContent(root: Element, report: (state: FillState) => void): () => void {
 let lead: Element | null = null
 let held: Element[] = []
 let chain: Element[] = []
 let state: FillState = {fill: false, footer: false, bar: false}
 let shownFills: Element[] = []
 const markLead = () => {
  const first = leadChild(root)
  const next = first && first !== root.firstElementChild ? first : null
  if(next === lead) return
  lead?.removeAttribute(LEAD_MARK)
  next?.setAttribute(LEAD_MARK, '')
  lead = next
 }
 const markHolders = () => {
  const next: Element[] = []
  for(const fill of shownFills) {
   for(let at = fill.parentElement; at && at !== root; at = at.parentElement) if(!at.hasAttribute(UI_HOLDS_FILL) && !next.includes(at)) next.push(at)
  }
  // A fill moved without a render of its own (a Teleport turned on or off)
  // leaves the UI kit's mark on the elements it left: they hold no fill now.
  for(const element of Array.from(root.querySelectorAll(`[${UI_HOLDS_FILL}]`))) if(!element.querySelector(FILLS)) element.removeAttribute(UI_HOLDS_FILL)
  for(const element of held) if(!next.includes(element)) element.removeAttribute(HOLDS_FILL_MARK)
  for(const element of next) element.setAttribute(HOLDS_FILL_MARK, '')
  held = next
 }
 const readFills = () => {
  const found = fills(root)
  shownFills = found.shownFills
  state = {...state, ...found.state}
 }
 const readBar = () => {
  const found = endsWithBar(root)
  chain = found.chain
  state = {...state, bar: found.bar}
 }
 const holds = (node: Node) => node.nodeType === Node.ELEMENT_NODE && ((node as Element).matches(WATCHED) || (node as Element).querySelector(WATCHED) !== null)
 const observer = new MutationObserver(records => {
  let fillChanged = false, barChanged = false, leadChanged = false
  for(const record of records) {
   const target = record.target, parent = target.parentNode
   if(!leadChanged) leadChanged = target === root || parent === root || parent?.parentNode === root
   if(!barChanged) barChanged = chain.includes(target as Element) || chain.includes(parent as Element) || record.type === 'characterData' && chain.includes(parent?.parentNode as Element)
   if(!fillChanged) fillChanged = record.type === 'attributes' ? holds(target) : record.type === 'childList' && (Array.from(record.addedNodes).some(holds) || Array.from(record.removedNodes).some(holds))
  }
  if(leadChanged) markLead()
  if(!fillChanged && !barChanged) return
  const before = state
  if(fillChanged) {
   readFills()
   markHolders()
  }
  if(barChanged) readBar()
  if(state.fill !== before.fill || state.footer !== before.footer || state.bar !== before.bar) report(state)
 })
 markLead()
 readFills()
 readBar()
 report(state)
 // The UI kit marks a fill's ancestors after the render that shows it, which
 // may come after this first read: mark only what it leaves unmarked.
 let stopped = false
 queueMicrotask(() => { if(!stopped) markHolders() })
 observer.observe(root, {childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ['style', 'hidden', 'class']})
 return () => {
  stopped = true
  observer.disconnect()
  lead?.removeAttribute(LEAD_MARK)
  for(const element of held) element.removeAttribute(HOLDS_FILL_MARK)
  lead = null
  held = []
 }
}
