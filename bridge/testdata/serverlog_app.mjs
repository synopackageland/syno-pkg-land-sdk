// An App that fails and writes detail lines, for serverlog_test.go.
// node/dist is the built package: npm run build in node/.
import { App, serverlog } from '../../node/dist/index.js'

const details = serverlog.declare([{ id: 'db' }])
const db = details.category('db')
await details.open()

const app = new App()
app.method('log.crash', () => { throw new Error('secret text') })
app.method('log.logged', () => {
  const e = serverlog.cause(new Error('secret text'), 'db.locked')
  serverlog.failed('log.logged', 'internal', e)
  throw e
})
app.method('log.detail', () => {
  if (db.on) db.line('query', { rows: 3 })
  return { on: db.on, ref: serverlog.refOf() }
})
await app.run()
