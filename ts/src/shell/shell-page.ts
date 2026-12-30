import {computed, inject, type ComputedRef, type InjectionKey} from 'vue'
import type {AppShellPage} from './app-pages'

/** The page AppShell shows now, as the App listed it. */
export const ShellPageKey: InjectionKey<Readonly<{value: AppShellPage | undefined}>> = Symbol('synopackageland:shell-page')

/**
 * The page AppShell shows now, for a page `component` that several pages
 * share (one per folder): it reads which page it is from the entry's `id` or
 * its other fields. The entry follows `pages`, so a rename reaches it without
 * a remount. Outside an AppShell it is undefined.
 */
export function useAppShellPage(): ComputedRef<AppShellPage | undefined> {
  const page = inject(ShellPageKey, undefined)
  return computed(() => page?.value)
}
