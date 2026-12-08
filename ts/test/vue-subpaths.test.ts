import {mkdtempSync,readFileSync,rmSync,writeFileSync} from 'node:fs'
import {tmpdir} from 'node:os'
import {join} from 'node:path'
import {fileURLToPath} from 'node:url'
import {build} from 'vite'
import {expect,test} from 'vitest'
import * as main from '../src/vue'
import * as fileStation from '../src/vue/file-station'
import * as sharedFolder from '../src/vue/shared-folder'
import * as background from '../src/vue/background'
import * as executor from '../src/vue/executor'

const modules={'file-station':fileStation,'shared-folder':sharedFolder,background,executor}
const external=[/^vue$/,/^@synopackageland\/ui($|\/)/,/^@lucide\/vue($|\/)/]

test('each Vue subpath is a build entry with a package export and types',()=>{
 const pkg=JSON.parse(readFileSync(new URL('../package.json',import.meta.url),'utf8'))
 const config=readFileSync(new URL('../vite.config.ts',import.meta.url),'utf8')
 for(const name of Object.keys(modules)){
  expect(pkg.exports[`./vue/${name}`],name).toEqual({types:`./dist/src/vue/${name}.d.ts`,import:`./dist/vue/${name}.js`})
  expect(config,name).toContain(`'vue/${name}': 'src/vue/${name}.ts'`)
 }
 expect(pkg.sideEffects).toEqual(['*.css'])
})

test('the Vue entry keeps every subpath component under the same name',()=>{
 for(const [name,mod] of Object.entries(modules))for(const [key,value] of Object.entries(mod)){
  expect(main[key as keyof typeof main],`${name}: ${key}`).toBe(value)
 }
 expect(Object.keys(fileStation).sort()).toEqual(['FileBrowser','FilesPage','NasPicker'])
})

// An App that renders AppShell from the Vue entry and imports File Station on
// demand must get FilesPage, its browser and picker in a separate chunk, although
// the Vue entry still re-exports them.
test('File Station loads on demand next to the Vue entry',async()=>{
 const root=mkdtempSync(join(tmpdir(),'sdk-app-')),dist=join(root,'node_modules/sdk')
 try{
  // The package's own build config: how it splits chunks decides what an App can leave out.
  await build({configFile:fileURLToPath(new URL('../vite.config.ts',import.meta.url)),logLevel:'silent',build:{outDir:dist,minify:false}})
  // The App imports the build by package name, as a real App does.
  writeFileSync(join(dist,'package.json'),JSON.stringify({name:'sdk',type:'module',sideEffects:['*.css']}))
  writeFileSync(join(root,'app.js'),"import {AppShell} from 'sdk/vue.js'\nexport const shell=AppShell\nexport const files=()=>import('sdk/vue/file-station.js').then(m=>m.FilesPage)\n")
  const out=await build({configFile:false,logLevel:'silent',root,build:{write:false,minify:false,lib:{entry:join(root,'app.js'),formats:['es'],fileName:'app'},rollupOptions:{external}}})
  const chunks=(Array.isArray(out)?out:[out]).flatMap(o=>'output' in o?o.output:[]).flatMap(c=>c.type==='chunk'?[c]:[])
  const byName=new Map(chunks.map(c=>[c.fileName,c])),first=new Set<typeof chunks[number]>()
  const walk=(c:typeof chunks[number])=>{if(first.has(c))return;first.add(c);for(const f of c.imports){const next=byName.get(f);if(next)walk(next)}}
  walk(chunks.find(c=>c.isEntry)!)
  const firstPaint=[...first].map(c=>c.code).join('\n'),later=chunks.filter(c=>!first.has(c)).map(c=>c.code).join('\n')
  expect(firstPaint).toContain('__name: "AppShell"')
  for(const name of ['FilesPage','FileBrowser','NasPicker']){
   expect(firstPaint,name).not.toContain(`__name: "${name}"`)
   expect(later,name).toContain(`__name: "${name}"`)
  }
 }finally{rmSync(root,{recursive:true,force:true})}
},120000)
