// Page actions on a phone (Chromium, touch, 390 px): the tab keeps answering,
// the actions end where the UI puts them, and the DOM moves of the shell's
// actions wrapper settle. 0.53.106 moved them back and forth forever.
// Every step has a hard time limit, so a hang fails instead of waiting.
import assert from 'node:assert/strict'
import {fileURLToPath} from 'node:url'
import {join} from 'node:path'
import {createServer} from 'vite'
const {chromium}=await import('playwright-core')
const here=fileURLToPath(new URL('.',import.meta.url))
// The whole check: a hang anywhere (a page that holds the main thread blocks
// Playwright's own calls too) ends the process with a failure.
const overall=setTimeout(()=>{console.error('phone actions: FAIL (no answer within 150 s, the page hangs)');process.exit(1)},150_000)
const limit=(promise,ms,what)=>Promise.race([promise,new Promise((_,reject)=>setTimeout(()=>reject(new Error(`${what}: no answer within ${ms} ms (the page hangs)`)),ms))])
const server=await createServer({configFile:join(here,'vite.config.ts')})
await server.listen()
const browser=await chromium.launch({headless:true,...(process.env.CHROMIUM_PATH?{executablePath:process.env.CHROMIUM_PATH}:{})})
let failed=false
// Where the shell's actions wrapper is now, and whether its action shows.
function where(){
 const wrap=document.querySelector('.app-page-bar-actions'),button=document.querySelector('[data-page-action]')
 const place=!wrap?'none':wrap.closest('[data-ui-mobile-page-actions]')?'phone-bar':wrap.closest('[data-ui-fab-actions]')?'fab':wrap.closest('[data-app-page-bar]')?'page-bar':wrap.closest('main')?'page':'elsewhere'
 const rect=button?.getBoundingClientRect()
 const bar=document.querySelector('[data-app-page-bar]')
 return {place,shown:!!rect&&rect.width>0&&rect.height>0,pageBar:!!bar&&!bar.hidden&&bar.getBoundingClientRect().height>0,
  topBar:!!document.querySelector('[data-ui-mobile-navigation]:not([hidden])'),moves:window.phoneActions.moves}
}
async function settled(page,what){
 // The tab answers, then no move of the actions for half a second.
 await limit(page.evaluate(()=>1),5000,`${what}: tab answers`)
 let last=await limit(page.evaluate(where),5000,what)
 for(let i=0;i<20;i++){
  await page.waitForTimeout(500)
  const now=await limit(page.evaluate(where),5000,what)
  if(now.moves===last.moves)return now
  last=now
 }
 throw new Error(`${what}: the actions still move after 10 s (${last.moves} moves)`)
}
async function open(kind,width=390){
 const context=await browser.newContext({viewport:{width,height:844},isMobile:true,hasTouch:true,deviceScaleFactor:1,reducedMotion:'reduce'})
 const page=await context.newPage(),errors=[]
 page.on('pageerror',error=>errors.push(error.message))
 await limit(page.goto(`${server.resolvedUrls.local[0]}phone-actions.html?case=${kind}`,{waitUntil:'commit'}),10_000,`${kind}: open`)
 await limit(page.waitForSelector('.app-shell',{timeout:10_000}),12_000,`${kind}: shell`)
 return {page,context,errors}
}
async function check(name,run){
 try{await limit(run(),40_000,name);console.log(`ok   ${name}`)}
 catch(error){failed=true;console.log(`FAIL ${name}: ${error.message}`)}
}
const MAX_MOVES=4
// On a touch phone the actions leave the page bar: for the UI's floating
// action button, or for its top bar where a docked bar (a sticky FormActions)
// takes the bottom. The page bar then holds nothing and is not drawn.
const onPhone=(state,what,place='fab')=>{
 assert.equal(state.place,place,`${what}: actions in the ${place}`)
 if(place==='phone-bar')assert.equal(state.topBar,true,`${what}: top bar drawn`)
 else assert.equal(state.shown,true,`${what}: action drawn`)
 assert.equal(state.pageBar,false,`${what}: no page bar`)
 assert.ok(state.moves<=MAX_MOVES,`${what}: ${state.moves} moves`)
}
try{
 for(const kind of ['slot','component']){
  await check(`phone: page actions from ${kind==='slot'?'the actions slot':'PageActions'}`,async()=>{
   const {page,context,errors}=await open(kind)
   onPhone(await settled(page,kind),kind)
   assert.deepEqual(errors,[])
   await context.close()
  })
 }
 await check('phone: actions that appear and disappear after load',async()=>{
  const {page,context,errors}=await open('late')
  let state=await settled(page,'before')
  assert.equal(state.place,'page-bar','without actions the empty wrapper stays in the page bar')
  assert.equal(state.pageBar,false,'an empty page bar is not drawn')
  for(let round=0;round<3;round++){
   const before=state.moves
   await limit(page.evaluate(()=>{window.phoneActions.shown.value=true}),5000,'show')
   state=await settled(page,'shown')
   onPhone({...state,moves:state.moves-before},`shown ${round}`)
   await limit(page.evaluate(()=>{window.phoneActions.shown.value=false}),5000,'hide')
   state=await settled(page,'hidden')
   assert.equal(state.place,'page-bar',`hidden ${round}: back in the page bar`)
   assert.equal(state.pageBar,false,`hidden ${round}: no page bar`)
   assert.ok(state.moves-before<=2*MAX_MOVES,`hidden ${round}: ${state.moves-before} moves`)
  }
  assert.deepEqual(errors,[])
  await context.close()
 })
 await check('phone: only a sticky FormActions draws no top bar',async()=>{
  const {page,context,errors}=await open('form')
  const state=await settled(page,'form')
  assert.equal(state.topBar,false,'no empty top bar')
  assert.equal(state.pageBar,false,'no empty page bar')
  assert.equal(await page.evaluate(()=>!!document.querySelector('[data-save]')?.closest('main')),true,'Save stays at the bottom of the page')
  assert.ok(state.moves<=MAX_MOVES)
  assert.deepEqual(errors,[])
  await context.close()
 })
 await check('phone: a sticky FormActions and page actions',async()=>{
  const {page,context,errors}=await open('form-actions')
  onPhone(await settled(page,'form-actions'),'form-actions','phone-bar')
  assert.equal(await page.evaluate(()=>!!document.querySelector('[data-save]')?.closest('main')),true,'Save stays at the bottom of the page')
  assert.deepEqual(errors,[])
  await context.close()
 })
 await check('phone to desktop width and back while open',async()=>{
  const {page,context,errors}=await open('slot')
  let state=await settled(page,'phone')
  onPhone(state,'phone')
  for(let round=0;round<2;round++){
   const before=state.moves
   await limit(page.setViewportSize({width:1280,height:844}),5000,'to desktop')
   state=await settled(page,'desktop')
   assert.equal(state.place,'page-bar',`desktop ${round}: actions in the page bar`)
   assert.equal(state.shown,true,`desktop ${round}: action drawn`)
   assert.equal(state.pageBar,true,`desktop ${round}: page bar drawn`)
   await limit(page.setViewportSize({width:390,height:844}),5000,'to phone')
   state=await settled(page,'phone again')
   onPhone({...state,moves:state.moves-before},`phone ${round}`)
  }
  assert.deepEqual(errors,[])
  await context.close()
 })
}finally{
 await limit(browser.close(),5000,'close').catch(()=>{})
 await server.close()
 clearTimeout(overall)
}
if(failed){console.error('phone actions: FAIL');process.exit(1)}
console.log('phone actions: ok')
