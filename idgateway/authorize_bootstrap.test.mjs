import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const html = readFileSync(process.env.SPL_AUTHORIZE_BOOTSTRAP, 'utf8');
const source = html.match(/<script nonce="[^"]+">([\s\S]*?)<\/script>/)[1];
const action = html.match(/<form id="f"[^>]*action="([^"]*)"/)[1].replaceAll('&amp;', '&');

const settings = lang => ({api: 'SYNO.Core.UserSettings', success: true, data: {Personal: {lang}}});
const region = language => language ? {api: 'SYNO.Core.Region.Language', success: true, data: {language}} : {api: 'SYNO.Core.Region.Language', success: false, error: {code: 105}};

/** Runs the bootstrap once against a fake DSM and returns what it posted. */
async function run({hash = '', token = 'example-token', result = [settings('cht'), region()], entry, timers = {setTimeout, clearTimeout}} = {}) {
  const current = new URL('https://dsm.example/authorize.cgi?resume=opaque' + hash);
  let target = new URL(action, current), submitted;
  const fields = {t: {value: ''}, l: {value: ''}}, requests = [];
  const form = {
    get action() { return target.href; },
    set action(value) { target = new URL(value, current); },
    submit() { submitted = {url: target.href, token: fields.t.value, lang: fields.l.value}; },
  };
  vm.runInNewContext(source, {
    document: {getElementById: id => id === 'f' ? form : fields[id]},
    location: current, AbortController, ...timers, encodeURIComponent,
    fetch: async (url, init) => {
      requests.push({url, init});
      if (url === '/webapi/entry.cgi') return entry ? entry(init) : {json: async () => ({success: true, data: {result}})};
      return {json: async () => ({SynoToken: token})};
    },
  });
  for (let i = 0; i < 50 && !submitted; i++) await new Promise(resolve => setImmediate(resolve));
  return {current, target, submitted, requests};
}

test('bootstrap keeps the normalized query and browser-only fragment in its POST navigation', async () => {
  for (const hash of ['', '#opened', '#/files?folder=a%2Fb', '#%E6%AA%94%E6%A1%88', '#https://foreign.example/']) {
    const {current, target, submitted, requests} = await run({hash});
    const expected = new URL(action, current);
    expected.hash = hash;
    assert.deepEqual(submitted, {url: expected.href, token: 'example-token', lang: 'cht'});
    assert.equal(target.origin, current.origin);
    assert.ok(target.searchParams.has('txn'));
    assert.ok(target.searchParams.has('return'));
    assert.deepEqual(requests.map(r => r.url), ['/webman/login.cgi?enable_syno_token=yes', '/webapi/entry.cgi']);
  }
});

test('bootstrap posts the account\'s DSM language as the entry reads it, the token in a header only', async () => {
  const {requests} = await run();
  const read = requests[1].init;
  assert.equal(read.method, 'POST');
  assert.equal(read.headers['X-SYNO-TOKEN'], 'example-token');
  assert.equal(read.credentials, 'same-origin');
  assert.ok(!requests[1].url.includes('example-token') && !read.body.includes('example-token'));
  assert.equal((await run({result: [settings('def'), region('jpn')]})).submitted.lang, 'jpn', 'DSM default when the account follows DSM');
  assert.equal((await run({result: [settings('def'), region()]})).submitted.lang, '', 'the browser when DSM shows nothing');
  assert.equal((await run({result: [settings('def'), region('def')]})).submitted.lang, '');
  assert.equal((await run({result: [settings('<b>x'), region()]})).submitted.lang, '', 'only a DSM language code');
  const refused = await run({entry: () => Promise.reject(new Error('down'))});
  assert.deepEqual([refused.submitted.token, refused.submitted.lang], ['example-token', ''], 'a failed read still signs in');
  const signedOut = await run({token: ''});
  assert.deepEqual([signedOut.submitted.token, signedOut.submitted.lang, signedOut.requests.length], ['', '', 1], 'no session, no language read');
});

test('a language read that never answers still signs in, without a language, after the bound', async () => {
  const timers = [];
  const hung = run({
    entry: init => new Promise((_, reject) => init.signal.addEventListener('abort', () => reject(new Error('aborted')))),
    timers: {setTimeout: (fn, ms) => { timers.push({fn, ms}); return timers.length; }, clearTimeout() {}},
  });
  // DSM never answers; only the bound's abort ends the read, as in a browser.
  for (let i = 0; i < 5; i++) await new Promise(resolve => setImmediate(resolve));
  assert.deepEqual(timers.map(t => t.ms), [1500]);
  timers[0].fn();
  const {submitted} = await hung;
  assert.deepEqual([submitted.token, submitted.lang], ['example-token', '']);
});
