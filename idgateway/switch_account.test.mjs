import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

// The gateway's no-access page (TestGatewayNoAccessOffersAnotherAccountOnlyOnDSMsOrigin).
const html = readFileSync(process.env.SPL_NOTICE_PAGE, 'utf8');
const source = html.match(/<script>([\s\S]*?)<\/script>/)[1];
const attr = name => html.match(new RegExp(`data-synopkgland-action="switch-account"[^>]* ${name}="([^"]*)"`))[1];

function page({logout = async () => ({json: async () => ({success: true})})} = {}) {
  const requests = [], replaced = [];
  let click;
  const button = {hidden: true, disabled: false, getAttribute: name => attr(name), addEventListener: (type, fn) => { if (type === 'click') click = fn; }};
  const note = {hidden: true};
  vm.runInNewContext(source, {
    document: {querySelector: selector => selector === '[data-synopkgland-action="switch-account"]' ? button : selector === '[data-synopkgland-note]' ? note : null},
    location: {replace: url => replaced.push(url)},
    fetch: async (url, init = {}) => {
      requests.push({url, init});
      if (url === '/webman/login.cgi?enable_syno_token=yes') return {json: async () => ({SynoToken: 'session-token'})};
      if (url === '/webapi/entry.cgi') return logout();
      return {status: 0, type: 'opaqueredirect'};
    },
  });
  const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(resolve => setImmediate(resolve)); };
  return {button, note, requests, replaced, press: async () => { click(); await settle(); }};
}

test('nothing signs out until the user presses the button', async () => {
  const p = page();
  assert.equal(p.button.hidden, false);
  assert.equal(p.note.hidden, false);
  assert.deepEqual(p.requests, []);
  assert.deepEqual(p.replaced, []);
});

test('a press signs out of DSM with the token in a header, then of the gateway, then opens the App', async () => {
  const p = page();
  await p.press();
  assert.equal(p.button.disabled, true);
  assert.deepEqual(p.requests.map(r => [r.url, r.init.method ?? 'GET']), [
    ['/webman/login.cgi?enable_syno_token=yes', 'GET'],
    ['/webapi/entry.cgi', 'POST'],
    [attr('data-logout'), 'POST'],
  ]);
  const [, dsm, gateway] = p.requests;
  assert.equal(dsm.init.headers['X-SYNO-TOKEN'], 'session-token');
  assert.equal(dsm.init.body, 'api=SYNO.API.Auth&method=logout&version=6');
  for (const r of p.requests) {
    assert.equal(r.init.mode, 'same-origin');
    assert.equal(r.init.credentials, 'same-origin');
    assert.ok(!r.url.includes('session-token'));
  }
  // Same-origin POSTs carry the page's Origin, which the gateway's sign-out checks.
  assert.equal(gateway.init.referrerPolicy, 'same-origin');
  assert.deepEqual(p.replaced, [attr('data-return')]);
});

test('a DSM that does not answer still drops the gateway session and opens the App', async () => {
  const p = page({logout: () => Promise.reject(new Error('down'))});
  await p.press();
  assert.deepEqual(p.requests.map(r => r.url).slice(-1), [attr('data-logout')]);
  assert.deepEqual(p.replaced, [attr('data-return')]);
});
