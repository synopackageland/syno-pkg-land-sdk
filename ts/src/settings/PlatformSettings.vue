<script setup lang="ts">
// The platform's part of AppSettingsPage, in one SettingsPage: the SDK's
// panels, each shown by AppSettingsPage only when it has something for this user.
import type {PortalAccess, SharedFolderAccess} from '../context'
import type {LogDetailAccess} from '../server-log'
import PortalSettings from '../portal/PortalSettings.vue'
import SharedFolderSettings from '../shared-folder/SharedFolderSettings.vue'
import ServerLogSettings from '../server-log/ServerLogSettings.vue'
import SettingsTabPanel from './SettingsTabPanel.vue'
import type {SettingsCopy} from './i18n'
defineProps<{copy: SettingsCopy; locale: string; portal?: PortalAccess; sharedFolders?: SharedFolderAccess; logDetails?: LogDetailAccess}>()
</script>
<template>
 <SettingsTabPanel :copy="copy">
  <PortalSettings v-if="portal" :portal="portal" />
  <SharedFolderSettings v-if="sharedFolders" :shared="sharedFolders" :locale="locale" />
  <ServerLogSettings v-if="logDetails" :access="logDetails" />
 </SettingsTabPanel>
</template>
