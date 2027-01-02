// Real-browser check of the server log panel (server-log.html) with six
// categories: picking and applying categories in the multi-select (mouse and
// keyboard), the time left (from remaining_seconds, not the browser's clock),
// switching off, a refusal with its error number, re-reading when the page is
// visible again and once a minute (never while hidden), the Support Center
// link inside the DSM desktop only, the panel in a kit Dialog (the list not
// clipped, Escape closes the list first), and no horizontal overflow on a
// phone. Prints the panel's height. --shots <dir> saves screenshots.
// playwright-core is not a dependency: npm i --no-save playwright-core@1.58.2 first.
import assert from 'node:assert/strict'
import {mkdirSync} from 'node:fs'
import {join} from 'node:path'
import {fileURLToPath} from 'node:url'
import {createServer} from 'vite'
const {chromium}=await import('playwright-core').catch(()=>{console.error('server log: install playwright-core first');process.exit(2)})
const here=fileURLToPath(new URL('.',import.meta.url))
const at=process.argv.indexOf('--shots'),shots=at<0?undefined:process.argv[at+1]
if(shots)mkdirSync(shots,{recursive:true})
const server=await createServer({configFile:join(here,'vite.config.ts'),logLevel:'error'})
await server.listen()
const launched=await chromium.launch({headless:true,...(process.env.CHROMIUM_PATH?{executablePath:process.env.CHROMIUM_PATH}:{})})
// Short waits: every step answers at once.
const browser={newPage:async options=>{const page=await launched.newPage(options);page.setDefaultTimeout(8000);return page},close:()=>launched.close()}
const url=query=>`${server.resolvedUrls.local[0]}server-log.html?${query}`
const shot=async(page,name)=>{if(shots)await page.screenshot({path:join(shots,`${name}.png`)})}
const list=page=>page.locator('[role=listbox]').filter({has:page.locator('[data-category]')})
const option=(page,id)=>page.locator('[role=option]',{has:page.locator(`[data-category=${id}]`)})
try{
 for(const [width,locale,left,number] of [[1024,'en','On for 30 more min. 3.0 MB of 8.0 MB used','Error number 7K3M-Q9TD'],[390,'zh-TW','還會開啟 30 分鐘。已使用 3.0 MB／8.0 MB','錯誤編號 7K3M-Q9TD']]){
  const page=await browser.newPage({viewport:{width,height:800}}),errors=[]
  page.on('pageerror',error=>errors.push(error.message))
  await page.clock.install()
  await page.goto(url(`locale=${locale}&desktop=1`))
  const picker=page.locator('[data-categories]')
  await picker.waitFor()
  console.log(`server log panel at ${width}px, nothing on: ${Math.round(await page.locator('[data-server-log-settings]').evaluate(e=>e.getBoundingClientRect().height))}px`)
  // Apply shows only once the choice differs from what is on, as a tool button.
  assert.equal(await page.locator('[data-apply]').count(),0)
  assert.equal(await page.locator('[data-switch-off]').count(),0)
  assert.equal((await page.locator('[data-time-left]').textContent()).trim(),'')
  await shot(page,`server-log-${width}-off`)

  // The list: six categories, each with its name and description.
  const fieldWidth=async()=>Math.round((await picker.boundingBox()).width)
  const widthBefore=await fieldWidth()
  await picker.click()
  await list(page).waitFor()
  assert.equal(await list(page).locator('[data-category]').count(),6)
  assert.equal(await page.locator('[role=combobox] input, input[type=search]').filter({visible:true}).count(),0,'no search field for six categories')
  assert.match(await option(page,'db').textContent(),width===1024?/Database.*without the query's content/:/資料庫.*不含查詢內容/)
  assert.match(await option(page,'sync').textContent(),/Sync.*Each sync run/)
  await shot(page,`server-log-${width}-open`)
  await option(page,'db').click()
  await option(page,'perf').click()
  // The declared order stays while options are picked.
  assert.deepEqual(await list(page).locator('[data-category]').evaluateAll(rows=>rows.map(r=>r.dataset.category)),['debug','perf','db','outbound','ai','sync'])
  await page.keyboard.press('Escape')
  await list(page).waitFor({state:'hidden'})
  assert.equal(await page.locator('[data-apply][data-variant=secondary]').count(),1)
  // Nothing moves while the user chooses: the field keeps its width beside or above Apply.
  assert.equal(await fieldWidth(),widthBefore,'the categories field keeps its width when Apply appears')
  await page.locator('[data-apply]').click()
  await page.locator('[data-switch-off]').waitFor()
  assert.deepEqual((await page.evaluate(()=>window.calls)).map(c=>c.toSorted()),[['db','perf']])
  assert.equal((await page.locator('[data-time-left]').textContent()).trim(),left)
  await shot(page,`server-log-${width}-two-on`)

  // A refusal shows its number; switching off works.
  await page.evaluate(()=>{window.refuse=true})
  await page.locator('[data-switch-off]').click()
  await page.locator('[role=alert]').filter({hasText:number}).first().waitFor()
  await page.evaluate(()=>{window.refuse=false})
  await page.locator('[data-switch-off]').click()
  await page.locator('[data-switch-off]').waitFor({state:'detached'})
  assert.deepEqual((await page.evaluate(()=>window.calls)).at(-1),[])

  // Keyboard: open the list, pick the first row, close, apply.
  await picker.focus()
  await page.keyboard.press('Enter')
  await list(page).waitFor()
  await page.keyboard.press('Enter')
  await page.keyboard.press('Escape')
  await list(page).waitFor({state:'hidden'})
  assert.equal(await page.locator('[data-apply]').isDisabled(),false)
  await page.locator('[data-apply]').click()
  await page.locator('[data-switch-off]').waitFor()
  assert.equal((await page.evaluate(()=>window.calls.at(-1))).length,1)
  await page.locator('[data-switch-off]').click()
  await page.locator('[data-switch-off]').waitFor({state:'detached'})

  // Another administrator's change: seen once a minute while visible and
  // when the page is visible or focused again, never while hidden.
  await page.evaluate(()=>window.other(['ai']))
  const reads=await page.evaluate(()=>window.reads())
  await page.clock.runFor(60000)
  await page.locator('[data-switch-off]').waitFor()
  assert.equal(await page.evaluate(()=>window.reads()),reads+1)
  await page.evaluate(()=>{Object.defineProperty(document,'visibilityState',{configurable:true,get:()=>'hidden'});document.dispatchEvent(new Event('visibilitychange'))})
  await page.evaluate(()=>window.other([]))
  await page.clock.runFor(180000)
  assert.equal(await page.evaluate(()=>window.reads()),reads+1)
  await page.evaluate(()=>{Object.defineProperty(document,'visibilityState',{configurable:true,get:()=>'visible'});document.dispatchEvent(new Event('visibilitychange'))})
  await page.locator('[data-switch-off]').waitFor({state:'detached'})
  assert.equal(await page.evaluate(()=>window.reads()),reads+2)
  await page.evaluate(()=>window.other(['db']))
  await page.evaluate(()=>window.dispatchEvent(new Event('focus')))
  await page.locator('[data-switch-off]').waitFor()
  // Ticks not applied stay through a re-read.
  await picker.click()
  await option(page,'outbound').click()
  await page.keyboard.press('Escape')
  await page.evaluate(()=>window.dispatchEvent(new Event('focus')))
  await page.waitForFunction(n=>window.reads()===n,reads+4)
  assert.equal(await page.locator('[data-apply]').isDisabled(),false)

  // Support Center, with the package ticked.
  await page.locator('[data-support-center]').click()
  assert.deepEqual(await page.evaluate(()=>window.launches),[['SYNO.SDS.SupportForm.Application',{extra:{pkg_id:'ExampleApp'}}]])
  assert.equal(await page.evaluate(()=>document.scrollingElement.scrollWidth>innerWidth),false)
  assert.deepEqual(errors,[])
  await page.close()

  // Outside the DSM desktop there is no Support Center link.
  const plain=await browser.newPage({viewport:{width,height:800}})
  await plain.goto(url(`locale=${locale}`))
  await plain.locator('[data-categories]').waitFor()
  assert.equal(await plain.locator('[data-support-center]').count(),0)
  await plain.close()

  // In a kit Dialog: the open list is not clipped, Escape closes the list
  // first and the dialog after it.
  const dialog=await browser.newPage({viewport:{width,height:800}})
  await dialog.goto(url(`locale=${locale}&dialog=1&desktop=1`))
  await dialog.locator('[data-open-dialog]').click()
  await dialog.locator('[role=dialog] [data-categories]').waitFor()
  await dialog.locator('[data-categories]').click()
  await list(dialog).waitFor()
  await dialog.waitForTimeout(300)
  for(const id of ['debug','sync']){
   const box=await option(dialog,id).boundingBox()
   assert.ok(box&&box.y>=0&&box.y+box.height<=800,`${id} row in view`)
   assert.equal(await option(dialog,id).evaluate(row=>{const r=row.getBoundingClientRect(),hit=document.elementFromPoint(r.left+r.width/2,r.top+r.height/2);return !!hit&&row.contains(hit)}),true,`${id} row not clipped`)
  }
  await shot(dialog,`server-log-${width}-dialog-open`)
  await dialog.keyboard.press('Escape')
  await list(dialog).waitFor({state:'hidden'})
  assert.equal(await dialog.locator('[role=dialog]').count()>0,true)
  await dialog.keyboard.press('Escape')
  await dialog.locator('[role=dialog]').waitFor({state:'detached'})
  assert.equal(await dialog.evaluate(()=>document.scrollingElement.scrollWidth>innerWidth),false)
  await dialog.close()

  // In a dialog that names it (title ''): no second heading, the section
  // keeps its name. Apply and "switch off now" turn disabled or go under the
  // focus; it stays in the panel, so Escape still closes the dialog.
  const named=await browser.newPage({viewport:{width,height:800}})
  await named.goto(url(`locale=${locale}&dialog=1&title=`))
  const openNamed=async()=>{await named.locator('[data-open-dialog]').click();await named.locator('[role=dialog] [data-categories]').waitFor()}
  await openNamed()
  assert.equal(await named.locator('[role=dialog] [data-ui-settings-title]').count(),0)
  assert.ok(await named.locator('[data-server-log-settings]').getAttribute('aria-label'))
  if(width===1024)await shot(named,'server-log-1024-dialog-titled')
  await named.locator('[data-categories]').click()
  await option(named,'db').click()
  await named.keyboard.press('Escape')
  await list(named).waitFor({state:'hidden'})
  await named.locator('[data-apply]').click()
  await named.locator('[data-switch-off]').waitFor()
  await named.waitForFunction(()=>document.activeElement?.hasAttribute('data-categories'))
  await named.keyboard.press('Escape')
  await named.locator('[role=dialog]').waitFor({state:'detached'})
  await openNamed()
  await named.locator('[data-switch-off]').click()
  await named.locator('[data-switch-off]').waitFor({state:'detached'})
  assert.notEqual(await named.evaluate(()=>document.activeElement?.tagName),'BODY')
  await named.keyboard.press('Escape')
  await named.locator('[role=dialog]').waitFor({state:'detached'})
  await named.close()
 }
 console.log('server log panel: ok')
}finally{await browser.close();await server.close()}
