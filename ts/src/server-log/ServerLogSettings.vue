<script setup lang="ts">
import {computed,nextTick,onBeforeUnmount,onMounted,ref,useTemplateRef,watch} from 'vue'
import {Button,Callout,Form,FormItem,Link,SettingsSection,Skeleton,Space,TagPicker} from '@synopackageland/ui'
import {format,joinSentences,uiLocale} from '../i18n'
import {logCategoryDescription,logCategoryLabel,withErrorNumber,type LogDetailAccess,type LogDetailStatus} from '../server-log'
import {canOpenSupportCenter,openSupportCenter} from '../dsm/support-center'
import {serverLogCatalogs} from './i18n'
// The administrator's server log detail categories (docs/server-log.md): the
// App's declared categories in a multi-select, Apply, "switch off now" and the
// time left. The server checks the administrator and audits every change.
// title replaces the section title; an empty string drops it where a window
// or dialog already names it (the section keeps its name for screen readers).
const props=defineProps<{access:LogDetailAccess;title?:string}>()
const m=computed(()=>serverLogCatalogs[uiLocale(props.access.locale)] as Record<string,string>)
const status=ref<LogDetailStatus>(),chosen=ref<string[]>([]),busy=ref(false),error=ref('')
// remaining_seconds as answered, and when (local time): the minutes count
// from these, not from until against the browser's clock.
const now=ref(Date.now()),answeredAt=ref(Date.now())
let disposed=false,reading=false,timer:ReturnType<typeof setInterval>|undefined
// keepTicks keeps the categories the administrator changed and did not apply.
function show(next:LogDetailStatus,keepTicks=false){
 if(disposed)return
 const before=status.value,ticks=new Set(chosen.value)
 const unsaved=new Set(keepTicks&&before?before.categories.filter(c=>ticks.has(c.id)!==c.on).map(c=>c.id):[])
 status.value=next
 chosen.value=next.categories.filter(c=>unsaved.has(c.id)?ticks.has(c.id):c.on).map(c=>c.id)
 now.value=answeredAt.value=Date.now()
}
function fail(e:unknown){
 if(disposed)return
 const code=(e as {code?:string}|null)?.code??''
 error.value=withErrorNumber(m.value[code]??m.value.unavailable!,e,props.access.locale)
}
async function run(work:()=>Promise<LogDetailStatus>){
 if(busy.value)return
 busy.value=true;error.value=''
 try{show(await work())}catch(e){fail(e)}finally{if(!disposed)busy.value=false}
}
const options=computed(()=>(status.value?.categories??[]).map(c=>({value:c.id,label:logCategoryLabel(c,props.access.locale),description:logCategoryDescription(c,props.access.locale)})))
const descriptions=computed(()=>Object.fromEntries(options.value.map(o=>[o.value,o.description])))
const anyOn=computed(()=>!!status.value?.categories.some(c=>c.on))
const changed=computed(()=>!!status.value?.categories.some(c=>chosen.value.includes(c.id)!==c.on))
// The server counts down; the panel only shows the minutes, rounded up.
const minutes=computed(()=>{
 const s=status.value
 if(!s)return 0
 return Math.max(0,Math.ceil((s.remaining_seconds*1000-(now.value-answeredAt.value))/60000))
})
function size(n:number){return n>=1<<20?`${(n/(1<<20)).toFixed(1)} MB`:`${Math.ceil(n/1024)} KB`}
const summary=computed(()=>{
 const s=status.value
 if(!s||!anyOn.value||minutes.value<=0)return ''
 return joinSentences([format(m.value.remaining!,{minutes:minutes.value},props.access.locale),format(m.value.used!,{used:size(s.bytes_used),limit:size(s.byte_limit)},props.access.locale)],props.access.locale)
})
// On a settings page the categories are a labelled row on the label column,
// level with the other panels' fields; in a dialog (title "") they take the
// whole width. Apply is a tool button after the categories, there only while
// the choice differs from what is on: the page's own Apply is the only capsule.
const supportCenter=computed(()=>!!props.access.packageId&&canOpenSupportCenter())
// Apply and "switch off now" turn disabled (or go) under the focus while the
// request runs and after it: the focus would fall to the page, where Escape no
// longer reaches a dialog around the panel. It stays in the panel: on the
// section while nothing can take it, then on the categories.
const section=useTemplateRef<{$el?:Element}>('section')
let holdFocus=false
function sectionEl(){const el=section.value?.$el;return el instanceof HTMLElement?el:undefined}
// Lost: on the page, gone, a disabled button, or held on the section itself.
function focusLost(el:HTMLElement){const a=document.activeElement;return !a||a===document.body||a===el||!a.isConnected||(a as HTMLButtonElement).disabled===true}
function keepFocus(){
 const el=sectionEl()
 if(!holdFocus||!el||!focusLost(el))return
 // The categories' combobox itself takes the focus once enabled again.
 const picker=busy.value?null:el.querySelector<HTMLElement>('[data-categories]')
 const target=picker&&picker.tabIndex>=0&&picker.getAttribute('aria-disabled')!=='true'?picker:undefined
 if(target){target.focus({preventScroll:true});holdFocus=false;return}
 el.tabIndex=-1
 el.focus({preventScroll:true})
}
watch([busy,anyOn,changed],()=>{void nextTick(keepFocus)},{flush:'post'})
function hold(){const el=sectionEl();holdFocus=!!el&&el.contains(document.activeElement)}
function apply(){hold();void run(()=>props.access.set(chosen.value))}
function off(){hold();void run(()=>props.access.set([]))}
// Another administrator may change the state, and the categories switch off
// by themselves: re-read once a minute while the page is visible, and when it
// becomes visible or focused again. Nothing is read while it is hidden.
function reread(){
 if(document.visibilityState==='hidden'||busy.value||reading||!status.value)return
 reading=true
 void props.access.status().then(next=>show(next,true),()=>{}).finally(()=>{reading=false})
}
function onVisible(){if(document.visibilityState==='visible')reread()}
onMounted(()=>{
 void run(()=>props.access.status())
 timer=setInterval(()=>{now.value=Date.now();reread()},60000)
 document.addEventListener('visibilitychange',onVisible)
 window.addEventListener('focus',reread)
})
onBeforeUnmount(()=>{
 disposed=true
 if(timer)clearInterval(timer)
 document.removeEventListener('visibilitychange',onVisible)
 window.removeEventListener('focus',reread)
})
</script>
<template>
 <SettingsSection ref="section" :title="title??m.title" :aria-label="title===''?m.title:undefined" :description="m.description" :collapsible="false" :aria-busy="busy||!status" data-server-log-settings>
  <Skeleton v-if="!status&&!error" width="16rem" height="28px" data-placeholder-row />
  <template v-else-if="status">
   <!-- On a settings page: a labelled row, the categories on the field column and
        the buttons after it, so the field keeps its width when Apply appears. -->
   <Form v-if="title!==''" class="server-log-form" @submit.prevent data-server-log-form>
    <FormItem :label="m.categories" field-width="lg">
    <TagPicker v-model="chosen" class="server-log-picker" :options="options" :colored="false" :disabled="busy" :placeholder="m.choose" :search-placeholder="m.search" :empty-text="m.noMatch" :label="m.title" width="100%" preserve-order data-categories>
     <template #option="{row}">
      <span class="server-log-option" :data-category="row.value"><span>{{ row.label }}</span><small v-if="descriptions[row.value]">{{ descriptions[row.value] }}</small></span>
     </template>
    </TagPicker>
     <template v-if="changed||anyOn||supportCenter" #after><Space align-items="center" spacing="compact" wrap>
     <Button v-if="changed" variant="secondary" :disabled="busy" data-apply @click="apply">{{ m.apply }}</Button>
     <Button v-if="anyOn" variant="secondary" :disabled="busy" data-switch-off @click="off">{{ m.switchOff }}</Button>
     <Link v-if="supportCenter" class="server-log-support" data-support-center @click="openSupportCenter(access.packageId!)">{{ m.supportCenter }}</Link>
     </Space></template>
    </FormItem>
    <FormItem v-show="summary" :label="false" inset><p class="server-log-left" role="status" data-time-left>{{ summary }}</p></FormItem>
   </Form>
   <template v-else>
    <div class="server-log-controls">
    <TagPicker v-model="chosen" class="server-log-picker" :options="options" :colored="false" :disabled="busy" :placeholder="m.choose" :search-placeholder="m.search" :empty-text="m.noMatch" :label="m.title" width="30rem" preserve-order data-categories>
     <template #option="{row}">
      <span class="server-log-option" :data-category="row.value"><span>{{ row.label }}</span><small v-if="descriptions[row.value]">{{ descriptions[row.value] }}</small></span>
     </template>
    </TagPicker>
     <Button v-if="changed" variant="secondary" :disabled="busy" data-apply @click="apply">{{ m.apply }}</Button>
     <Button v-if="anyOn" variant="secondary" :disabled="busy" data-switch-off @click="off">{{ m.switchOff }}</Button>
     <Link v-if="supportCenter" class="server-log-support" data-support-center @click="openSupportCenter(access.packageId!)">{{ m.supportCenter }}</Link>
    </div>
    <p class="server-log-left" role="status" data-time-left>{{ summary }}</p>
   </template>
  </template>
  <Callout v-if="error" tone="danger" dismiss-scope="occurrence"><span role="alert">{{ error }}</span></Callout>
 </SettingsSection>
</template>
<style scoped>
.server-log-controls{display:flex;align-items:center;flex-wrap:wrap;gap:var(--ui-space-2,8px) var(--ui-space-3,12px)}
.server-log-controls :deep(.server-log-picker){flex:1 1 16rem;min-width:0;max-width:28rem}
.server-log-option{display:flex;flex-direction:column;min-width:0}
.server-log-option small{font-size:var(--ui-font-size-sm,12px);line-height:16px;color:var(--ui-text-secondary);display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden}
.server-log-left{margin:0;color:var(--ui-text-secondary)}
.server-log-controls + .server-log-left{margin-top:var(--ui-space-2,8px)}
.server-log-left:empty{display:none}
[data-server-log-settings]:focus{outline:none}
/* The kit's FormItem shrinks the field to make room for #after (and keeps
   #after beside it when the row stacks its label): the field would narrow when
   Apply appears. Here the field keeps its width (its fieldWidth cap) and the
   buttons wrap under it when the row has no room beside it. */
.server-log-form :deep(div:has(> [data-field-after])){flex-wrap:wrap}
.server-log-form :deep(div:has(> [data-field-after]) > [data-field-control]){flex:0 0 100%}

@media (max-width:600px){.server-log-controls :deep(.server-log-picker){flex-basis:100%;max-width:none}}
</style>
