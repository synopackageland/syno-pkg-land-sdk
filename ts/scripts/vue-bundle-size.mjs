// Builds small Apps against the packed SDK (ts/dist + package.json exports) the way
// the Vue template does (docs/frontend-bundles.md) and prints each App's first-paint chunks
// (first paint: the entry and the chunks it imports statically) and its on-demand
// chunks. Vue, the UI kit and Lucide are bundled into the App, as in a real one.
// Run `npm run build` first. Usage: node scripts/vue-bundle-size.mjs [fixture...]
import {mkdtempSync,mkdirSync,rmSync,symlinkSync,writeFileSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {fileURLToPath} from 'node:url'
import {gzipSync} from 'node:zlib'
import {build} from 'vite'
import vue from '@vitejs/plugin-vue'

const pkg=fileURLToPath(new URL('..',import.meta.url))
// The first-paint imports Studio Office's App makes from the Vue entry, without File Station.
const shell="import {AppShell,LoginPage,PortalSettings,ExecutorSettings,ExecutorSetupKey,createSession,uiLocale} from '@synopackageland/sdk/vue'\n"
const use='export const used=[AppShell,LoginPage,PortalSettings,ExecutorSettings,ExecutorSetupKey,createSession,uiLocale]\n'
export const fixtures={
 shell:shell+use,
 'files-static':shell+"import {FilesPage} from '@synopackageland/sdk/vue'\n"+use+'export const files=FilesPage\n',
 // Before the subpaths: a dynamic import of the Vue entry, which AppShell already keeps in the first chunk.
 'files-lazy-entry':shell+"import {defineAsyncComponent} from 'vue'\n"+use+"export const files=defineAsyncComponent(()=>import('@synopackageland/sdk/vue').then(m=>m.FilesPage))\n",
 'files-lazy':shell+"import {defineAsyncComponent} from 'vue'\n"+use+"export const files=defineAsyncComponent(()=>import('@synopackageland/sdk/vue/file-station').then(m=>m.FilesPage))\n",
 'all-lazy':shell+"import {defineAsyncComponent} from 'vue'\n"+use+[
  "files:()=>import('@synopackageland/sdk/vue/file-station').then(m=>m.FilesPage)",
  "picker:()=>import('@synopackageland/sdk/vue/file-station').then(m=>m.NasPicker)",
  "share:()=>import('@synopackageland/sdk/vue/shared-folder').then(m=>m.SharedFolderSettings)",
  "background:()=>import('@synopackageland/sdk/vue/background').then(m=>m.BackgroundPanel)",
  "delegate:()=>import('@synopackageland/sdk/vue/background').then(m=>m.DelegatePanel)",
  "approval:()=>import('@synopackageland/sdk/vue/executor').then(m=>m.ExecutorApproval)",
 ].map(l=>'export const '+l.replace(':','=defineAsyncComponent(')+')\n').join(''),
}

export async function measure(name,source){
 const root=mkdtempSync(join(tmpdir(),'sdk-app-'))
 try{
  const nm=join(root,'node_modules')
  mkdirSync(join(nm,'@synopackageland'),{recursive:true})
  mkdirSync(join(nm,'@lucide'),{recursive:true})
  symlinkSync(pkg,join(nm,'@synopackageland/sdk'))
  for(const dep of ['vue','@synopackageland/ui','@lucide/vue'])symlinkSync(join(pkg,'node_modules',dep),join(nm,dep))
  writeFileSync(join(root,'main.ts'),source)
  const out=await build({configFile:false,logLevel:'silent',root,base:'./',plugins:[vue()],build:{write:false,lib:{entry:join(root,'main.ts'),formats:['es'],fileName:()=>'app.module.js'},cssCodeSplit:false,rollupOptions:{output:{chunkFileNames:'chunks/[name]-[hash].js'}}}})
  const chunks=(Array.isArray(out)?out:[out]).flatMap(o=>o.output).filter(c=>c.type==='chunk')
  // First paint is the entry chunk plus every chunk it imports statically; the rest load on demand.
  const byName=new Map(chunks.map(c=>[c.fileName,c])),first=new Set()
  const walk=c=>{if(first.has(c))return;first.add(c);for(const f of c.imports)walk(byName.get(f))}
  walk(chunks.find(c=>c.isEntry))
  const total=list=>({chunks:list.length,bytes:list.reduce((a,c)=>a+Buffer.byteLength(c.code),0),gzip:list.reduce((a,c)=>a+gzipSync(c.code).length,0)})
  return {name,main:total([...first]),lazy:total(chunks.filter(c=>!first.has(c)))}
 }finally{rmSync(root,{recursive:true,force:true})}
}

if(process.argv[1]===fileURLToPath(import.meta.url)){
 const kb=n=>(n/1024).toFixed(1)+' KiB'
 for(const name of process.argv.slice(2).length?process.argv.slice(2):Object.keys(fixtures)){
  try{
   const r=await measure(name,fixtures[name])
   console.log(`${name}: first paint ${kb(r.main.bytes)} (gzip ${kb(r.main.gzip)}) in ${r.main.chunks} chunks; on demand ${kb(r.lazy.bytes)} (gzip ${kb(r.lazy.gzip)}) in ${r.lazy.chunks} chunks`)
  }catch(e){console.log(`${name}: failed: ${String(e.message).split('\n')[0]}`)}
 }
}
