// What AppShell's fill-page rules and its content watcher cost, in Chromium:
// a fill page with a long flat list (four elements a row), its rows direct
// children of the page content or nested in App wrappers, without and with a
// SectionTabs fill. Each variant times first render, appending rows one at a
// time, inserting one at the top, changing a row's text and its class, and
// removing rows; each change gets its own microtask checkpoint (the shell's
// observer runs) and its own style recalculation, as a live list's frames do.
// It reads Chrome's UpdateLayoutTree trace events (style time, elements
// restyled), the time in mutation observer callbacks (the shell's watcher) and
// the wall time of each change (script, style and layout).
// Variants: the shell as built (its scoped CSS and slot-content.ts's watcher
// on the page), each rule that looks at siblings or descendants (:has(), ~,
// :nth-child(of)) removed alone and kept alone, the rules without the watcher
// and the watcher without the rules, and the floor: none of the fill rules for
// the page's children and no watcher. The UI kit's theme is on
// the page in every variant, and the page carries the marks the UI kit writes
// (data-ui-holds-fill on the ancestors of a shown fill).
//   node test/browser/shell-fill-cost.mjs [--rows 2000] [--count 20] [--only shipped,floor]
//     [--source AppShell.vue --script slot-content.ts] [--layout nested,direct]
//     [--no-theme | --theme-without <regexp> [--theme-keep <index>]] [--json out.json]
// playwright-core is not a dependency: pnpm add --save-dev playwright-core first.
import {readFileSync,writeFileSync} from 'node:fs'
import {fileURLToPath} from 'node:url'
import {createRequire} from 'node:module'
import {compileStyle,parse} from '@vue/compiler-sfc'
import ts from 'typescript'

const {chromium}=await import('playwright-core').catch(()=>{console.error('shell fill cost: run pnpm add --save-dev playwright-core first');process.exit(2)})
const arg=name=>{const at=process.argv.indexOf(name);return at>0?process.argv[at+1]:undefined}
const rows=Number(arg('--rows')??2000)
const count=Number(arg('--count')??20)
const only=arg('--only')?.split(',')
const source=readFileSync(arg('--source')??fileURLToPath(new URL('../../src/shell/AppShell.vue',import.meta.url)),'utf8')
const script=readFileSync(arg('--script')??fileURLToPath(new URL('../../src/shell/slot-content.ts',import.meta.url)),'utf8')
const id='data-v-fill'
const require=createRequire(import.meta.url)
let theme=process.argv.includes('--no-theme')?'':readFileSync(require.resolve('@synopackageland/ui/themes/dsm7-embedded.css'),'utf8')
// --theme-without <regexp>: the theme without the rules whose selector matches
// (but the --theme-keep'th of them).
if(arg('--theme-without')){
 const postcss=createRequire(require.resolve('@vue/compiler-sfc'))('postcss')
 const pattern=new RegExp(arg('--theme-without')),root=postcss.parse(theme)
 const keep=arg('--theme-keep')===undefined?-1:Number(arg('--theme-keep'))
 let at=0,removed=0
 root.walkRules(rule=>{if(!pattern.test(rule.selector))return;if(at++===keep){console.log('theme keeps:',rule.selector.replace(/\s+/g,' ').slice(0,200));return}rule.remove();removed++})
 theme=root.toString()
 console.log(`theme: ${removed} rules removed`)
}
// slot-content.ts as a function body that fills `exports` (vue's node types are not used by the watcher).
const watcher=ts.transpileModule(script,{compilerOptions:{module:ts.ModuleKind.CommonJS,target:ts.ScriptTarget.ES2022}}).outputText

// The scoped block's fill rules for the page's children, one a line; a suspect looks at siblings or descendants.
const scoped=parse(source).descriptor.styles.find(style=>style.scoped).content
const lines=scoped.split('\n').filter(line=>/^\.app-page-fill[^{]*\.app-page-content[^{]* (>|:deep)[^{]*\{.*\}\s*$/.test(line))
const suspects=lines.filter(line=>/:has\(|~|\bof\b/.test(line))
const floorLines=lines.filter(line=>/:has\(|~|\bof\b|holds-fill|page-lead/.test(line))
const compile=content=>compileStyle({source:content,filename:'AppShell.vue',id,scoped:true}).code
const without=drop=>drop.reduce((text,line)=>text.replace(line,''),scoped)
const short=line=>line.replace(/^\.app-page-fill \.app-page-content/,'').replace(/\[data-ui-section-tabs-fill\], \[data-ui-settings-page\]/g,'FILL').replace(/\s*\{.*$/,'').slice(0,70)
const variants=[
 ['shipped',compile(scoped),true],
 ...suspects.map((line,i)=>[`without #${i+1}`,compile(without([line])),true]),
 ...suspects.map((line,i)=>[`only #${i+1}`,compile(without(floorLines.filter(other=>other!==line))),false]),
 ['rules only',compile(scoped),false],
 ['watcher only',compile(without(floorLines)),true],
 ['floor',compile(without(floorLines)),false],
].filter(([name])=>!only||only.some(o=>name.startsWith(o)))

const row=i=>`<div class="row" data-row="${i}"><span class="row-name">Row ${i}</span><span class="row-size">${i} KB</span><button type="button">Open</button></div>`
const T=list=>`<div class="ui-section-tabs-fill" data-ui-section-tabs-fill><nav>Tabs</nav><div class="ui-tab-panel">${list}</div></div>`
const list=`<div class="list" id="list"></div>`
const allLayouts={
 'direct': {body:'', list:'content'},
 'direct + fill': {body:T('<p>Tab</p>'), list:'content'},
 'nested': {body:`<div class="app"><div data-page="files"><h2>Files</h2>${list}</div></div>`, list:'#list'},
 'nested + fill': {body:`<div class="app"><div data-page="files">${T(list)}</div></div>`, list:'#list'},
}
const layouts=Object.entries(allLayouts).filter(([name])=>!arg('--layout')||arg('--layout').split(',').includes(name))
const ops=[['render',1],['append',count],['top',count],['text',count],['cls',count],['remove',count]]

const browser=await chromium.launch(process.env.CHROMIUM_PATH?{executablePath:process.env.CHROMIUM_PATH}:{})
const results=[]
try{
 const page=await browser.newPage({viewport:{width:1200,height:800}})
 const trace=async run=>{
  await browser.startTracing(page,{categories:['devtools.timeline']})
  const {wall,script}=await run()
  const events=JSON.parse((await browser.stopTracing()).toString()).traceEvents.filter(e=>e.name==='UpdateLayoutTree'&&e.ph==='X')
  return {wall,script,style:events.reduce((s,e)=>s+e.dur,0)/1000,elements:events.reduce((s,e)=>s+(e.args?.elementCount??0),0)}
 }
 for(const [layoutName,layout] of layouts)for(const [variant,css,watch] of variants){
  await page.setContent(`<!doctype html><style>${theme}</style><style>${css}</style><div data-ui-app class="app-shell"><main data-height="fill" style="height:800px;display:flex;flex-direction:column"><div class="app-page app-page-fill" ${id}><div data-page-content-body><div class="app-page-content" ${id}>${layout.body}</div></div></div></main></div>`)
  await page.evaluate(({target,rows,html,watcher,watch})=>{
   const make=new Function('i','return `'+html+'`')
   const content=document.querySelector('.app-page-content'),page=document.querySelector('.app-page')
   const parent=target==='content'?content:document.querySelector(target)
   // The UI kit's marks: every ancestor of a shown fill.
   for(const fill of document.querySelectorAll('[data-ui-section-tabs-fill], [data-ui-settings-page]'))for(let at=fill.parentElement;at;at=at.parentElement)at.setAttribute('data-ui-holds-fill','')
   // The shell's watcher on the content, as AppShell runs it.
   // The observers' callbacks, timed (the watcher's script; a style read in it counts here too).
   // setContent keeps the window: wrap the browser's own observer once.
   const Native=globalThis.NativeMutationObserver??=MutationObserver
   globalThis.observed=0
   globalThis.MutationObserver=class extends Native{constructor(callback){super((records,observer)=>{const start=performance.now();callback(records,observer);globalThis.observed+=performance.now()-start})}}
   if(watch){
    const exports={};new Function('exports','require',watcher)(exports,()=>({}))
    if(exports.watchContent)exports.watchContent(content,state=>page.classList.toggle('app-page-holds-fill',state.fill))
    else{const read=()=>exports.fillState(content);read();new MutationObserver(read).observe(content,{childList:true,subtree:true,attributes:true,attributeFilter:['style','hidden','class']})}
   }
   const tmp=document.createElement('template')
   const el=i=>{tmp.innerHTML=make(i);return tmp.content.firstElementChild}
   const flush=()=>document.documentElement.offsetHeight
   // Each change: the DOM write, the observers (a microtask checkpoint), then style and layout.
   const each=async(n,change)=>{globalThis.observed=0;const start=performance.now();for(let i=0;i<n;i++){change(i);await Promise.resolve();flush()}return {wall:performance.now()-start,script:globalThis.observed}}
   flush()
   globalThis.bench={
    render:()=>each(1,()=>{const f=document.createDocumentFragment();for(let i=0;i<rows;i++)f.append(el(i));parent.append(f)}),
    append:n=>each(n,i=>parent.append(el(rows+i))),
    top:n=>each(n,i=>parent.prepend(el(-1-i))),
    text:n=>{const all=parent.querySelectorAll('.row-name');return each(n,i=>{all[(i*97)%all.length].textContent='Renamed '+i})},
    cls:n=>{const all=parent.querySelectorAll('.row');return each(n,i=>{all[(i*97)%all.length].classList.toggle('row-selected')})},
    remove:n=>each(n,i=>parent.querySelectorAll('.row')[(i*97)%rows].remove()),
   }
  },{target:layout.list,rows,html:row('${i}'),watcher,watch})
  const out={layout:layoutName,variant}
  for(const [op,n] of ops){
   const r=await trace(()=>page.evaluate(([op,n])=>globalThis.bench[op](n),[op,n]))
   out[op]={wall:r.wall/n,script:r.script/n,style:r.style/n,elements:Math.round(r.elements/n)}
  }
  results.push(out)
  const f=v=>v<10?v.toFixed(2):v.toFixed(0)
  console.log([layoutName.padEnd(14),variant.padEnd(11),...ops.map(([op])=>`${op} ${f(out[op].wall)}/${f(out[op].script)}/${f(out[op].style)}ms ${out[op].elements}`)].join('  '))
 }
}finally{await browser.close()}
console.log('(each change: wall / observer script / style recalculation ms, elements restyled)')
if(suspects.length){console.log('suspect rules:');suspects.forEach((line,i)=>console.log(` #${i+1} ${short(line)}`))}
if(arg('--json'))writeFileSync(arg('--json'),JSON.stringify({rows,count,suspects:suspects.map(short),results},null,1))
