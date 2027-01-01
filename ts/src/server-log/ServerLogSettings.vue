<script setup lang="ts">
import {computed,onBeforeUnmount,onMounted,ref} from 'vue'
import {Button,Callout,Checkbox,FormActions,SettingsRow,SettingsSection,Skeleton} from '@synopackageland/ui'
import {format,uiLocale} from '../i18n'
import {logCategoryLabel,withErrorNumber,type LogDetailAccess,type LogDetailStatus} from '../server-log'
import {serverLogCatalogs} from './i18n'
// The administrator's server log detail categories (docs/server-log.md): the
// App's declared categories as checkboxes, the time left and "switch off now".
// The server checks the administrator and audits every change.
const props=defineProps<{access:LogDetailAccess}>()
const m=computed(()=>serverLogCatalogs[uiLocale(props.access.locale)] as Record<string,string>)
const status=ref<LogDetailStatus>(),selected=ref<Record<string,boolean>>({}),busy=ref(false),error=ref('')
// remaining_seconds as answered, and when (local time): the minutes count
// from these, not from until against the browser's clock.
const now=ref(Date.now()),answeredAt=ref(Date.now())
let disposed=false,timer:ReturnType<typeof setInterval>|undefined
// keepTicks keeps the boxes the administrator changed and did not apply.
function show(next:LogDetailStatus,keepTicks=false){
 if(disposed)return
 const before=status.value,ticks=selected.value
 const unsaved=new Set(keepTicks&&before?before.categories.filter(c=>!!ticks[c.id]!==c.on).map(c=>c.id):[])
 status.value=next
 selected.value=Object.fromEntries(next.categories.map(c=>[c.id,unsaved.has(c.id)?!!ticks[c.id]:c.on]))
 now.value=answeredAt.value=Date.now()
}
function fail(e:unknown){
 if(disposed)return
 const code=(e as {code?:string}|null)?.code??''
 error.value=withErrorNumber(m.value[`serverLog.${code}`]??m.value['serverLog.unavailable']!,e,props.access.locale)
}
async function run(work:()=>Promise<LogDetailStatus>){
 if(busy.value)return
 busy.value=true;error.value=''
 try{show(await work())}catch(e){fail(e)}finally{if(!disposed)busy.value=false}
}
const anyOn=computed(()=>!!status.value?.categories.some(c=>c.on))
const changed=computed(()=>!!status.value?.categories.some(c=>!!selected.value[c.id]!==c.on))
// The server counts down; the panel only shows the minutes, rounded up.
const minutes=computed(()=>{
 const s=status.value
 if(!s)return 0
 return Math.max(0,Math.ceil((s.remaining_seconds*1000-(now.value-answeredAt.value))/60000))
})
const left=computed(()=>anyOn.value&&minutes.value>0?format(m.value['serverLog.remaining']!,{minutes:minutes.value},props.access.locale):m.value['serverLog.allOff'])
function size(n:number){return n>=1<<20?`${(n/(1<<20)).toFixed(1)} MB`:`${Math.ceil(n/1024)} KB`}
const used=computed(()=>status.value&&anyOn.value?format(m.value['serverLog.used']!,{used:size(status.value.bytes_used),limit:size(status.value.byte_limit)},props.access.locale):'')
function apply(){void run(()=>props.access.set(Object.entries(selected.value).filter(([,on])=>on).map(([id])=>id)))}
function off(){void run(()=>props.access.set([]))}
onMounted(()=>{
 void run(()=>props.access.status())
 // Re-read once a minute: the categories switch off by themselves.
 timer=setInterval(()=>{now.value=Date.now();if(anyOn.value&&!busy.value)void props.access.status().then(next=>show(next,true),()=>{})},60000)
})
onBeforeUnmount(()=>{disposed=true;if(timer)clearInterval(timer)})
</script>
<template>
 <SettingsSection :title="m['serverLog.title']" :description="m['serverLog.description']" :collapsible="false" :aria-busy="busy||!status" data-server-log-settings>
  <template v-if="!status&&!error"><SettingsRow label="" data-placeholder-row><Skeleton width="16rem" height="20px" /></SettingsRow></template>
  <template v-else-if="status">
   <SettingsRow v-for="c in status.categories" :key="c.id" label="">
    <Checkbox v-model="selected[c.id]" :data-category="c.id" :disabled="busy" :label="logCategoryLabel(c,access.locale)" />
   </SettingsRow>
   <SettingsRow label=""><span role="status" data-time-left>{{ left }}</span><span v-if="used"> · {{ used }}</span></SettingsRow>
   <SettingsRow label="" field-width="full">
    <FormActions>
     <Button variant="primary" :disabled="busy||!changed" data-apply @click="apply">{{ m['serverLog.apply'] }}</Button>
     <Button v-if="anyOn" variant="secondary" :disabled="busy" data-switch-off @click="off">{{ m['serverLog.switchOff'] }}</Button>
    </FormActions>
   </SettingsRow>
  </template>
  <Callout v-if="error" tone="danger" dismiss-scope="occurrence"><span role="alert">{{ error }}</span></Callout>
 </SettingsSection>
</template>
