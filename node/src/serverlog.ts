// The App's server log, the same lines as the Go package serverlog
// (docs/server-log.md): quiet on success, one line for a failure or a slow
// action, detail categories an administrator switches on for 30 minutes,
// and an error number the screen shows.
//
// A call formats its line in memory and hands it to a bounded buffer; it
// never waits for the output and never blocks the event loop. In a container
// App's service the lines also go to the package's server.log
// (SYNOPKGLAND_SERVERLOG_KEEP). An error's
// text never reaches a line: only a cause class.
import { AsyncLocalStorage } from 'node:async_hooks'
import { randomBytes } from 'node:crypto'
import { spawn, type ChildProcess } from 'node:child_process'
import fs, { promises as fsp, readFileSync } from 'node:fs'
import { isAbsolute, join } from 'node:path'
import type { Writable } from 'node:stream'

/** A line is at most this many bytes, newline included; a longer one ends in " cut=1". */
export const MAX_LINE = 1024
/** Identical failures within this window fold into the first line. */
export const FOLD_WINDOW_MS = 60_000
/** At most this many faults fold at a time. */
export const FOLD_KEYS = 128
/** A folded line lists at most this many other numbers in refs=. */
export const MAX_FOLD_REFS = 4
/** The header that carries a number between trusted processes. */
export const REF_HEADER = 'X-Spl-Log-Ref'
/** Categories stay on this long after an administrator switches them on. */
export const DETAIL_DURATION_MS = 30 * 60_000
/** The bytes one switch-on may write. */
export const DEFAULT_DETAIL_BYTES = 8 << 20
/** At most this many categories. */
export const MAX_CATEGORIES = 16

/** Standard detail category ids; the administrator panel labels them. */
export const DEBUG = 'debug'
export const PERFORMANCE = 'perf'
export const DATABASE = 'db'
export const OUTBOUND = 'outbound'
export const AI = 'ai'

/** Summary pairs: counts, durations, ids and codes only, never user content. */
export type Pairs = Readonly<Record<string, unknown>>

type Level = 'ERROR' | 'WARN' | 'INFO' | 'DETAIL'

let clock: () => number = Date.now

/** For tests: a fixed clock in milliseconds; undefined goes back to Date.now. */
export function setClock(fn?: () => number): void {
  clock = fn ?? Date.now
}

// ---- values ----

function safeChar(c: number): boolean {
  return (c >= 97 && c <= 122) || (c >= 65 && c <= 90) || (c >= 48 && c <= 57) ||
    c === 46 || c === 95 || c === 58 || c === 47 || c === 64 || c === 43 || c === 45 || c === 44
}

/** Whether s is written as it is: 1 to 64 characters from [A-Za-z0-9._:/@+,-]; anything else is written as "?". */
export function isToken(s: string): boolean {
  if (s.length === 0 || s.length > 64) return false
  for (let i = 0; i < s.length; i++) if (!safeChar(s.charCodeAt(i))) return false
  return true
}

export function validKey(k: string): boolean {
  return /^[a-z][a-z0-9_]{0,23}$/.test(k)
}

export function validCause(s: string): boolean {
  return /^[a-z0-9_.-]{1,40}$/.test(s)
}

function value(v: unknown): string {
  switch (typeof v) {
    case 'string': return isToken(v) ? v : '?'
    case 'number': return Number.isInteger(v) && Math.abs(v) < 1e21 ? String(v === 0 ? 0 : v) : '?'
    case 'bigint': return String(v)
    case 'boolean': return v ? 'true' : 'false'
  }
  if (v instanceof Error) return value(causeOf(v))
  return '?'
}

class Line {
  private buf: string
  private cut = false
  constructor(at: number, level: Level, event: string) {
    this.buf = new Date(at).toISOString() + ' ' + level + ' ' + value(event)
  }
  add(key: string, v: unknown): void {
    if (this.cut || !validKey(key)) return
    const start = this.buf.length
    this.buf += ' ' + key + '=' + value(v)
    if (this.buf.length > MAX_LINE - 7) {
      this.buf = this.buf.slice(0, start) + ' cut=1'
      this.cut = true
    }
  }
  pairs(p: Pairs | undefined): void {
    if (p) for (const k of Object.keys(p)) this.add(k, p[k])
  }
  text(): string { return this.buf + '\n' }
}

/** For tests and the shared vectors: one line as it is written, without its newline. */
export function formatLine(at: number, level: Level, event: string, pairs: ReadonlyArray<readonly [string, unknown]>): string {
  const l = new Line(at, level, event)
  for (const [k, v] of pairs) l.add(k, v)
  return l.text().slice(0, -1)
}

// ---- output ----
//
// Lines queue here and go to file descriptor 2 with one fs.write in flight
// (libuv's thread pool, never the event loop; process.stderr on a pipe is
// synchronous on Linux). The queue is ours, so a process 'exit' handler can
// write what is left, and a full non-blocking pipe (EAGAIN, when the App also
// uses process.stderr) is retried instead of losing every later line.

const SOFT_BOUND = 256 << 10
const HARD_BOUND = 1 << 20
const RETRY_MS = 20

let sink: Writable | undefined // tests: a stream instead of fd 2
let dropped = 0
let dropNote = false

const queue: string[] = []
let queued = 0 // characters in queue (lines are ASCII)
let head: Buffer | undefined // queue[0] as bytes while it is written
let headOff = 0
let inFlight = false
let retrying = false
let broken = false
let exitHook = false
let idle: Array<() => void> = []

// ---- the kept file: <dir>/server.log, as Go's serverlog.Persist writes it ----
//
// Only a helper process makes the file's system calls. A call that never
// returns (a disk that does not answer) would otherwise hold a thread of this
// process, and Node joins its thread pool and its workers at exit; the helper
// holds only the file's copy, and nothing here waits for it beyond a limit.
// The lines go to its stdin with non-blocking writes of our own (never the
// stream's), so exit knows what the helper has; it answers one byte on its
// stdout for each line it appended (or lost), appends whole lines only and
// ends when its stdin closes. It starts with the first line.

/** server.log moves to server.log.1 past this size (one old file). */
export const MAX_LOG_FILE = 1 << 20
/** The directory whose server.log also gets every line; the SDK's Compose plan sets it. */
export const KEEP_ENV = 'SYNOPKGLAND_SERVERLOG_KEEP'
const KEEP_BOUND = 1 << 20 // characters waiting for the helper; past it only the file's copy is dropped
const KEEP_CHUNK = 64 << 10
const KEEP_EXIT_MS = 1000 // an exiting process waits at most this for the helper
const KEEP_RETRY_MS = 50
const C = fs.constants
const OPEN_FLAGS = C.O_WRONLY | C.O_APPEND | C.O_CREAT | (C.O_NOFOLLOW ?? 0)
let keepOpenFlags = OPEN_FLAGS | (C.O_NONBLOCK ?? 0)

// The helper, CommonJS for `node -e`: argv dir, open flags, MAX_LOG_FILE.
// One write per line as Go does, so a helper that ends mid-batch never
// leaves half a line: private (0600), a regular file never opened through a
// link, moved to server.log.1 past MAX_LOG_FILE by whichever process finds it
// full. Any failure loses the lines there only.
const KEEP_HELPER = `'use strict'
const fs = require('fs')
const path = require('path').join(process.argv[1], 'server.log')
const flags = Number(process.argv[2]), max = Number(process.argv[3])
const pause = (ms) => Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms)
function append(lines, size) {
  for (let attempt = 0; attempt < 2; attempt++) {
    let fd
    try { fd = fs.openSync(path, flags, 0o600) } catch { return }
    try {
      const st = fs.fstatSync(fd)
      if (!st.isFile()) return
      if (attempt === 0 && st.size > 0 && st.size + size > max) {
        try {
          const now = fs.lstatSync(path)
          if (now.ino === st.ino && now.dev === st.dev) fs.renameSync(path, path + '.1')
        } catch {}
        continue
      }
      if ((st.mode & 0o777) !== 0o600) fs.fchmodSync(fd, 0o600)
      for (const line of lines) fs.writeSync(fd, Buffer.from(line, 'latin1'))
      return
    } catch { return } finally { try { fs.closeSync(fd) } catch {} }
  }
}
function ack(n) {
  const b = Buffer.alloc(n, 46)
  for (let off = 0; off < n;) {
    try { off += fs.writeSync(1, b, off) } catch (e) { if (e.code !== 'EAGAIN') return; pause(5) }
  }
}
const buf = Buffer.alloc(${KEEP_CHUNK})
let rest = ''
for (;;) {
  let n
  try { n = fs.readSync(0, buf, 0, buf.length, null) } catch (e) { if (e.code === 'EAGAIN' || e.code === 'EINTR') { pause(5); continue } break }
  if (n === 0) break
  const s = rest + buf.toString('latin1', 0, n)
  const end = s.lastIndexOf('\\n') + 1
  rest = s.slice(end)
  if (end === 0) continue
  const lines = s.slice(0, end).split(/(?<=\\n)/)
  append(lines, end)
  ack(lines.length)
}
`

function envKeep(): string {
  const d = process.env[KEEP_ENV] ?? ''
  return isAbsolute(d) ? d : ''
}

interface Helper {
  proc: ChildProcess
  dir: string
  in: number // its stdin, non-blocking
  out: number // its stdout, non-blocking
  sent: number // whole lines in its stdin
  acked: number // lines it appended or lost
}

let keepDir = envKeep()
const keepQueue: string[] = [] // whole lines not yet in the helper's stdin
let keepQueued = 0
let keepDropped = 0 // lines whose file copy was dropped, noted once in the file
let keepHead: Buffer | undefined // keepQueue[0 .. keepHeadLines) while it goes to the helper
let keepHeadLines = 0
let keepHeadOff = 0
let keepRetry: ReturnType<typeof setTimeout> | undefined
let keepFailures = 0 // helpers that ended without answering
let helper: Helper | undefined

/** For tests: also append to <dir>/server.log; undefined goes back to SYNOPKGLAND_SERVERLOG_KEEP. */
export function setKeep(dir?: string): void {
  keepDir = dir ?? envKeep()
  keepFailures = 0
  if (helper && helper.dir !== keepDir) helperGone(helper, true)
}

/** For tests: open server.log without O_NONBLOCK, so a FIFO there blocks like a disk that does not answer. */
export function setKeepBlocking(on: boolean): void {
  keepOpenFlags = OPEN_FLAGS | (on ? 0 : (C.O_NONBLOCK ?? 0))
}

/** For tests: lines whose kept-file copy was dropped since the last note. */
export function keepDroppedLines(): number { return keepDropped }

function keepPut(text: string): void {
  if (keepQueued + text.length > KEEP_BOUND) {
    keepDropped++ // stderr still has it
    return
  }
  keepQueue.push(text)
  keepQueued += text.length
  keepPump()
}

function startHelper(): Helper | undefined {
  if (keepFailures >= 3) return undefined
  let proc: ChildProcess
  try {
    proc = spawn(process.execPath, ['-e', KEEP_HELPER, keepDir, String(keepOpenFlags), String(MAX_LOG_FILE)],
      { stdio: ['pipe', 'pipe', 'ignore'], detached: true, env: {}, windowsHide: true })
  } catch {
    keepFailures = 3
    return undefined
  }
  const stdin = proc.stdin as (Writable & { _handle?: { fd?: number }, unref?: () => void }) | null
  const stdout = proc.stdout as (NodeJS.ReadableStream & { _handle?: { fd?: number }, unref?: () => void }) | null
  const inFd = stdin?._handle?.fd
  const outFd = stdout?._handle?.fd
  if (!stdin || !stdout || typeof inFd !== 'number' || inFd < 0 || typeof outFd !== 'number' || outFd < 0) {
    proc.kill()
    keepFailures = 3
    return undefined
  }
  const h: Helper = { proc, dir: keepDir, in: inFd, out: outFd, sent: 0, acked: 0 }
  stdin.on('error', () => undefined)
  stdout.on('data', (b: Buffer) => {
    h.acked += b.length
    if (helper === h) keepFailures = 0
    keepPump()
  })
  proc.on('error', () => helperGone(h, false))
  proc.on('exit', () => helperGone(h, false))
  // Neither the helper nor its pipes keep this process alive.
  proc.unref()
  stdin.unref?.()
  stdout.unref?.()
  return h
}

// The helper ended (or the directory changed): what it had not answered is
// lost there; a line half in its stdin goes whole to the next one.
function helperGone(h: Helper, close: boolean): void {
  if (helper === h) {
    helper = undefined
    if (h.acked === 0 && !close) keepFailures++
    keepHeadOff = 0
  }
  h.acked = h.sent
  if (close) h.proc.stdin?.destroy()
  if (keepRetry) { clearTimeout(keepRetry); keepRetry = undefined }
  keepPump()
}

// Hands whole lines to the helper without waiting: 'again' when its stdin is
// full, 'done' when everything is in, 'lost' when no helper can start.
function keepWrite(): 'done' | 'again' | 'lost' {
  for (;;) {
    if (!keepHead) {
      if (keepQueue.length === 0) {
        if (keepDropped === 0) return 'done'
        const l = new Line(clock(), 'WARN', 'log')
        l.add('event', 'dropped')
        l.add('n', keepDropped)
        keepDropped = 0
        keepQueue.push(l.text())
        keepQueued += keepQueue[0]!.length
      }
      let n = 0
      let size = 0
      while (n < keepQueue.length && (n === 0 || size + keepQueue[n]!.length <= KEEP_CHUNK)) size += keepQueue[n++]!.length
      keepHead = Buffer.from(keepQueue.slice(0, n).join(''), 'latin1')
      keepHeadLines = n
      keepHeadOff = 0
    }
    helper ??= startHelper()
    const h = helper
    if (!h) {
      keepDropped = 0
      keepQueue.length = 0
      keepQueued = 0
      keepHead = undefined
      return 'lost'
    }
    try {
      keepHeadOff += fs.writeSync(h.in, keepHead, keepHeadOff)
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code === 'EAGAIN') return 'again'
      if (helper === h) {
        helper = undefined
        if (h.acked === 0) keepFailures++
        keepHeadOff = 0
      }
      h.acked = h.sent
      continue
    }
    if (keepHeadOff >= keepHead.length) {
      for (let i = 0; i < keepHeadLines; i++) keepQueued -= keepQueue.shift()!.length
      h.sent += keepHeadLines
      keepHead = undefined
    }
  }
}

function keepPump(): void {
  if (keepRetry === undefined && keepDir !== '' && keepWrite() === 'again') {
    keepRetry = setTimeout(() => { keepRetry = undefined; keepPump() }, KEEP_RETRY_MS)
    keepRetry.unref?.()
  }
  settle()
}

function keepBusy(): boolean {
  return keepHead !== undefined || keepQueue.length > 0 || (helper !== undefined && helper.acked < helper.sent)
}

// At exit: hand the rest to the helper and wait for its answers, all within
// KEEP_EXIT_MS. The helper goes on after this process ends.
function keepAtExit(phase: 'hand' | 'wait', end: number): void {
  if (keepDir === '') return
  if (keepRetry) { clearTimeout(keepRetry); keepRetry = undefined }
  if (phase === 'hand') {
    while (keepWrite() === 'again' && Date.now() < end) sleepSync(5)
    return
  }
  const h = helper
  if (!h) return
  const buf = Buffer.alloc(4096)
  while (h.acked < h.sent && Date.now() < end) {
    try {
      const n = fs.readSync(h.out, buf, 0, buf.length, null)
      if (n === 0) return
      h.acked += n
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code !== 'EAGAIN') return
      sleepSync(5)
    }
  }
}

function settle(): void {
  if (queue.length > 0 || inFlight || retrying || keepBusy()) return
  const waiting = idle
  idle = []
  for (const f of waiting) f()
}

/** Sends lines to stream instead of stderr; undefined goes back to stderr. For tests. */
export function setOutput(stream?: Writable): void {
  sink = stream
  dropped = 0
  dropNote = false
}

/** Lines dropped because the output was full, since the last note. */
export function droppedLines(): number { return dropped }

function dropLine(): string {
  const l = new Line(clock(), 'WARN', 'log')
  l.add('event', 'dropped')
  l.add('n', dropped)
  dropped = 0
  return l.text()
}

function write(text: string, level: Level): void {
  const bound = level === 'ERROR' || level === 'WARN' ? HARD_BOUND : SOFT_BOUND
  if (keepDir !== '') keepPut(text)
  if (sink) {
    const s = sink
    if (s.writableLength + text.length > bound || s.destroyed) {
      dropped++
      if (!dropNote && !s.destroyed) {
        dropNote = true
        s.once('drain', () => { dropNote = false; s.write(dropLine()) })
      }
      return
    }
    s.write(text)
    return
  }
  if (broken) return
  if (queued + text.length > bound) {
    dropped++
    return
  }
  if (!exitHook) {
    exitHook = true
    process.on('exit', atExit)
  }
  queue.push(text)
  queued += text.length
  pump()
}

function shift(): void {
  queued -= queue.shift()!.length
  head = undefined
  headOff = 0
}

function pump(): void {
  if (inFlight || retrying || broken) return
  if (queue.length === 0) {
    if (dropped > 0) {
      const t = dropLine()
      queue.push(t)
      queued += t.length
    } else {
      settle()
      return
    }
  }
  head ??= Buffer.from(queue[0]!, 'latin1')
  inFlight = true
  fs.write(2, head, headOff, head.length - headOff, null, (err, n) => {
    inFlight = false
    if (err) {
      const code = (err as NodeJS.ErrnoException).code
      if (code === 'EAGAIN') {
        retrying = true
        setTimeout(() => { retrying = false; pump() }, RETRY_MS).unref()
        return
      }
      if (code === 'EPIPE' || code === 'EBADF') {
        broken = true
        queue.length = 0
        queued = 0
        head = undefined
        settle()
        return
      }
      shift() // another error loses this line only
    } else {
      headOff += n
      if (headOff >= head!.length) shift()
    }
    pump()
  })
}

function sleepSync(ms: number): void {
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms)
}

// At exit (process.exit, a crash, the end of the loop): close the open folds
// and write what is still queued, synchronously, with a few bounded EAGAIN
// retries. A line whose write is in flight is left to the thread pool.
function atExit(): void {
  if (sink) return
  for (const e of folds.values()) close(e)
  for (const t of pending) {
    if (keepDir !== '') { keepQueue.push(t); keepQueued += t.length }
    queue.push(t)
    queued += t.length
  }
  pending = []
  // The kept file's lines go to its helper first (non-blocking), its
  // answers are awaited last: at most KEEP_EXIT_MS in all.
  const keepEnd = Date.now() + KEEP_EXIT_MS
  keepAtExit('hand', keepEnd)
  writeRestSync()
  keepAtExit('wait', keepEnd)
}

function writeRestSync(): void {
  if (broken) return
  if (dropped > 0) queue.push(dropLine())
  let i = inFlight ? 1 : 0
  let off = inFlight ? 0 : headOff
  let retries = 0
  while (i < queue.length) {
    const buf = i === 0 && head ? head : Buffer.from(queue[i]!, 'latin1')
    try {
      off += fs.writeSync(2, buf, off, buf.length - off)
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code === 'EAGAIN' && retries < 5) {
        retries++
        sleepSync(RETRY_MS)
        continue
      }
      return
    }
    if (off >= buf.length) { i++; off = 0 }
  }
}

// ---- folding ----

interface Fold {
  key: string
  level: Level
  event: string
  op: string
  code: string
  cause: string
  ref: string
  first: number
  n: number
  refs: string[]
  more: number
  dur: number
  timer?: ReturnType<typeof setTimeout>
}

const folds = new Map<string, Fold>()
let pending: string[] = []

function foldKey(level: Level, event: string, op: string, code: string, cause: string): string {
  return [level, event, op, code, cause].join('\u0000')
}

function hit(key: string, ref: string, now: number, dur: number): string | undefined {
  const e = folds.get(key)
  if (!e || now - e.first >= FOLD_WINDOW_MS) return undefined
  e.n++
  e.dur = Math.max(e.dur, dur)
  if (!e.timer) {
    // A quiet App writes nothing after this; the window's end writes the summary.
    e.timer = setTimeout(() => expire(e), FOLD_WINDOW_MS - (now - e.first))
    e.timer.unref?.()
  }
  if (ref !== '' && ref !== e.ref && !e.refs.includes(ref)) {
    if (e.refs.length < MAX_FOLD_REFS) e.refs.push(ref)
    else e.more++
  }
  return e.ref
}

function active(key: string, now: number): string | undefined {
  const e = folds.get(key)
  return e && now - e.first < FOLD_WINDOW_MS ? e.ref : undefined
}

function open(level: Level, event: string, op: string, code: string, cause: string, ref: string, now: number, dur: number): void {
  const key = foldKey(level, event, op, code, cause)
  const old = folds.get(key)
  if (old) close(old)
  if (folds.size >= FOLD_KEYS) {
    let oldest: Fold | undefined
    for (const e of folds.values()) if (!oldest || e.first < oldest.first) oldest = e
    if (oldest) close(oldest)
  }
  folds.set(key, { key, level, event, op, code, cause, ref, first: now, n: 0, refs: [], more: 0, dur })
}

function close(e: Fold): void {
  if (e.timer) clearTimeout(e.timer)
  folds.delete(e.key)
  if (e.n > 0) pending.push(summary(e))
}

function summary(e: Fold): string {
  const l = new Line(clock(), e.level, e.event)
  l.add('op', e.op)
  if (e.code !== '') l.add('code', e.code)
  l.add('ref', e.ref)
  if (e.cause !== '') l.add('cause', e.cause)
  if (e.dur > 0) l.add('ms', e.dur)
  l.add('n', e.n)
  if (e.refs.length > 0) l.add('refs', e.refs.join(','))
  if (e.more > 0) l.add('more', e.more)
  return l.text()
}

function writePending(): void {
  const lines = pending
  pending = []
  for (const text of lines) write(text, text.includes(' ERROR ') ? 'ERROR' : 'WARN')
}

function expire(e: Fold): void {
  if (folds.get(e.key) !== e) return
  close(e)
  writePending()
}

function emit(l: Line, level: Level): number {
  const now = clock()
  for (const e of folds.values()) if (now - e.first >= FOLD_WINDOW_MS) close(e)
  writePending()
  const text = l.text()
  write(text, level)
  return text.length
}

/**
 * Writes the folded lines that are still open. With ms it also resolves once
 * the queued lines are written, at most ms later (as drained(ms)): a process
 * that ends without its 'exit' event (a worker killed by its parent) awaits
 * it first. stopped() calls it.
 */
export function flush(): void
export function flush(ms: number): Promise<void>
export function flush(ms?: number): Promise<void> | void {
  for (const e of folds.values()) close(e)
  writePending()
  if (ms !== undefined) return drained(ms)
}

// ---- numbers ----

const REF_ALPHABET = '0123456789ABCDEFGHJKMNPQRSTVWXYZ'
const REF_PATTERN = /^[0-9A-HJKMNP-TV-Z]{4}-[0-9A-HJKMNP-TV-Z]{4}$/

/** A fresh error number: two groups of four from Crockford's base 32, 40 random bits. */
export function newRef(): string {
  const b = randomBytes(8)
  let s = ''
  for (let i = 0; i < 8; i++) {
    if (i === 4) s += '-'
    s += REF_ALPHABET[b[i]! & 31]
  }
  return s
}

/** The number when s has exactly the format newRef makes, else undefined. Only for a trusted caller's value, never a browser's. */
export function parseRef(s: unknown): string | undefined {
  return typeof s === 'string' && REF_PATTERN.test(s) ? s : undefined
}

const refs = new AsyncLocalStorage<string>()

/** Runs fn with ref as the number of every line it writes (also after awaits). An invalid ref is ignored. */
export function withRef<T>(ref: string | undefined, fn: () => T): T {
  const r = parseRef(ref)
  return r ? refs.run(r, fn) : fn()
}

/**
 * The number of the surrounding withRef, else ''. Inside a handler of the App
 * class it is the request's number, which the browser gets with an error.
 */
export function refOf(): string {
  return refs.getStore() ?? ''
}

const logged = new Set<string>()

function noteLogged(ref: string): void {
  if (logged.size >= 64) logged.clear()
  logged.add(ref)
}

/**
 * Whether failed() wrote (or folded) a line with ref, the number of its
 * surrounding withRef, in this process. The App class asks it so the runtime
 * writes no second line for the call.
 */
export function loggedFailure(ref: string): boolean {
  return logged.has(ref)
}

// ---- causes ----

const CAUSE = Symbol.for('synopkgland.serverlog.cause')

/**
 * Attaches a safe cause to err for its failure line: 1 to 40 characters from
 * [a-z0-9_.-] naming a class, never a value ("db.locked", "stt.upstream").
 * An invalid cause becomes "app". Returns err.
 */
export function cause<T>(err: T, c: string): T {
  if (err === null || err === undefined) return err
  const name = validCause(c) ? c : 'app'
  if (typeof err === 'object' || typeof err === 'function') {
    Object.defineProperty(err, CAUSE, { value: name, configurable: true, enumerable: false })
    return err
  }
  const e = new Error('error')
  Object.defineProperty(e, CAUSE, { value: name, configurable: true, enumerable: false })
  return e as T
}

const ERRNO = new Set(['ENOSPC', 'EACCES', 'EPERM', 'ENOENT', 'EIO', 'EROFS', 'EEXIST', 'ENOTDIR', 'EISDIR', 'EMFILE', 'ENFILE', 'EPIPE', 'ECONNREFUSED', 'ECONNRESET', 'ETIMEDOUT', 'EAGAIN'])

function chain(err: unknown): object[] {
  const out: object[] = []
  let e = err
  while (e !== null && typeof e === 'object' && out.length < 8 && !out.includes(e)) {
    out.push(e)
    e = (e as { cause?: unknown }).cause
  }
  return out
}

function classify(e: object): string | undefined {
  const name = (e as { name?: unknown }).name
  const code = (e as { code?: unknown }).code
  if (name === 'AbortError') return 'canceled'
  if (name === 'TimeoutError') return 'deadline'
  if (typeof code === 'string') {
    if (ERRNO.has(code)) return code.toLowerCase()
    if (code === 'ENOTFOUND' || code === 'EAI_AGAIN' || code === 'EHOSTUNREACH' || code === 'ENETUNREACH') return 'net'
    if (/^UND_ERR_.*TIMEOUT$/.test(code)) return 'net_timeout'
    if (code.startsWith('UND_ERR_')) return 'net'
    if (code === 'ERR_STREAM_PREMATURE_CLOSE') return 'eof'
    if (/^E[A-Z]+$/.test(code) && typeof (e as { errno?: unknown }).errno === 'number') return 'errno'
  }
  if (e instanceof SyntaxError) return 'json'
  return undefined
}

/**
 * The cause written for err: the one cause() attached (anywhere in its
 * .cause chain), else a class from its type and code, never its text:
 * "canceled", "deadline", an errno name ("enospc", "econnrefused"),
 * "errno", "net", "net_timeout", "eof", "json"; else "error". '' for none.
 */
export function causeOf(err: unknown): string {
  if (err === null || err === undefined) return ''
  const list = chain(err)
  for (const e of list) {
    const c = (e as { [CAUSE]?: unknown })[CAUSE]
    if (typeof c === 'string') return c
  }
  for (const e of list) {
    const c = classify(e)
    if (c) return c
  }
  return 'error'
}

// ---- lines ----

/**
 * Writes a request failure line for a server that answers through its own
 * protocol (an aiohttp or Node web server behind the gateway): op is the
 * method ("" written as "-"), code the error code, errOrCause a cause token
 * or an error (its class). It uses refOf() or the number of the identical
 * line folding now or a fresh one, folds like Go's, and returns the number
 * for the error body.
 */
export function failed(op: string, code: string, errOrCause?: unknown): string {
  const c = typeof errOrCause === 'string' ? errOrCause : causeOf(errOrCause)
  const o = op === '' ? '-' : op
  const now = clock()
  const key = foldKey('ERROR', 'request', o, code, c)
  let ref = refOf()
  if (ref !== '') noteLogged(ref)
  if (ref === '') ref = active(key, now) ?? newRef()
  if (hit(key, ref, now, 0) !== undefined) return ref
  const l = new Line(now, 'ERROR', 'request')
  l.add('op', o)
  l.add('code', code)
  l.add('ref', ref)
  if (c !== '') l.add('cause', c)
  open('ERROR', 'request', o, code, c, ref, now, 0)
  emit(l, 'ERROR')
  return ref
}

/** The failure line of a job or other work outside a request; repeats fold. Returns the number. */
export function jobFailed(job: string, err: unknown): string {
  const ref0 = refOf()
  const c = causeOf(err)
  const now = clock()
  const key = foldKey('ERROR', 'job', job, '', c)
  const adopted = hit(key, ref0, now, 0)
  if (adopted !== undefined) return adopted
  const ref = ref0 || newRef()
  const l = new Line(now, 'ERROR', 'job')
  l.add('op', job)
  l.add('ref', ref)
  l.add('cause', c)
  open('ERROR', 'job', job, '', c, ref, now, 0)
  emit(l, 'ERROR')
  return ref
}

/** One INFO line when a job works again after failures. */
export function jobRecovered(job: string, downMs: number, failures: number): void {
  const l = new Line(clock(), 'INFO', 'job')
  l.add('op', job)
  l.add('event', 'recovered')
  const ref = refOf()
  if (ref !== '') l.add('ref', ref)
  l.add('ms', Math.trunc(downMs))
  l.add('failures', failures)
  emit(l, 'INFO')
}

/** The one summary line when a large job ends: its duration and pairs such as {files: 1200}. */
export function jobFinished(job: string, ms: number, pairs?: Pairs): void {
  const l = new Line(clock(), 'INFO', 'job')
  l.add('op', job)
  l.add('event', 'finished')
  const ref = refOf()
  if (ref !== '') l.add('ref', ref)
  l.add('ms', Math.trunc(ms))
  l.pairs(pairs)
  emit(l, 'INFO')
}

/**
 * One always-on WARN line for an action made of many quick steps that took
 * longer than the App's own limit in total. Repeats of op fold. Returns the
 * number.
 */
export function slowAction(op: string, ms: number, pairs?: Pairs): string {
  const ref0 = refOf()
  const took = Math.trunc(ms)
  const now = clock()
  const key = foldKey('WARN', 'action', op, '', '')
  const kept = hit(key, ref0, now, took)
  if (kept !== undefined) return ref0 || kept
  const ref = ref0 || newRef()
  const l = new Line(now, 'WARN', 'action')
  l.add('op', op)
  l.add('ref', ref)
  l.add('ms', took)
  l.pairs(pairs)
  open('WARN', 'action', op, '', '', ref, now, took)
  emit(l, 'WARN')
  return ref
}

/** One line when something works again after a fault: what (a token), how long it was down, after how many failures. */
export function recovered(what: string, downMs: number, failures: number): void {
  const l = new Line(clock(), 'INFO', 'recovered')
  l.add('what', what)
  l.add('ms', Math.trunc(downMs))
  l.add('failures', failures)
  emit(l, 'INFO')
}

/** Names the program in its start and stop lines (prog=). */
export interface ServiceOptions {
  /** A token such as "agent", for an App with more than one program (two services in one container). */
  program?: string
}

let program = ''

/**
 * The one success line of a service start. An App with more than one program
 * names this one: started(VERSION, {program: 'agent'}) writes prog=agent,
 * and stopped() names it too.
 */
export function started(version: string, opts?: ServiceOptions): void {
  program = opts?.program ?? ''
  const l = new Line(clock(), 'INFO', 'service')
  l.add('event', 'start')
  if (program !== '') l.add('prog', program)
  l.add('version', version)
  emit(l, 'INFO')
}

/**
 * Writes the open folded lines and the stop line, then waits (at most 2 s)
 * until the output has taken them. The line names opts.program, else the one
 * started() was given.
 */
export function stopped(reason: string, opts?: ServiceOptions): Promise<void> {
  flush()
  const l = new Line(clock(), 'INFO', 'service')
  l.add('event', 'stop')
  const name = opts?.program || program
  if (name !== '') l.add('prog', name)
  l.add('reason', reason)
  emit(l, 'INFO')
  return drained(2000)
}

/** Resolves once the queued lines are written, at most ms later. */
export function drained(ms: number): Promise<void> {
  const waits: Array<Promise<void>> = []
  const s = sink
  if (s && s.writableLength > 0) waits.push(new Promise((resolve) => { s.write('', () => resolve()) }))
  if (queue.length > 0 || inFlight || retrying || keepBusy()) waits.push(new Promise((resolve) => { idle.push(resolve) }))
  if (waits.length === 0) return Promise.resolve()
  // Kept referenced on stderr: the App awaits this, at most ms, and an EAGAIN
  // retry timer alone does not keep the process alive.
  return new Promise((resolve) => {
    const t = setTimeout(resolve, ms)
    if (s) t.unref?.()
    void Promise.all(waits).then(() => { clearTimeout(t); resolve() })
  })
}

// ---- detail categories ----

export interface CategorySpec {
  /** [a-z][a-z0-9_]{0,23}; the standard ids where they fit. */
  id: string
  /** UI locale to checkbox label; "en" is required for an id that is not standard. */
  label?: Readonly<Record<string, string>>
}

const STANDARD = new Set([DEBUG, PERFORMANCE, DATABASE, OUTBOUND, AI])

interface State {
  on: string[]
  until: number // 0: none
  boot: string
  gen: string
  used: number
}

const OFF: State = { on: [], until: 0, boot: '', gen: '', used: 0 }

/** Reads detail.json as Go does; anything invalid is all off. */
export function parseState(raw: string | undefined): State {
  if (raw === undefined) return OFF
  try {
    const s = JSON.parse(raw) as Record<string, unknown>
    if (s === null || typeof s !== 'object' || s.v !== 1) return OFF
    const on = Array.isArray(s.on) ? s.on.filter((x): x is string => typeof x === 'string') : []
    const until = typeof s.until === 'string' ? Date.parse(s.until) : NaN
    return {
      on,
      until: Number.isFinite(until) ? until : 0,
      boot: typeof s.boot === 'string' ? s.boot : '',
      gen: typeof s.gen === 'string' ? s.gen : '',
      used: typeof s.used === 'number' && s.used > 0 ? s.used : 0,
    }
  } catch {
    return OFF
  }
}

/** One declared category. on is one property read. */
export class Detail {
  /** Whether the category is switched on. Guard each line with it. */
  on = false
  constructor(readonly id: string, private readonly details: Details) {}

  /**
   * Writes one DETAIL line "<id>.<event>" with refOf() and the pairs, when on.
   * Pass counts, durations, ids and codes only.
   */
  line(event: string, pairs?: Pairs): void {
    if (!this.on) return
    const l = new Line(clock(), 'DETAIL', this.id + '.' + event)
    const ref = refOf()
    if (ref !== '') l.add('ref', ref)
    l.pairs(pairs)
    this.details.count(emit(l, 'DETAIL'))
  }
}

/** An App's declared categories; they follow <dir>/detail.json. */
export class Details {
  private readonly list: Detail[] = []
  private readonly byId = new Map<string, Detail>()
  private dir = ''
  private boot = ''
  private sig = ''
  private cur: State = OFF
  private base = 0
  private used = 0
  private offGen: string | undefined // switched off here at the byte limit
  private wasOn = false
  private timer: ReturnType<typeof setInterval> | undefined
  private checking = false
  byteLimit = DEFAULT_DETAIL_BYTES

  constructor(categories: readonly CategorySpec[]) {
    if (categories.length > MAX_CATEGORIES) throw new Error('serverlog: too many detail categories')
    for (const c of categories) {
      if (!validKey(c.id)) throw new Error('serverlog: invalid detail category id ' + JSON.stringify(c.id))
      if (this.byId.has(c.id)) throw new Error('serverlog: detail category declared twice: ' + c.id)
      if (!STANDARD.has(c.id) && !c.label?.['en']) throw new Error('serverlog: detail category ' + c.id + ' needs an en label')
      const d = new Detail(c.id, this)
      this.list.push(d)
      this.byId.set(c.id, d)
    }
  }

  /** The declared category id; an undeclared id throws. */
  category(id: string): Detail {
    const d = this.byId.get(id)
    if (!d) throw new Error('serverlog: detail category not declared: ' + id)
    return d
  }

  /**
   * Follows <dir>/detail.json: a stat every two seconds off the event loop,
   * a read only when it changed. Without dir it uses
   * SYNOPKGLAND_SERVERLOG_DIR; without either the categories stay off.
   * Resolves after the first read.
   */
  open(dir: string | undefined = process.env['SYNOPKGLAND_SERVERLOG_DIR']): Promise<void> {
    if (!dir) return Promise.resolve()
    this.dir = dir
    try {
      this.boot = readFileSync('/proc/sys/kernel/random/boot_id', 'utf8').trim()
    } catch {
      this.boot = ''
    }
    this.sig = ''
    if (!this.timer) {
      this.timer = setInterval(() => { void this.check() }, 2000)
      this.timer.unref?.()
    }
    return this.check()
  }

  /** Stops following the file. */
  close(): void {
    if (this.timer) clearInterval(this.timer)
    this.timer = undefined
  }

  /** For tests and the shared vectors: the boot id this process compares with. */
  setBoot(boot: string): void {
    this.boot = boot
  }

  /** Reads the file when it changed and switches off what ran out. */
  async check(): Promise<void> {
    if (this.checking || this.dir === '') return
    this.checking = true
    try {
      const path = join(this.dir, 'detail.json')
      const st = await fsp.stat(path).catch(() => undefined)
      const sig = st ? `${st.ino}:${st.size}:${st.mtimeMs}` : 'none'
      if (sig !== this.sig) {
        let raw: string | undefined
        let again = false
        if (st && st.size <= 64 << 10) raw = await fsp.readFile(path, 'utf8').catch(() => { again = true; return undefined })
        this.apply(parseState(raw))
        this.sig = again ? '' : sig
      }
      this.evaluate()
    } finally {
      this.checking = false
    }
  }

  /** Makes s the state of this process. For tests: applies a state without a file. */
  apply(s: State): void {
    const on = s.on.filter((id) => this.byId.has(id))
    if (s.gen !== this.cur.gen || on.length === 0) {
      this.used = 0
      this.offGen = undefined
    }
    this.cur = { ...s, on }
    this.base = s.used
    this.wasOn = false
    this.evaluate(false)
  }

  private offReason(): string {
    const s = this.cur
    if (s.on.length === 0) return 'admin'
    if (this.boot !== '' && s.boot !== '' && s.boot !== this.boot) return 'restart'
    if (s.until !== 0 && clock() >= s.until) return 'expired'
    if (this.offGen === s.gen || this.base + this.used >= this.byteLimit) return 'bytes'
    return ''
  }

  private evaluate(note = true): void {
    const reason = this.offReason()
    const set = new Set(reason === '' ? this.cur.on : [])
    for (const d of this.list) d.on = set.has(d.id)
    if (reason !== '' && reason !== 'admin' && note && this.wasOn) {
      const l = new Line(clock(), 'INFO', 'detail')
      l.add('event', 'off')
      l.add('reason', reason)
      emit(l, 'INFO')
    }
    this.wasOn = reason === ''
  }

  /** @internal Adds the bytes of one detail line; switches off here at the limit. */
  count(n: number): void {
    this.used += n
    if (this.base + this.used >= this.byteLimit) {
      this.offGen = this.cur.gen
      this.evaluate()
    }
  }
}

/** Declares the App's detail categories once, at startup; a mistake throws. */
export function declare(categories: readonly CategorySpec[]): Details {
  return new Details(categories)
}

/** For tests: forgets open folds. */
export function reset(): void {
  for (const e of folds.values()) if (e.timer) clearTimeout(e.timer)
  folds.clear()
  pending = []
}
