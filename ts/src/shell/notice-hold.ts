import {shallowReactive, type InjectionKey} from 'vue'

/**
 * Pages that show the executor's approval themselves, by the id of the shell
 * page they are on (AppSettingsPage while its visible tab holds the approval
 * section). AppShell does not draw its executor notice on such a page: one
 * Approve, not two. Internal to the SDK; not exported.
 */
export type NoticeHolds = Map<symbol, string | undefined>
export const ExecutorNoticeHoldKey: InjectionKey<NoticeHolds> = Symbol('synopackageland:executor-notice-hold')
export function createNoticeHolds(): NoticeHolds {return shallowReactive(new Map())}
