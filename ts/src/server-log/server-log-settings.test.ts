// @vitest-environment jsdom
import {afterEach,expect,test} from 'vitest'
import {createApp,h,nextTick} from 'vue'
import {AppRoot} from '@synopackageland/ui'
import ServerLogSettings from './ServerLogSettings.vue'
import type {LogDetailStatus} from '../server-log'

afterEach(()=>{document.body.replaceChildren()})
async function settle(){for(let i=0;i<8;i++){await nextTick();await new Promise(r=>setTimeout(r,0))}}
function access(initial:string[]=[]){
 const on=new Set<string>(initial)
 const status=():LogDetailStatus=>({categories:[{id:'db',standard:true,on:on.has('db')}],remaining_seconds:on.size?1800:0,byte_limit:8<<20,bytes_used:0})
 return {locale:'en',status:async()=>status(),set:async(next:readonly string[])=>{on.clear();next.forEach(id=>on.add(id));return status()}}
}
function mount(props:Record<string,unknown>,on:string[]=[]){
 const root=document.createElement('div');document.body.append(root)
 const a=access(on)
 const app=createApp({render:()=>h(AppRoot,null,{default:()=>h(ServerLogSettings,{access:a,...props})})})
 app.mount(root)
 return {app,root}
}

test('title "" leaves the heading out; the section keeps its name',async()=>{
 const {app,root}=mount({title:''})
 try{
  await settle()
  const section=root.querySelector('[data-server-log-settings]')!
  expect(section.querySelector('[data-ui-settings-title]')).toBeNull()
  expect(section.getAttribute('aria-label')).toBe('Server log details')
 }finally{app.unmount()}
 const other=mount({})
 try{
  await settle()
  const section=other.root.querySelector('[data-server-log-settings]')!
  expect(section.querySelector('[data-ui-settings-title]')?.textContent).toBe('Server log details')
  expect(section.hasAttribute('aria-label')).toBe(false)
 }finally{other.app.unmount()}
})

test('"switch off now" goes away under the focus; the focus stays in the panel',async()=>{
 const {app,root}=mount({},['db'])
 try{
  await settle()
  const off=root.querySelector<HTMLButtonElement>('[data-switch-off]')!
  off.focus();off.click()
  await settle()
  expect(root.querySelector('[data-switch-off]')).toBeNull()
  const section=root.querySelector('[data-server-log-settings]')!
  expect(document.activeElement).not.toBe(document.body)
  expect(section.contains(document.activeElement)).toBe(true)
 }finally{app.unmount()}
})
