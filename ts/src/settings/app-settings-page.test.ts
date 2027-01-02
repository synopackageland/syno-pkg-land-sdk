// @vitest-environment jsdom
// AppSettingsPage's rules: the platform's tab shows only with something in it
// for this user, one tab in all draws no tab strip, a draft survives a tab
// switch, and a tab has one Apply (with Reset) that applies every changed section.
import {afterEach,expect,test,vi} from 'vitest'
import {createApp,defineComponent,h,nextTick,reactive,ref,type Component,type Slots} from 'vue'
import {AppRoot,SettingsSection} from '@synopackageland/ui'
import AppSettingsPage from './AppSettingsPage.vue'
import {useSettingsDraft} from './draft'
import type {PortalAccess,PortalStatus,SharedFolderAccess,SharedFolderItem,SharedFolderStatus} from '../context'
import type {LogDetailAccess,LogDetailStatus} from '../server-log'

// jsdom has neither; SectionTabs measures its indicator with them.
globalThis.CSS??={escape:(value:string)=>value} as never
globalThis.ResizeObserver??=class{observe(){}unobserve(){}disconnect(){}} as never

const settle=async()=>{for(let i=0;i<10;i++){await nextTick();await new Promise(r=>setTimeout(r,0))}}
const mounted:(()=>void)[]=[]
afterEach(()=>{for(const unmount of mounted.splice(0))unmount()})

const active:PortalStatus={state:'active',canManage:true,controlPanel:true,alias:'demo',defaultAlias:'demo',url:'https://nas/demo/'}
const portal={messages:new Proxy({},{get:(_,k)=>String(k)}),status:async()=>active,lastStatus:()=>active,apply:async()=>active,disable:async()=>active,openControlPanel(){}} as unknown as PortalAccess
const folders=(n:number)=>({messages:new Proxy({},{get:(_,k)=>String(k)}),canGrant:()=>false,grant:async()=>{throw new Error()},openControlPanel(){},
 status:async():Promise<SharedFolderStatus>=>({account:'app',pending:false,folders:Array.from({length:n},(_,i)=>({key:`f${i}`,name:`Folder ${i}`,path:`/volume1/f${i}`,exists:true,required:'read',granted:'read',state:'ready'}) as SharedFolderItem)})}) as unknown as SharedFolderAccess
const logStatus:LogDetailStatus={categories:[{id:'db',standard:true,on:false}],remaining_seconds:0,byte_limit:1<<20,bytes_used:0}
const log=(served:boolean):LogDetailAccess=>({locale:'en',status:async()=>{if(!served)throw {code:'unknown_method'};return logStatus},set:async()=>logStatus})

// A section with one field and its draft, as an App writes one.
function section(name:string,saved:{value:string},order:string[]=[]){
 return defineComponent({setup(){
  const value=ref(saved.value)
  useSettingsDraft({dirty:()=>value.value!==saved.value,reset:()=>{value.value=saved.value},apply:async()=>{order.push(name);if(value.value==='refused')return false;saved.value=value.value}})
  return ()=>h(SettingsSection,{title:name,collapsible:false},()=>h('input',{value:value.value,onInput:(e:Event)=>{value.value=(e.target as HTMLInputElement).value},'data-field':name}))
 }})
}

async function mount(props:Record<string,unknown>,slots:Slots|Record<string,()=>unknown>){
 const root=document.createElement('div');document.body.append(root)
 const app=createApp({render:()=>h(AppRoot,null,()=>h(AppSettingsPage as Component,{ctx:{locale:'en'},...props},slots))})
 app.mount(root);await settle()
 mounted.push(()=>{app.unmount();root.remove()})
 const tabs=()=>Array.from(root.querySelectorAll('[data-ui-tab-value]')).map(e=>e.getAttribute('data-ui-tab-value'))
 const field=(name:string)=>root.querySelector<HTMLInputElement>(`input[data-field="${name}"]`)!
 const type=async(name:string,text:string)=>{const input=field(name);input.value=text;input.dispatchEvent(new Event('input'));await settle()}
 const buttons=(selector:string)=>Array.from(root.querySelectorAll<HTMLButtonElement>(selector))
 return {root,tabs,field,type,buttons}
}

test('one tab in all draws no tab strip',async()=>{
 const v=await mount({tabs:[{id:'general',title:'General'}]},{'tab-general':()=>h('p',{'data-general':''},'General settings')})
 expect(v.root.querySelector('[role=tablist]')).toBeNull()
 expect(v.tabs()).toEqual([])
 expect(v.root.querySelector('[data-ui-settings-page] [data-general]')).not.toBeNull()
})

test('the platform tab comes last, and only with something in it for this user',async()=>{
 const general={'tab-general':()=>h('p','General settings')}
 const tabs=[{id:'general',title:'General'}]
 // Nothing for this user: an ordinary user without a portal, whatever the App passes.
 expect((await mount({tabs,sharedFolders:folders(1),logDetails:log(true),admin:false},general)).tabs()).toEqual([])
 // An administrator, but no folder stored and no server log details served.
 expect((await mount({tabs,sharedFolders:folders(0),logDetails:log(false),admin:true},general)).tabs()).toEqual([])
 // The portal is declared: everyone sees its link or the way to it.
 const withPortal=await mount({tabs,ctx:{locale:'en',portal}},general)
 expect(withPortal.tabs()).toEqual(['general','platform'])
 expect(withPortal.root.querySelector('[data-ui-tab-value=platform]')!.textContent).toBe('Advanced')
 // A stored folder, or served log details, for an administrator.
 expect((await mount({tabs,sharedFolders:folders(1),admin:true},general)).tabs()).toEqual(['general','platform'])
 const logged=await mount({tabs,logDetails:log(true),ctx:{locale:'en',user:{name:'admin',isAdmin:true}}},general)
 expect(logged.tabs()).toEqual(['general','platform'])
 expect(logged.root.querySelector('[data-settings-tab=platform] [data-server-log-settings]')).not.toBeNull()
},20000)

test('with no tab of its own the App gets the platform part alone, without a strip',async()=>{
 const v=await mount({tabs:[],ctx:{locale:'en',portal}},{})
 expect(v.tabs()).toEqual([])
 expect(v.root.querySelector('[data-settings-tab=platform] [data-ui-settings-page-footer]')).toBeNull()
 expect(v.root.textContent).toContain('https://nas/demo/')
 // Nothing at all: nothing drawn.
 const empty=await mount({tabs:[]},{})
 expect(empty.root.querySelector('[data-app-settings]')).toBeNull()
})

test('a draft survives a tab switch',async()=>{
 const saved=reactive({value:'first'})
 const v=await mount({tabs:[{id:'general',title:'General'}],ctx:{locale:'en',portal}},{'tab-general':(S=>()=>h(S))(section('General',saved))})
 await v.type('General','edited')
 ;(v.root.querySelector('[data-ui-tab-value=platform]') as HTMLElement).click();await settle()
 ;(v.root.querySelector('[data-ui-tab-value=general]') as HTMLElement).click();await settle()
 expect(v.field('General').value).toBe('edited')
 expect(v.buttons('[data-settings-apply]')[0]!.disabled).toBe(false)
})

test('a tab has one Apply, after Reset, for all its sections; the platform tab has none',async()=>{
 const a=reactive({value:'a'}),b=reactive({value:'b'}),order:string[]=[]
 const v=await mount({tabs:[{id:'general',title:'General'}],ctx:{locale:'en',portal}},{'tab-general':((A,B)=>()=>[h(A),h(B)])(section('A',a,order),section('B',b,order))})
 const footer=v.root.querySelector('[data-settings-tab=general] [data-ui-settings-page-footer]')!
 expect(Array.from(footer.querySelectorAll('button')).map(b=>b.textContent!.trim())).toEqual(['Reset','Apply'])
 expect(v.root.querySelectorAll('[data-settings-tab=general] [data-variant=primary]').length).toBe(1)
 expect(v.root.querySelector('[data-settings-tab=platform] [data-ui-settings-page-footer]')).toBeNull()
 expect(v.root.querySelector('[data-settings-tab=platform] [data-variant=primary]')).toBeNull()
 // The footer is there before any edit, with nothing to apply.
 const [reset]=v.buttons('[data-settings-reset]'),[apply]=v.buttons('[data-settings-apply]')
 expect([reset!.disabled,apply!.disabled]).toEqual([true,true])
 // Reset puts every changed field back.
 await v.type('A','a2');await v.type('B','b2')
 reset!.click();await settle()
 expect([v.field('A').value,v.field('B').value]).toEqual(['a','b'])
 // Apply saves only the changed sections, in page order.
 await v.type('B','b3');await v.type('A','a3')
 apply!.click();await settle()
 expect(order).toEqual(['A','B'])
 expect([a.value,b.value]).toEqual(['a3','b3'])
 expect(apply!.disabled).toBe(true)
})

test('a section that is not saved stops Apply; the sections after it keep their drafts',async()=>{
 const a=reactive({value:'a'}),b=reactive({value:'b'}),order:string[]=[]
 const v=await mount({tabs:[{id:'general',title:'General'}]},{'tab-general':((A,B)=>()=>[h(A),h(B)])(section('A',a,order),section('B',b,order))})
 await v.type('A','refused');await v.type('B','b2')
 v.buttons('[data-settings-apply]')[0]!.click();await settle()
 expect(order).toEqual(['A'])
 expect(b.value).toBe('b')
 expect(v.field('B').value).toBe('b2')
})

test('useSettingsDraft outside the page does nothing',()=>{
 const apply=vi.fn()
 const root=document.createElement('div')
 const app=createApp({setup(){useSettingsDraft({dirty:()=>true,apply,reset(){}});return ()=>h('p','alone')}})
 expect(()=>app.mount(root)).not.toThrow()
 app.unmount()
 expect(apply).not.toHaveBeenCalled()
})

test('refresh() reads the platform panels again and keeps the App\'s drafts',async()=>{
 const saved=reactive({value:'first'})
 const status=vi.fn(async()=>active)
 const page=ref<{refresh():void}>()
 const root=document.createElement('div');document.body.append(root)
 const General=section('General',saved)
 const app=createApp({render:()=>h(AppRoot,null,()=>h(AppSettingsPage as Component,{ref:page,ctx:{locale:'en',portal:{...portal,status}},tabs:[{id:'general',title:'General'}]},{'tab-general':()=>h(General)}))})
 app.mount(root);await settle()
 mounted.push(()=>{app.unmount();root.remove()})
 const input=root.querySelector<HTMLInputElement>('input[data-field="General"]')!
 input.value='edited';input.dispatchEvent(new Event('input'));await settle()
 const before=status.mock.calls.length
 page.value!.refresh();await settle()
 expect(status.mock.calls.length).toBeGreaterThan(before)
 expect(root.querySelector<HTMLInputElement>('input[data-field="General"]')!.value).toBe('edited')
})

// A Shared Folder answer arriving late turns one tab into two, and log details
// that are not served turn two into one: the App's tab stays mounted through
// both, with the draft typed meanwhile and the same field.
test('the App\'s tab stays mounted when the platform tab comes or goes',async()=>{
 let answerFolders:(s:SharedFolderStatus)=>void=()=>{}
 const refusals:((e:unknown)=>void)[]=[]
 const shared={...folders(1),status:()=>new Promise<SharedFolderStatus>(r=>{answerFolders=r})} as SharedFolderAccess
 const saved=reactive({value:'first'})
 const General=section('General',saved)
 const one=await mount({tabs:[{id:'general',title:'General'}],sharedFolders:shared,admin:true},{'tab-general':()=>h(General)})
 expect(one.tabs()).toEqual([])
 const field=one.field('General')
 await one.type('General','typed before')
 answerFolders(await folders(1).status());await settle()
 expect(one.tabs()).toEqual(['general','platform'])
 expect(one.field('General')).toBe(field)
 expect(field.value).toBe('typed before')
 expect(one.buttons('[data-settings-apply]').length).toBe(1)

 const Other=section('General',reactive({value:'first'}))
 const log={locale:'en',status:()=>new Promise<LogDetailStatus>((_,r)=>{refusals.push(r)}),set:async()=>logStatus} as LogDetailAccess
 const two=await mount({tabs:[{id:'general',title:'General'}],logDetails:log,admin:true},{'tab-general':()=>h(Other)})
 expect(two.tabs()).toEqual(['general','platform'])
 const second=two.field('General')
 await two.type('General','typed meanwhile')
 // The page's probe and the panel's own read both learn it is not served.
 for(const refuse of refusals)refuse({code:'unknown_method'});await settle()
 expect(two.tabs()).toEqual([])
 expect(two.field('General')).toBe(second)
 expect(second.value).toBe('typed meanwhile')
 expect(two.root.querySelector('[data-app-settings] [data-settings-tab=general]')).not.toBeNull()
},20000)

// The executor's section shows for an administrator only while there is
// something to do; background saves show for every user of an App that has
// them; both come before the portal, the server log last.
test('the platform tab takes the executor approval and background saves, each only when it has something',async()=>{
 const tabs=[{id:'general',title:'General'}],general={'tab-general':()=>h('p','General')}
 const executor=(state:string)=>({status:async()=>({state}),authorize:async()=>({state:'ready'}),control:async()=>({state:'ready'})})
 const call=(saves:boolean)=>vi.fn(async(method:string)=>{
  if(method==='delegate.status'&&saves)return {lifetime:'until-revoked',destinations:['exports']}
  throw {code:'unknown_method'}
 })
 const admin={name:'admin',isAdmin:true},user={name:'alice',isAdmin:false}
 // Ready: nothing to do, no section and no tab for it.
 expect((await mount({tabs,ctx:{locale:'en',user:admin,executor:executor('ready'),call:call(false)}},general)).tabs()).toEqual([])
 // Approval needed: the administrator's section.
 const approval=await mount({tabs,ctx:{locale:'en',user:admin,executor:executor('needs-admin-approval'),call:call(false)}},general)
 expect(approval.tabs()).toEqual(['general','platform'])
 expect(approval.root.querySelector('[data-settings-tab=platform] [data-executor-consent]')).not.toBeNull()
 // An ordinary user is never asked to approve here.
 expect((await mount({tabs,ctx:{locale:'en',user,executor:executor('needs-admin-approval'),call:call(false)}},general)).tabs()).toEqual([])
 // Background saves, for an ordinary user too, before the portal.
 const saves=await mount({tabs,ctx:{locale:'en',user,portal,executor:executor('ready'),call:call(true)}},general)
 expect(saves.tabs()).toEqual(['general','platform'])
 const sections=Array.from(saves.root.querySelectorAll('[data-settings-tab=platform] [data-ui-settings-title]')).map(t=>t.textContent!.trim())
 expect(sections).toEqual(['Background saves','title'])
},30000)
