// @vitest-environment jsdom
import {expect, test, vi} from 'vitest'
import {createAppContext} from '../entry'

const pageURL = 'https://localhost/webman/3rdparty/ExampleApp/app/launch.html'
const ingressURL = 'https://localhost/synopkgland/ExampleApp/'
const cgiURL = 'https://localhost/webman/3rdparty/ExampleApp/cgi/api.cgi'
const reply = (body: unknown, status = 200) => new Response(JSON.stringify(body), {status, headers: {'Content-Type': 'application/json'}})
const ok = (data: unknown) => reply({success: true, data})
const nginx = (status: number) => new Response('<html>nginx</html>', {status, headers: {'Content-Type': 'text/html'}})
const context = (request: typeof globalThis.fetch, daemonIngress: string | null = '/synopkgland/ExampleApp/') =>
 createAppContext({packageId: 'ExampleApp', build: 'b', token: 'tok', pageURL, daemonIngress: daemonIngress ?? undefined, fetch: request})
const urls = (request: {mock: {calls: unknown[][]}}) => request.mock.calls.map(call => call[0])

test('an advertised ingress carries ctx.call and ctx.batch with the SynoToken header only', async () => {
 const request = vi.fn<typeof globalThis.fetch>(async (_url, init) =>
  JSON.parse(String(init?.body)).v === 1 ? ok({v: 1, results: [{success: true, data: 1}]}) : ok({items: []}))
 const ctx = context(request)
 await expect(ctx.call('items.list', {limit: 1})).resolves.toEqual({items: []})
 await expect(ctx.batch!([{method: 'items.count'}])).resolves.toEqual([{success: true, data: 1}])
 expect(urls(request)).toEqual([ingressURL, ingressURL])
 for(const [url, init] of request.mock.calls) {
  expect(new URL(String(url)).search).toBe('')
  expect(init).toMatchObject({method: 'POST', mode: 'same-origin', credentials: 'same-origin', redirect: 'error', headers: {'X-SYNO-TOKEN': 'tok'}})
 }
 expect(JSON.parse(String(request.mock.calls[0]![1]?.body))).toEqual({method: 'items.list', params: {limit: 1}})
 // The descriptor and the SDK's own state stay on the CGI, as in the CLI's ctl.
 await ctx.call('synopkgland.describe')
 await ctx.call('executor.status')
 expect(urls(request).slice(2)).toEqual([cgiURL, cgiURL])
})

test('without an ingress every call, batch and transfer keeps the CGI', async () => {
 const request = vi.fn<typeof globalThis.fetch>(async () => ok(null))
 const ctx = context(request, null)
 await ctx.call('items.list')
 await ctx.call('app.status')
 expect(urls(request)).toEqual([cgiURL, cgiURL])
 expect(ctx.files?.endpoint).toBe(cgiURL)
})

test('a missing location or a stopped daemon sends the call to the CGI with the same body and token', async () => {
 for(const status of [404, 502, 503]) {
  const request = vi.fn<typeof globalThis.fetch>(async url => url === ingressURL ? nginx(status) : ok('cgi'))
  const ctx = context(request)
  await expect(ctx.call('items.create', {name: 'a'})).resolves.toBe('cgi')
  expect(urls(request)).toEqual([ingressURL, cgiURL])
  const [first, second] = request.mock.calls.map(call => call[1])
  expect(second?.body).toBe(first?.body)
  expect(second?.headers).toEqual(first?.headers)
  // Transfers follow the CGI while the daemon is away.
  expect(ctx.files?.endpoint).toBe(cgiURL)
  await ctx.call('items.list')
  // A missing location keeps the CGI for the page; a stopped daemon is tried again.
  expect(urls(request)[2]).toBe(status === 404 ? cgiURL : ingressURL)
 }
})

test('a call the daemon may have run is never sent again to the CGI', async () => {
 for(const failure of [() => nginx(504), () => {throw new TypeError('network')}]) {
  const request = vi.fn<typeof globalThis.fetch>(async url => url === ingressURL ? failure() : ok('cgi'))
  await expect(context(request).call('items.delete', {id: 1})).rejects.toBeDefined()
  expect(urls(request)).toEqual([ingressURL])
 }
})

test('a refused non-administrator call keeps its error shape and is final', async () => {
 const error = {code: 'permission_denied', message: 'administrators only'}
 for(const status of [200, 404, 503]) {
  const request = vi.fn<typeof globalThis.fetch>(async () => reply({success: false, error}, status))
  const ctx = context(request)
  if(status === 200) await expect(ctx.call('settings.update', {})).rejects.toEqual(error)
  else await expect(ctx.call('settings.update', {})).rejects.toBeDefined()
  // The daemon's own JSON answer never falls back to the CGI.
  expect(urls(request)).toEqual([ingressURL])
 }
 // The CGI fallback hands the same refusal back unchanged.
 const request = vi.fn<typeof globalThis.fetch>(async url => url === ingressURL ? nginx(502) : reply({success: false, error}))
 await expect(context(request).call('settings.update', {})).rejects.toEqual(error)
})

test('uploads and downloads use the ingress through ctx.files.endpoint', async () => {
 const request = vi.fn<typeof globalThis.fetch>(async () => ok({id: 'f1'}))
 const ctx = context(request)
 expect(ctx.files?.endpoint).toBe(ingressURL)
 expect(ctx.files?.token?.()).toBe('tok')
 // An App's own transfer: the upload body is posted as is, the token in the header.
 const upload = new URL(ctx.files!.endpoint!)
 upload.searchParams.set('method', 'files.upload')
 await request(upload.href, {method: 'POST', headers: {'X-SYNO-TOKEN': ctx.files!.token!()!}, body: new Blob(['data'])})
 expect(new URL(String(request.mock.calls[0]![0])).pathname).toBe('/synopkgland/ExampleApp/')
 // A download link built from the same endpoint (the native form posts SynoToken).
 const download = new URL(ctx.files!.endpoint!)
 download.searchParams.set('method', 'files.download')
 expect(download.origin + download.pathname).toBe(ingressURL)
 // After the daemon comes back, the endpoint follows the ingress again.
 const flaky = vi.fn<typeof globalThis.fetch>().mockImplementationOnce(async () => nginx(502)).mockImplementation(async () => ok(null))
 const again = context(flaky)
 await again.call('items.list')
 expect(again.files?.endpoint).toBe(cgiURL)
 await again.call('items.list')
 expect(urls(flaky)).toEqual([ingressURL, cgiURL, ingressURL])
 expect(again.files?.endpoint).toBe(ingressURL)
})
