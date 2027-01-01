import { test } from 'node:test'
import assert from 'node:assert/strict'
import { closeSync, constants, existsSync, mkdirSync, mkdtempSync, openSync, readFileSync, rmSync, statSync, symlinkSync, writeFileSync } from 'node:fs'
import { execFileSync } from 'node:child_process'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { Writable } from 'node:stream'
import { spawn } from 'node:child_process'
import { serverlog } from '../src/index.js'

// Shared with the Go and Python tests.
const vectors = JSON.parse(readFileSync(new URL('../../../serverlog/testdata/vectors.json', import.meta.url), 'utf8'))
const BASE = Date.parse('2027-01-01T09:30:00.000Z')

function collect() {
  const lines: string[] = []
  let part = ''
  const stream = new Writable({
    write(chunk, _enc, cb) {
      part += String(chunk)
      const all = part.split('\n')
      part = all.pop()!
      lines.push(...all)
      cb()
    },
  })
  return { lines, stream }
}

test('values, keys, causes, numbers and lines follow the shared vectors', () => {
  for (const [s, want] of vectors.tokens) assert.equal(serverlog.isToken(s), want, s)
  for (const [s, want] of vectors.keys) assert.equal(serverlog.validKey(s), want, s)
  for (const [s, want] of vectors.causes) assert.equal(serverlog.validCause(s), want, s)
  for (const [s, want] of vectors.refs) assert.equal(serverlog.parseRef(s) !== undefined, want, s)
  for (const c of vectors.lines) assert.equal(serverlog.formatLine(Date.parse(c.time), c.level, c.event, c.pairs), c.want)
  for (let i = 0; i < 20; i++) assert.ok(serverlog.parseRef(serverlog.newRef()))
})

test('folding follows the shared vectors', async () => {
  try {
    for (const c of vectors.folding) {
      const { lines, stream } = collect()
      serverlog.setOutput(stream)
      serverlog.reset()
      for (const s of c.steps) {
        serverlog.setClock(() => BASE + s.at)
        const got = serverlog.withRef(s.ref, () => {
          switch (s.call) {
            case 'job_failed': return serverlog.jobFailed(s.op, serverlog.cause(new Error('x'), s.cause))
            case 'slow_action': return serverlog.slowAction(s.op, s.ms, Object.fromEntries(s.pairs))
            case 'failed': return serverlog.failed(s.op, s.code, s.cause)
            case 'job_recovered': return serverlog.jobRecovered(s.op, s.down_ms, s.failures)
            case 'job_finished': return serverlog.jobFinished(s.op, s.ms, Object.fromEntries(s.pairs))
            case 'started': return serverlog.started(s.version)
            case 'stopped': return void serverlog.stopped(s.reason)
            case 'flush': return serverlog.flush()
          }
          throw new Error('unknown call ' + s.call)
        })
        if (s.want_ref) assert.equal(got, s.want_ref, `${c.name} at ${s.at}`)
      }
      serverlog.flush()
      await new Promise((r) => setImmediate(r))
      assert.deepEqual(lines, c.want, c.name)
    }
  } finally {
    serverlog.setClock()
    serverlog.setOutput()
    serverlog.reset()
  }
})

test('detail state follows the shared vectors', () => {
  const v = vectors.detail_state
  serverlog.setClock(() => Date.parse(v.now))
  try {
    for (const c of v.cases) {
      const d = serverlog.declare(v.declared.map((id: string) => ({ id, label: { en: id } })))
      d.byteLimit = v.byte_limit
      d.setBoot(v.boot)
      d.apply(serverlog.parseState(c.file ?? undefined))
      const on = v.declared.filter((id: string) => d.category(id).on).sort()
      assert.deepEqual(on, c.want, c.name)
    }
  } finally {
    serverlog.setClock()
  }
})

test('a cause class comes from the type, never the text', () => {
  const enospc = Object.assign(new Error('disk /volume1/secret full'), { code: 'ENOSPC', errno: -28 })
  assert.equal(serverlog.causeOf(enospc), 'enospc')
  assert.equal(serverlog.causeOf(new DOMException('x', 'AbortError')), 'canceled')
  assert.equal(serverlog.causeOf(new TypeError('fetch failed', { cause: Object.assign(new Error('x'), { code: 'UND_ERR_CONNECT_TIMEOUT' }) })), 'net_timeout')
  assert.equal(serverlog.causeOf(new Error('x', { cause: serverlog.cause(new Error('y'), 'stt.upstream') })), 'stt.upstream')
  assert.equal(serverlog.causeOf(serverlog.cause(new Error('x'), 'Bad Cause')), 'app')
  assert.equal(serverlog.causeOf(new Error('password=hunter2')), 'error')
  assert.equal(serverlog.causeOf(undefined), '')
})

test('a stalled output never blocks: detail goes first, errors stay, drops are counted', () => {
  let written = 0
  const stalled = new Writable({ highWaterMark: 16 << 10, write(_c, _e, _cb) { written++ /* never calls back */ } })
  serverlog.setOutput(stalled)
  try {
    const d = serverlog.declare([{ id: 'ai' }])
    d.apply({ on: ['ai'], until: 0, boot: '', gen: 'AAAA-AAAA', used: 0 })
    d.byteLimit = 1 << 30
    const ai = d.category('ai')
    const start = performance.now()
    for (let i = 0; i < 20000; i++) ai.line('reply', { ms: i, tokens: i })
    const afterDetail = serverlog.droppedLines()
    assert.ok(afterDetail > 0, 'detail lines were dropped')
    assert.ok(stalled.writableLength <= 256 << 10, 'detail stays within the smaller bound')
    const before = stalled.writableLength
    for (let i = 0; i < 100; i++) serverlog.jobFailed('job' + i, new Error('x'))
    assert.ok(stalled.writableLength > before, 'errors are still taken when detail is dropped')
    assert.equal(serverlog.droppedLines(), afterDetail)
    for (let i = 0; i < 20000; i++) serverlog.jobFailed('many' + i, new Error('x'))
    assert.ok(stalled.writableLength <= 1 << 20, 'errors stay within the larger bound')
    assert.ok(performance.now() - start < 10000, 'no call waited for the output')
    assert.equal(written, 1)
  } finally {
    serverlog.setOutput()
    serverlog.reset()
  }
})

test('the categories follow the state file', async () => {
  const dir = mkdtempSync(join(tmpdir(), 'serverlog-'))
  const d = serverlog.declare([{ id: 'db' }, { id: 'calls', label: { en: 'Calls' } }])
  const until = new Date(Date.now() + 60_000).toISOString().replace(/\.\d+Z$/, 'Z')
  try {
    await d.open(dir)
    assert.equal(d.category('db').on, false)
    writeFileSync(join(dir, 'detail.json'), JSON.stringify({ v: 1, on: ['calls'], until, gen: 'AAAA-AAAA' }))
    await d.check()
    assert.deepEqual([d.category('db').on, d.category('calls').on], [false, true])
    writeFileSync(join(dir, 'detail.json'), JSON.stringify({ v: 1, on: [] }) + '  ')
    await d.check()
    assert.equal(d.category('calls').on, false)
  } finally {
    d.close()
  }
})

function child(mode: string, readAfterMs = 0, args: string[] = [], env: NodeJS.ProcessEnv = process.env): Promise<{ code: number | null, lines: string[] }> {
  const script = new URL('./fixtures/serverlog-child.js', import.meta.url)
  const p = spawn(process.execPath, [script.pathname, mode, ...args], { stdio: ['ignore', 'ignore', 'pipe'], env })
  let text = ''
  p.stderr!.pause()
  setTimeout(() => { p.stderr!.on('data', (b) => { text += String(b) }); p.stderr!.resume() }, readAfterMs)
  return new Promise((resolve) => p.on('close', (code) => resolve({ code, lines: text.split('\n').filter(Boolean) })))
}

test('lines written just before process.exit reach the output, with the open folds', async () => {
  const { code, lines } = await child('exit')
  assert.equal(code, 1)
  assert.equal(lines.filter((l) => / ERROR job op=boom ref=\S+ cause=error$/.test(l)).length, 1, lines.join('\n'))
  assert.equal(lines.filter((l) => / ERROR job op=boom ref=\S+ cause=error n=1$/.test(l)).length, 1, lines.join('\n'))
  assert.ok(!lines.some((l) => l.includes('secret')))
})

test('a full non-blocking pipe is retried, not lost', async () => {
  const { code, lines } = await child('eagain', 500)
  assert.equal(code, 0)
  assert.equal(lines.filter((l) => / ERROR job op=j\d+ /.test(l)).length, 2000)
  assert.ok(lines.at(-1)!.endsWith('INFO service event=stop reason=done'))
})

test('failed without a duration writes no ms; started and stopped name the program', async () => {
  const { lines, stream } = collect()
  serverlog.setOutput(stream)
  try {
    serverlog.failed('call.start', 'internal', 'db.locked')
    serverlog.failed('call.start', 'internal', 'db.locked')
    serverlog.started('1.4.0', { program: 'worker' })
    await serverlog.stopped('signal')
    serverlog.started('1.4.0')
    await serverlog.stopped('signal', { program: 'agent' })
  } finally {
    serverlog.setOutput()
    serverlog.reset()
  }
  assert.ok(!lines.some((l) => l.includes(' ms=')), lines.join('\n'))
  assert.ok(lines[1]!.endsWith(' INFO service event=start prog=worker version=1.4.0'), lines.join('\n'))
  assert.ok(lines[2]!.endsWith(' n=1'), lines.join('\n'))
  assert.ok(lines[3]!.endsWith(' INFO service event=stop prog=worker reason=signal'), lines.join('\n'))
  assert.ok(lines[4]!.endsWith(' INFO service event=start version=1.4.0'), lines.join('\n'))
  assert.ok(lines[5]!.endsWith(' INFO service event=stop prog=agent reason=signal'), lines.join('\n'))
})

test('flush(ms) writes the open folds and waits for them', async () => {
  const { lines, stream } = collect()
  serverlog.setOutput(stream)
  try {
    serverlog.jobFailed('f', new Error('x'))
    serverlog.jobFailed('f', new Error('x'))
    await serverlog.flush(1000)
  } finally {
    serverlog.setOutput()
    serverlog.reset()
  }
  assert.equal(lines.length, 2, lines.join('\n'))
  assert.ok(lines[1]!.endsWith(' n=1'))
})

test('lines also go to the kept server.log: private, never through a link, one old file', async () => {
  const dir = join(mkdtempSync(join(tmpdir(), 'serverlog-keep-')), 'serverlog')
  mkdirSync(dir, { mode: 0o700 })
  const { lines, stream } = collect()
  serverlog.setOutput(stream)
  serverlog.setKeep(dir)
  try {
    serverlog.jobFailed('kept', new Error('x'))
    await serverlog.flush(2000)
    const path = join(dir, 'server.log')
    assert.deepEqual(readFileSync(path, 'utf8').split('\n').filter(Boolean), lines)
    assert.equal(statSync(path).mode & 0o777, 0o600)
    rmSync(path)
    const elsewhere = join(dir, '..', 'elsewhere')
    writeFileSync(elsewhere, '')
    symlinkSync(elsewhere, path)
    serverlog.jobFailed('linked', new Error('x'))
    await serverlog.flush(2000)
    assert.equal(readFileSync(elsewhere, 'utf8'), '')
    rmSync(path)
    writeFileSync(path, 'x'.repeat(serverlog.MAX_LOG_FILE - 10) + '\n')
    serverlog.jobFailed('after', new Error('x'))
    await serverlog.flush(2000)
    assert.match(readFileSync(path, 'utf8'), /^\S+ ERROR job op=after ref=\S+ cause=error\n$/)
    assert.equal(statSync(path + '.1').size, serverlog.MAX_LOG_FILE - 9)
  } finally {
    serverlog.setKeep()
    serverlog.setOutput()
    serverlog.reset()
    rmSync(join(dir, '..'), { recursive: true, force: true })
  }
})

test('several processes append whole lines to the kept server.log, and process.exit keeps the folds', async () => {
  const dir = join(mkdtempSync(join(tmpdir(), 'serverlog-keep-')), 'serverlog')
  mkdirSync(dir, { mode: 0o700 })
  const env = { ...process.env, SYNOPKGLAND_SERVERLOG_KEEP: dir }
  try {
    const runs = await Promise.all([0, 1, 2, 3].map((n) => child('keep', 0, ['5000', String(n)], env)))
    for (const r of runs) assert.equal(r.code, 0)
    const kept = ['server.log.1', 'server.log'].flatMap((f) => existsSync(join(dir, f)) ? readFileSync(join(dir, f), 'utf8').split('\n').filter(Boolean) : [])
    assert.ok(statSync(join(dir, 'server.log.1')).size > serverlog.MAX_LOG_FILE / 2)
    assert.ok(statSync(join(dir, 'server.log')).size <= serverlog.MAX_LOG_FILE + 4 * 1024)
    for (const l of kept) assert.match(l, /^\S+Z (ERROR job op=p\d\.\d+ ref=\S+ cause=error|INFO service event=stop reason=done)$/)
    rmSync(dir, { recursive: true })
    mkdirSync(dir, { mode: 0o700 })
    const { code } = await child('keep-exit', 0, [], env)
    assert.equal(code, 1)
    const text = readFileSync(join(dir, 'server.log'), 'utf8')
    assert.match(text, / ERROR job op=boom ref=\S+ cause=error\n/)
    assert.match(text, / ERROR job op=boom ref=\S+ cause=error n=1\n/)
  } finally {
    rmSync(join(dir, '..'), { recursive: true, force: true })
  }
})

// A kept server.log that never answers: a FIFO without a reader, opened blocking.
function deadDisk(): { dir: string, release: () => void } {
  const dir = join(mkdtempSync(join(tmpdir(), 'serverlog-dead-')), 'serverlog')
  mkdirSync(dir, { mode: 0o700 })
  execFileSync('mkfifo', ['-m', '600', join(dir, 'server.log')])
  return {
    dir,
    release: () => {
      // Lets a helper still blocked in open go on, then removes the FIFO.
      const fd = openSync(join(dir, 'server.log'), constants.O_RDONLY | constants.O_NONBLOCK)
      setTimeout(() => { closeSync(fd); rmSync(join(dir, '..'), { recursive: true, force: true }) }, 200).unref()
    },
  }
}

test('a kept file that never answers holds up neither stderr, flush, stopped nor the detail switch', async () => {
  const { dir, release } = deadDisk()
  const { lines, stream } = collect()
  serverlog.setOutput(stream)
  serverlog.setKeepBlocking(true)
  serverlog.setKeep(dir)
  const d = serverlog.declare([{ id: 'calls', label: { en: 'Calls' } }])
  try {
    serverlog.jobFailed('first', new Error('x'))
    let start = Date.now()
    await serverlog.flush(300)
    assert.ok(Date.now() - start < 1000, 'flush waits at most its limit')
    assert.ok(lines.some((l) => / ERROR job op=first /.test(l)), lines.join('\n'))
    start = Date.now()
    for (let i = 0; i < 30000; i++) serverlog.jobFailed('many' + i, new Error('x'))
    assert.ok(Date.now() - start < 5000, 'no call waited for the file')
    assert.ok(serverlog.keepDroppedLines() > 0, 'a full file queue drops the file copy')
    assert.equal(serverlog.droppedLines(), 0, 'and only the file copy')
    assert.ok(lines.some((l) => / op=many29999 /.test(l)))
    const until = new Date(Date.now() + 60_000).toISOString().replace(/\.\d+Z$/, 'Z')
    await d.open(dir)
    writeFileSync(join(dir, 'detail.json'), JSON.stringify({ v: 1, on: ['calls'], until, gen: 'AAAA-AAAA' }))
    await d.check()
    assert.equal(d.category('calls').on, true, 'the detail switch goes on')
    start = Date.now()
    await serverlog.stopped('signal')
    assert.ok(Date.now() - start < 2500, 'stopped waits at most 2 s')
    assert.ok(lines.at(-1)!.endsWith('INFO service event=stop reason=signal'), lines.at(-1))
  } finally {
    d.close()
    release()
    serverlog.setKeepBlocking(false)
    serverlog.setKeep()
    serverlog.setOutput()
    serverlog.reset()
  }
})

test('a process whose kept file never answers still writes stderr and stops within 2 s', async () => {
  const { dir, release } = deadDisk()
  const script = new URL('./fixtures/serverlog-child.js', import.meta.url)
  const p = spawn(process.execPath, [script.pathname, 'keep-dead'], { stdio: ['ignore', 'ignore', 'pipe'], env: { ...process.env, SYNOPKGLAND_SERVERLOG_KEEP: dir } })
  let text = ''
  let released = 0
  p.stderr!.on('data', (b) => {
    text += String(b)
    if (!released && text.includes('stopped-ms=')) {
      // The exit waits for the thread pool (docs/server-log.md): let the open go on.
      released = Date.now()
      release()
    }
  })
  const code = await new Promise<number | null>((resolve) => p.on('close', resolve))
  const lines = text.split('\n').filter(Boolean)
  assert.equal(code, 0, text)
  const ms = Number(/stopped-ms=(\d+)/.exec(text)?.[1])
  assert.ok(ms < 2500, `stopped took ${ms} ms`)
  assert.ok(Date.now() - released < 3000, 'the exit ends once the file answers')
  assert.equal(lines.filter((l) => / ERROR job op=dead ref=\S+ cause=error$/.test(l)).length, 1, text)
  assert.equal(lines.filter((l) => / ERROR job op=dead ref=\S+ cause=error n=1$/.test(l)).length, 1, text)
  assert.ok(lines.some((l) => l.endsWith('INFO service event=stop reason=done')), text)
})
