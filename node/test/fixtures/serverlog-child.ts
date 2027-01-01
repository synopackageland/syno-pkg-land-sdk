// Child process for serverlog.test.ts: writes lines to its stderr, then exits.
import { writeSync } from 'node:fs'
import { Socket } from 'node:net'
import { serverlog } from '../../src/index.js'

const mode = process.argv[2]
if (mode === 'exit') {
  serverlog.jobFailed('boom', new Error('secret text'))
  serverlog.jobFailed('boom', new Error('secret text'))
  process.exit(1)
}
if (mode === 'eagain') {
  // What libuv does when the App uses a stream on its stderr pipe: the pipe
  // becomes non-blocking, and a full pipe answers EAGAIN.
  new Socket({ fd: 2, readable: false, writable: true })
  for (let i = 0; i < 2000; i++) serverlog.jobFailed('j' + i, new Error('x'))
  await serverlog.stopped('done')
  process.exit(0)
}
if (mode === 'keep') {
  // SYNOPKGLAND_SERVERLOG_KEEP is set: lines go to stderr and to <dir>/server.log.
  const n = Number(process.argv[3])
  for (let i = 0; i < n; i++) serverlog.jobFailed(`p${process.argv[4]}.${i}`, new Error('x'))
  await serverlog.stopped('done')
  process.exit(0)
}
if (mode === 'keep-exit') {
  serverlog.jobFailed('boom', new Error('x'))
  serverlog.jobFailed('boom', new Error('x'))
  process.exit(1)
}
if (mode === 'keep-dead') {
  // <dir>/server.log is a FIFO without a reader, opened blocking: a disk
  // that does not answer. stderr and stopped() keep their limits; the exit
  // then waits for the thread pool until the test lets the open go on.
  serverlog.setKeepBlocking(true)
  serverlog.jobFailed('dead', new Error('x'))
  serverlog.jobFailed('dead', new Error('x'))
  const start = Date.now()
  await serverlog.stopped('done')
  writeSync(2, `stopped-ms=${Date.now() - start}\n`)
  process.exit(0)
}
