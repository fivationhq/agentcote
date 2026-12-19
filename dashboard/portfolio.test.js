import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { parseHTML } from 'linkedom';
import { NAV_SECTIONS, resolveNavSection } from './board.js';
import { REASONS, fmtDay, stateLine, askLine, renderCounts, renderAsk, renderStopped, renderPortfolioProject, filterProjects, keepHistoryField } from './portfolio.js';

const NOW = Date.parse('2026-12-19T12:00:00Z');
const { document } = parseHTML('<!doctype html><html><body></body></html>');

function item(over = {}) {
  return {
    id: 'demoitem0000001', title: 'Booking app', workspace: 'Acme', workspace_id: 'ws1', state: 'active', state_at: '2026-01-12 10:00:00.000Z',
    reason: '', note: '', started_on: '2026-01-12', started_estimated: false, work_days: 38, first_day: '2026-01-12', last_day: '2026-12-18',
    last_work_at: '2026-12-18 10:00:00.000Z', quiet: false, quiet_days: 1, proposal: null, ask: '',
    repos: [{ key: 'github.com/acme/demo-api', title: 'Demo API', project_id: 'p1', archived: false, deleted: false }], log: [], ...over,
  };
}
const buttons = (node) => [...node.querySelectorAll('button')].map((b) => b.textContent);
const click = (node, text) => [...node.querySelectorAll('button')].find((b) => b.textContent === text).dispatchEvent(new document.defaultView.Event('click'));

test('counts show six numbers, and unknown starts only when there are any', () => {
  const data = { counts: { started: 14, done: 5, active: 4, quiet: 2, paused: 1, dropped: 2 }, unknown_start: 6 };
  const txt = renderCounts(document, data).textContent;
  for (const s of ['14Started', '5Done', '4Active', '2Quiet', '1Paused', '2Dropped', 'Start unknown: 6 older projects']) assert.ok(txt.includes(s), s);
  assert.ok(renderCounts(document, { ...data, unknown_start: 1 }).textContent.includes('Start unknown: 1 older project'));
  assert.ok(!renderCounts(document, { ...data, unknown_start: 0 }).textContent.includes('Start unknown'));
});

test('state lines say when and why', () => {
  assert.equal(fmtDay('2026-05-03', NOW), '3 May');
  assert.equal(fmtDay('2025-05-03 10:00:00.000Z', NOW), '3 May 2025');
  assert.equal(stateLine(item(), NOW), 'Acme · active · since 12 Jan · 38 work days');
  assert.equal(stateLine(item({ started_estimated: true, work_days: 1, repos: [{}, {}, {}] }), NOW), 'Acme · active · since about 12 Jan · 1 work day · 3 repos');
  assert.equal(stateLine(item({ started_on: '', quiet: true }), NOW), 'Acme · quiet · start unknown · 38 work days');
  assert.equal(stateLine(item({ state: 'dropped', state_at: '2026-05-03 10:00:00.000Z', reason: 'too_hard' }), NOW), 'Acme · dropped 3 May · too hard for the model · 38 work days');
  assert.deepEqual(REASONS.map(([v]) => v), ['too_hard', 'too_expensive', 'waiting', 'no_demand', 'no_time', 'replaced', 'other']);
});

test('old projects without stored work days show their last work', () => {
  assert.equal(stateLine(item({ started_on: '', quiet: true, work_days: 0, last_work_at: '2026-02-22 10:00:00.000Z' }), NOW), 'Acme · quiet · start unknown · last work 22 Feb');
  assert.equal(stateLine(item({ work_days: 0, last_work_at: '' }), NOW), 'Acme · active · since 12 Jan · no recorded work');
});

test('each question has its own line and answers', () => {
  assert.equal(askLine(item({ ask: 'quiet', quiet_days: 41 }), NOW), 'quiet for 41 days');
  assert.equal(askLine(item({ ask: 'quiet', quiet_days: null, last_work_at: '' }), NOW), 'no recorded work');
  assert.equal(askLine(item({ ask: 'archived' }), NOW), 'all its repos are archived');
  assert.equal(askLine(item({ ask: 'revive', state: 'dropped', state_at: '2026-05-03 10:00:00.000Z' }), NOW), 'dropped 3 May, but there is new work');
  const proposal = { state: 'dropped', reason: 'too_hard', note: 'Sent to client', machine: 'workstation-a', at: 'x' };
  assert.equal(askLine(item({ ask: 'proposal', proposal }), NOW), 'a session on workstation-a suggests: dropped, too hard for the model, "Sent to client"');

  assert.deepEqual(buttons(renderAsk(document, item({ ask: 'quiet' }), {}, NOW)), ['Continue', 'Pause…', 'Drop…', 'Done', 'Hide']);
  assert.deepEqual(buttons(renderAsk(document, item({ ask: 'revive', state: 'paused' }), {}, NOW)), ['Revive', 'Not now']);
  const seen = [];
  const row = renderAsk(document, item({ ask: 'proposal', proposal }), { confirm: (i) => seen.push(['confirm', i.id]), dismiss: (i) => seen.push(['dismiss', i.id]) }, NOW);
  click(row, 'Confirm');
  click(row, 'Dismiss');
  assert.deepEqual(seen, [['confirm', 'demoitem0000001'], ['dismiss', 'demoitem0000001']]);
});

test('text from sessions never becomes markup', () => {
  const bad = '<img src=x onerror=alert(1)>';
  const i = item({ title: bad, note: bad, workspace: bad, state: 'dropped', ask: 'proposal', proposal: { state: 'done', note: bad, machine: bad }, repos: [{ key: bad, title: bad }, { key: 'b', title: bad }], log: [{ type: 'dropped', note: bad, source: 'session', at: '2026-05-03 10:00:00.000Z' }] });
  for (const node of [renderAsk(document, i, {}, NOW), renderStopped(document, i, {}, NOW), renderPortfolioProject(document, i, {}, NOW)]) {
    assert.equal(node.querySelectorAll('img').length, 0);
    assert.ok(node.textContent.includes(bad));
  }
});

test('stopped projects show the effort and can be revived only with a repo', () => {
  const i = item({ state: 'dropped', state_at: '2026-05-03 10:00:00.000Z', reason: 'too_hard', note: 'Model lost track of albums', first_day: '2026-02-01', last_day: '2026-05-02', work_days: 11 });
  const row = renderStopped(document, i, {}, NOW);
  assert.ok(row.textContent.includes('worked on 1 Feb to 2 May'));
  assert.ok(row.textContent.includes('Model lost track of albums'));
  assert.deepEqual(buttons(row), ['Revive']);
  const kept = { ...i, repos: [{ key: 'a', title: 'A', deleted: true }] };
  assert.deepEqual(buttons(renderStopped(document, kept, {}, NOW)), []);
  const open = buttons(renderPortfolioProject(document, kept, {}, NOW));
  assert.ok(open.includes('Erase…') && !open.includes('Revive'), open.join());
  assert.ok(!buttons(renderPortfolioProject(document, i, {}, NOW)).includes('Erase…'));
});

test('history lines say who decided', () => {
  const log = [{ type: 'dropped', reason: 'too_hard', source: 'session', at: '2026-05-03 10:00:00.000Z', note: '' }, { type: 'done', source: 'owner', at: '2026-05-04 10:00:00.000Z' }, { type: 'started', source: 'hub', at: '2026-01-12' }];
  const txt = renderPortfolioProject(document, item({ log }), {}, NOW).textContent;
  for (const s of ['3 May · Dropped, too hard for the model, suggested by a session', '4 May · Done, by you', '12 Jan · Started']) assert.ok(txt.includes(s), s);
});

test('a joined project lists its repos with a way to split each', () => {
  const split = [];
  const two = item({ repos: [{ key: 'a', title: 'A', project_id: 'p1' }, { key: 'b', title: 'B', deleted: true }] });
  const row = renderPortfolioProject(document, two, { split: (i, key) => split.push(key) }, NOW);
  assert.equal(buttons(row).filter((b) => b === 'Split off').length, 2);
  click(row, 'Split off');
  assert.deepEqual(split, ['a']);
  assert.ok(row.textContent.includes('deleted from the hub'));
  assert.ok(!buttons(renderPortfolioProject(document, item(), {}, NOW)).includes('Split off'));
  assert.equal(renderPortfolioProject(document, item(), {}, NOW).querySelectorAll('input').length, 0);
  assert.equal(renderPortfolioProject(document, item(), { pick: () => {} }, NOW).querySelectorAll('input[type="checkbox"]').length, 1);
});

test('filters match the counts, and hidden projects only show when asked for', () => {
  const all = [item({ id: '1' }), item({ id: '2', quiet: true, title: 'Demo site' }), item({ id: '3', state: 'hidden' }), item({ id: '4', state: 'done', workspace: 'Globex' })];
  const ids = (f) => filterProjects(all, f).map((i) => i.id).join('');
  assert.equal(ids({}), '124');
  assert.equal(ids({ state: 'hidden' }), '3');
  assert.equal(ids({ state: 'active' }), '1');
  assert.equal(ids({ state: 'quiet' }), '2');
  assert.equal(ids({ workspace: 'Globex' }), '4');
  assert.equal(ids({ q: 'demo SITE' }), '2');
  assert.equal(ids({ q: 'demo-api' }), '124');
});

test('portfolio is its own navigation section', () => {
  assert.equal(resolveNavSection('/portfolio'), 'portfolio');
  assert.equal(resolveNavSection('#/portfolio?year=2026'), 'portfolio');
  assert.equal(NAV_SECTIONS.portfolio.defaultRoute, '#/portfolio');
});

// A wrong import name blanks the whole dashboard, and nothing else here loads app.js.
test('app.js only imports names that exist', async () => {
  const src = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
  const imports = [...src.matchAll(/import \{([^}]+)\} from '(\.\/[a-z]+\.js)'/g)];
  assert.ok(imports.length >= 3);
  for (const [, names, file] of imports) {
    const mod = await import(file);
    for (const n of names.split(',').map((s) => s.trim()).filter(Boolean)) assert.ok(n in mod, `${file} has no ${n}`);
  }
});

test('deleting keeps a history entry unless the owner unticks it', () => {
  const f = keepHistoryField(document);
  assert.ok(f.node.textContent.includes('Keep a history entry (title, repo, dates, outcome, notes)'));
  assert.ok(f.node.textContent.includes('Untick to erase its history too. Active projects are recorded as dropped.'));
  assert.equal(f.checked(), true);
  f.node.querySelector('input').checked = false;
  assert.equal(f.checked(), false);
});

test('every delete request says whether to keep history', () => {
  const src = readFileSync(new URL('./app.js', import.meta.url), 'utf8');
  const calls = [...src.matchAll(/\/api\/cote\/(?:project|workspace)\/delete'[^;]*;/g)].map((m) => m[0]);
  assert.equal(calls.length, 3);
  for (const c of calls) assert.match(c, /keep_history/);
});

test('the Docker image and the release check cover every dashboard file', () => {
  const read = (f) => readFileSync(new URL(f, import.meta.url), 'utf8');
  assert.match(read('../server/Dockerfile'), /^COPY server\/pb_public \/pb\/pb_public$/m);
  const assets = [...read('./sw.js').match(/SHELL_ASSETS = \[([^\]]*)\]/)[1].matchAll(/'\.\/([^']+\.(?:js|css|html))'/g)].map((m) => m[1]);
  assert.ok(assets.includes('portfolio.js'));
  for (const f of assets) assert.equal(read(`../server/pb_public/${f}`), read(`./${f}`), f);
  for (const wf of ['ci', 'release']) {
    assert.match(read(`../.github/workflows/${wf}.yml`), /diff -r .*dashboard server\/pb_public/, wf);
  }
});
