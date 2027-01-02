<script lang="ts">
/** One tab of the App's own settings; its content is the slot `tab-<id>`. */
export interface AppSettingsTab {
 id: string
 title: string
}
/** The id of the platform's tab, after the App's tabs. */
export const PLATFORM_TAB = 'platform'
// Whether each server log access is served, once known: a later visit to the
// page draws the platform tab as it was, from the first frame.
const served = new WeakMap<object, boolean>()
</script>
<script setup lang="ts">
// A settings page for the AppShell that is tidy by default (the UI kit's
// docs/layout-rules.md, "Settings pages"). The App names its tabs and fills each
// with SettingsSections; this draws SectionTabs fill keep-mounted with one kit
// SettingsPage per tab, so a draft survives a tab switch and each tab scrolls
// its body over its own footer. A tab whose sections register a draft
// (useSettingsDraft) gets one footer, Reset then Apply; the others none.
// After the App's tabs comes the platform's, by itself: the Application
// Portal, the Shared Folders and the server log details, as far as this user
// has anything there. With one tab in all there is no tab strip.
import {computed, ref, shallowReactive, watch} from 'vue'
import {SectionTabs} from '@synopackageland/ui'
import type {Context, SharedFolderAccess} from '../context'
import type {LogDetailAccess} from '../server-log'
import PlatformSettings from './PlatformSettings.vue'
import SettingsTabPanel from './SettingsTabPanel.vue'
import {settingsCopy} from './i18n'

const props = withDefaults(defineProps<{
 ctx: Pick<Context, 'locale' | 'portal' | 'user'>
 /** The App's own tabs, in order; an empty list leaves only the platform's. */
 tabs: AppSettingsTab[]
 /** Whether the user is a DSM administrator; left out, ctx.user says. */
 admin?: boolean
 /** The App's Shared Folder access (sharedFolderAccessFor): administrators see the folders the install wizard stored. */
 sharedFolders?: SharedFolderAccess
 /** The App's server log access (createLogDetailAccess): administrators switch detail categories on. */
 logDetails?: LogDetailAccess
}>(), {admin: undefined})
defineSlots<{[K in `tab-${string}`]?: () => unknown}>()
/** The shown tab's id (v-model, optional). */
const model = defineModel<string>({default: ''})
const copy = computed(() => settingsCopy(props.ctx.locale))
const admin = computed(() => props.admin ?? props.ctx.user?.isAdmin === true)

// The platform's part shows what it has for this user. Its tab is there while
// the portal is declared, or for an administrator while the server log may be
// served (its panel holds its place while it reads), or once a Shared Folder
// is known; a backend without server log details answers unknown_method and
// the log leaves.
const folders = ref(props.sharedFolders?.lastStatus?.()?.folders.length ?? 0)
const logServed = ref<boolean | undefined>(props.logDetails ? served.get(props.logDetails) : undefined)
function probe(isAdmin: boolean, shared?: SharedFolderAccess, log?: LogDetailAccess) {
 if(!isAdmin) return
 if(shared) void shared.status().then(s => {if(shared === props.sharedFolders) folders.value = s.folders.length}, () => {})
 if(log && logServed.value === undefined) void log.status().then(() => true, e => (e as {code?: string} | null)?.code !== 'unknown_method').then(on => {
  served.set(log, on)
  if(log === props.logDetails) logServed.value = on
 })
}
watch(() => [admin.value, props.sharedFolders, props.logDetails] as const, ([isAdmin, shared, log]) => probe(isAdmin, shared, log), {immediate: true})
// refresh() reads the platform's panels again (the App calls it when DSM shows
// the window again); the App's own tabs and their drafts stay as they are.
const reads = ref(0)
defineExpose({refresh() {reads.value++; probe(admin.value, props.sharedFolders, props.logDetails)}})
const portal = computed(() => props.ctx.portal)
const showFolders = computed(() => admin.value && !!props.sharedFolders && folders.value > 0)
const showLog = computed(() => admin.value && !!props.logDetails && logServed.value !== false)
const platform = computed(() => !!portal.value || showFolders.value || showLog.value)

const items = computed(() => [
 ...props.tabs.map(t => ({value: t.id, label: t.title})),
 ...(platform.value ? [{value: PLATFORM_TAB, label: copy.value.advanced}] : []),
])
// An id that is not (or no longer) a tab shows the first.
const active = computed({
 get: () => items.value.some(t => t.value === model.value) ? model.value : items.value[0]?.value ?? '',
 set: value => {model.value = value},
})
const platformProps = computed(() => ({
 copy: copy.value, locale: props.ctx.locale, portal: portal.value,
 sharedFolders: showFolders.value ? props.sharedFolders : undefined,
 logDetails: showLog.value ? props.logDetails : undefined,
}))
// Where each App tab's panel goes: the element that holds its marker (the
// tab strip's panel, or the one-tab wrapper). One ref function per tab, so a
// render does not set it again; it writes only when the element changes.
const targets = shallowReactive<Record<string, Element | null>>({})
const markers = new Map<string, (el: unknown) => void>()
function marker(id: string) {
 let set = markers.get(id)
 if(!set) markers.set(id, set = el => {
  const next = el instanceof Element ? el.parentElement : null
  if(targets[id] !== next) targets[id] = next
 })
 return set
}
const only = computed(() => items.value.length === 1 ? items.value[0]!.value : undefined)
</script>
<template>
 <SectionTabs v-if="items.length > 1" v-model="active" :items="items" :aria-label="copy.settings" fill keep-mounted data-app-settings>
  <template v-for="t in tabs" :key="t.id" #[`panel-${t.id}`]><span :ref="marker(t.id)" hidden data-settings-target /></template>
  <template v-if="platform" #[`panel-${PLATFORM_TAB}`]>
   <PlatformSettings :key="reads" v-bind="platformProps" :data-settings-tab="PLATFORM_TAB" />
  </template>
 </SectionTabs>
 <PlatformSettings v-else-if="only === PLATFORM_TAB" :key="reads" v-bind="platformProps" :data-settings-tab="PLATFORM_TAB" data-app-settings />
 <div v-else-if="only" data-app-settings><span :ref="marker(only)" hidden data-settings-target /></div>
 <!-- The App's tabs live here and are moved into whichever layout shows them:
      a tab strip that comes or goes never remounts them, so a draft stays. -->
 <Teleport v-for="t in tabs" :key="t.id" :to="targets[t.id] ?? undefined" :disabled="!targets[t.id]">
  <SettingsTabPanel v-show="!!targets[t.id]" :copy="copy" :data-settings-tab="t.id"><slot :name="`tab-${t.id}`" /></SettingsTabPanel>
 </Teleport>
</template>
