<script lang="ts">
// Keep recovery visible if the App remounts settings on the same page.
const pageRemovals=new WeakMap<PortalAccess,'removedFromPage'|'removalUnconfirmed'>()
</script>
<script setup lang="ts">
import {computed,onBeforeUnmount,onMounted,ref} from 'vue'
import {Button,Callout,Dialog,Form,FormItem,Input,Link,SettingsSection,Skeleton,Space} from '@synopackageland/ui'
import type {PortalAccess,PortalStatus} from '../context'
import {listenExecutorStatus,useExecutorSetup} from '../delegate/use-executor-setup'
// SDK text in DSM's language comes with ctx.portal; DSM decides who may change the alias.
// With status.entry (below DSM 7.2) the alias form needs the registered entry.
// Approving the executor, or checking it again, changes what the entry allows.
const props=defineProps<{portal:PortalAccess}>()
const setup=useExecutorSetup()
const m=props.portal.messages
// The section starts as the status the access read last and reads it again
//. reading: with none yet, the first status is on its way; the section
// shows the link, alias and actions rows an administrator sees, so the page
// does not move when it arrives (the regression test F6, the regression test D2).
const status=ref<PortalStatus>(),alias=ref(''),busy=ref(false),error=ref(''),reading=ref(true)
const confirmRemoval=ref(false),recovery=ref(pageRemovals.get(props.portal))
let usesEntry=false
let disposed=false
function show(next:PortalStatus){
 if(disposed)return
 status.value=next;alias.value=next.alias||next.defaultAlias
 // A portal's relative API routes disappear with its alias. Match the actual
 // active URL, not fullPage (which also includes DSM's ?standalone launch).
 if(next.url){
  try{
   const url=new URL(next.url),folder=url.pathname.replace(/\/?$/,'/'),page=window.location.pathname
   usesEntry ||= url.origin===window.location.origin&&(page===folder.slice(0,-1)||page.startsWith(folder))
  }catch{/* no usable portal URL */}
 }
}
const last=props.portal.lastStatus?.()
if(last)show(last)
// DSM reloads its web server on a change, so the reply can come late or never.
// After REPLY_MS the panel shows a fresh status and stays busy until the change
// ends either way; then it reads the status again.
const REPLY_MS=5000
const late=Symbol('late')
async function run(change:()=>Promise<PortalStatus>){
 if(busy.value)return
 busy.value=true;error.value=''
 const pending=change()
 try{
  const first=await Promise.race([pending,new Promise<typeof late>(r=>setTimeout(()=>r(late),REPLY_MS))])
  if(first!==late){show(first);return}
  show(await props.portal.status())
  try{await pending}
  finally{show(await props.portal.status())}
 }
 catch(e){if(!disposed)error.value=m[(e as {code?:string})?.code||'']||m.portal_unavailable}
 finally{if(!disposed)busy.value=false}
}
// The entry gates the alias form; the note says what the panel needs next.
const entryPending=computed(()=>!!status.value?.canManage&&!!status.value.entry&&status.value.entry!=='registered')
const note=computed(()=>{
 const s=status.value
 if(!s)return undefined
 if(entryPending.value)return s.entry==='unregistered'?m.entryOff:m.cleanupRequired
 if(s.state==='active')return undefined
 if(s.canManage)return m.inactive
 return s.controlPanel?undefined:m.askAdmin
})
// The panel sits among other settings (the SDK's AppSettingsPage), so none of
// its buttons looks like the page's Apply. The rows are one Form: Apply is a
// tool button after the alias (FormItem #after, so the field keeps its width),
// there only while it would change something (an edited alias, or an inactive
// entry that an alias turns on); Turn off is a text action after the link it
// turns off; Control Panel is a link and Remove entry a quiet text action on
// the value column under them (the UI's button policy).
// link ends in a colon for the CLI's plain panel; the row's label column separates it.
const linkLabel=m.link?.replace(/\s*[:：]\s*$/,'')
// The row of tools: the entry to enable or remove, or the way to Control Panel.
// It starts on the value column under the fields it belongs to; with no field
// above it (someone who may only open Control Panel) it starts at the edge.
const tools=computed(()=>!!status.value&&(entryPending.value||status.value.canManage||!!status.value.controlPanel))
const hasRows=computed(()=>!!status.value&&(status.value.state==='active'||(status.value.canManage&&!entryPending.value)))
// Older CLIs build ctx.portal's messages without this text.
const openControlPanel=computed(()=>m.openControlPanel??m.controlPanel)
const aliasChanged=computed(()=>!!status.value&&(status.value.state!=='active'||alias.value.trim()!==(status.value.alias||status.value.defaultAlias)))
// Enabling the entry also applies the alias: an entry without one stays inactive.
// A refused alias leaves the registered entry and the form to choose another.
async function enable(){
 const next=await props.portal.register!()
 if(!(next.canManage&&next.entry==='registered'&&next.state==='inactive'))return next
 show(next)
 return props.portal.apply(next.alias||next.defaultAlias)
}
function load(){if(!busy.value&&!recovery.value)void props.portal.status().then(show,()=>{}).finally(()=>{if(!disposed)reading.value=false})}
function remove(){if(usesEntry)confirmRemoval.value=true;else void run(()=>props.portal.unregister!())}
async function removeFromPage(){
 confirmRemoval.value=false
 if(busy.value)return
 busy.value=true
 // The web server can drop the reply as well as the next status request.
 // Give a useful next step immediately, without claiming removal succeeded.
 recovery.value='removalUnconfirmed';pageRemovals.set(props.portal,recovery.value)
 try{await props.portal.unregister!();recovery.value='removedFromPage';pageRemovals.set(props.portal,recovery.value)}
 catch{/* The DSM desktop is the independent route for checking the result. */}
 finally{if(!disposed)busy.value=false}
}
let stopListening=()=>{}
onMounted(()=>{stopListening=listenExecutorStatus(setup,load);load()})
onBeforeUnmount(()=>{disposed=true;stopListening()})
</script>
<template>
 <SettingsSection v-if="recovery" :title="m.title" :collapsible="false">
  <Callout tone="info"><span role="status">{{ m[recovery] }}</span></Callout>
  <Link href="/" external>{{ m.openDesktop }}</Link>
 </SettingsSection>
 <SettingsSection v-else-if="status||reading" :title="m.title" :description="note" :collapsible="false" :aria-busy="busy||!status">
  <Form v-if="!status" class="portal-form">
   <FormItem :label="linkLabel" text-only data-placeholder-row><Skeleton width="16rem" height="20px" /></FormItem>
   <FormItem :label="m.alias" data-placeholder-row><Skeleton width="16rem" height="28px" /></FormItem>
   <FormItem :label="false" inset data-placeholder-row><Skeleton width="10rem" height="20px" /></FormItem>
  </Form>
  <Form v-else class="portal-form" @submit.prevent="run(()=>portal.apply(alias))">
   <FormItem v-if="status.state==='active'" :label="linkLabel" field-width="full" text-only>
    <Space align-items="center" spacing="compact" wrap>
     <Link :href="status.url" external>{{ status.url }}</Link>
     <Button v-if="status.canManage&&!entryPending" variant="text" :disabled="busy" data-portal-disable @click="run(()=>portal.disable())">{{ m.disable }}</Button>
    </Space>
   </FormItem>
   <FormItem v-if="status.canManage&&!entryPending" :label="m.alias">
    <Input id="portal-alias" v-model="alias" :aria-label="m.alias" maxlength="64" autocomplete="off" :disabled="busy" />
    <template v-if="aliasChanged" #after><Button type="submit" variant="secondary" :disabled="busy" data-portal-apply>{{ m.apply }}</Button></template>
   </FormItem>
   <!-- The way to Control Panel, and the rare entry actions, follow the fields on the value column. -->
   <FormItem v-if="tools" :label="false" :inset="hasRows" data-portal-tools>
    <Space align-items="center" spacing="regular" wrap>
     <template v-if="entryPending">
      <Button v-if="status.entry==='unregistered'" variant="secondary" :disabled="busy" @click="run(enable)">{{ m.register }}</Button>
      <Button v-else variant="secondary" :disabled="busy" @click="remove">{{ m.unregister }}</Button>
     </template>
     <Link v-else-if="status.canManage||status.controlPanel" data-portal-control-panel @click="portal.openControlPanel()">{{ status.canManage?openControlPanel:m.controlPanel }}</Link>
     <Button v-if="status.canManage&&!entryPending&&status.entry" variant="text" tone="neutral" :disabled="busy" data-portal-remove @click="remove">{{ m.unregister }}</Button>
    </Space>
   </FormItem>
   <Callout v-if="error" tone="danger"><span role="alert">{{ error }}</span></Callout>
  </Form>
 </SettingsSection>
 <Dialog v-model:open="confirmRemoval" :title="m.unregister" :description="m.removeFromPage" :close-label="m.cancel">
  <template #footer><Button variant="secondary" @click="confirmRemoval=false">{{ m.cancel }}</Button><Button variant="danger" :disabled="busy" @click="removeFromPage">{{ m.unregister }}</Button></template>
 </Dialog>
</template>
<style scoped>
/* The kit's FormItem shrinks the field to make room for #after (and keeps
   #after beside it when the row stacks its label): the field would narrow when
   Apply appears. Here the field keeps its width (its fieldWidth cap) and the
   buttons wrap under it when the row has no room beside it. */
.portal-form :deep(div:has(> [data-field-after])){flex-wrap:wrap}
.portal-form :deep(div:has(> [data-field-after]) > [data-field-control]){flex:0 0 100%}
</style>
