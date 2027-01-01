// Child process for serverlog.test.ts: writes lines to its stderr, then exits.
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
