import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import { join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import test from 'node:test'

const root = fileURLToPath(new URL('..', import.meta.url))
const skip = new Set(['node_modules', '.git', 'dist', 'target', 'test', 'testdata'])

function* catalogs(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (entry.isDirectory() && !skip.has(entry.name)) yield* catalogs(join(dir, entry.name))
    else if (entry.isFile() && /^zh[-_]TW\.json$/.test(entry.name)) yield join(dir, entry.name)
  }
}

// Our products address the user as 您 in Traditional Chinese, never 你.
test('every Traditional Chinese catalog the SDK ships says 您', () => {
  const found = [...catalogs(root)]
  assert.ok(found.length >= 12, `only ${found.length} zh-TW catalogs found`)
  const informal = []
  for (const file of found) {
    const walk = (value, key) => {
      if (typeof value === 'string') { if (value.includes('你')) informal.push(`${relative(root, file)} ${key}: ${value}`) }
      else if (value && typeof value === 'object') for (const [k, v] of Object.entries(value)) walk(v, key ? `${key}.${k}` : k)
    }
    walk(JSON.parse(readFileSync(file, 'utf8')), '')
  }
  assert.deepEqual(informal, [])
})
