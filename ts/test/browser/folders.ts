// Browser fixture for folders-shots.mjs: AppShell with a folder list in the
// sidebar (UI 0.25.77): marks, row menus, a "New folder" heading button, a
// section that scrolls by itself, initials in the narrow sidebar. Query:
// dark=1, narrow=1 (a DSM window's sidebar starts narrow), count=<folders>,
// web=1 (the web layout of a full page). The sidebar-header slot holds an
// AppSidebarButton "New meeting", drawn in the phone drawer too.
import '@synopackageland/ui/themes/dsm7-embedded.css'
import {createApp,defineComponent,h,ref} from 'vue'
import {FolderPlus,Inbox,Pin,Plus,Settings,Star,Trash2} from '@lucide/vue'
import {AppSidebarButton} from '@synopackageland/ui'
import AppShell from '../../src/shell/AppShell.vue'
import {useAppShellPage} from '../../src/shell/shell-page'
import type {AppShellGroup,AppShellPage} from '../../src/shell/app-pages'

const params=new URLSearchParams(location.search)
const names=['Invoices','Travel plans','Receipts 2026','Family photos','Taxes','Work','Recipes','Car','Insurance','Garden','School','Music','Old projects','Scans']
const folders=ref(names.slice(0,Number(params.get('count') ?? names.length)).map((name,index)=>({id:String(index+1),name,pinned:index===0,unread:index===1?4:0})))
const events=ref<string[]>([])
const FolderPage=defineComponent({setup(){
 const page=useAppShellPage()
 return ()=>h('div',{'data-folder':page.value?.id},[h('p',`Folder ${page.value?.title}`),h('p',{'data-events':''},events.value.join(', '))])
}})
const Plain=defineComponent({setup(){const page=useAppShellPage();return ()=>h('p',`${page.value?.title}`)}})
const menu=[{key:'rename',label:'Rename'},{key:'pin',label:'Pin to top'},{type:'separator' as const,key:'sep'},{key:'delete',label:'Delete',danger:true}]
const groups:AppShellGroup[]=[{key:'folders',label:'Folders',scroll:true,narrow:'initials',actions:[{key:'new',label:'New folder',icon:FolderPlus}]}]
const pages=()=>[
 {id:'inbox',title:'Inbox',icon:Inbox,badge:12,component:Plain},
 {id:'starred',title:'Starred',icon:Star,component:Plain},
 {id:'trash',title:'Trash',icon:Trash2,component:Plain},
 ...folders.value.map(folder=>({id:`folder:${folder.id}`,title:folder.name,group:'folders',component:FolderPage,badge:folder.unread||undefined,mark:folder.pinned?{icon:Pin,label:'Pinned'}:undefined,menu})),
 {id:'settings',title:'Settings',icon:Settings,placement:'bottom' as const,component:Plain},
] satisfies AppShellPage[]
const page=ref(params.get('page') ?? 'folder:2')
const collapsed=ref(params.get('narrow')==='1')
createApp({render:()=>h(AppShell,{appRoot:true,locale:'en',wideLayout:params.get('web')==='1'?'web':undefined,colorScheme:params.get('dark')==='1'?'dark':'light',modelValue:page.value,'onUpdate:modelValue':(v:string)=>{page.value=v},
 pages:pages(),groups,brandName:'Folders fixture',sidebarCollapsible:true,sidebarCollapsed:collapsed.value,'onUpdate:sidebarCollapsed':(v:boolean)=>{collapsed.value=v},
 onItemAction:(target:AppShellPage,key:string)=>{events.value=[...events.value,`item ${target.id} ${key}`]},
 onGroupAction:(group:AppShellGroup,key:string)=>{events.value=[...events.value,`group ${group.key} ${key}`]},
},{'sidebar-header':()=>h(AppSidebarButton,{icon:Plus,label:'New meeting',onClick:()=>{events.value=[...events.value,'new meeting']}})})}).mount('#app')
;(window as unknown as {folders:unknown}).folders={page,folders,events,collapsed}
