// @vitest-environment jsdom
// A fill page's content gives its height to the page, not to whatever node
// the slot happens to render first. jsdom has no layout and does not compute
// the flex shorthand: read the last matching declaration of AppShell's own
// scoped style (its later fill rules are at least as specific), on content
// that watchContent marks as AppShell runs it.
import {readFileSync} from 'node:fs'
import {compileStyle,parse} from '@vue/compiler-sfc'
import {afterEach,expect,test} from 'vitest'
import {LEAD_MARK,leadChild,watchContent} from './slot-content'

const id='data-v-fill'
const source=readFileSync('src/shell/AppShell.vue','utf8')
const css=parse(source).descriptor.styles.filter(style=>style.scoped).map(style=>{
 const result=compileStyle({source:style.content,filename:'AppShell.vue',id,scoped:true})
 const root=result.rawResult!.root
 // None of these plain-page fixtures contains SettingsPage or SectionTabs.
 // Chromium covers those layouts in test/browser/shell-fill-rules.mjs.
 root.walkRules(rule=>{
  if(rule.selector.includes('holds-fill')||rule.selector.includes(':has(')) rule.remove()
 })
 return root.toString()
}).join('\n')

const stops:(()=>void)[]=[]
function content(children:string){
 const sheet=document.createElement('style');sheet.textContent=css;document.head.append(sheet)
 const page=document.createElement('div');page.className='app-page app-page-fill';page.setAttribute(id,'')
 page.innerHTML=`<div class="app-page-content" ${id}>${children}</div>`
 document.body.append(page)
 stops.push(watchContent(page.firstElementChild!,()=>{}))
 return (selector:string)=>{
  const element=page.querySelector(selector)!
  let flex=''
  for(const rule of Array.from(sheet.sheet!.cssRules) as CSSStyleRule[]){
   const value=/(?:^|[{;]\s*)flex:\s*([^;}]+)/.exec(rule.cssText)?.[1]?.trim()
   if(value&&element.matches(rule.selectorText)) flex=value
  }
  return flex
 }
}
afterEach(()=>{for(const stop of stops.splice(0)) stop();document.head.innerHTML='';document.body.innerHTML=''})

test('the content is a flex column, not a one-row grid',()=>{
 content('<main class="page">Page</main>')
 const style=getComputedStyle(document.querySelector('.app-page-content')!)
 expect(style.display).toBe('flex')
 expect(style.flexDirection).toBe('column')
})

test.each([
 ['an empty node before the page','<span class="extra"></span><main class="page">Page</main>'],
 ['a hidden node before the page','<span class="extra" hidden>x</span><main class="page">Page</main>'],
 ['a node after the page','<main class="page">Page</main><div class="extra">Toast host</div>'],
 ['an empty node after the page','<main class="page">Page</main><div class="extra"></div>'],
])('with %s, the page takes the height and the other node keeps its size',(_,children)=>{
 const flex=content(children)
 expect(flex('.page')).toBe('1 1 0%')
 expect(flex('.extra')).toBe('0 0 auto')
})

// The lead is the first child CSS draws (`:not(:empty, [hidden])`): any text
// counts, a comment does not.
test.each([
 ['<p class="lead">A</p><p>B</p>','.lead'],
 ['<span></span><!-- x --><p hidden>Off</p><p class="lead"> </p>','.lead'],
 ['<span><!-- only a comment --></span><div class="lead"><i></i></div>','.lead'],
 ['<span></span><p hidden>Off</p>',null],
])('the lead of %s',(children,selector)=>{
 const root=document.createElement('div');root.innerHTML=children
 expect(leadChild(root)).toBe(selector?root.querySelector(selector):null)
})

test('the lead mark follows the children as they come and go, and only where :first-child does not cover it',async()=>{
 const flex=content('<span class="anchor"></span><main class="page">Page</main>')
 const root=document.querySelector('.app-page-content')!
 expect(root.querySelector('.page')!.hasAttribute(LEAD_MARK)).toBe(true)
 expect(flex('.page')).toBe('1 1 0%')
 const first=document.createElement('p');first.className='first';first.textContent='Notice'
 root.prepend(first);await Promise.resolve()
 expect(root.querySelectorAll(`[${LEAD_MARK}]`).length).toBe(0)
 expect(flex('.first')).toBe('1 1 0%')
 expect(flex('.page')).toBe('0 0 auto')
 first.hidden=true;await Promise.resolve()
 expect(flex('.page')).toBe('1 1 0%')
 root.querySelector('.anchor')!.textContent='Now drawn';await Promise.resolve()
 expect(flex('.anchor')).toBe('1 1 0%')
 expect(flex('.page')).toBe('0 0 auto')
})
