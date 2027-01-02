// One Apply per settings tab, as DSM's Control Panel: each section of a tab
// registers its draft with useSettingsDraft, and the tab's footer (Reset, then
// Apply) resets or applies every changed one, in the order they registered.
import {computed, inject, onBeforeUnmount, provide, ref, shallowReactive, toValue, type InjectionKey, type MaybeRefOrGetter} from 'vue'

export interface SettingsDraft {
 /** The section's fields differ from what is saved. */
 dirty: MaybeRefOrGetter<boolean>
 /** A field holds a value Apply would refuse: Apply stays disabled. */
 invalid?: MaybeRefOrGetter<boolean>
 /**
  * Saves the draft. Resolve false (or throw) when it was not saved, after
  * showing why in the section: the sections after it keep their drafts.
  */
 apply(): unknown
 /** Puts the fields back to what is saved. */
 reset(): void
}

const KEY: InjectionKey<Set<SettingsDraft>> = Symbol('settings-drafts')

/** The drafts of one tab and its footer's state; AppSettingsPage calls it once per tab. */
export function provideSettingsDrafts() {
 const drafts = shallowReactive(new Set<SettingsDraft>())
 provide(KEY, drafts)
 const list = () => [...drafts]
 const saving = ref(false)
 const has = computed(() => drafts.size > 0)
 const dirty = computed(() => list().some(d => toValue(d.dirty)))
 const invalid = computed(() => list().some(d => toValue(d.dirty) && !!toValue(d.invalid)))
 async function apply() {
  if(saving.value || invalid.value) return
  saving.value = true
  try {
   for(const d of list()) {
    if(!toValue(d.dirty)) continue
    let saved: unknown
    try {saved = await d.apply()} catch {saved = false}
    if(saved === false) break
   }
  } finally {saving.value = false}
 }
 function reset() {for(const d of list()) if(toValue(d.dirty)) d.reset()}
 return {has, dirty, invalid, saving, apply, reset}
}

/**
 * Puts a section's draft under its tab's Reset and Apply while the section is
 * mounted. Call it in the setup of a component inside an AppSettingsPage tab;
 * elsewhere it does nothing.
 */
export function useSettingsDraft(draft: SettingsDraft): void {
 const drafts = inject(KEY, null)
 if(!drafts) return
 drafts.add(draft)
 onBeforeUnmount(() => {drafts.delete(draft)})
}
