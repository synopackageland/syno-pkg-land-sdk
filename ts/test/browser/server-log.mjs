// Real-browser check of the server log panel (server-log.html): ticking and
// applying categories, the time left (from remaining_seconds, not the
// browser's clock), switching off, a refusal with its error number, and no
// horizontal overflow on a phone. --shots <dir> saves screenshots.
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
const server=await createServer({configFile:join(here,'vite.config.ts')})
await server.listen()
const browser=await chromium.launch({headless:true,...(process.env.CHROMIUM_PATH?{executablePath:process.env.CHROMIUM_PATH}:{})})
try{
 for(const [width,locale,left,number] of [[1024,'en','On for 30 more min. 3.0 MB of 8.0 MB used','Error number 7K3M-Q9TD'],[390,'zh-TW','還會開啟 30 分鐘。已使用 3.0 MB／8.0 MB','錯誤編號 7K3M-Q9TD']]){
  const page=await browser.newPage({viewport:{width,height:800}}),errors=[]
  page.on('pageerror',error=>errors.push(error.message))
  await page.goto(`${server.resolvedUrls.local[0]}server-log.html?locale=${locale}`)
  await page.waitForSelector('[data-category=db]')
  assert.equal(await page.locator('[data-category]').count(),6)
  assert.equal(await page.locator('[data-apply]').isDisabled(),true)
  await page.locator('label',{has:page.locator('[data-category=db]')}).or(page.locator('[data-category=db]')).first().click()
  await page.locator('[data-apply]').click()
  await page.waitForSelector('[data-switch-off]')
  assert.deepEqual(await page.evaluate(()=>window.calls),[['db']])
  assert.equal((await page.locator('[data-time-left]').textContent()).trim(),left)
  await page.evaluate(()=>{window.refuse=true})
  await page.locator('[data-switch-off]').click()
  const alert=page.locator('[role=alert]').filter({hasText:number}).first()
  await alert.waitFor()
  if(shots)await page.screenshot({path:join(shots,`server-log-${width}.png`)})
  await page.evaluate(()=>{window.refuse=false})
  await page.locator('[data-switch-off]').click()
  await page.waitForSelector('[data-switch-off]',{state:'detached'})
  assert.deepEqual(await page.evaluate(()=>window.calls),[['db'],[]])
  assert.equal(await page.evaluate(()=>document.scrollingElement.scrollWidth>innerWidth),false)
  assert.deepEqual(errors,[])
  await page.close()
 }
 console.log('server log panel: ok')
}finally{await browser.close();await server.close()}
