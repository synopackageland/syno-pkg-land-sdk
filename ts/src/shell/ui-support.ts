// What the installed UI kit offers of the sidebar features AppShell passes on,
// read from its components' declared props and events, so an App on an older
// kit gets one console message per missing feature instead of stray attributes.
import {AppLayout, AppSidebar} from '@synopackageland/ui'

function declares(component: unknown, field: 'props' | 'emits', name: string): boolean {
  const declared = (component as Record<string, unknown> | undefined)?.[field]
  return Array.isArray(declared) ? declared.includes(name) : !!declared && typeof declared === 'object' && name in declared
}

/** AppLayout's narrow DSM-window sidebar (UI 0.25.77). */
export const narrowSidebarSupported = (layout: unknown = AppLayout) => declares(layout, 'props', 'sidebarCollapsible')
/** AppSidebar's row menus, marks and section heading buttons (UI 0.25.77). */
export const sidebarExtrasSupported = (sidebar: unknown = AppSidebar) => declares(sidebar, 'emits', 'itemAction')

const told = new Set<string>()
/** Says once per feature that the installed UI kit does not draw it. */
export function warnUnsupported(feature: string) {
  if(told.has(feature)) return
  told.add(feature)
  console.warn(`[@synopackageland/sdk] AppShell: ${feature} needs @synopackageland/ui 0.25.77 or later; the installed UI does not draw it.`)
}
