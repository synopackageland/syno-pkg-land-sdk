// Generate the identity gateway's and the entry page's notice page (style,
// templates and shared texts) from spec/notice/notice-page.html and the
// entry's own catalog ts/i18n/authorization/*.json, so the Go and TypeScript
// pages have one look, one structure and one wording. --check fails when a
// generated file differs.
import { pathToFileURL } from 'node:url'
import { resolve } from 'node:path'
import { readFileSync, readdirSync, writeFileSync, existsSync, realpathSync } from 'node:fs'

const root = new URL('../', import.meta.url)
const source = 'spec/notice/notice-page.html'
const catalog = 'ts/i18n/authorization'
const html = readFileSync(new URL(source, root), 'utf8')

const style = /<style id="notice-style">\n([\s\S]*?)\n<\/style>/.exec(html)?.[1]
if (!style) throw new Error(`${source}: no notice-style`)
const templates = {}
for (const [, name, body] of html.matchAll(/<template id="notice-([a-z]+)">\n([\s\S]*?)\n<\/template>/g)) {
  // One line: the templates hold no text whose line breaks matter.
  templates[name] = body.split('\n').map(line => line.trim()).join('')
}
for (const name of ['page', 'hint', 'link', 'button', 'image', 'icon'])
  if (!templates[name]) throw new Error(`${source}: no notice-${name}`)
if (/<script|\son[a-z]+=|javascript:|url\(/i.test(style + Object.values(templates).join('')))
  throw new Error(`${source}: no script, event handler or remote source`)

// The texts both pages say alike: who may use the App and what to ask, and
// the two ways out. The entry reads them from its catalog; the gateway gets
// this copy.
const shared = /^authorization\.(admin_required|app_privilege_denied|group_required)\.(title|body|namedBody)$|^authorization\.entry\.(switch_account|switch_account_note|back_to_dsm)$/
const texts = {}
for (const file of readdirSync(new URL(`${catalog}/`, root)).filter(name => name.endsWith('.json')).sort()) {
  const messages = JSON.parse(readFileSync(new URL(`${catalog}/${file}`, root), 'utf8'))
  const picked = Object.fromEntries(Object.keys(messages).filter(key => shared.test(key)).sort().map(key => [key.slice('authorization.'.length), messages[key]]))
  if (Object.keys(picked).length !== 12) throw new Error(`${catalog}/${file}: ${Object.keys(picked).length} of the 12 notice texts`)
  texts[file.slice(0, -'.json'.length)] = picked
}

const header = `// Generated from ${source} and ${catalog} by scripts/notice-page.mjs. DO NOT EDIT.\n`
const goString = value => JSON.stringify(value)
const go = header + `
package idgateway

// noticeStyle is the notice page's complete style sheet; CSP pins its hash.
const noticeStyle = ${goString(style)}

// noticeTemplatesJSON holds the notice page's parts; see fillNotice.
const noticeTemplatesJSON = ${goString(JSON.stringify(templates))}

// noticeTextsJSON holds the entry's no-access texts by locale ({package} is
// the App's name).
const noticeTextsJSON = ${goString(JSON.stringify(texts))}
`
const ts = header +
  `/** The notice page's complete style sheet. */\n` +
  `export const noticeStyle = ${JSON.stringify(style)}\n` +
  `/** The notice page's parts; see fillNotice. */\n` +
  `export const noticeTemplates = ${JSON.stringify(templates)} as const\n`

export const files = { 'idgateway/notice_page.gen.go': go, 'ts/src/entry/noticePage.gen.ts': ts }

if (process.argv[1] && import.meta.url === pathToFileURL(realpathSync(resolve(process.argv[1]))).href) {
  const check = process.argv.includes('--check')
  for (const [name, content] of Object.entries(files)) {
    const path = new URL(name, root)
    const unchanged = existsSync(path) && readFileSync(path, 'utf8') === content
    if (!check && !unchanged) writeFileSync(path, content)
    else if (check && !unchanged) {
      console.error(`${name} differs from ${source} or ${catalog}; run node scripts/notice-page.mjs`)
      process.exitCode = 1
    }
  }
}
