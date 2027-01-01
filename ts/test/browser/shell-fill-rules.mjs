// Real-browser check for AppShell's fill-page child rules. They read marks
// (data-ui-holds-fill from the UI kit, data-app-holds-fill and
// data-app-page-lead from slot-content.ts's watchContent, app-page-holds-fill
// on the page) instead of the :has(), sibling and :nth-child(of) selectors
// they replace, whose cost in Chrome grows with every row of a long list
// (shell-fill-cost.mjs). In Chromium this compares, for each layout, the
// earlier selectors (CSS alone) with the shipped rules and the watcher running
// on the page as AppShell runs it: every element under the page content that
// is displayed must get the same display, flex, min-height and overflow-y.
// Each layout is checked with three UI kits: one that marks nothing (before
// 0.25.30, the shell marks the wrappers), one that marks every fill (0.25.30
// to 0.25.59) and one that marks shown fills (0.25.60 on). Changes (a fill
// mounted later, removed, moved, shown or hidden by v-show, rows added) are
// read right after the microtask checkpoint that follows them, in the same
// task: what is compared is what the next frame would paint, so a wrong
// layout in between would fail it. It also checks a few values directly.
// playwright-core is not a dependency: pnpm add --save-dev playwright-core first.
import {readFileSync} from 'node:fs'
import {fileURLToPath} from 'node:url'
import {compileStyle,parse} from '@vue/compiler-sfc'
import ts from 'typescript'

const {chromium}=await import('playwright-core').catch(()=>{console.error('shell fill rules: run pnpm add --save-dev playwright-core first');process.exit(2)})
const id='data-v-fill'
const FILL='[data-ui-section-tabs-fill], [data-ui-settings-page]'
const P='.app-page-fill .app-page-content'
const current=readFileSync(fileURLToPath(new URL('../../src/shell/AppShell.vue',import.meta.url)),'utf8')
const script=ts.transpileModule(readFileSync(fileURLToPath(new URL('../../src/shell/slot-content.ts',import.meta.url)),'utf8'),{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText
// The rules as they were (SDK 0.53.90), applied to the same source.
const replacements=[
 [`${P} > :deep(:not(:empty, [hidden])) { flex: none; min-height: 0; }`,
  `${P} > :deep(:not(:empty, [hidden])) { flex: 1 1 0%; min-height: 0; }`],
 [`${P} > :deep(:not(:empty, [hidden]):where(:first-child, [data-app-page-lead])) { flex: 1 1 0%; }`,
  `${P} > :deep(:not(:empty, [hidden]):where(:nth-child(n + 2 of :not(:empty, [hidden])))) { flex: none; }`],
 [`${P} :deep([data-ui-holds-fill]:not([hidden], .contents, ${FILL})), ${P} :deep([data-app-holds-fill]:not([hidden], .contents, ${FILL})) {`,
  `${P} :deep(:not([hidden], ${FILL}):has(${FILL})) {`],
 [`.app-page-fill.app-page-holds-fill .app-page-content > :deep(:not(${FILL}):not([data-ui-holds-fill], [data-app-holds-fill])) { flex: none; }`,
  `${P} > :deep(:not(${FILL}):not(:has(${FILL})):is(:has(~ :is(${FILL}), ~ * :is(${FILL})), :is(${FILL}, :has(${FILL})) ~ *)) { flex: none; }`],
 [`${P} :deep(:is(.ui-section-tabs-fill, .ui-section-tabs-fill > .ui-section-tabs-inline-page) > .ui-tab-panel:not(:has(> .ui-settings-page)))`,
  `${P} :deep(:is(.ui-section-tabs-fill, .ui-section-tabs-fill > .ui-section-tabs-inline-page) > .ui-tab-panel:not(:has(> [data-ui-settings-page])))`],
]
let previous=current
for(const [now,before] of replacements){
 if(!previous.includes(now)){console.error('shell fill rules: AppShell.vue no longer has the rule',now);process.exit(1)}
 previous=previous.replace(now,before)
}
const css=source=>parse(source).descriptor.styles.filter(style=>style.scoped).map(style=>compileStyle({source:style.content,filename:'AppShell.vue',id,scoped:true}).code).join('\n')

const S='<div class="ui-settings-page" data-ui-settings-page><p>Settings</p></div>'
const T='<div class="ui-section-tabs-fill" data-ui-section-tabs-fill><nav>Tabs</nav><div class="ui-tab-panel"><p>Tab</p></div></div>'
const TS='<div class="ui-section-tabs-fill" data-ui-section-tabs-fill><nav>Tabs</nav><div class="ui-tab-panel"><div class="ui-settings-page" data-ui-settings-page><p>Settings</p></div></div></div>'
const rows=n=>Array.from({length:n},(_,i)=>`<div class="row"><span>Row ${i}</span><button>Open</button></div>`).join('')
const layouts={
 'plain page': '<p>Intro</p><div>Body</div><div></div><p hidden>Off</p><div>More</div>',
 'empty and hidden nodes first': '<div></div><p hidden>Off</p><div>Body</div><div>More</div>',
 'a blank text node first': '<span> </span><div>Body</div>',
 'fill first': `${S}<p>After</p><div></div>`,
 'fill in the middle': `<p>Note</p>${T}<div>After</div>`,
 'fill last': `<p>Note</p><div>Callout</div>${S}`,
 'fill nested in App wrappers': `<p>Note</p><div class="app"><div>Error</div><div data-page="settings"><h2>Heading</h2>${T}</div></div><div>Toasts</div>`,
 'fill in a nested App root': `<p>Note</p><div class="app" data-ui-app><div data-page="settings">${TS}</div></div>`,
 'hidden fill and a shown one': `<p>Note</p><div hidden>${S}</div><div>${T}</div><div></div>`,
 'v-show hidden fill and a shown one': `<p>Note</p><div style="display: none">${S}</div><div>${T}</div><div></div>`,
 'two fills': `<p>Note</p>${S}<div>Between</div><div>${T}</div><p>End</p>`,
 'only a fill': S,
 'fill then empty and hidden nodes': `${T}<div></div><p hidden>Off</p>`,
 'a SettingsPage in a tab': `<p>Note</p><div class="app">${TS}</div>`,
 'a long list beside a fill': `<p>Note</p><div class="app"><div class="list">${rows(200)}</div>${T}</div>`,
}
// Changes after the first render: [start, change in the page]. The change runs
// as the App's render would, the UI kit's marks follow it (as its components
// do after the render; a move re-renders nothing, so they stay), then the
// microtask checkpoint lets the shell's observer run.
const changes={
 'fill mounted later': [`<p>Note</p><div class="app"><div class="w"></div></div>`, `document.querySelector('.w').innerHTML=${JSON.stringify(S)}`],
 'fill removed': [`<p>Note</p><div class="app"><div class="w">${S}</div></div>`, `document.querySelector('.w').replaceChildren()`],
 'fill moved': [`<p>Note</p><div class="a">${T}</div><div class="b"><p>B</p></div>`, `document.querySelector('.b').append(document.querySelector('[data-ui-section-tabs-fill]'))`, 'move'],
 'fill moved into the page from outside': [`<p>Note</p><div class="b"><p>B</p></div>`, `document.querySelector('.b').append(document.querySelector('.outside [data-ui-section-tabs-fill]'))`, 'move'],
 'fill shown by v-show': [`<p>Note</p><div class="w" style="display: none">${T}</div><div>${S}</div>`, `document.querySelector('.w').style.display=''`],
 'second fill mounted': [`<p>Note</p><div class="w">${S}</div><div class="x"></div>`, `document.querySelector('.x').innerHTML=${JSON.stringify(T)}`],
 'an empty first node gets content': [`<div class="anchor"></div><main>Page</main>`, `document.querySelector('.anchor').textContent='Now'`],
 'a node inserted before the page': [`<main>Page</main>`, `document.querySelector('.app-page-content').insertAdjacentHTML('afterbegin','<span></span><p class="first">First</p>')`],
 'rows appended beside a fill': [`<p>Note</p><div class="app"><div class="list"></div>${T}</div>`, `document.querySelector('.list').insertAdjacentHTML('beforeend',${JSON.stringify(rows(100))})`],
 'rows prepended on a plain page': [`<main><div class="list">${rows(20)}</div></main>`, `document.querySelector('.list').insertAdjacentHTML('afterbegin',${JSON.stringify(rows(20))})`],
}
// What the UI kits mark: nothing; every fill; shown fills.
const kits=['none','every fill','shown fills']

const browser=await chromium.launch(process.env.CHROMIUM_PATH?{executablePath:process.env.CHROMIUM_PATH}:{})
const failures=[]
const fail=msg=>{failures.push(msg);console.error('FAIL',msg)}
let compared=0
try{
 const page=await browser.newPage()
 const shell=body=>`<div class="app-page app-page-fill" ${id}><div class="app-page-content" ${id}>${body}</div></div><div class="outside">${T}</div>`
 // Every element under the content that is displayed.
 const read=()=>page.evaluate(()=>[...document.querySelectorAll('.app-page-content *')].filter(e=>e.checkVisibility()).map(e=>{
  const s=getComputedStyle(e)
  return `${e.tagName.toLowerCase()}${e.className?'.'+e.className:''}: ${s.display} ${s.flexGrow} ${s.flexShrink} ${s.flexBasis} ${s.minHeight} ${s.overflowY}`
 }))
 const before=async(style,body,change)=>{
  await page.setContent(`<style>${style}</style>${shell(body)}`)
  if(change)await page.evaluate(change)
  return read()
 }
 // The shipped rules: the UI kit's marks, the watcher (as AppShell mounts it:
 // its first read comes before the UI kit marks), then the change.
 const now=async(style,body,change,kit,kind)=>{
  await page.setContent(`<style>${style}</style>${shell(body)}`)
  return page.evaluate(async({script,change,kit,kind})=>{
   const exports={};new Function('exports','require',script)(exports,()=>({}))
   const app=document.querySelector('.app-page'),content=document.querySelector('.app-page-content')
   const ui=()=>{
    if(kit==='none')return
    for(const e of document.querySelectorAll('[data-ui-holds-fill]'))e.removeAttribute('data-ui-holds-fill')
    for(const fill of document.querySelectorAll('[data-ui-section-tabs-fill], [data-ui-settings-page]')){
     if(kit==='shown fills'&&!fill.checkVisibility())continue
     for(let at=fill.parentElement;at;at=at.parentElement)at.setAttribute('data-ui-holds-fill','')
    }
   }
   const states=[]
   globalThis.stop=exports.watchContent(content,state=>{states.push(state.fill);app.classList.toggle('app-page-holds-fill',state.fill)})
   ui()
   await Promise.resolve()
   if(change){
    new Function(change)()
    if(kind!=='move')ui()
    await Promise.resolve()
   }
   return states
  },{script,change,kit,kind}).then(read)
 }
 const old=css(previous),shipped=css(current)
 if(old===shipped)fail('the earlier rules were not substituted')
 const compare=(name,a,b)=>{
  compared++
  if(JSON.stringify(a)===JSON.stringify(b))return
  const at=a.findIndex((line,i)=>line!==b[i])
  fail(`${name}: computed styles differ at element ${at}\n now:    ${a[at]}\n before: ${b[at]}`)
 }
 for(const kit of kits){
  for(const [name,body] of Object.entries(layouts))compare(`${name} (UI kit marks: ${kit})`,await now(shipped,body,null,kit),await before(old,body))
  for(const [name,[body,change,kind]] of Object.entries(changes))compare(`${name} (UI kit marks: ${kit})`,await now(shipped,body,change,kit,kind),await before(old,body,change))
 }
 // The watcher takes its marks off when the page goes.
 await now(shipped,layouts['fill nested in App wrappers'],null,'none')
 const left=await page.evaluate(()=>{globalThis.stop();return document.querySelectorAll('[data-app-holds-fill], [data-app-page-lead]').length})
 if(left)fail(`${left} marks left after the watcher stopped`)
 // Direct values: the first child that draws takes the height; with a fill
 // component, only the child that is or holds it does.
 const grow=async(body,selector,change)=>{await now(shipped,body,change,'shown fills');return page.evaluate(s=>getComputedStyle(document.querySelector(`.app-page-content > ${s}`)).flexGrow,selector)}
 const expect=async(name,body,selector,value,change)=>{const got=await grow(body,selector,change);if(got!==value)fail(`${name}: ${selector} flex-grow ${got}, want ${value}`)}
 await expect('plain page','<div></div><p class="a">A</p><p class="b">B</p>','.a','1')
 await expect('plain page','<div></div><p class="a">A</p><p class="b">B</p>','.b','0')
 await expect('fill nested',`<p class="a">A</p><div class="w"><div>${S}</div></div><p class="b">B</p>`,'.a','0')
 await expect('fill nested',`<p class="a">A</p><div class="w"><div>${S}</div></div><p class="b">B</p>`,'.w','1')
 await expect('fill nested',`<p class="a">A</p><div class="w"><div>${S}</div></div><p class="b">B</p>`,'.b','0')
 await expect('fill mounted later',`<p class="a">A</p><div class="w"></div>`,'.w','1',`document.querySelector('.w').innerHTML=${JSON.stringify(`<div>${S}</div>`)}`)
 // Not as before, on purpose: a fill hidden by v-show no longer counts as one,
 // as it never did for whether the page fills (fillState), so on a page that
 // fills anyway the first child that draws takes the height.
 await expect('only a fill hidden by v-show',`<p class="a">A</p><div class="w" style="display: none">${S}</div>`,'.a','1')
}finally{await browser.close()}
if(failures.length){console.error(`shell fill rules: ${failures.length} failure(s)`);process.exit(1)}
console.log(`shell fill rules: ok (${compared} comparisons: ${Object.keys(layouts).length} layouts and ${Object.keys(changes).length} changes, ${kits.length} UI kits)`)
