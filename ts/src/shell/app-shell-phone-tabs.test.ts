// @vitest-environment jsdom
import {afterEach,expect,test,vi} from 'vitest'
import {createApp,defineComponent,h,nextTick,onMounted,ref} from 'vue'
import {Download,FileText,Home,List,Settings,Star} from '@lucide/vue'
import AppShell from './AppShell.vue'
import {phoneTabItems,sidebarGroups,type AppShellPage} from './app-pages'

afterEach(()=>{vi.restoreAllMocks();vi.unstubAllGlobals();document.body.innerHTML=''})
async function settle(){await nextTick();await nextTick();await nextTick()}
function viewport(width:number,coarse:boolean){
 vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width} as DOMRect)
 const media=new EventTarget() as MediaQueryList
 Object.assign(media,{matches:coarse,media:'(pointer: coarse)',addListener:()=>{},removeListener:()=>{}})
 vi.stubGlobal('matchMedia',vi.fn(()=>media))
}
function mount(props:{pages:readonly AppShellPage[];modelValue?:string;[key:string]:unknown},slots?:Record<string,unknown>){
 const page=ref(String(props.modelValue ?? 'home'))
 const updates:string[]=[]
 const root=document.createElement('div');document.body.append(root)
 const app=createApp({render:()=>h(AppShell,{appRoot:true,locale:'en',...props,modelValue:page.value,'onUpdate:modelValue':(key:string)=>{updates.push(key);page.value=key}},slots)})
 app.mount(root)
 return {root,page,updates,unmount:()=>app.unmount()}
}
const tabs=(root:Element)=>Array.from(root.querySelectorAll<HTMLButtonElement>('[data-ui-tab-bar-item]'))

const pages:AppShellPage[]=[
 {id:'home',title:'Home',icon:Home},
 {id:'settings',title:'Settings',icon:Settings,placement:'bottom'},
 {id:'logs',title:'Logs',icon:FileText,group:'Tools'},
 {id:'detail',title:'Detail',hidden:true},
 {id:'plain',title:'Plain'},
]

test('a phone shows the sidebar pages as labelled tabs that follow and set the page',async()=>{
 viewport(390,true)
 const {root,page,updates,unmount}=mount({pages})
 try{
  await settle()
  const bar=root.querySelector('[data-ui-tab-bar]')
  expect(bar).not.toBeNull()
  // The sidebar's order and pages: groups first, bottom placement last, hidden left out.
  expect(tabs(root).map(tab=>tab.getAttribute('data-ui-tab-bar-item'))).toEqual(['home','plain','logs','settings'])
  expect(tabs(root).map(tab=>tab.textContent?.trim())).toEqual(['Home','Plain','Logs','Settings'])
  // The UI's labelled bar (its default since 0.25.40): an icon over the page's
  // title, which is also the tab's accessible name.
  expect(bar!.hasAttribute('data-ui-tab-bar-labelled')).toBe(true)
  const home=root.querySelector('[data-ui-tab-bar-item="home"]')!
  expect(home.querySelector('[data-ui-tab-bar-glyph] svg')).not.toBeNull()
  expect(home.querySelector('[data-ui-tab-bar-label]')?.classList.contains('sr-only')).toBe(false)
  expect(home.hasAttribute('data-icon-only')).toBe(false)
  // A page without an icon shows its title alone, as AppTabBar does.
  const plain=root.querySelector('[data-ui-tab-bar-item="plain"]')!
  expect(plain.querySelector('[data-ui-tab-bar-glyph]')).toBeNull()
  expect(plain.querySelector('[data-ui-tab-bar-label]')?.textContent).toBe('Plain')
  expect(root.querySelector('[data-ui-tab-bar-item="home"]')?.getAttribute('aria-current')).toBe('page')
  root.querySelector<HTMLButtonElement>('[data-ui-tab-bar-item="logs"]')!.click();await settle()
  expect(updates).toEqual(['logs'])
  expect(root.querySelector('[data-ui-tab-bar-item="logs"]')?.getAttribute('aria-current')).toBe('page')
  // A page outside the tabs marks none current.
  page.value='detail';await settle()
  expect(root.querySelector('[data-ui-tab-bar] [aria-current="page"]')).toBeNull()
  // The More tab opens the navigation drawer in place of the menu button.
  expect(root.querySelector('[data-ui-mobile-menu]')).toBeNull()
  root.querySelector<HTMLButtonElement>('[data-ui-tab-bar-more]')!.click();await settle()
  expect(document.querySelector('[data-ui-nav-drawer]')?.getAttribute('data-state')).toBe('open')
 }finally{unmount()}
})

test.each([
 {name:'desktop',width:1280,coarse:false,ctx:undefined},
 {name:'narrow desktop',width:390,coarse:false,ctx:undefined},
 {name:'DSM window',width:390,coarse:true,ctx:{fullPage:false}},
 {name:'wide full page',width:1280,coarse:true,ctx:{fullPage:true}},
])('no tab bar on a $name',async({width,coarse,ctx})=>{
 viewport(width,coarse)
 const {root,unmount}=mount({pages,ctx})
 try{
  await settle()
  expect(root.querySelector('[data-ui-tab-bar]')).toBeNull()
 }finally{unmount()}
})

test('a full page in the Portal on a phone shows the tab bar',async()=>{
 viewport(390,true)
 const {root,unmount}=mount({pages,ctx:{fullPage:true}})
 try{
  await settle()
  expect(tabs(root)).toHaveLength(4)
 }finally{unmount()}
})

test('more than the bar holds goes under More, which lists the rest and the drawer',async()=>{
 viewport(390,true)
 const many:AppShellPage[]=[Home,Download,List,Star,FileText,Settings].map((icon,index)=>({id:`p${index}`,title:`Page ${index}`,icon}))
 const {root,updates,unmount}=mount({pages:many,modelValue:'p0'})
 try{
  await settle()
  expect(tabs(root).map(tab=>tab.getAttribute('data-ui-tab-bar-item'))).toEqual(['p0','p1','p2','p3'])
  const more=root.querySelector<HTMLButtonElement>('[data-ui-tab-bar-more]')!
  expect(more).not.toBeNull()
  more.dispatchEvent(new PointerEvent('pointerdown',{bubbles:true,button:0}));more.click();await settle()
  const items=Array.from(document.querySelectorAll<HTMLElement>('[role="menuitem"]'))
  expect(items.map(item=>item.textContent?.trim())).toEqual(['Page 4','Page 5','Application navigation'])
  items[1]!.click();await settle()
  expect(updates).toEqual(['p5'])
  expect(root.querySelector('[data-ui-tab-bar-more]')?.getAttribute('aria-current')).toBe('page')
 }finally{unmount()}
})

test("phoneTabs 'none' keeps the drawer as the navigation",async()=>{
 viewport(390,true)
 const {root,unmount}=mount({pages,phoneTabs:'none'})
 try{
  await settle()
  expect(root.querySelector('[data-ui-tab-bar]')).toBeNull()
  expect(root.querySelector('[data-ui-mobile-menu]')).not.toBeNull()
 }finally{unmount()}
})

test.each(['auto','none'] as const)("the App's tabbar slot wins over phoneTabs %s",async phoneTabs=>{
 viewport(390,true)
 const {root,unmount}=mount({pages,phoneTabs},{tabbar:()=>h('nav',{'data-own-tabs':''},'Own')})
 try{
  await settle()
  expect(root.querySelector('[data-own-tabs]')).not.toBeNull()
  expect(root.querySelector('[data-ui-tab-bar]')).toBeNull()
 }finally{unmount()}
})

test('one listed page needs no tab bar',async()=>{
 viewport(390,true)
 const {root,unmount}=mount({pages:[{id:'home',title:'Home',icon:Home},{id:'detail',title:'Detail',hidden:true}]})
 try{
  await settle()
  expect(root.querySelector('[data-ui-tab-bar]')).toBeNull()
 }finally{unmount()}
})

test('tab items take the sidebar items and keep counts, other badge text as a dot',()=>{
 const items=phoneTabItems(sidebarGroups([
  {id:'a',title:'A',icon:Home,badge:3},
  {id:'b',title:'B',badge:'12'},
  {id:'c',title:'C',badge:'New'},
  {id:'d',title:'D',badge:''},
  {id:'e',title:'E',hidden:true},
 ]))
 expect(items).toEqual([
  {key:'a',label:'A',icon:Home,badge:3},
  {key:'b',label:'B',icon:undefined,badge:12},
  {key:'c',label:'C',icon:undefined,badge:true},
  {key:'d',label:'D',icon:undefined,badge:undefined},
 ])
})

// navItem: a page names the navigation item selected while it shows (a live
// page that ended, under its list; a detail page under its parent).
const meetings=(live:Partial<AppShellPage>={}):AppShellPage[]=>[
 {id:'meetings',title:'Meetings',icon:List},
 {id:'live',title:'Meeting in progress',icon:Star,...live},
 {id:'settings',title:'Settings',icon:Settings,placement:'bottom'},
]
const selected=(root:Element,selector:string)=>Array.from(root.querySelectorAll(`${selector}[aria-current="page"]`)).map(item=>item.getAttribute('data-ui-tab-bar-item') ?? item.textContent?.trim())
const navItems=(root:Element)=>Array.from(root.querySelectorAll('[data-nav-item]')).map(item=>item.textContent?.trim())

test('the sidebar selects the page itself, or the item its navItem names',async()=>{
 viewport(1280,false)
 const own=mount({pages:meetings(),modelValue:'live'})
 const under=mount({pages:meetings({navItem:'meetings'}),modelValue:'live'})
 try{
  await settle()
  expect(selected(own.root,'[data-nav-item]')).toEqual(['Meeting in progress'])
  expect(selected(under.root,'[data-nav-item]')).toEqual(['Meetings'])
  // The page stays the page: its title and the slots' page are its own.
  expect(under.root.querySelector('h1.app-page-title')?.textContent).toBe('Meeting in progress')
 }finally{own.unmount();under.unmount()}
})

test('the phone tab bar selects the page itself, or the item its navItem names',async()=>{
 viewport(390,true)
 const own=mount({pages:meetings(),modelValue:'live'})
 const under=mount({pages:meetings({navItem:'meetings'}),modelValue:'live'})
 try{
  await settle()
  expect(selected(own.root,'[data-ui-tab-bar-item]')).toEqual(['live'])
  expect(selected(under.root,'[data-ui-tab-bar-item]')).toEqual(['meetings'])
 }finally{own.unmount();under.unmount()}
})

test('a live page that ended moves the selection and leaves the navigation without a remount, a scroll or a tab title',async()=>{
 viewport(390,true)
 let mounts=0,bodies=0
 const Live=defineComponent({setup(){onMounted(()=>{mounts++});return ()=>h('p',{'data-live':''},'Live')}})
 const Body=defineComponent({setup(){onMounted(()=>{bodies++});return ()=>h('p','Body')}})
 const list=ref<AppShellPage[]>(meetings({component:Live}))
 const page=ref('live'),root=document.createElement('div');document.body.append(root)
 const app=createApp({render:()=>h(AppShell,{appRoot:true,locale:'en',pages:list.value,modelValue:page.value,'onUpdate:modelValue':(key:string)=>{page.value=key}},{default:()=>h(Body)})})
 try{
  app.mount(root);await settle()
  const scroller=root.querySelector<HTMLElement>('.app-page')!
  let top=0;Object.defineProperty(scroller,'scrollTop',{get:()=>top,set:value=>{top=value}})
  top=240
  expect(selected(root,'[data-ui-tab-bar-item]')).toEqual(['live'])
  // A tab page: no title row.
  expect(root.querySelector('[data-ui-mobile-title]')).toBeNull()
  expect(root.querySelector('[data-ui-mobile-navigation]')?.getAttribute('data-ui-mobile-bar-title')).toBe('none')
  list.value=meetings({component:Live,navItem:'meetings'})
  // At once, before the tab bar's markup is read again: not a tab page.
  await nextTick()
  expect(root.querySelector('[data-ui-mobile-navigation]')?.getAttribute('data-ui-mobile-bar-title')).not.toBe('none')
  await settle()
  expect(selected(root,'[data-ui-tab-bar-item]')).toEqual(['meetings'])
  expect(root.querySelector('[data-ui-mobile-title]')?.textContent).toBe('Meeting in progress')
  // The App takes the live item out of the navigation.
  list.value=meetings({component:Live,navItem:'meetings',hidden:true});await settle()
  expect(tabs(root).map(tab=>tab.getAttribute('data-ui-tab-bar-item'))).toEqual(['meetings','settings'])
  expect(page.value).toBe('live')
  expect(root.querySelector('[data-live]')).not.toBeNull()
  expect(root.querySelector('h1.app-page-title')?.textContent).toBe('Meeting in progress')
  expect([mounts,bodies,top]).toEqual([1,1,240])
  // A press on the selected item opens its page.
  root.querySelector<HTMLButtonElement>('[data-ui-tab-bar-item="meetings"]')!.click();await settle()
  expect(page.value).toBe('meetings')
  expect(root.querySelector('[data-live]')).toBeNull()
 }finally{app.unmount();root.remove()}
})

test('hidden at run time takes the item out of the sidebar and keeps the page mounted',async()=>{
 viewport(1280,false)
 let mounts=0
 const Live=defineComponent({setup(){onMounted(()=>{mounts++});return ()=>h('p',{'data-live':''},'Live')}})
 const list=ref<AppShellPage[]>(meetings({component:Live}))
 const root=document.createElement('div');document.body.append(root)
 const app=createApp({render:()=>h(AppShell,{appRoot:true,locale:'en',pages:list.value,modelValue:'live'})})
 try{
  app.mount(root);await settle()
  expect(navItems(root)).toEqual(['Meetings','Meeting in progress','Settings'])
  list.value=meetings({component:Live,hidden:true});await settle()
  expect(navItems(root)).toEqual(['Meetings','Settings'])
  expect(root.querySelector('[data-live]')).not.toBeNull()
  expect(mounts).toBe(1)
 }finally{app.unmount();root.remove()}
})

test('a press on the item selected through navItem emits its page id, in the sidebar and in the drawer, which closes',async()=>{
 viewport(1280,false)
 const desk=mount({pages:meetings({navItem:'meetings'}),modelValue:'live'})
 try{
  await settle()
  Array.from(desk.root.querySelectorAll<HTMLElement>('[data-nav-item]')).find(item=>item.textContent?.trim()==='Meetings')!.click();await settle()
  expect(desk.updates).toEqual(['meetings'])
 }finally{desk.unmount()}
 vi.restoreAllMocks();viewport(390,true)
 const phone=mount({pages:meetings({navItem:'meetings',hidden:true}),modelValue:'live',phoneTabs:'none'})
 try{
  await settle()
  phone.root.querySelector<HTMLButtonElement>('[data-ui-mobile-menu]')!.click();await settle()
  const drawer=document.querySelector('[data-ui-nav-drawer]')!
  expect(drawer.getAttribute('data-state')).toBe('open')
  const item=Array.from(drawer.querySelectorAll<HTMLElement>('[data-nav-item]')).find(item=>item.textContent?.trim()==='Meetings')!
  expect(item.getAttribute('aria-current')).toBe('page')
  item.click();await settle()
  expect(phone.updates).toEqual(['meetings'])
  expect(document.querySelector('[data-ui-nav-drawer]')?.getAttribute('data-state') ?? 'closed').not.toBe('open')
 }finally{phone.unmount()}
})

test('a navItem that names no listed page selects nothing',async()=>{
 viewport(390,true)
 const {root,unmount}=mount({pages:meetings({navItem:'gone'}),modelValue:'live'})
 try{
  await settle()
  expect(selected(root,'[data-ui-tab-bar-item]')).toEqual([])
  expect(root.querySelector('h1.app-page-title')?.textContent).toBe('Meeting in progress')
 }finally{unmount()}
})
