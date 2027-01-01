// Browser fixture for server-log.mjs: the server log panel with a stand-in server. ?locale=
import '@synopackageland/ui/themes/dsm7-embedded.css'
import {createApp,h} from 'vue'
import {Settings} from '@lucide/vue'
import AppShell from '../../src/shell/AppShell.vue'
import ServerLogSettings from '../../src/server-log/ServerLogSettings.vue'
import type {LogDetailStatus} from '../../src/server-log'

const on=new Set<string>(),calls:string[][]=[]
const ids=['debug','perf','db','outbound','ai','sync']
const status=():LogDetailStatus=>({
 categories:ids.map(id=>({id,standard:id!=='sync',on:on.has(id),...(id==='sync'?{label:{en:'Sync'}}:{})})),
 ...(on.size?{until:'2000-01-01T00:00:00Z'}:{}),remaining_seconds:on.size?1800:0,byte_limit:8<<20,bytes_used:on.size?3<<20:0,
})
Object.assign(window,{calls,refuse:false})
const locale=new URLSearchParams(location.search).get('locale')??'en'
const access={
 locale,
 status:async()=>status(),
 set:async(next:readonly string[])=>{
  if((window as unknown as {refuse:boolean}).refuse)throw {code:'audit_unavailable',message:'x',ref:'7K3M-Q9TD'}
  calls.push([...next]);on.clear();next.forEach(id=>on.add(id));return status()
 },
}
createApp({render:()=>h(AppShell,{
 appRoot:true,locale,modelValue:'settings',pages:[{id:'settings',title:'Settings',icon:Settings}],
 ctx:{fullPage:true,displayName:'Example',user:{name:'admin',isAdmin:true}},
},{default:()=>h(ServerLogSettings,{access})})}).mount('#app')
