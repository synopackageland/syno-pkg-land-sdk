// Vue entry: the headless entry plus components and composables.
// The heavier components also have their own modules under ./vue/ (published as
// @synopackageland/sdk/vue/<name>) so an App can import() them on demand. The
// names stay exported here for existing imports; a bundler drops the ones an App
// does not use, since the package has no side effects outside its CSS.
export * from './index'
export {ExecutorSetupKey, useExecutorSetup, ExecutorPreloadKey, useExecutorPreload} from './delegate/use-executor-setup'
export {createSession, type IdentitySession, type SessionOptions, type SessionSubject} from './identity/session'
export {useNasRequest} from './nas/use-request'
export {default as AppShell} from './shell/AppShell.vue'
export {default as PageActions} from './shell/PageActions.vue'
export {default as UiUpdateNotice} from './shell/UiUpdateNotice.vue'
export {PageActionsTarget} from './shell/page-actions'
export {default as PageInfo} from './shell/PageInfo.vue'
export {PageInfoTarget} from './shell/page-info'
export {default as PageMeta} from './shell/PageMeta.vue'
export {PageMetaMenu, PageMetaTarget, type PageMetaMenuHost} from './shell/page-meta'
export type {AppShellDenied, AppShellPage, AppShellPageEntry, AppShellPageSurface} from './shell/app-pages'
export {default as PortalSettings} from './portal/PortalSettings.vue'
export {default as LoginPage} from './identity/LoginPage.vue'
export {default as ExecutorNotice} from './delegate/ExecutorNotice.vue'
export {default as AuthorizationGate} from './authorization/AuthorizationGate.vue'
export {useAuthorization, type AuthorizationControl, type AuthorizationGateState} from './authorization/use-authorization'
export {default as AuthorizationSettings} from './authorization/AuthorizationSettings.vue'
export {default as EntryGuard} from './entry/EntryGuard.vue'
export {FilesPage, FileBrowser, NasPicker} from './vue/file-station'
export {SharedFolderSettings, SharedFolderPermissionDialog} from './vue/shared-folder'
export {BackgroundPanel, DelegatePanel, BackgroundSavePanel, BackgroundSaveSettings} from './vue/background'
export {ExecutorSettings, ExecutorApproval} from './vue/executor'
