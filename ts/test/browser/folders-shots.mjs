// Real-browser check and screenshots of AppShell's folder sidebar (UI 0.25.77):
// a DSM window at 1024px, wide and narrow, the web layout, and a phone, light
// and dark, with a main button in the sidebar-header slot. Checks
// that only the folder section scrolls in the window, that the narrow sidebar
// shows initials without menus, and that a row's menu works in the phone
// drawer. --shots <dir> saves the screenshots.
// playwright-core is not a dependency: npm i --no-save playwright-core@1.58.2 first.
import {createServer} from 'vite'
import {fileURLToPath} from 'node:url'
import {mkdirSync} from 'node:fs'
import {join} from 'node:path'

const {chromium}=await import('playwright-core').catch(()=>{console.error('folders: npm i --no-save playwright-core first');process.exit(2)})
const here=fileURLToPath(new URL('.',import.meta.url))
const arg=name=>{const at=process.argv.indexOf(name);return at>0?process.argv[at+1]:undefined}
const shots=arg('--shots')
if(shots)mkdirSync(shots,{recursive:true})
const server=await createServer({configFile:join(here,'vite.config.ts')})
await server.listen()
const base=server.resolvedUrls.local[0]
const browser=await chromium.launch(process.env.CHROMIUM_PATH?{executablePath:process.env.CHROMIUM_PATH}:{})
const failures=[]
const fail=msg=>{failures.push(msg);console.error('FAIL',msg)}
try{
for(const dark of [false,true]){
 const scheme=dark?'dark':'light'
 // A DSM window of 1024 x 700, the sidebar wide, then narrow.
 for(const narrow of [false,true]){
  const page=await browser.newPage({viewport:{width:1024,height:700}})
  page.on('pageerror',e=>fail(`window ${scheme}: page error ${e.message}`))
  await page.goto(`${base}folders.html?dark=${dark?1:0}&narrow=${narrow?1:0}`)
  await page.waitForSelector('[data-folder]');await page.waitForTimeout(500)
  const state=await page.evaluate(()=>{
   const nav=document.querySelector('[data-ui-layout-sidebar] nav')
   const inner=nav?.querySelector('[data-nav-scroll]')
   return {fill:nav?.hasAttribute('data-nav-fill'),navScrolls:nav?nav.scrollHeight>nav.clientHeight+1:null,innerScrolls:inner?inner.scrollHeight>inner.clientHeight+1:false,
    more:nav?.querySelectorAll('[data-nav-more]').length,initials:nav?.querySelectorAll('[data-nav-initials]').length,action:!!nav?.querySelector('[data-nav-group-action]'),
    collapsed:document.querySelector('.app-shell')?.getAttribute('data-ui-sidebar-collapsed')}
  })
  console.log(`window ${scheme} ${narrow?'narrow':'wide'}`,JSON.stringify(state))
  const header=await page.evaluate(()=>{const box=document.querySelector('[data-ui-layout-sidebar] [data-ui-sidebar-header]'),button=box?.querySelector('button');return button?{text:button.textContent.trim(),name:button.getAttribute('aria-label'),inBody:!!box.closest('[data-ui-sidebar-body]'),width:Math.round(button.getBoundingClientRect().width)}:null})
  console.log(`window ${scheme} ${narrow?'narrow':'wide'} header`,JSON.stringify(header))
  if(!header||header.inBody)fail(`window ${scheme}: the main button is missing or scrolls with the list`)
  else if(narrow?(header.width>40||(header.name??header.text)!=='New meeting'):header.text!=='New meeting')fail(`window ${scheme} ${narrow?'narrow':'wide'}: main button ${JSON.stringify(header)}`)
  if(!narrow){
   if(!state.fill||!state.innerScrolls||state.navScrolls)fail(`window ${scheme}: the folder section does not scroll alone ${JSON.stringify(state)}`)
   if(!state.action)fail(`window ${scheme}: no New folder button`)
   await page.hover('[data-nav-key="folder:3"]')
  }else{
   if(state.collapsed!=='true'||state.more!==0||state.action||!state.initials)fail(`window ${scheme} narrow: ${JSON.stringify(state)}`)
   await page.hover('[data-nav-key="folder:3"]');await page.waitForTimeout(800)
  }
  if(shots)await page.screenshot({path:join(shots,`window-1024-${narrow?'narrow':'wide'}-${scheme}.png`)})
  if(!narrow){
   await page.click('[data-nav-key="folder:3"] ~ [data-nav-more], [aria-label="More actions for Receipts 2026"]');await page.waitForTimeout(300)
   if(shots)await page.screenshot({path:join(shots,`window-1024-menu-${scheme}.png`)})
   await page.click('[role="menuitem"]:has-text("Rename")');await page.waitForTimeout(200)
   const events=await page.evaluate(()=>window.folders.events.value)
   if(events.join()!=='item folder:3 rename')fail(`window ${scheme}: menu events ${events}`)
  }
  await page.close()
 }
 // The web layout (a full page) at 1280px: the main button under the brand.
 {
  const page=await browser.newPage({viewport:{width:1280,height:800}})
  page.on('pageerror',e=>fail(`web ${scheme}: page error ${e.message}`))
  await page.goto(`${base}folders.html?dark=${dark?1:0}&web=1`)
  await page.waitForSelector('[data-folder]');await page.waitForTimeout(500)
  const web=await page.evaluate(()=>{const box=document.querySelector('[data-ui-layout-sidebar] [data-ui-sidebar-header]');return {mode:document.querySelector('.app-shell')?.getAttribute('data-ui-layout-mode'),text:box?.textContent?.trim()}})
  if(web.mode!=='web'||web.text!=='New meeting')fail(`web ${scheme}: ${JSON.stringify(web)}`)
  if(shots)await page.screenshot({path:join(shots,`web-1280-${scheme}.png`)})
  await page.close()
 }
 // A phone: the tab bar, then the drawer with a row's menu.
 const page=await browser.newPage({viewport:{width:390,height:844},deviceScaleFactor:2,hasTouch:true,isMobile:true})
 page.on('pageerror',e=>fail(`phone ${scheme}: page error ${e.message}`))
 await page.goto(`${base}folders.html?dark=${dark?1:0}&count=6&page=inbox`)
 await page.waitForSelector('[data-ui-tab-bar]');await page.waitForTimeout(500)
 if(shots)await page.screenshot({path:join(shots,`phone-tabs-${scheme}.png`)})
 if(await page.$('[data-ui-tab-bar] [data-nav-more], [data-ui-tab-bar] [data-nav-group-action]'))fail(`phone ${scheme}: a menu in the tab bar`)
 await page.tap('[data-ui-tab-bar-more]');await page.waitForTimeout(400)
 const app=await page.$('[role="menuitem"]:has-text("Application navigation")')
 if(app){await app.tap();await page.waitForTimeout(600)}
 const drawer=await page.$('[data-ui-nav-drawer][data-state="open"]')
 if(!drawer)fail(`phone ${scheme}: no drawer`)
 else{
  if(shots)await page.screenshot({path:join(shots,`phone-drawer-${scheme}.png`)})
  if((await page.textContent('[data-ui-nav-drawer] [data-ui-sidebar-header]'))?.trim()!=='New meeting')fail(`phone ${scheme}: no main button in the drawer`)
  const more=await page.$('[data-ui-nav-drawer] [aria-label="More actions for Taxes"]')
  if(!more||!(await more.isVisible()))fail(`phone ${scheme}: no visible row menu in the drawer`)
  else{
   await more.tap();await page.waitForTimeout(500)
   if(shots)await page.screenshot({path:join(shots,`phone-drawer-menu-${scheme}.png`)})
   const entry=await page.$('[role="menuitem"]:has-text("Delete")')
   if(!entry)fail(`phone ${scheme}: the row menu did not open`)
   else{await entry.tap();await page.waitForTimeout(300)}
   const events=await page.evaluate(()=>window.folders.events.value)
   if(events.join()!=='item folder:5 delete')fail(`phone ${scheme}: drawer menu events ${events}`)
   const open=await page.$('[data-ui-nav-drawer][data-state="open"]')
   console.log(`phone ${scheme}: drawer after a pick ${open?'open':'closed'}`)
  }
 }
 await page.close()
}
}finally{await browser.close();await server.close()}
if(failures.length){console.error(`${failures.length} failure(s)`);process.exit(1)}
console.log('folders: ok')
