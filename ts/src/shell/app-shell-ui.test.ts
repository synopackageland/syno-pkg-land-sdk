// @vitest-environment jsdom
import {expect,test,vi} from 'vitest'
import {createApp,h,nextTick,ref} from 'vue'
import AppShell from './AppShell.vue'

test.each([
 {width:1024,fullPage:false,navigation:undefined},
 {width:1400,fullPage:true,navigation:undefined},
 {width:1024,fullPage:false,navigation:'sidebar'},
 {width:1024,fullPage:false,navigation:'top'},
 {width:1400,fullPage:true,navigation:'top'},
 {width:390,fullPage:true,navigation:'top'},
] as const)('real navigation: $navigation at $width (fullPage=$fullPage)',async({width,fullPage,navigation})=>{
 vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width} as DOMRect)
 const root=document.createElement('div');document.body.append(root)
 const page=ref('home')
 const app=createApp({render:()=>h(AppShell,{
  locale:'en',modelValue:page.value,'onUpdate:modelValue':(value:string)=>{page.value=value},
  pages:[{id:'home',title:'Home'},{id:'logs',title:'Logs'}],navigation,
  ctx:{fullPage,displayName:'My App',user:{name:'alice',isAdmin:false}},
 })})
 try{
  app.mount(root);await nextTick();await nextTick()
  const layout=root.querySelector('.app-shell')!
  const mobile=width===390
  const top=navigation==='top'&&!mobile
  expect(layout.getAttribute('data-ui-navigation')).toBe(top?'top':null)
  expect(layout.getAttribute('data-ui-layout-mode')).toBe(mobile?'mobile':fullPage?'web':'window')
  expect(root.querySelector('[data-ui-mobile-menu]')!==null).toBe(mobile)
  // A phone shows the page in its bar and renders the navigation in the drawer once it opens.
  if(mobile) expect(root.querySelector('[data-ui-mobile-title]')?.textContent).toBe('Home')
  else expect(root.querySelector('nav')?.getAttribute('data-ui-navigation')).toBe(top?'top':null)
  if(top){
   if(fullPage) expect(root.querySelector('[data-ui-sidebar-footer]')?.textContent).toContain('alice')
   else expect(root.querySelector('[data-ui-sidebar-footer]')).toBeNull()
   expect(root.querySelector('[data-ui-sidebar-collapse], [data-ui-sidebar-resize]')).toBeNull()
  }
  if(mobile){
   root.querySelector<HTMLButtonElement>('[data-ui-mobile-menu]')!.click();await nextTick()
   expect(document.querySelector('[data-ui-nav-drawer]')?.getAttribute('data-state')).toBe('open')
   expect(document.querySelector('[data-ui-nav-drawer] nav')?.getAttribute('data-ui-navigation')).toBeNull()
  }
  const logs=Array.from(document.querySelectorAll<HTMLElement>('nav button')).find(button=>button.textContent?.includes('Logs'))!
  logs.click();await nextTick();await nextTick()
  expect(page.value).toBe('logs')
  expect(root.querySelector('h1.app-page-title')?.textContent).toContain('Logs')
  if(mobile){
   expect(root.querySelector('[data-ui-mobile-title]')?.textContent).toBe('Logs')
   expect(document.querySelector('[data-ui-nav-drawer]')?.getAttribute('data-state')??'closed').toBe('closed')
  }
 }finally{app.unmount();root.remove();vi.restoreAllMocks()}
})

// With the real UI components: the notices share the page body, and so the
// padding, with the page's title; app-root gives the shell its own app root.
test.each([undefined,true])('in the real page (header %s) the notices sit beside the title inside the page body',async header=>{
 const root=document.createElement('div');document.body.append(root)
 const app=createApp({render:()=>h(AppShell,{appRoot:true,locale:'en',modelValue:'home',pages:[{id:'home',title:'Home',header}]},{notices:()=>h('p',{class:'notice'},'Saved')})})
 app.config.idPrefix='shell-ui';app.mount(root);await nextTick()
 // The shell fills the root: no element of the locale's provider sits between them.
 expect(root.querySelector('[data-ui-app] > [data-ui-background] > .app-shell')).not.toBeNull()
 const body=root.querySelector('[data-ui-app] [data-page-content-body]')!
 expect(body.querySelector(':scope > [data-ui-page-header]')!==null).toBe(header===true)
 expect(body.querySelector(':scope > h1.app-page-title')!==null).toBe(header!==true)
 expect(body.querySelector(':scope > .app-notices > .notice')?.textContent).toBe('Saved')
 // Without the header, its bar is the layout's toolbar: outside the scrolling page.
 const bar=root.querySelector('[data-app-page-bar]')
 expect(bar!==null).toBe(header!==true)
 expect(bar?.closest('main')??null).toBeNull()
 app.unmount();root.remove()
})

// A DSM window narrowed to the mobile layout shows a phone bar with the page
// and a drawer with the App; DSM's own page title ("vtnas - Synology NAS") and
// icon are not the App's.
test('a narrow DSM window shows the page in the phone bar and the App in its drawer, not the DSM page title',async()=>{
 document.title='vtnas - Synology NAS'
 vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width:390} as DOMRect)
 const host={platform:()=>({web:true,host:'dsm' as const,dsmStandalone:false,dsmLanguage:null,appLocale:null,systemVersion:null,fullVersion:null,theme:null})}
 const ctx={call:async()=>undefined as never,reopen:()=>()=>{},locale:'en',host,displayName:'Connect',appIcon:'webman/3rdparty/Connect/images/icon_64.png'}
 const root=document.createElement('div');document.body.append(root)
 const app=createApp({render:()=>h(AppShell,{ctx,locale:'en',modelValue:'home',pages:[{id:'home',title:'Home'}]})})
 app.mount(root);await nextTick();await nextTick()
 expect(root.querySelector('[data-ui-mobile-title]')?.textContent).toBe('Home')
 root.querySelector<HTMLButtonElement>('[data-ui-mobile-menu]')!.click();await nextTick()
 const brand=document.querySelector('[data-ui-nav-drawer] [data-ui-sidebar-brand]')!
 expect(brand.textContent).toContain('Connect')
 expect(document.body.textContent).not.toContain('Synology NAS')
 expect(brand.querySelector('img')?.getAttribute('src')).toBe('webman/3rdparty/Connect/images/icon_64.png')
 app.unmount();root.remove();document.title='';vi.restoreAllMocks()
})

// DSM renders its portal header in the same document, outside the App root.
// Merely being standalone is insufficient: remove_banner leaves hidden nodes.
test('a visible DSM portal header removes duplicate branding and the default account only',async()=>{
 const {portalFixture}=await import('./portal-chrome.test-fixture')
 const fixture=portalFixture()
 vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width:1400,height:39} as DOMRect)
 const root=document.createElement('div');fixture.main.append(root)
 const props={locale:'en',modelValue:'home',pages:[{id:'home',title:'Home'}],ctx:{fullPage:true as const,displayName:'Portal App',user:{name:'alice',isAdmin:false}}}
 const app=createApp({render:()=>h(AppShell,props)})
 app.mount(root);await nextTick();await nextTick()
 expect(root.querySelector('.app-shell')?.classList.contains('app-shell-portal-brand')).toBe(true)
 expect(root.textContent).not.toContain('alice')
 fixture.main.classList.add('sds-standalone-main-window--no-banner')
 await new Promise(resolve=>setTimeout(resolve,0));await nextTick()
 expect(root.querySelector('.app-shell')?.classList.contains('app-shell-portal-brand')).toBe(false)
 expect(root.textContent).toContain('alice')
 app.unmount();fixture.remove();vi.restoreAllMocks()
})

// The shell reads DSM's window again once per frame after it changes.
const frame=()=>new Promise(resolve=>requestAnimationFrame(()=>setTimeout(resolve,0)))
// The UI's mobile layout (AppLayout data-ui-layout-mode="mobile") marks DSM's
// header for the icon-only stylesheet rules; unmounting clears the marks.
test('the shell marks the portal header only while its layout is mobile',async()=>{
 const {portalFixture}=await import('./portal-chrome.test-fixture')
 const fixture=portalFixture()
 vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width:1400,height:39} as DOMRect)
 const root=document.createElement('div');fixture.main.append(root)
 const app=createApp({render:()=>h(AppShell,{locale:'en',modelValue:'home',pages:[{id:'home',title:'Home'}],ctx:{fullPage:true as const,displayName:'Portal App',user:{name:'alice',isAdmin:false}}})})
 app.mount(root);await nextTick();await nextTick()
 const layout=root.querySelector<HTMLElement>('[data-ui-layout-mode]')!
 const marked=()=>fixture.main.hasAttribute('data-synopkgland-portal-mobile')
 expect(marked()).toBe(layout.getAttribute('data-ui-layout-mode')==='mobile')
 layout.setAttribute('data-ui-layout-mode','mobile');await frame()
 expect(marked()).toBe(true)
 // DSM renders the account menu into the body on the first tap: it is named then.
 const menu=document.createElement('div');menu.className='x-menu sds-standalone-main-window-header__toolbar__menu'
 menu.innerHTML='<ul class="x-menu-list"><a class="x-menu-list-item sds-standalone-help">Help</a></ul>'
 document.body.append(menu);await frame()
 expect(menu.getAttribute('data-synopkgland-portal-account')).toBe('alice')
 expect(fixture.account.querySelector('button')?.textContent).toBe('alice')
 layout.setAttribute('data-ui-layout-mode','web');await frame()
 expect(marked()).toBe(false)
 expect(menu.hasAttribute('data-synopkgland-portal-account')).toBe(false)
 layout.setAttribute('data-ui-layout-mode','mobile');await frame()
 app.unmount()
 expect(marked()).toBe(false)
 expect(menu.hasAttribute('data-synopkgland-portal-account')).toBe(false)
 menu.remove()
 fixture.remove();vi.restoreAllMocks()
})

test.each([false,true])('portal detection preserves custom footer and respects fullPage=%s',async fullPage=>{
 const {portalFixture}=await import('./portal-chrome.test-fixture')
 const fixture=portalFixture()
 vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width:1400,height:39} as DOMRect)
 const root=document.createElement('div');fixture.main.append(root)
 const app=createApp({render:()=>h(AppShell,{wideLayout:'web',locale:'en',modelValue:'home',pages:[{id:'home',title:'Home'}],ctx:{fullPage,displayName:'Portal App',user:{name:'alice',isAdmin:false}}},{'sidebar-footer':()=>h('p','App footer')})})
 const remove=vi.spyOn(window,'removeEventListener')
 app.mount(root);await nextTick();await nextTick()
 expect(root.querySelector('.app-shell')?.classList.contains('app-shell-portal-brand')).toBe(fullPage)
 expect(root.textContent).toContain('App footer')
 app.unmount()
 if(fullPage) expect(remove.mock.calls.some(([event])=>event==='resize')).toBe(true)
 fixture.remove();vi.restoreAllMocks()
})

// While an App's first reads load, the sidebar and the page title already
// stand; the page body says it is loading and the App's actions wait.
test('a loading shell draws the sidebar and title with a loading body in place of the page',async()=>{
 const root=document.createElement('div');document.body.append(root)
 const Page=()=>h('p',{class:'page'},'Page body')
 const app=createApp({data:()=>({loading:true}),render(){return h(AppShell,{appRoot:true,locale:'en',loading:this.loading,modelValue:'home',pages:[{id:'home',title:'Home',component:Page},{id:'logs',title:'Logs'}]},{default:()=>h('p',{class:'slot'},'Slot body'),actions:()=>h('button',{class:'act'},'New')})}})
 app.config.idPrefix='shell-loading';const vm=app.mount(root) as unknown as {loading:boolean};await nextTick()
 expect(root.querySelector('[data-ui-sidebar-body]')?.textContent).toContain('Logs')
 expect(root.querySelector('h1.app-page-title')?.textContent).toContain('Home')
 expect(root.querySelector('.app-page-content')?.textContent).toContain('Loading…')
 expect(root.querySelector('.page, .slot, .act')).toBeNull()
 expect(root.querySelector('.app-shell')?.classList.contains('app-shell-fill')).toBe(true)
 vm.loading=false;await nextTick()
 expect(root.querySelector('.page')?.textContent).toBe('Page body')
 expect(root.querySelector('.slot')).not.toBeNull()
 expect(root.querySelector('.act')).not.toBeNull()
 expect(root.textContent).not.toContain('Loading…')
 app.unmount();root.remove()
})

// Exercise the published UI brand event with the real shell, including App overrides.
test.each([1365,390])('the published UI brand selects home and allows an App override at %spx',async width=>{
 vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width} as DOMRect)
 const root=document.createElement('div');document.body.append(root)
 const page=ref('logs'),override=ref(false)
 const app=createApp({render:()=>h(AppShell,{
  appRoot:true,locale:'en',modelValue:page.value,'onUpdate:modelValue':(value:string)=>{page.value=value},
  pages:[{id:'home',title:'Home',hidden:true},{id:'logs',title:'Logs'},{id:'custom',title:'Custom home'}],
  ctx:{fullPage:true,displayName:'My App'},
  onBrand:(event:MouseEvent)=>{if(override.value){event.preventDefault();page.value='custom'}},
 })})
 try{
  app.mount(root);await nextTick();await nextTick()
  // A phone's brand heads its navigation drawer, which renders once it opens.
  const brand=async()=>{
   if(width===390){root.querySelector<HTMLButtonElement>('[data-ui-mobile-menu]')!.click();await nextTick()}
   const button=document.querySelector<HTMLButtonElement>('[data-ui-layout-sidebar] [data-ui-brand-action]')
   expect(button).not.toBeNull()
   return button!
  }
  ;(await brand()).click();await nextTick()
  expect(page.value).toBe('home')
  expect(root.querySelector('h1.app-page-title')?.textContent).toContain('Home')
  page.value='logs';override.value=true;await nextTick()
  ;(await brand()).click();await nextTick()
  expect(page.value).toBe('custom')
  expect(root.querySelector('h1.app-page-title')?.textContent).toContain('Custom home')
 }finally{app.unmount();root.remove();vi.restoreAllMocks()}
})

// ui.banner: hidden leaves no DSM account menu: the shell's account signs out of DSM.
// A page of its own on DSM's origin (the entry page from ui.launch: new-page, a
// portal alias, a short path) reports standalone-web with dsmStandalone.
test.each([
 {host:'dsm',dsmStandalone:true,signOut:true,shown:true},
 {host:'dsm',dsmStandalone:null,signOut:true,shown:true},
 {host:'standalone-web',dsmStandalone:true,signOut:true,shown:true},
 {host:'standalone-web',dsmStandalone:null,signOut:true,shown:false},
 {host:'standalone-web',dsmStandalone:false,signOut:true,shown:false},
 {host:'native-shell',dsmStandalone:true,signOut:true,shown:false},
 {host:'unavailable',dsmStandalone:true,signOut:true,shown:false},
 {host:'dsm',dsmStandalone:true,signOut:false,shown:false},
 {host:'standalone-web',dsmStandalone:true,signOut:false,shown:false},
] as const)('a full page signs out from the sidebar account on $host (dsmStandalone=$dsmStandalone, signOut=$signOut)',async({host,dsmStandalone,signOut,shown})=>{
 vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width:1400} as DOMRect)
 const root=document.createElement('div');document.body.append(root)
 const requested=vi.fn(()=>({status:'requested'} as const))
 const hostAdapter={platform:()=>({host,dsmStandalone}),...(signOut?{signOut:requested}:{})}
 const app=createApp({render:()=>h(AppShell,{locale:'en',modelValue:'home',pages:[{id:'home',title:'Home'}],
  ctx:{fullPage:true,displayName:'My App',user:{name:'alice',isAdmin:false},host:hostAdapter as never}})})
 try{
  app.mount(root);await nextTick();await nextTick()
  const footer=root.querySelector('[data-ui-sidebar-footer]')!
  expect(footer.textContent).toContain('alice')
  const button=footer.querySelector<HTMLButtonElement>('button[aria-label="Sign out"]') ?? undefined
  expect(button!==undefined).toBe(shown)
  button?.click()
  expect(requested).toHaveBeenCalledTimes(shown?1:0)
 }finally{app.unmount();root.remove();vi.restoreAllMocks()}
})

// An App with its own standalone session (createSession): the account row names
// the signed-in user and signs out of that session, with no host sign-out; once
// nobody is signed in, the row is the DSM account's again.
test('the account row signs out of the App\'s own session',async()=>{
 vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width:1400} as DOMRect)
 const root=document.createElement('div');document.body.append(root)
 const subject=ref<{user:string;uid:string;expiresAt:string}|undefined>({user:'bob',uid:'1001',expiresAt:''})
 const logout=vi.fn(async()=>{subject.value=undefined})
 const hostSignOut=vi.fn(()=>({status:'requested'} as const))
 // A page outside DSM: the host offers no DSM sign-out there.
 const hostAdapter={platform:()=>({host:'standalone-web',dsmStandalone:false}),signOut:hostSignOut}
 const app=createApp({render:()=>h(AppShell,{locale:'en',modelValue:'home',pages:[{id:'home',title:'Home'}],session:{subject,logout},
  ctx:{fullPage:true,displayName:'My App',user:{name:'alice',isAdmin:false},host:hostAdapter as never}})})
 try{
  app.mount(root);await nextTick();await nextTick()
  const footer=()=>root.querySelector('[data-ui-sidebar-footer]')!
  expect(footer().textContent).toContain('bob')
  footer().querySelector<HTMLButtonElement>('button[aria-label="Sign out"]')!.click();await nextTick();await nextTick()
  expect(logout).toHaveBeenCalledOnce()
  expect(hostSignOut).not.toHaveBeenCalled()
  expect(footer().textContent).toContain('alice')
  expect(footer().querySelector('button[aria-label="Sign out"]')).toBeNull()
 }finally{app.unmount();root.remove();vi.restoreAllMocks()}
})

// The account is one row: the user, then sign out as an icon with its name, beside the collapse button.
test('the sidebar account keeps the user and sign out on one row',async()=>{
 vi.spyOn(HTMLElement.prototype,'getBoundingClientRect').mockReturnValue({width:1400} as DOMRect)
 const root=document.createElement('div');document.body.append(root)
 const hostAdapter={platform:()=>({host:'dsm'}),signOut:()=>({status:'requested'} as const)}
 const app=createApp({render:()=>h(AppShell,{locale:'en',modelValue:'home',pages:[{id:'home',title:'Home'}],
  ctx:{fullPage:true,displayName:'My App',user:{name:'alice',isAdmin:true},host:hostAdapter as never}})})
 try{
  app.mount(root);await nextTick();await nextTick()
  const account=root.querySelector('[data-ui-sidebar-footer] .app-shell-account')!
  expect(Array.from(account.children).map(c=>c.matches('[data-ui-sidebar-user]')?'user':c.getAttribute('aria-label'))).toEqual(['user','Sign out'])
  expect(account.querySelector('button')?.textContent?.trim()).toBe('')
 }finally{app.unmount();root.remove();vi.restoreAllMocks()}
})


test.each([false,true])('the real AppRoot applies an explicit scheme to the normal and denied branches (denied=%s)',async denied=>{
 const root=document.createElement('div');document.body.append(root)
 const colorScheme=ref<'light'|'dark'|undefined>()
 const app=createApp({render:()=>h(AppShell,{appRoot:true,colorScheme:colorScheme.value,denied,locale:'en',modelValue:'home',pages:[{id:'home',title:'Home'}]})})
 try {
  app.mount(root);await nextTick()
  expect(root.querySelector('[data-ui-app]')?.getAttribute('data-ui-color-scheme')).toBeNull()
  colorScheme.value='dark';await nextTick()
  expect(root.querySelector('[data-ui-app]')?.getAttribute('data-ui-color-scheme')).toBe('dark')
  colorScheme.value='light';await nextTick()
  expect(root.querySelector('[data-ui-app]')?.getAttribute('data-ui-color-scheme')).toBeNull()
  expect(root.querySelector('[color-scheme], [colorscheme]')).toBeNull()
 } finally {app.unmount();root.remove()}
})
