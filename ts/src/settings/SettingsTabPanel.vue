<script setup lang="ts">
// One tab of AppSettingsPage: the kit's SettingsPage, with Reset then Apply in
// its footer while a section of the tab registered a draft (useSettingsDraft).
// The footer is there from the first frame the draft is, so nothing moves while
// the user edits; a tab without a draft (the platform's) has no footer.
import {Button, SettingsPage} from '@synopackageland/ui'
import {provideSettingsDrafts} from './draft'
import type {SettingsCopy} from './i18n'
defineProps<{copy: SettingsCopy}>()
const page = provideSettingsDrafts()
</script>
<template>
 <SettingsPage :dirty="page.dirty.value" :saving="page.saving.value" :invalid="page.invalid.value">
  <slot />
  <template v-if="page.has.value" #footer>
   <Button variant="secondary" :disabled="!page.dirty.value || page.saving.value" data-settings-reset @click="page.reset()">{{ copy.reset }}</Button>
   <Button variant="primary" :disabled="!page.dirty.value || page.invalid.value" :loading="page.saving.value" data-settings-apply @click="page.apply()">{{ copy.apply }}</Button>
  </template>
 </SettingsPage>
</template>
