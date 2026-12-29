import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import test from 'node:test'

const root = fileURLToPath(new URL('..', import.meta.url))
const source = 'spec/notice/notice-page.html'
const generated = ['idgateway/notice_page.gen.go', 'ts/src/entry/noticePage.gen.ts']

test('the gateway\'s and the entry\'s notice page come from one source and one catalog', () => {
  const work = mkdtempSync(join(tmpdir(), 'notice-page-'))
  try {
    for (const dir of ['scripts', 'spec/notice', 'idgateway', 'ts/src/entry']) mkdirSync(join(work, dir), { recursive: true })
    cpSync(join(root, 'scripts/notice-page.mjs'), join(work, 'scripts/notice-page.mjs'))
    cpSync(join(root, source), join(work, source))
    cpSync(join(root, 'ts/i18n/authorization'), join(work, 'ts/i18n/authorization'), { recursive: true })
    const run = (...args) => spawnSync(process.execPath, [join(work, 'scripts/notice-page.mjs'), ...args], { encoding: 'utf8' })
    assert.equal(run('--check').status, 1, 'missing files fail the check')
    assert.equal(run().status, 0)
    for (const name of generated) assert.equal(readFileSync(join(work, name), 'utf8'), readFileSync(join(root, name), 'utf8'), name)
    assert.equal(run('--check').status, 0)
    // A style changed on one side only, or a catalog text changed without
    // regenerating, fails.
    writeFileSync(join(work, generated[1]), readFileSync(join(work, generated[1]), 'utf8').replace('#057feb', '#ff0000'))
    assert.equal(run('--check').status, 1)
    run()
    const catalog = join(work, 'ts/i18n/authorization/en.json')
    const messages = JSON.parse(readFileSync(catalog, 'utf8'))
    messages['authorization.admin_required.title'] = 'Changed'
    writeFileSync(catalog, JSON.stringify(messages))
    assert.equal(run('--check').status, 1)
    // A script or an inline event handler never enters the page.
    writeFileSync(join(work, source), readFileSync(join(root, source), 'utf8').replace('<button type="button"', '<button type="button" onclick="x()"'))
    assert.notEqual(run().status, 0)
  } finally {
    rmSync(work, { recursive: true, force: true })
  }
})
