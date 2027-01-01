// Browser fixture for server-log.mjs: the server log panel with a stand-in server.
// ?locale=, ?dialog=1 (the panel in a kit Dialog, opened by a button), ?title=, ?desktop=1
// (a stand-in DSM desktop, so the panel offers Support Center).
import '@synopackageland/ui/themes/dsm7-embedded.css'
import {createApp,h,ref} from 'vue'
import {Settings} from '@lucide/vue'
import {Button,Dialog} from '@synopackageland/ui'
import AppShell from '../../src/shell/AppShell.vue'
import ServerLogSettings from '../../src/server-log/ServerLogSettings.vue'
import type {LogDetailStatus} from '../../src/server-log'

const on=new Set<string>(),calls:string[][]=[],launches:unknown[][]=[]
let reads=0
const ids=['debug','perf','db','outbound','ai','sync']
const status=():LogDetailStatus=>({
 categories:ids.map(id=>({id,standard:id!=='sync',on:on.has(id),...(id==='sync'?{label:{en:'Sync'},description:{en:'Each sync run with its counts and time'}}:{})})),
 ...(on.size?{until:'2000-01-01T00:00:00Z'}:{}),remaining_seconds:on.size?1800:0,byte_limit:8<<20,bytes_used:on.size?3<<20:0,
})
const query=new URLSearchParams(location.search)
// other(ids) is another administrator's change on the server.
Object.assign(window,{calls,launches,refuse:false,reads:()=>reads,other:(next:string[])=>{on.clear();next.forEach(id=>on.add(id))}})
if(query.get('desktop'))Object.assign(window,{SYNO:{SDS:{AppLaunch:(...args:unknown[])=>{launches.push(args)}}}})
const locale=query.get('locale')??'en'
const access={
 locale,
 packageId:'ExampleApp',
 status:async()=>{reads++;return status()},
 set:async(next:readonly string[])=>{
  if((window as unknown as {refuse:boolean}).refuse)throw {code:'audit_unavailable',message:'x',ref:'7K3M-Q9TD'}
  calls.push([...next]);on.clear();next.forEach(id=>on.add(id));return status()
 },
}
const open=ref(false)
// ?title= replaces the section title (empty: none, the dialog names it).
const panel=()=>h(ServerLogSettings,{access,...(query.has('title')?{title:query.get('title')!}:{})})
const content=()=>query.get('dialog')?[
 h(Button,{variant:'primary','data-open-dialog':'',onClick:()=>{open.value=true}},()=>'Server log'),
 h(Dialog,{open:open.value,'onUpdate:open':(v:boolean)=>{open.value=v},title:'Server log',width:'640px'},{default:panel}),
]:panel()
createApp({render:()=>h(AppShell,{
 appRoot:true,locale,modelValue:'settings',pages:[{id:'settings',title:'Settings',icon:Settings}],
 ctx:{fullPage:true,displayName:'Example',user:{name:'admin',isAdmin:true}},
},{default:content})}).mount('#app')
