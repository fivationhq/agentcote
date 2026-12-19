import test from 'node:test';
import assert from 'node:assert/strict';
import { parseHTML } from 'linkedom';
import { callbackURL, keepReturn, matchCode, parseConsoleLink, renderConsoleLogin, takeReturn } from './consolelogin.js';

const challenge = 'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM';
const state = 'demo-state-0123456789';
const query = { port: '51234', state, challenge };

function storage() {
  const m = new Map();
  return { getItem: (k) => (m.has(k) ? m.get(k) : null), setItem: (k, v) => m.set(k, String(v)), removeItem: (k) => m.delete(k) };
}

test('matchCode gives the same code as the CLI', async () => {
  assert.equal(await matchCode(challenge), '0D2-99B');
});

test('parseConsoleLink accepts only a whole port and plain tokens', () => {
  assert.deepEqual(parseConsoleLink(query), { port: 51234, state, challenge });
  for (const port of ['', '80', '1023', '65536', '70000', '1e4', '51234@example.com', '51234/x', ' 51234', '-5000', '5000.5']) {
    assert.equal(parseConsoleLink({ ...query, port }), null, `port ${port}`);
  }
  assert.equal(parseConsoleLink({ ...query, state: 'short' }), null);
  assert.equal(parseConsoleLink({ ...query, state: `${state}&x=1` }), null);
  assert.equal(parseConsoleLink({ ...query, challenge: 'a b' }), null);
  assert.equal(parseConsoleLink({}), null);
});

test('callbackURL always goes to this computer', () => {
  const u = new URL(callbackURL({ port: 51234, state }, 'a&b=c'));
  assert.equal(u.origin, 'http://127.0.0.1:51234');
  assert.equal(u.pathname, '/callback');
  assert.equal(u.searchParams.get('code'), 'a&b=c');
  assert.equal(u.searchParams.get('state'), state);
});

test('the link is kept through sign-in once, for ten minutes, and only for the console', () => {
  const s = storage();
  keepReturn(s, '#/console?port=51234', 1000);
  assert.equal(takeReturn(s, 2000), '#/console?port=51234');
  assert.equal(takeReturn(s, 2000), '');
  keepReturn(s, '#/console?port=51234', 1000);
  assert.equal(takeReturn(s, 1000 + 10 * 60 * 1000 + 1), '');
  keepReturn(s, '#/security', 1000);
  assert.equal(takeReturn(s, 1001), '');
  keepReturn(s, '#/consolex', 1000);
  assert.equal(takeReturn(s, 1001), '');
});

test('renderConsoleLogin asks first, shows the code, and rejects a bad link', () => {
  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  let approved = 0;
  const page = renderConsoleLogin(doc, parseConsoleLink(query), '0D2-99B', { onApprove: () => approved++ });
  assert.equal(page.querySelector('h1').textContent, 'Sign in the console on this computer?');
  assert.ok(page.textContent.includes('0D2-99B'));
  assert.ok(page.textContent.includes('only if you just started cote console yourself'));
  assert.equal(approved, 0);
  page.querySelector('button').click();
  assert.equal(approved, 1);
  assert.equal(page.querySelector('button').disabled, true);
  assert.equal(page.querySelector('a').getAttribute('href'), '#/');

  const bad = renderConsoleLogin(doc, null, '', {});
  assert.ok(bad.textContent.includes('This sign-in link is not valid. Start cote console again.'));
  assert.equal(bad.querySelector('button'), null);
});
