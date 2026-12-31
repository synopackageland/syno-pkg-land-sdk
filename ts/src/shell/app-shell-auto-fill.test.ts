// @vitest-environment jsdom
// A page that shows a SettingsPage or a SectionTabs fill fills the height by
// itself, however the App wraps it, and a settings footer is the window's
// bottom edge whether or not the SettingsPage sits in tabs.
import {readFileSync} from 'node:fs'
import {compileStyle,parse} from '@vue/compiler-sfc'
import {afterEach,expect,test} from 'vitest'
import {createApp,defineComponent,h,nextTick,ref,vShow,withDirectives,type Component} from 'vue'
import {AppActionBar,SectionTabs,SettingsPage} from '@synopackageland/ui'
import AppShell from './AppShell.vue'
import type {AppShellPageEntry} from './app-pages'
import {watchContent} from './slot-content'

// jsdom has neither; SectionTabs measures its indicator with them.
globalThis.CSS??={escape:(value:string)=>value} as never
globalThis.ResizeObserver??=class{observe(){}unobserve(){}disconnect(){}} as never

const tabs=[{value:'general',label:'General'},{value:'about',label:'About'}]
const Settings=defineComponent({render:()=>h(SettingsPage,null,{default:()=>h('p','Sections'),footer:()=>h('button','Apply')})})
const Tabbed=defineComponent({render:()=>h(SectionTabs,{modelValue:'general',items:tabs,fill:true},{'panel-general':()=>h(Settings)})})
// The template's page wrappers: nothing in the App passes the height on.
const wrapped=(page:Component)=>defineComponent({render:()=>h('div',{class:'integration-app'},[h('div',{'data-page':'settings'},[h('h2','Hidden heading'),h(page)])])})

const mounted:(()=>void)[]=[]
afterEach(()=>{for(const unmount of mounted.splice(0)) unmount();document.head.innerHTML=''})
async function mount(pages:AppShellPageEntry[],modelValue='settings',slots:Record<string,unknown>={}){
 const root=document.createElement('div');document.body.append(root)
 const current=ref(modelValue)
 const app=createApp({render:()=>h(AppShell,{locale:'en',modelValue:current.value,pages},slots)})
 app.mount(root);await nextTick();await nextTick()
 mounted.push(()=>{app.unmount();root.remove()})
 const page=()=>root.querySelector('.app-page')!
 return {root,current,fill:()=>page().classList.contains('app-page-fill'),flush:()=>page().classList.contains('app-page-flush'),shell:()=>root.querySelector('.app-shell')!.classList.contains('app-shell-fill')}
}

test.each([
 ['a SettingsPage', Settings],
 ['a SectionTabs fill with a SettingsPage', Tabbed],
 ['a SettingsPage inside App wrappers', wrapped(Settings)],
 ['a SectionTabs fill inside App wrappers', wrapped(Tabbed)],
])('a page that shows %s fills the height and drops the space under its footer',async(_,component)=>{
 const shell=await mount([{id:'settings',title:'Settings',component}])
 expect(shell.fill()).toBe(true)
 expect(shell.shell()).toBe(true)
 expect(shell.flush()).toBe(true)
})

test('a SettingsPage without a footer fills but keeps the space under the page',async()=>{
 const Plain=defineComponent({render:()=>h(SettingsPage,null,{default:()=>h('p','Read only')})})
 const shell=await mount([{id:'settings',title:'Settings',component:Plain}])
 expect(shell.fill()).toBe(true)
 expect(shell.flush()).toBe(false)
})

test('any other page scrolls as a whole, and fill: false keeps a settings page scrolling',async()=>{
 const other=await mount([{id:'settings',title:'Settings',component:defineComponent({render:()=>h('p','Long text')})}])
 expect(other.fill()).toBe(false)
 expect(other.shell()).toBe(false)
 const kept=await mount([{id:'settings',title:'Settings',component:Tabbed,fill:false}])
 expect(kept.fill()).toBe(false)
 expect(kept.flush()).toBe(true)
})

// A page the default slot keeps mounted but hidden must not make the current page fill.
test('a settings page kept mounted and hidden by v-show or hidden does not count',async()=>{
 const body=(page:string)=>[h('p',{class:'status'},'Status'),withDirectives(h('div',[h(Tabbed)]),[[vShow,page==='settings']]),h('div',{hidden:true},[h(Settings)])]
 const shell=await mount([{id:'status',title:'Status'},{id:'settings',title:'Settings'}],'status',{default:({page}:{page:string})=>body(page)})
 expect(shell.fill()).toBe(false)
 expect(shell.flush()).toBe(false)
 shell.current.value='settings';await nextTick();await nextTick()
 expect(shell.fill()).toBe(true)
 expect(shell.flush()).toBe(true)
 shell.current.value='status';await nextTick();await nextTick()
 expect(shell.fill()).toBe(false)
})

// A fill page that ends with its own docked bar (a recorder's controls) has no
// end space under it: the bar is the bottom edge, as a settings footer is.
const Log=()=>h('div',{class:'log'},'Transcript')
const actionBar=()=>h(AppActionBar,null,{default:()=>h('button','Stop')})
const pageBar=()=>h('div',{class:'controls','data-ui-page-bar':''},[h('button','Pause')])
test.each([
 ['an AppActionBar',()=>h('div',{class:'recorder'},[Log(),actionBar()])],
 ['an element marked data-ui-page-bar',()=>h('div',{class:'recorder'},[h('section',[Log(),h('div',{class:'dock'},[pageBar()])])])],
 ['a docked bar followed by an empty or hidden node',()=>[h('div',{class:'recorder'},[Log(),pageBar()]),h('div',{class:'toasts'}),h('p',{hidden:true},'Off')]],
])('a fill page that ends with %s drops the end space',async(_,render)=>{
 const shell=await mount([{id:'live',title:'Live',fill:true,hideOnScroll:false,component:defineComponent({render})}],'live')
 expect(shell.fill()).toBe(true)
 expect(shell.flush()).toBe(true)
})

test('a docked bar that is not last, is hidden, or sits on a scrolling page keeps the end space',async()=>{
 const notLast=await mount([{id:'live',title:'Live',fill:true,component:defineComponent({render:()=>h('div',[pageBar(),Log()])})}],'live')
 expect(notLast.flush()).toBe(false)
 const hidden=await mount([{id:'live',title:'Live',fill:true,component:defineComponent({render:()=>h('div',[Log(),withDirectives(pageBar(),[[vShow,false]])])})}],'live')
 expect(hidden.flush()).toBe(false)
 const scrolling=await mount([{id:'live',title:'Live',component:defineComponent({render:()=>h('div',[Log(),pageBar()])})}],'live')
 expect(scrolling.fill()).toBe(false)
 expect(scrolling.flush()).toBe(false)
})

test('the end space follows the bar as it comes and goes',async()=>{
 const running=ref(false)
 const shell=await mount([{id:'live',title:'Live',fill:true,component:defineComponent({render:()=>h('div',[Log(),running.value?pageBar():null])})}],'live')
 expect(shell.flush()).toBe(false)
 running.value=true;await nextTick();await nextTick()
 expect(shell.flush()).toBe(true)
 running.value=false;await nextTick();await nextTick()
 expect(shell.flush()).toBe(false)
})

const id='data-v-auto'
const source=readFileSync('src/shell/AppShell.vue','utf8')
const compiled=parse(source).descriptor.styles.filter(style=>style.scoped).map(style=>compileStyle({source:style.content,filename:'AppShell.vue',id,scoped:true}).code).join('\n')

// jsdom has no layout: read what AppShell's scoped style assigns to the App's
// wrappers on a fill page, on content that watchContent marks as AppShell runs
// it (here as with a UI kit that marks nothing itself), and with the marks a UI
// kit from 0.25.30 writes (data-ui-holds-fill on each ancestor of a shown fill).
test.each([['the shell marks the wrappers',false],['the UI kit marks the wrappers',true]])("the App's wrappers pass the height to the SettingsPage without CSS of their own: %s",async(_,uiMarks)=>{
 // No rule that looks at siblings or positions among any elements, and no
 // :has() but one that names classes (a tab panel holding a SettingsPage):
 // Chrome's cost for those grows with every row of a long list
 // (test/browser/shell-fill-cost.mjs).
 const rules=compiled.replace(/\/\*[\s\S]*?\*\//g,'')
 expect(rules).not.toMatch(/ ~ |:nth-(last-)?child\([^)]* of /)
 expect(rules.match(/:has\([^)]*\)/g)).toEqual([':has(> .ui-settings-page)'])
 const sheet=document.createElement('style');sheet.textContent=compiled;document.head.append(sheet)
 const page=document.createElement('div');page.className='app-page app-page-fill';page.setAttribute(id,'')
 page.innerHTML=`<div class="app-page-content" ${id}><p class="note">Note</p><div class="app"><div class="callout">Error</div><div data-page="settings"><div class="ui-section-tabs-fill" data-ui-section-tabs-fill><nav></nav><div class="ui-tab-panel"><div class="ui-settings-page" data-ui-settings-page></div></div></div></div><div data-page="other" hidden><div class="ui-settings-page" data-ui-settings-page></div></div></div><div class="ui-section-tabs-fill" data-ui-section-tabs-fill><nav></nav><div class="ui-tab-panel about"><p>About</p></div></div></div>`
 document.body.append(page)
 if(uiMarks) for(const fill of Array.from(page.querySelectorAll('[data-ui-section-tabs-fill]:not([hidden] *), [data-ui-settings-page]:not([hidden] *)'))) for(let at=fill.parentElement;at;at=at.parentElement) at.setAttribute('data-ui-holds-fill','')
 const stop=watchContent(page.firstElementChild!,state=>page.classList.toggle('app-page-holds-fill',state.fill))
 await Promise.resolve()
 try{
  expect(page.classList.contains('app-page-holds-fill')).toBe(true)
  expect(page.querySelectorAll('[data-app-holds-fill]').length).toBe(uiMarks?0:4)
  const style=(selector:string)=>getComputedStyle(page.querySelector(selector)!)
  for(const selector of ['.app','[data-page=settings]']){
   expect(style(selector).display).toBe('flex')
   expect(style(selector).flexDirection).toBe('column')
   expect(style(selector).flexGrow).toBe('1')
   expect(style(selector).minHeight).toBe('0px')
  }
  expect(style('[data-page=other]').display).toBe('none')
  expect(style('.callout').display).not.toBe('flex')
  expect(style('.note').flexGrow).toBe('0')
  // A tab that is not a SettingsPage scrolls under its strip; a SettingsPage scrolls its own body.
  expect(style('.ui-tab-panel.about').overflowY).toBe('auto')
  expect(style('[data-page=settings] .ui-tab-panel').overflowY).not.toBe('auto')
 }finally{stop();page.remove()}
 expect(page.querySelectorAll('[data-app-holds-fill], [data-app-page-lead]').length).toBe(0)
})

test('marked contents wrappers stay boxless on a fill page',()=>{
 const sheet=document.createElement('style')
 sheet.textContent=`.contents { display: contents; }\n${compiled}`
 document.head.append(sheet)
 const page=document.createElement('div')
 page.className='app-page app-page-fill'
 page.setAttribute(id,'')
 page.innerHTML=`<div class="app-page-content" ${id}>
   <div data-ui-holds-fill>
     <div class="contents" data-ui-holds-fill><nav>Tabs</nav><div data-ui-settings-page>Settings</div></div>
   </div>
   <div data-app-holds-fill>
     <div class="contents" data-app-holds-fill><nav>Tabs</nav><div data-ui-settings-page>Settings</div></div>
   </div>
 </div>`
 document.body.append(page)
 try{
  for(const mark of ['data-ui-holds-fill','data-app-holds-fill']){
   expect(getComputedStyle(page.querySelector(`div[${mark}]:not(.contents)`)!).display).toBe('flex')
   expect(getComputedStyle(page.querySelector(`.contents[${mark}]`)!).display).toBe('contents')
  }
 }finally{page.remove()}
})
