// @vitest-environment jsdom
// On a first install the approval window showed "The App is starting" for
// minutes, with the password field for a moment every few seconds: each
// status read that answered starting took the form away, and what was typed
// with it. Once shown, the form stays mounted, the same input with its text,
// whatever a later background read answers, until the approval is there.
import {afterEach,beforeEach,expect,test,vi} from 'vitest'
import {createApp,h,nextTick,type Component} from 'vue'
import {AppRoot} from '@synopackageland/ui'
import ExecutorApproval from './ExecutorApproval.vue'
import ExecutorSettings from './ExecutorSettings.vue'
import ExecutorNotice from './ExecutorNotice.vue'
import BackgroundSaveSettings from './BackgroundSaveSettings.vue'
import type {BackgroundSaveFacade} from './long-running'
import type {CapabilityStatus,ExecutorSetup} from './executor-setup'
import {ExecutorSetupKey} from './use-executor-setup'
import {lifecycleCopy} from './lifecycle'

const needs:CapabilityStatus={state:'needs-admin-approval',code:'task_missing',reason:'Task is missing.'}
// What later background reads answer, one after another: the package starts,
// its status cannot be read, it is unavailable, a read fails.
const later:Array<CapabilityStatus|Error|{code:string}>=[
 {state:'blocked',code:'executor_unreachable',reason:'APP_STARTING: the executor status request failed.',retry:true},
 {code:'APP_STARTING'},
 {state:'blocked',code:'executor_unreachable',reason:'EXECUTOR_UNAVAILABLE: the executor status request failed.'},
 new Error('network'),
 {state:'blocked',code:'executor_starting',reason:"executor_starting: the executor's start step has not ended."},
]

function windowSetup(){
 const listeners:Array<(s:CapabilityStatus)=>void>=[]
 let answer:CapabilityStatus|Error|{code:string}=needs
 const setup:ExecutorSetup={
  fileDelegate:false,
  async status(){if('state' in answer)return answer;throw answer},
  async authorize(){return {state:'ready'}},
  async control(){return {state:'ready'}},
  subscribe(listener){listeners.push(listener)},
 }
 return {setup,answer(next:CapabilityStatus|Error|{code:string}){answer=next;if('state' in next)listeners.forEach(l=>l(next))}}
}

const cleanup:Array<()=>void>=[]
beforeEach(()=>{vi.useFakeTimers()})
afterEach(()=>{cleanup.splice(0).forEach(fn=>fn());vi.useRealTimers()})
async function mount(component:Component,props:Record<string,unknown>,setup:ExecutorSetup){
 const root=document.createElement('div');document.body.append(root)
 let exposed:{refresh?():unknown}|undefined
 const app=createApp({render:()=>h(AppRoot,{},()=>h(component,{admin:true,locale:'en',...props,ref:(r:unknown)=>{exposed=r as typeof exposed}},()=>h('p',{class:'content'},'App content')))})
 app.provide(ExecutorSetupKey,setup)
 app.mount(root);cleanup.push(()=>{app.unmount();root.remove()})
 await vi.advanceTimersByTimeAsync(0)
 return {root,refresh:()=>exposed?.refresh?.()}
}
async function type(input:HTMLInputElement,text:string){input.value=text;input.dispatchEvent(new Event('input'));await nextTick()}

const bgSdk={
 async status(){throw {code:'EXECUTOR_UNAVAILABLE'}},
 async destination(key:string){return {key,status:'none'}},
} as unknown as BackgroundSaveFacade

for(const [name,component,props,open,selector] of [
 ['ExecutorApproval',ExecutorApproval,{},undefined,'#delegate-password'],
 ['ExecutorSettings',ExecutorSettings,{},undefined,'#delegate-password'],
 ['ExecutorNotice',ExecutorNotice,{ctx:{user:{isAdmin:true}}},(root:Element)=>root.querySelector<HTMLButtonElement>('.executor-notice button')!.click(),'[role=dialog] #delegate-password'],
 ['BackgroundSaveSettings',BackgroundSaveSettings,{sdk:bgSdk,picker:{provider:{},keys:['save']}},undefined,'#save-password'],
] as const){
 test(`${name}: status reads that answer starting, unavailable or an error keep the typed password`,async()=>{
  const pkg=windowSetup()
  const {root,refresh}=await mount(component,props,pkg.setup)
  open?.(root)
  await vi.advanceTimersByTimeAsync(0)
  const input=document.querySelector<HTMLInputElement>(selector)
  expect(input,'the form is shown').not.toBeNull()
  await type(input!,'half-typed')
  for(const next of later){
   pkg.answer(next)
   // A background read: a reopen, the panel's refresh, the lifecycle retry.
   await refresh()
   await vi.advanceTimersByTimeAsync(4_000)
   const now=document.querySelector<HTMLInputElement>(selector)
   expect(now,`${JSON.stringify(next)}`).toBe(input)
   expect(now!.isConnected).toBe(true)
   expect(now!.value).toBe('half-typed')
  }
  // The approval is really there: the form closes.
  pkg.answer({state:'ready'})
  await refresh()
  await vi.advanceTimersByTimeAsync(16_000)
  if(name==='ExecutorApproval')expect(root.querySelector('.content')).not.toBeNull()
  if(name!=='BackgroundSaveSettings')expect(document.querySelector(selector)).toBeNull()
 })
}

// The scope read (the App's delegate.status) answering starting does not turn
// a status that needs approval into "starting".
test('ExecutorSettings: a starting scope read does not replace a status that needs approval',async()=>{
 const pkg=windowSetup()
 const setup={...pkg.setup,fileDelegate:true}
 const call=vi.fn(async()=>{throw {code:'APP_STARTING'}})
 const {root}=await mount(ExecutorSettings,{ctx:{call}},setup)
 expect(call).toHaveBeenCalled()
 expect(root.querySelector('#delegate-password')).not.toBeNull()
 expect(root.textContent).not.toContain(lifecycleCopy('starting','en'))
})
