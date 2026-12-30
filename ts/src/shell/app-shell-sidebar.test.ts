// @vitest-environment jsdom
// The sidebar features of UI 0.25.77 through AppShell: a page's mark and menu,
// a declared section's heading buttons, scroll and narrow look, the narrow DSM
// window sidebar, the phone drawer and tab bar, and run-time changes.
import {afterEach,expect,test,vi} from 'vitest'
import {createApp,defineComponent,h,nextTick,onMounted,ref} from 'vue'
import {Folder,FolderPlus,Inbox,Pin,Plus,Settings,Star} from '@lucide/vue'
import {AppSidebarButton} from '@synopackageland/ui'
import AppShell from './AppShell.vue'
import {phoneTabItems,sidebarGroups,type AppShellGroup,type AppShellPage} from './app-pages'
import {useAppShellPage} from './shell-page'
import {narrowSidebarSupported,sidebarExtrasSupported,warnUnsupported} from './ui-support'

afterEach(()=>{vi.restoreAllMocks();vi.unstubAllGlobals();document.body.innerHTML=''})
async function settle(){for(let i=0;i<4;i++) await nextTick();await new Promise(resolve=>setTimeout(resolve,0))}
function viewport(width:number,coarse:boolean){
 vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width} as DOMRect)
 const media=new EventTarget() as MediaQueryList
 Object.assign(media,{matches:coarse,media:'(pointer: coarse)',addListener:()=>{},removeListener:()=>{}})
 vi.stubGlobal('matchMedia',vi.fn(()=>media))
}

const menu=[{key:'rename',label:'Rename'},{key:'delete',label:'Delete',danger:true}]
const folderGroup:AppShellGroup={key:'folders',label:'Folders',actions:[{key:'new-folder',label:'New folder',icon:FolderPlus}],scroll:true,narrow:'initials'}
const folder=(id:string,title:string,extra:Partial<AppShellPage>={}):AppShellPage=>({id:`folder:${id}`,title,group:'folders',menu,...extra})
const library:AppShellPage[]=[
 {id:'inbox',title:'Inbox',icon:Inbox,badge:3},
 {id:'starred',title:'Starred',icon:Star},
]
const settings:AppShellPage={id:'settings',title:'Settings',icon:Settings,placement:'bottom'}

interface Mounted{root:HTMLElement;page:{value:string};list:{value:AppShellPage[]};groups:{value:AppShellGroup[]};events:unknown[][];unmount:()=>void}
function mount(options:{pages:AppShellPage[];groups?:AppShellGroup[];modelValue?:string;props?:Record<string,unknown>;slots?:Record<string,unknown>}):Mounted{
 const page=ref(options.modelValue ?? 'inbox'),list=ref(options.pages),groups=ref(options.groups ?? [])
 const events:unknown[][]=[]
 const root=document.createElement('div');document.body.append(root)
 const app=createApp({render:()=>h(AppShell,{appRoot:true,locale:'en',...options.props,pages:list.value,groups:groups.value,modelValue:page.value,
  'onUpdate:modelValue':(key:string)=>{events.push(['page',key]);page.value=key},
  onItemAction:(target:AppShellPage,key:string)=>events.push(['item',target.id,key]),
  onGroupAction:(group:AppShellGroup,key:string)=>events.push(['group',group.key,key]),
 },options.slots)})
 app.mount(root)
 return {root,page,list,groups,events,unmount:()=>{app.unmount();root.remove()}}
}
const sidebar=(root:ParentNode)=>root.querySelector('[data-ui-layout-sidebar] nav, [data-ui-nav-drawer] nav')!
const rows=(root:ParentNode)=>Array.from(root.querySelectorAll('[data-nav-item]')).map(row=>row.querySelector('[data-nav-label]')?.textContent?.trim())
const sections=(root:ParentNode)=>Array.from(root.querySelectorAll('section')).filter(section=>section.querySelector('[data-nav-group-items]') || section.querySelector('[data-nav-group-label]'))
async function pick(row:HTMLElement,label:string){
 row.dispatchEvent(new MouseEvent('contextmenu',{bubbles:true,cancelable:true}));await settle()
 const entry=Array.from(document.querySelectorAll<HTMLElement>('[role="menuitem"]')).find(item=>item.textContent?.trim()===label)
 expect(entry,`menu entry ${label}`).toBeDefined()
 entry!.click();await settle()
}

test("a page's other fields reach its sidebar row; the shell's own fields do not",()=>{
 const [group]=sidebarGroups([{id:'a',title:'A',icon:Folder,badge:2,mark:'Draft',menu,busy:'Syncing',attrs:{'data-x':'1'},header:true,fill:true,navItem:'b',phoneTitle:true,hideOnScroll:false,description:'old'}])
 expect(group.items).toEqual([{key:'a',label:'A',icon:Folder,badge:2,mark:'Draft',menu,busy:'Syncing',attrs:{'data-x':'1'}}])
 // A field the SDK does not know (one a later UI adds) is passed on as well.
 const [later]=sidebarGroups([{id:'a',title:'A',...{laterField:7}} as AppShellPage])
 expect(later.items[0]).toMatchObject({key:'a',laterField:7})
})

test('pages without the new fields give the sidebar the groups they always did',()=>{
 const pages:AppShellPage[]=[{id:'a',title:'A',icon:Folder,badge:'new'},{id:'s',title:'S',placement:'bottom'},{id:'t',title:'T',group:'Tools'},{id:'h',title:'H',hidden:true}]
 expect(sidebarGroups(pages)).toEqual([{items:[{key:'a',label:'A',icon:Folder,badge:'new'}]},{label:'Tools',items:[{key:'t',label:'T'}]},{items:[{key:'s',label:'S'}]}])
 // A group label no declaration has as key stays a label.
 expect(sidebarGroups(pages,[folderGroup])).toEqual([{items:[{key:'a',label:'A',icon:Folder,badge:'new'}]},{label:'Tools',items:[{key:'t',label:'T'}]},{...folderGroup,items:[]},{items:[{key:'s',label:'S'}]}])
})

test('a declared section takes its fields and its pages, and stays without them, in its place',()=>{
 const tags:AppShellGroup={key:'tags',label:'Tags'}
 const withFolders=sidebarGroups([...library,folder('1','Work'),{id:'tag:a',title:'A',group:'tags'},settings],[folderGroup,tags])
 expect(withFolders.map(group=>group.label)).toEqual([undefined,'Folders','Tags',undefined])
 expect(withFolders[1]).toMatchObject({key:'folders',actions:folderGroup.actions,scroll:true,narrow:'initials'})
 // No folder yet: the section and its "New folder" stay, before the next declared one.
 const empty=sidebarGroups([...library,{id:'tag:a',title:'A',group:'tags'},settings],[folderGroup,tags])
 expect(empty.map(group=>[group.label,group.items.length])).toEqual([[undefined,2],['Folders',0],['Tags',1],[undefined,1]])
 // Nothing declared is drawn yet: after the pages' sections, before the bottom one.
 expect(sidebarGroups([...library,settings],[folderGroup,tags]).map(group=>group.label)).toEqual([undefined,'Folders','Tags',undefined])
})

test('the tab bar takes no menu, mark or other row field, and a dot badge stays a dot',()=>{
 const items=phoneTabItems(sidebarGroups([folder('1','Work',{mark:{icon:Pin,label:'Pinned'},badge:4})],[folderGroup]))
 expect(items).toEqual([{key:'folder:1',label:'Work',icon:undefined,badge:4}])
})

test('a DSM window shows marks, row menus and heading buttons; picks and presses name the page and the group',async()=>{
 viewport(1024,false)
 const shell=mount({pages:[...library,folder('1','Work',{mark:{icon:Pin,label:'Pinned'}}),folder('2','Travel'),settings],groups:[folderGroup]})
 try{
  await settle()
  const nav=sidebar(shell.root)
  expect(rows(nav)).toEqual(['Inbox','Starred','Work','Travel','Settings'])
  const work=nav.querySelector<HTMLElement>('[data-nav-key="folder:1"]')!
  expect(work.querySelector('[data-nav-mark="icon"]')?.textContent).toBe('Pinned')
  expect(nav.querySelectorAll('[data-nav-more]')).toHaveLength(2)
  expect(nav.querySelector('[data-nav-key="inbox"]')?.parentElement?.hasAttribute('data-nav-row')).toBe(false)
  // Only the folders scroll by themselves.
  expect(nav.querySelectorAll('[data-nav-scroll-section]')).toHaveLength(1)
  expect(nav.querySelector('[data-nav-scroll-section]')?.textContent).toContain('Travel')
  const action=nav.querySelector<HTMLButtonElement>('[data-nav-group-action]')!
  expect(action.getAttribute('aria-label')).toBe('New folder')
  action.click();await settle()
  // The row's "…" never selects the row.
  nav.querySelector<HTMLButtonElement>('[data-nav-key="folder:2"] ~ [data-nav-more], [data-nav-more][aria-label="More actions for Travel"]')!.click();await settle()
  document.body.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true}));await settle()
  await pick(work,'Rename')
  expect(shell.events).toEqual([['group','folders','new-folder'],['item','folder:1','rename']])
  expect(shell.page.value).toBe('inbox')
 }finally{shell.unmount()}
})

test('folders added, renamed and removed at run time leave the current page mounted and named anew',async()=>{
 viewport(1024,false)
 let mounts=0
 const seen:string[]=[]
 const FolderView=defineComponent({setup(){
  const page=useAppShellPage();onMounted(()=>{mounts++})
  return ()=>{seen.push(page.value?.title ?? '-');return h('p',{'data-folder':page.value?.id},page.value?.title)}
 }})
 const pages=(names:[string,string][])=>[...library,...names.map(([id,title])=>folder(id,title,{component:FolderView})),settings]
 const shell=mount({pages:pages([['1','Work'],['2','Travel']]),groups:[folderGroup],modelValue:'folder:2'})
 try{
  await settle()
  expect(shell.root.querySelector('[data-folder]')?.textContent).toBe('Travel')
  shell.list.value=pages([['1','Work'],['2','Trips'],['3','Receipts']]);await settle()
  expect(rows(sidebar(shell.root))).toEqual(['Inbox','Starred','Work','Trips','Receipts','Settings'])
  expect(shell.root.querySelector('[data-folder]')?.textContent).toBe('Trips')
  expect(shell.root.querySelector('h1.app-page-title')?.textContent).toBe('Trips')
  expect(sidebar(shell.root).querySelector('[aria-current="page"]')?.textContent?.trim()).toBe('Trips')
  shell.list.value=pages([['2','Trips'],['3','Receipts']]);await settle()
  expect(rows(sidebar(shell.root))).toEqual(['Inbox','Starred','Trips','Receipts','Settings'])
  expect(mounts).toBe(1)
  // Another folder is another page: its component starts afresh, for that folder.
  sidebar(shell.root).querySelector<HTMLElement>('[data-nav-key="folder:3"]')!.click();await settle()
  expect(shell.root.querySelector('[data-folder]')?.getAttribute('data-folder')).toBe('folder:3')
  expect(mounts).toBe(2)
  // The last folder removed: the section and its button stay.
  shell.page.value='inbox';shell.list.value=pages([]);await settle()
  expect(rows(sidebar(shell.root))).toEqual(['Inbox','Starred','Settings'])
  expect(sidebar(shell.root).querySelector('[data-nav-group-action]')?.getAttribute('aria-label')).toBe('New folder')
  // The groups follow too: the App takes the button away while it cannot create.
  shell.groups.value=[{...folderGroup,actions:[{key:'new-folder',label:'New folder',icon:FolderPlus,disabled:true}]}];await settle()
  expect(sidebar(shell.root).querySelector<HTMLButtonElement>('[data-nav-group-action]')?.disabled).toBe(true)
  shell.groups.value=[{key:'folders',label:'Folders'}];await settle()
  expect(sidebar(shell.root).querySelector('[data-nav-group-action]')).toBeNull()
  expect(seen).not.toContain('-')
 }finally{shell.unmount()}
})

test('a DSM window narrows its sidebar when the App lets it: initials, no menus, the choice emitted',async()=>{
 viewport(1024,false)
 const pages=[...library,folder('1','Work'),folder('2','Travel plans'),settings]
 const collapsed=ref(true)
 const updates:boolean[]=[]
 const root=document.createElement('div');document.body.append(root)
 const app=createApp({render:()=>h(AppShell,{appRoot:true,locale:'en',pages,groups:[folderGroup],modelValue:'folder:2',sidebarCollapsible:true,sidebarCollapsed:collapsed.value,'onUpdate:sidebarCollapsed':(value:boolean)=>{updates.push(value);collapsed.value=value}})})
 try{
  app.mount(root);await settle()
  const layout=root.querySelector('.app-shell')!
  expect(layout.hasAttribute('data-ui-sidebar-collapsible')).toBe(true)
  expect(layout.getAttribute('data-ui-sidebar-collapsed')).toBe('true')
  const nav=sidebar(root)
  // The folders read their initials; the label stays the name.
  expect(nav.querySelector('[data-nav-key="folder:2"] [data-nav-initials]')?.textContent).toBe('TP')
  expect(nav.querySelector('[data-nav-key="folder:2"] [data-nav-label]')?.textContent).toBe('Travel plans')
  expect(nav.querySelector('[data-nav-key="folder:2"]')?.getAttribute('aria-current')).toBe('page')
  expect(nav.querySelector('[data-nav-more]')).toBeNull()
  expect(nav.querySelector('[data-nav-group-action]')).toBeNull()
  root.querySelector<HTMLButtonElement>('[data-ui-sidebar-footer] [data-ui-sidebar-collapse]')!.click();await settle()
  expect(updates).toEqual([false])
  expect(layout.hasAttribute('data-ui-sidebar-collapsed')).toBe(false)
  expect(sidebar(root).querySelectorAll('[data-nav-more]')).toHaveLength(2)
 }finally{app.unmount();root.remove()}
})

test('sidebar-collapse-below starts a small window narrow; without the props the window sidebar is as before',async()=>{
 viewport(1024,false)
 const below=mount({pages:[...library,settings],props:{sidebarCollapseBelow:1100}})
 const plain=mount({pages:[...library,settings]})
 try{
  await settle()
  expect(below.root.querySelector('.app-shell')?.getAttribute('data-ui-sidebar-collapsed')).toBe('true')
  const layout=plain.root.querySelector('.app-shell')!
  expect(layout.hasAttribute('data-ui-sidebar-collapsible')).toBe(false)
  expect(layout.hasAttribute('data-ui-sidebar-collapsed')).toBe(false)
  expect(Array.from(layout.attributes).map(attribute=>attribute.name).filter(name=>/sidebarcollaps|onupdate/i.test(name))).toEqual([])
  expect(plain.root.querySelector('[data-ui-sidebar-collapse]')).toBeNull()
 }finally{below.unmount();plain.unmount()}
})

test('on a phone the drawer offers a row its menu and heading buttons; the tab bar has none',async()=>{
 viewport(390,true)
 // Four pages: the tab bar holds them all and More opens the drawer.
 const shell=mount({pages:[library[0],folder('1','Work'),folder('2','Travel'),settings],groups:[folderGroup]})
 try{
  await settle()
  const bar=shell.root.querySelector('[data-ui-tab-bar]')!
  const tabs=Array.from(bar.querySelectorAll('[data-ui-tab-bar-item]'))
  expect(tabs.map(tab=>tab.getAttribute('data-ui-tab-bar-item'))).toEqual(['inbox','folder:1','folder:2','settings'])
  expect(bar.querySelector('[data-nav-more], [data-nav-group-action]')).toBeNull()
  expect(tabs.some(tab=>tab.hasAttribute('aria-haspopup'))).toBe(false)
  shell.root.querySelector<HTMLButtonElement>('[data-ui-tab-bar-more]')!.click();await settle()
  const drawer=document.querySelector<HTMLElement>('[data-ui-nav-drawer]')!
  expect(drawer.getAttribute('data-state')).toBe('open')
  // Drawn at the row's end under a coarse pointer; pressing it keeps the drawer.
  const more=drawer.querySelector<HTMLButtonElement>('[data-nav-more][aria-label="More actions for Travel"]')!
  expect(more).not.toBeNull()
  more.click();await settle()
  expect(drawer.getAttribute('data-state')).toBe('open')
  document.body.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true}));await settle()
  const travel=drawer.querySelector<HTMLElement>('[data-nav-key="folder:2"]')!
  await pick(travel,'Delete')
  drawer.querySelector<HTMLButtonElement>('[data-nav-group-action]')!.click();await settle()
  expect(shell.events).toEqual([['item','folder:2','delete'],['group','folders','new-folder']])
  expect(shell.page.value).toBe('inbox')
 }finally{shell.unmount()}
})

test("an older UI's AppLayout and AppSidebar are recognised, and the App is told once per missing feature",()=>{
 expect([narrowSidebarSupported(),sidebarExtrasSupported()]).toEqual([true,true])
 // UI 0.25.10's declarations.
 expect(narrowSidebarSupported({props:{wideLayout:{},sidebarStorageKey:{}}})).toBe(false)
 expect(sidebarExtrasSupported({emits:['update:modelValue','update:expandedKeys','select','branchToggle']})).toBe(false)
 expect(sidebarExtrasSupported({emits:{itemAction:null}})).toBe(true)
 const warn=vi.spyOn(console,'warn').mockImplementation(()=>{})
 warnUnsupported('a test feature');warnUnsupported('a test feature')
 expect(warn).toHaveBeenCalledTimes(1)
 expect(warn.mock.calls[0][0]).toContain('@synopackageland/ui 0.25.77 or later')
})

test('the sidebar-header slot reaches AppLayout with its scope: wide, narrow, the phone drawer, and nothing without it',async()=>{
 const scopes:string[]=[]
 const clicks:string[]=[]
 const slots={'sidebar-header':({collapsed,phone}:{collapsed:boolean;phone:boolean})=>{scopes.push(`${collapsed}/${phone}`);return h(AppSidebarButton,{icon:Plus,label:'New meeting',onClick:()=>clicks.push('new')})}}
 const header=(root:ParentNode)=>root.querySelector<HTMLElement>('[data-ui-sidebar-header]')
 viewport(1024,false)
 const wide=mount({pages:[...library,settings],slots})
 const narrow=mount({pages:[...library,settings],slots,props:{sidebarCollapsible:true,sidebarCollapsed:true}})
 const plain=mount({pages:[...library,settings]})
 try{
  await settle()
  const button=header(wide.root)!.querySelector<HTMLButtonElement>('button')!
  expect(button.textContent?.trim()).toBe('New meeting')
  // Above the navigation, outside its scrolling.
  expect(header(wide.root)!.closest('[data-ui-sidebar-body]')).toBeNull()
  expect(header(wide.root)!.compareDocumentPosition(sidebar(wide.root)) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  button.click()
  expect(clicks).toEqual(['new'])
  // Narrow: the button is its icon, named by its label.
  const icon=header(narrow.root)!.querySelector<HTMLButtonElement>('button')!
  expect(icon.getAttribute('aria-label') ?? icon.textContent?.trim()).toBe('New meeting')
  expect(scopes).toContain('false/false')
  expect(scopes).toContain('true/false')
  expect(header(plain.root)).toBeNull()
  expect(plain.root.querySelector('[data-ui-sidebar-has-header]')).toBeNull()
 }finally{wide.unmount();narrow.unmount();plain.unmount()}
 vi.restoreAllMocks();viewport(390,true)
 scopes.length=0
 const phone=mount({pages:[library[0],settings],slots})
 try{
  await settle()
  phone.root.querySelector<HTMLButtonElement>('[data-ui-tab-bar-more]')!.click();await settle()
  const drawer=document.querySelector<HTMLElement>('[data-ui-nav-drawer]')!
  expect(drawer.getAttribute('data-state')).toBe('open')
  expect(header(drawer)?.textContent?.trim()).toBe('New meeting')
  expect(scopes).toContain('false/true')
 }finally{phone.unmount()}
})
