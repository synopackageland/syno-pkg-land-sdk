<script setup lang="ts">
// The executor's approval in the window's content, in place of the App's
// pages: until the provided executor (ExecutorSetupKey) reads ready, an
// administrator approves it here with the user password (ExecutorSettings),
// and anyone else is told to ask one. A later status that is not ready, or
// one read on reopen, brings it back. Without an executor there is nothing
// to approve. On a full page (Portal or standalone) it names the App with
// ctx.displayName and ctx.appIcon, as a DSM window's title bar does. A
// stopped or starting package waits for no approval: it says so and checks
// again on its own until the executor answers. An approval form already shown
// stays mounted through such answers (useHeldForm). With preload the
// App's pages mount while the first status is read, hidden and inert, so
// their own reads run alongside it; a ready status shows that same instance,
// any other unmounts it and discards what it loaded. purpose is the App's own
// sentence for what it needs system privileges for.
import {computed,inject,onBeforeUnmount,onMounted,provide,ref} from 'vue'
import {Callout,LoadingArea} from '@synopackageland/ui'
import {isFullPage,type Context} from '../context'
import ExecutorSettings from './ExecutorSettings.vue'
import ExecutorConsent from './ExecutorConsent.vue'
import type {CapabilityState,CapabilityStatus} from './executor-setup'
import {ExecutorPreloadKey,ExecutorSetupKey,confirmFailure,lifecycleStatus,listenExecutorStatus} from './use-executor-setup'
import {ShellPageKey} from '../shell/shell-page'
import {delegateCopy} from './copy'
import {appLifecycle,lifecycleCopy} from './lifecycle'
import {useLifecycleRetry} from './use-lifecycle-retry'
import {useHeldForm} from './use-held-form'
const props=defineProps<{admin:boolean;locale?:string;purpose?:string;ctx?:Pick<Context,'reopen'>&Partial<Pick<Context,'displayName'|'appIcon'|'fullPage'|'host'|'call'|'webApi'>>;preload?:boolean}>()
const setup=inject(ExecutorSetupKey,undefined)
const settingsCtx=computed<Pick<Context,'call'|'webApi'>|undefined>(()=>setup?.call?{webApi:props.ctx?.webApi,call:(method,params)=>setup.call!(method,params)}:props.ctx?.call?props.ctx as Pick<Context,'call'|'webApi'>:undefined)
const copy=computed(()=>delegateCopy(props.locale))
const state=ref<CapabilityState|'checking'>('checking'),current=ref<CapabilityStatus>()
// A context that tells neither its launch nor its host is taken for a window.
// Inside AppShell the sidebar (or the phone's bar) names the App; only a full
// page without the shell names it, inside the card.
const inShell=inject(ShellPageKey,undefined)!==undefined
const appName=computed(()=>{const ctx=props.ctx,page=ctx?.fullPage??(ctx?.host?isFullPage({host:ctx.host}):false);return page&&!inShell&&ctx?.displayName?ctx.displayName:undefined})
function show(next:CapabilityStatus){current.value=next;state.value=next.state}
let disposed=false,stopListening=()=>{},stopReopen:(()=>void)|undefined
// A later check keeps what is shown until it answers, so the content stays mounted.
async function check(){
 try{const next=await setup!.status();if(!disposed)show(next)}
 catch(e){if(!disposed){const next=lifecycleStatus(e);if(next)show(next);else{current.value=undefined;state.value='blocked'}}}
}
const lifecycle=computed(()=>appLifecycle(current.value))
// An administrator's approval, once shown, stays mounted until the executor
// reads ready: a later check that says starting or stopped does not take the
// form (and a password being typed) away; ExecutorSettings says it itself.
const {form:settings}=useHeldForm<'settings'>(()=>props.admin&&state.value!=='ready'&&state.value!=='checking'&&!lifecycle.value?'settings':undefined,()=>state.value==='ready')
const preloads=computed(()=>!!props.preload&&!!setup&&(state.value==='ready'||state.value==='checking'))
provide(ExecutorPreloadKey,computed(()=>preloads.value&&state.value==='checking'))
useLifecycleRetry(()=>lifecycle.value,check)
onMounted(()=>{
 if(!setup)return
 stopListening=listenExecutorStatus(setup,next=>{if(!disposed&&!confirmFailure(next))show(next)})
 stopReopen=props.ctx?.reopen(()=>{void check()})
 void check()
})
onBeforeUnmount(()=>{disposed=true;stopReopen?.();stopListening()})
</script>

<template>
  <div v-if="preloads" :class="['executor-pages',{'executor-preloading':state==='checking'}]" :inert="state==='checking'||undefined" :aria-hidden="state==='checking'?'true':undefined"><slot /></div>
  <slot v-else-if="!setup||state==='ready'" />
  <LoadingArea v-if="setup&&state==='checking'" :text="copy.loading" />
  <div v-else-if="setup&&state!=='ready'" class="executor-approval">
    <ExecutorSettings v-if="settings" :admin="true" :locale="locale" :ctx="settingsCtx" :initial="current" :purpose="purpose" title="" layout="page" :app-name="appName" @confirmed="check" />
    <Callout v-else-if="lifecycle" tone="info" role="status">{{ lifecycleCopy(lifecycle,locale) }}</Callout>
    <ExecutorConsent v-else-if="state==='needs-admin-approval'" :admin="false" :locale="locale" :purpose="purpose" layout="page" :app-name="appName" />
    <Callout v-else tone="info">{{ copy.executorBlocked }}</Callout>
  </div>
</template>

<style scoped>
/* Ready pages lay out as if the wrapper were not there; preloading ones have
   the window's size, for components that measure, but are never seen. */
.executor-pages { display: contents; }
.executor-pages.executor-preloading { display: block; position: fixed; inset: 0; visibility: hidden; overflow: hidden; pointer-events: none; }
.executor-approval { padding: var(--ui-space-6, 24px); }
</style>
