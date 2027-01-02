<script setup lang="ts">
// The platform's part of AppSettingsPage, in one SettingsPage: the SDK's
// panels, each shown by AppSettingsPage only when it has something for this
// user. What the user acts on comes first (the executor's approval, the
// background save folder), the server log last.
import type {Context, PortalAccess, SharedFolderAccess} from '../context'
import type {LogDetailAccess} from '../server-log'
import type {BackgroundSaveFacade} from '../delegate/long-running'
import type {NasProvider} from '../nas/contract'
import PortalSettings from '../portal/PortalSettings.vue'
import SharedFolderSettings from '../shared-folder/SharedFolderSettings.vue'
import ServerLogSettings from '../server-log/ServerLogSettings.vue'
import ExecutorSettings from '../delegate/ExecutorSettings.vue'
import BackgroundSavePanel from '../delegate/BackgroundSavePanel.vue'
import SettingsTabPanel from './SettingsTabPanel.vue'
import type {SettingsCopy} from './i18n'
defineProps<{
 copy: SettingsCopy; locale: string; admin: boolean
 ctx?: Partial<Pick<Context, 'call' | 'webApi' | 'displayName'>>
 executor?: boolean
 background?: {sdk: BackgroundSaveFacade; keys: string[]; provider: NasProvider; sampleSave?: boolean}
 portal?: PortalAccess; sharedFolders?: SharedFolderAccess; logDetails?: LogDetailAccess
}>()
const emit = defineEmits<{confirmed: []}>()
</script>
<template>
 <SettingsTabPanel :copy="copy">
  <ExecutorSettings v-if="executor" :admin="admin" :locale="locale" :ctx="ctx?.call ? ctx as Pick<Context, 'call' | 'webApi'> : undefined" @confirmed="emit('confirmed')" />
  <BackgroundSavePanel v-if="background" :sdk="background.sdk" :admin="admin" :locale="locale" :picker="{provider: background.provider, keys: background.keys}" :ctx="ctx?.call ? ctx as Pick<Context, 'call' | 'displayName' | 'webApi'> : undefined" :sample-save="background.sampleSave" />
  <PortalSettings v-if="portal" :portal="portal" />
  <SharedFolderSettings v-if="sharedFolders" :shared="sharedFolders" :locale="locale" />
  <ServerLogSettings v-if="logDetails" :access="logDetails" />
 </SettingsTabPanel>
</template>
