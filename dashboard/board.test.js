import test from 'node:test';
import { readFileSync } from 'node:fs';
import assert from 'node:assert/strict';
import { parseHTML } from 'linkedom';
import {
  columns,
  ageLabel,
  renderCard,
  renderPendingQueue,
  enrollCommands,
  renderChecklist,
  parseHashQuery,
  parseResourceFilters,
  resourceFiltersToQuery,
  resourceValueLine,
  renderResourceRow,
  resourceDetailLine,
  resourcesEmptyState,
  resourceEditBody,
  renderSecurityOverview,
  idleProjects,
  archivedProjects,
  renderIdleProjectCard,
  planEnrollWorkspaces,
  groupNodes,
  renderNodeGroup,
  formatRecoveryCodesText,
  mergeTimeline,
  filterTimeline,
  detectInstallMode,
  isSafeHttpUrl,
  sanitizeLinks,
  sanitizeTags,
  FAQ_ITEMS,
  filterFaqItems,
  redactDebugText,
  formatDebugReport,
  formatSessionRemaining,
  NAV_SECTIONS,
  resolveNavSection,
  resolveAccountTab,
  TOUR_STEPS,
  TOUR_EXPLORE,
  evaluateTourProgress,
  renderChatMessageRow,
  formatQuotaReset,
  isResourceStale,
  buildModerationPayload,
  editedMessage,
  answerElsewhere,
} from './board.js';
import {
  hexToBytes,
  bytesToBase64Url,
  importSeedKeyPair,
  signControlMessage,
  verifyControlMessage,
  signRoomApproval,
  verifyRoomApproval,
  encryptSigningBackup,
  decryptSigningBackup,
} from './crypto.js';

test('groups by state and excludes ended/archived', () => {
  const sessions = [
    {
      id: 's1',
      state: 'working',
      workspace: 'ws-acme',
      archived: false,
      last_event_at: '2026-01-01T00:05:00Z',
      title: 'demo-api',
    },
    {
      id: 's2',
      state: 'working',
      workspace: 'ws-acme',
      archived: false,
      last_event_at: '2026-01-01T00:15:00Z',
      title: 'demo-web',
    },
    {
      id: 's3',
      state: 'needs_you',
      workspace: 'ws-personal',
      archived: false,
      last_event_at: '2026-01-01T00:10:00Z',
      title: 'demo-notes',
    },
    {
      id: 's4',
      state: 'idle',
      workspace: 'ws-acme',
      archived: false,
      last_event_at: '2026-01-01T00:01:00Z',
      title: 'demo-cli',
    },
    {
      id: 's5',
      state: 'stale',
      workspace: 'ws-globex',
      archived: false,
      last_event_at: '2025-12-31T22:00:00Z',
      title: 'demo-batch',
    },
    {
      id: 's6',
      state: 'ended',
      workspace: 'ws-acme',
      archived: false,
      last_event_at: '2026-01-01T00:20:00Z',
      title: 'demo-finished',
    },
    {
      id: 's7',
      state: 'working',
      workspace: 'ws-acme',
      archived: true,
      last_event_at: '2026-01-01T00:25:00Z',
      title: 'demo-archived',
    },
    {
      id: 's8',
      state: 'idle',
      expand: { project: { workspace: 'ws-acme', archived: true } },
      last_event_at: '2026-01-01T00:30:00Z',
      title: 'demo-archived-expanded',
    },
  ];

  const grouped = columns(sessions, {});
  assert.deepEqual(Object.keys(grouped), ['needs_you', 'working', 'idle', 'stale']);
  assert.deepEqual(
    grouped.working.map((s) => s.id),
    ['s2', 's1'],
    'working column sorted by last_event_at desc and excludes archived'
  );
  assert.deepEqual(
    grouped.needs_you.map((s) => s.id),
    ['s3']
  );
  assert.deepEqual(
    grouped.idle.map((s) => s.id),
    ['s4']
  );
  assert.deepEqual(
    grouped.stale.map((s) => s.id),
    ['s5']
  );
});

test('focus filter keeps one workspace', () => {
  const sessions = [
    {
      id: 's1',
      state: 'working',
      workspace: 'ws-acme',
      archived: false,
      last_event_at: '2026-01-01T00:10:00Z',
      title: 'demo-acme',
    },
    {
      id: 's2',
      state: 'needs_you',
      workspace: 'ws-personal',
      archived: false,
      last_event_at: '2026-01-01T00:12:00Z',
      title: 'demo-personal',
    },
    {
      id: 's3',
      state: 'idle',
      expand: { project: { workspace: 'ws-acme', archived: false } },
      last_event_at: '2026-01-01T00:08:00Z',
      title: 'demo-acme-2',
    },
  ];

  const grouped = columns(sessions, { workspace: 'ws-acme' });
  assert.deepEqual(
    grouped.working.map((s) => s.id),
    ['s1']
  );
  assert.deepEqual(
    grouped.idle.map((s) => s.id),
    ['s3']
  );
  assert.deepEqual(grouped.needs_you, []);
  assert.deepEqual(grouped.stale, []);
});

test('ageLabel', () => {
  assert.equal(
    ageLabel('2026-01-01T00:00:00Z', Date.parse('2026-01-01T00:12:00Z')),
    '12m'
  );
  assert.equal(
    ageLabel('2026-01-01 00:00:00.000Z', Date.parse('2026-01-01T03:00:00Z')),
    '3h'
  );
  assert.equal(
    ageLabel('2026-01-01T00:00:00Z', Date.parse('2026-01-03T04:00:00Z')),
    '2d'
  );
});

test('renders text not html', () => {
  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const el = renderCard(doc, {
    id: 's-xss',
    projectId: 'p-xss',
    state: 'needs_you',
    title: '<img src=x onerror=alert(1)>',
    goal: '<script>alert(1)</script>',
    status: '<b>hi</b>',
    question: '<svg onload=alert(1)>',
    workspaceName: '<i>Acme</i>',
    machine: '<iframe src=x></iframe>',
    harness: 'claude-code',
    last_event_at: '2026-01-01T00:00:00Z',
    now: Date.parse('2026-01-01T00:05:00Z'),
  });

  assert.equal(el.querySelector('img'), null);
  assert.equal(el.querySelector('script'), null);
  assert.equal(el.querySelector('svg'), null);
  assert.equal(el.querySelector('b'), null);
  assert.equal(el.querySelector('i'), null);
  assert.equal(el.querySelector('iframe'), null);

  const text = el.textContent;
  assert.ok(text.includes('<img src=x onerror=alert(1)>'));
  assert.ok(text.includes('<script>alert(1)</script>'));
  assert.ok(text.includes('<b>hi</b>'));
  assert.ok(text.includes('<svg onload=alert(1)>'));
  assert.ok(text.includes('<i>Acme</i>'));
  assert.ok(text.includes('<iframe src=x></iframe>'));
});

test('enrollCommands returns OS-specific install, cote init, add, and prompt per harness', () => {
  const harnesses = ['antigravity', 'claude-code', 'codex'];
  for (const h of harnesses) {
    const unixCmds = enrollCommands('https://cote.example.com/', h);
    assert.equal(unixCmds.harness, h);
    assert.equal(unixCmds.os, 'unix');
    assert.ok(unixCmds.install.includes('brew install fivationhq/tap/cote'));
    assert.ok(unixCmds.install.includes('agentcote/releases/latest/download/install.sh'));
    assert.equal(
      unixCmds.init,
      `cote init --url https://cote.example.com --harness ${h}`
    );
    assert.equal(
      unixCmds.add,
      'cote add --title "Demo App" --goal "Project goal" --status "Initial setup"'
    );
    assert.equal(unixCmds.smoke, 'cote doctor --smoke');
    assert.equal(unixCmds.scan, 'cote scan --register ~/code');
    assert.equal(
      unixCmds.prompt,
      'Set up AgentCote and register this project using the project-ops skill'
    );

    const winCmds = enrollCommands('https://cote.example.com/', h, 'windows');
    assert.equal(winCmds.harness, h);
    assert.equal(winCmds.os, 'windows');
    assert.ok(winCmds.install.includes('agentcote/releases/latest/download/install.ps1'));
    assert.equal(
      winCmds.init,
      `cote init --url https://cote.example.com --harness ${h}`
    );
    assert.equal(winCmds.add, unixCmds.add);
    assert.equal(winCmds.prompt, unixCmds.prompt);
  }

  const fallback = enrollCommands('https://cote.example.com/', 'opencode');
  assert.equal(fallback.harness, 'claude-code');
  assert.equal(
    fallback.init,
    'cote init --url https://cote.example.com --harness claude-code'
  );
});

test('renderChecklist renders done, missing, optional, and text not html', () => {
  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const list = renderChecklist(doc, [
    {
      id: 'owner',
      label: 'Owner account',
      ok: true,
      required: true,
      detail: 'Owner account configured',
      action: null,
    },
    {
      id: 'nodes',
      label: 'Enrolled nodes',
      ok: false,
      required: true,
      detail: 'Enroll a machine with `hub enroll`',
      action: { label: 'Enroll node', route: '#/enroll' },
    },
    {
      id: 'xss_opt',
      label: '<img src=x onerror=alert(1)>',
      ok: false,
      required: false,
      detail: '<script>alert(1)</script>',
      action: { label: '<b>Unsafe</b>', route: 'javascript:alert(1)' },
    },
  ]);

  assert.equal(list.querySelector('img'), null);
  assert.equal(list.querySelector('script'), null);
  assert.equal(list.querySelector('b'), null);

  const items = list.querySelectorAll('li');
  assert.equal(items.length, 3);
  assert.ok(items[0].textContent.includes('✓'));
  assert.ok(items[0].textContent.includes('Owner account'));
  assert.ok(items[1].textContent.includes('○'));
  const enrollLink = items[1].querySelector('a');
  assert.ok(enrollLink);
  assert.equal(enrollLink.getAttribute('href'), '#/enroll');
  assert.equal(enrollLink.textContent, 'Enroll node');

  assert.ok(items[2].textContent.includes('Optional'));
  assert.ok(items[2].textContent.includes('<img src=x onerror=alert(1)>'));
  assert.ok(items[2].textContent.includes('<script>alert(1)</script>'));
  assert.equal(items[2].querySelector('a'), null, 'non-hash action route must not render a link');
});

test('parseHashQuery parses path and query params cleanly', () => {
  assert.deepEqual(parseHashQuery('#/enroll?code=ABCD-EFGH'), {
    path: '/enroll',
    query: { code: 'ABCD-EFGH' },
  });
  assert.deepEqual(parseHashQuery('#/enroll?code=ABCD-EFGH&note=hello%20world'), {
    path: '/enroll',
    query: { code: 'ABCD-EFGH', note: 'hello world' },
  });
  assert.deepEqual(parseHashQuery('#/nodes'), {
    path: '/nodes',
    query: {},
  });
  assert.deepEqual(parseHashQuery(''), {
    path: '/',
    query: {},
  });
});

test('idleProjects excludes active sessions and archived projects, sorts by title, respects workspace', () => {
  const projects = [
    { id: 'p1', workspace: 'ws-acme', title: 'demo-zebra', archived: false },
    { id: 'p2', workspace: 'ws-acme', title: 'demo-alpha', archived: false },
    { id: 'p3', workspace: 'ws-acme', title: 'demo-active', archived: false },
    { id: 'p4', workspace: 'ws-acme', title: 'demo-archived', archived: true },
    { id: 'p5', workspace: 'ws-personal', title: 'demo-beta', archived: false },
  ];
  const sessions = [
    { id: 's1', project: 'p3', state: 'working' },
    { id: 's2', project: 'p2', state: 'ended' },
  ];

  const allIdle = idleProjects(projects, sessions, {});
  assert.deepEqual(
    allIdle.map((p) => p.id),
    ['p2', 'p5', 'p1']
  );

  const acmeIdle = idleProjects(projects, sessions, { workspace: 'ws-acme' });
  assert.deepEqual(
    acmeIdle.map((p) => p.id),
    ['p2', 'p1']
  );

  const allArch = archivedProjects(projects, {});
  assert.deepEqual(
    allArch.map((p) => p.id),
    ['p4']
  );

  const personalArch = archivedProjects(projects, { workspace: 'ws-personal' });
  assert.deepEqual(personalArch, []);
});

test('renderIdleProjectCard renders text not html', () => {
  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const el = renderIdleProjectCard(doc, {
    id: 'p-xss',
    title: '<img src=x onerror=alert(1)>',
    goal: '<script>alert(1)</script>',
    status: '<svg onload=alert(1)>',
    env: 'prod',
    expand: { workspace: { name: '<b>Acme</b>', color: '#2563eb' } },
  });

  assert.equal(el.querySelector('img'), null);
  assert.equal(el.querySelector('script'), null);
  assert.equal(el.querySelector('svg'), null);
  assert.equal(el.querySelector('b'), null);

  const text = el.textContent;
  assert.ok(text.includes('<img src=x onerror=alert(1)>'));
  assert.ok(text.includes('<script>alert(1)</script>'));
  assert.ok(text.includes('<svg onload=alert(1)>'));
  assert.ok(text.includes('<b>Acme</b>'));
  const link = el.querySelector('a');
  assert.ok(link);
  assert.equal(link.getAttribute('href'), '#/p/p-xss');
});

test('planEnrollWorkspaces partitions requested workspaces and prechecks all when omitted', () => {
  const existing = [
    { id: 'ws-1', name: 'Personal' },
    { id: 'ws-2', name: 'Acme' },
  ];

  const withParam = planEnrollWorkspaces(existing, 'Personal, Globex, acme, globex, , Initech');
  assert.deepEqual(withParam.precheckedIds, ['ws-1', 'ws-2']);
  assert.deepEqual(withParam.toCreate, ['Globex', 'Initech']);

  const subsetParam = planEnrollWorkspaces(existing, 'Acme');
  assert.deepEqual(subsetParam.precheckedIds, ['ws-2']);
  assert.deepEqual(subsetParam.toCreate, []);

  const emptyParam = planEnrollWorkspaces(existing, '');
  assert.deepEqual(emptyParam.precheckedIds, ['ws-1', 'ws-2']);
  assert.deepEqual(emptyParam.toCreate, []);

  const undefParam = planEnrollWorkspaces(existing, undefined);
  assert.deepEqual(undefParam.precheckedIds, ['ws-1', 'ws-2']);
  assert.deepEqual(undefParam.toCreate, []);
});

test('groupNodes groups by machine and harness with counts and deterministic order', () => {
  const wsById = {
    'ws-p': { id: 'ws-p', name: 'Personal', color: '#2F8F74' },
    'ws-a': { id: 'ws-a', name: 'Acme', color: '#C98A12' },
  };
  const nodes = [
    {
      id: 'n1',
      machine: 'demo-laptop',
      harness: 'claude-code',
      workspace: 'ws-p',
      revoked: false,
      last_seen: '2026-01-01T00:10:00Z',
    },
    {
      id: 'n2',
      machine: 'demo-laptop',
      harness: 'claude-code',
      workspace: 'ws-a',
      revoked: true,
      last_seen: '2026-01-01T00:05:00Z',
    },
    {
      id: 'n3',
      machine: 'demo-desktop',
      harness: 'antigravity',
      workspace: 'ws-a',
      revoked: false,
      last_seen: '2026-01-01T00:20:00Z',
    },
  ];

  const groups = groupNodes(nodes, wsById);
  assert.equal(groups.length, 2);
  assert.equal(groups[0].machine, 'demo-desktop');
  assert.equal(groups[0].harness, 'antigravity');
  assert.equal(groups[0].activeCount, 1);
  assert.equal(groups[0].revokedCount, 0);

  assert.equal(groups[1].machine, 'demo-laptop');
  assert.equal(groups[1].harness, 'claude-code');
  assert.equal(groups[1].activeCount, 1);
  assert.equal(groups[1].revokedCount, 1);
  assert.equal(groups[1].nodes.length, 2);
  assert.equal(groups[1].nodes[0].workspaceName, 'Personal');
  assert.equal(groups[1].nodes[1].workspaceName, 'Acme');
});

test('renderNodeGroup renders text not html', () => {
  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const groups = groupNodes(
    [
      {
        id: 'n-xss',
        machine: '<img src=x onerror=alert(1)>',
        harness: 'claude-code',
        workspace: 'ws-xss',
        revoked: false,
        last_seen: '2026-01-01T00:00:00Z',
      },
    ],
    {
      'ws-xss': { id: 'ws-xss', name: '<script>alert(1)</script>', color: '#2F8F74' },
    }
  );

  const el = renderNodeGroup(doc, groups[0], {
    now: Date.parse('2026-01-01T00:05:00Z'),
  });

  assert.equal(el.querySelector('img'), null);
  assert.equal(el.querySelector('script'), null);
  assert.ok(el.textContent.includes('<img src=x onerror=alert(1)>'));
  assert.ok(el.textContent.includes('<script>alert(1)</script>'));
  assert.ok(el.textContent.includes('Revoke all'));
});

test('formatRecoveryCodesText formats origin, warning, and all codes', () => {
  const codes = ['AAAA-BBBB', 'CCCC-DDDD', 'EEEE-FFFF'];
  const text = formatRecoveryCodesText(codes, 'https://cote.example.com/');
  assert.ok(text.includes('AgentCote'));
  assert.ok(text.includes('https://cote.example.com'));
  assert.ok(/single-use|one-time/i.test(text));
  assert.ok(text.includes('1. AAAA-BBBB'));
  assert.ok(text.includes('2. CCCC-DDDD'));
  assert.ok(text.includes('3. EEEE-FFFF'));
});

test('columns deduplicates sessions sharing the same (project, node) and keeps distinct nodes separate', () => {
  const sessions = [
    {
      id: 's-old',
      project: 'p1',
      node: 'n1',
      state: 'working',
      workspace: 'ws-personal',
      last_event_at: '2026-01-01T00:05:00Z',
    },
    {
      id: 's-new',
      project: 'p1',
      node: 'n1',
      state: 'working',
      workspace: 'ws-personal',
      last_event_at: '2026-01-01T00:10:00Z',
    },
    {
      id: 's-other-node',
      project: 'p1',
      node: 'n2',
      state: 'working',
      workspace: 'ws-personal',
      last_event_at: '2026-01-01T00:08:00Z',
    },
    {
      id: 's-needs',
      project: 'p2',
      node: 'n1',
      state: 'needs_you',
      workspace: 'ws-personal',
      last_event_at: '2026-01-01T00:02:00Z',
    },
    {
      id: 's-working-p2',
      project: 'p2',
      node: 'n1',
      state: 'working',
      workspace: 'ws-personal',
      last_event_at: '2026-01-01T00:12:00Z',
    },
  ];
  const grouped = columns(sessions);
  assert.deepEqual(
    grouped.working.map((s) => s.id),
    ['s-new', 's-other-node']
  );
  assert.equal(grouped.working[0].extraSessions, 1);
  assert.equal(grouped.working[1].extraSessions, 0);
  // needs_you outranks working for same (p2, n1)
  assert.deepEqual(
    grouped.needs_you.map((s) => s.id),
    ['s-needs']
  );
  assert.equal(grouped.needs_you[0].extraSessions, 1);
});

test('columns shows every session that needs you, also in the same project on the same machine', () => {
  const s = (id, state) => ({ id, project: 'p1', node: 'n1', state, last_event_at: '2026-01-01T00:00:00Z' });
  const grouped = columns([s('a', 'needs_you'), s('b', 'needs_you'), s('c', 'working'), s('d', 'idle')]);
  assert.deepEqual(grouped.needs_you.map((x) => x.id).sort(), ['a', 'b']);
  // The other two are counted once.
  assert.deepEqual(grouped.needs_you.map((x) => x.extraSessions), [2, 0]);
  assert.equal(grouped.working.length + grouped.idle.length, 0);
});

test('renderCard renders P2 reply chips, delivery badges, cancel, history, and steer safely', () => {
  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const calls = [];
  const el = renderCard(
    doc,
    {
      id: 's-p2',
      projectId: 'p-p2',
      state: 'needs_you',
      title: 'demo-api',
      question: 'Which split?',
      questionKind: 'question',
      requestId: 'req-1',
      options: ['<img src=x onerror=alert(1)>', 'Validation'],
      messages: [
        { id: 'm1', kind: 'instruct', body: 'Run tests', status: 'queued' },
        { id: 'm2', kind: 'answer', body: 'Use held-out', status: 'ambiguous' },
      ],
      last_event_at: '2026-01-01T00:00:00Z',
      now: Date.parse('2026-01-01T00:05:00Z'),
    },
    {
      onAnswer: (payload) => calls.push(['answer', payload]),
      onSend: (payload) => calls.push(['send', payload]),
      onCancelMessage: (id) => calls.push(['cancel', id]),
    }
  );

  assert.equal(el.querySelector('img'), null);
  const chips = el.querySelectorAll('button.chip--action');
  assert.equal(chips.length, 2);
  assert.equal(chips[0].textContent, '<img src=x onerror=alert(1)>');

  // Both ways to answer name the project and question that were on the card.
  const expect = { project_id: 'p-p2', request_id: 'req-1' };
  chips[1].click();
  const replyForm = el.querySelector('input[aria-label="Reply to question"]').closest('form');
  replyForm.querySelector('input').value = 'Both';
  replyForm.dispatchEvent(new doc.defaultView.Event('submit', { cancelable: true }));
  assert.deepEqual(calls.map(([k, p]) => [k, p.body, p.expect]), [
    ['answer', 'Validation', expect],
    ['answer', 'Both', expect],
  ]);

  assert.ok(el.textContent.includes('1 queued'));
  assert.ok(el.textContent.includes('1 ambiguous'));
  assert.ok(el.textContent.includes('Cancel'));
  const historyLink = el.querySelector('a[href="#/p/p-p2?tab=history"].card__action-link');
  assert.ok(historyLink);
  assert.equal(historyLink.textContent, 'History');
  assert.ok(el.textContent.includes('Steer'));
  assert.ok(el.textContent.includes('Edit queue'));
});

test('renderPendingQueue renders safe edit/cancel controls for queued and read-only for leased', () => {
  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  let edited = null;
  let cancelled = null;
  const list = renderPendingQueue(
    doc,
    [
      { id: 'm2', seq: 2, kind: 'instruct', status: 'queued', body: '<b>Updated plan</b>' },
      { id: 'm1', seq: 1, kind: 'instruct', status: 'leased', body: 'Already running' },
    ],
    {
      onEditMessage: (id, body) => {
        edited = { id, body };
      },
      onCancelMessage: (id) => {
        cancelled = id;
      },
    }
  );

  assert.ok(list);
  assert.equal(list.querySelector('b'), null);
  const items = list.querySelectorAll('.queue-item');
  assert.equal(items.length, 2);
  // Sorted by seq ascending: #1 (leased) first, #2 (queued) second
  assert.ok(items[0].textContent.includes('leased (in flight)'));
  assert.equal(items[0].querySelectorAll('button').length, 0);
  assert.ok(items[1].textContent.includes('<b>Updated plan</b>'));

  const buttons = Array.from(items[1].querySelectorAll('button'));
  const editBtn = buttons.find((b) => b.textContent === 'Edit');
  const saveBtn = buttons.find((b) => b.textContent === 'Save');
  const cancelBtn = buttons.find((b) => b.textContent === 'Cancel');
  assert.ok(editBtn && saveBtn && cancelBtn);

  editBtn.click();
  const input = items[1].querySelector('input');
  input.value = 'Revised instruction';
  saveBtn.click();
  assert.deepEqual(edited, { id: 'm2', body: 'Revised instruction' });

  cancelBtn.click();
  assert.equal(cancelled, 'm2');
});

test('mergeTimeline merges events and owner messages with session metadata and filterTimeline filters noise', () => {
  const sessionsById = {
    s1: {
      id: 's1',
      harness_session_id: 'cc-sess-1',
      expand: { node: { machine: 'demo-mbp', harness: 'claude-code' } },
    },
  };
  const events = [
    {
      id: 'e1',
      session: 's1',
      type: 'status',
      at: '2026-01-01 10:00:00.000Z',
      payload: { text: 'Initial build green' },
    },
    {
      id: 'e2',
      session: 's1',
      type: 'question',
      at: '2026-01-01 10:10:00.000Z',
      payload: { text: 'Deploy now?', options: ['Yes', 'No'] },
    },
    {
      id: 'e3',
      session: 's1',
      type: 'heartbeat',
      at: '2026-01-01 10:12:00.000Z',
      payload: { tool: 'Bash' },
    },
    {
      id: 'e4',
      session: 's1',
      type: 'turn.end',
      at: '2026-01-01 10:13:00.000Z',
      payload: {},
    },
  ];
  const messages = [
    {
      id: 'm1',
      session: 's1',
      kind: 'answer',
      body: 'Yes, deploy to staging',
      choice: 'Yes',
      origin: 'web',
      seq: 1,
      status: 'acked',
      expires: '2026-01-02 10:05:00.000Z',
    },
    {
      id: 'm2',
      session: 's1',
      kind: 'instruct',
      body: 'Run smoke test after deploy',
      origin: 'web',
      seq: 2,
      status: 'queued',
      expires: '2026-01-02 10:15:00.000Z',
    },
  ];

  const items = mergeTimeline(events, messages, sessionsById);
  assert.equal(items.length, 6);
  assert.deepEqual(
    items.map((i) => i.id),
    ['m2', 'e4', 'e3', 'e2', 'm1', 'e1']
  );
  assert.equal(items[0].badge, 'owner: instruct');
  assert.equal(items[0].deliveryStatus, 'queued');
  assert.equal(items[0].nodeLabel, 'demo-mbp · claude-code');
  assert.equal(items[1].fallbackSummary, 'Turn completed (idle)');
  assert.equal(items[2].fallbackSummary, 'Tool activity: Bash');
  assert.equal(items[3].badge, 'question');
  assert.equal(items[3].text, 'Deploy now?');
  assert.equal(items[4].text, '[Yes] Yes, deploy to staging');

  const updatesOnly = filterTimeline(items, 'updates');
  assert.deepEqual(
    updatesOnly.map((i) => i.id),
    ['m2', 'e2', 'm1', 'e1']
  );
  assert.equal(filterTimeline(items, 'all').length, 6);
});

test('detectInstallMode identifies standalone, native prompt, iOS Safari, and unsupported', () => {
  assert.equal(
    detectInstallMode({ isStandalone: true, hasBeforeInstallPrompt: true, userAgent: 'iPhone Safari' }),
    'installed'
  );
  assert.equal(
    detectInstallMode({ isStandalone: false, hasBeforeInstallPrompt: true, userAgent: 'Android Chrome' }),
    'prompt'
  );
  assert.equal(
    detectInstallMode({
      isStandalone: false,
      hasBeforeInstallPrompt: false,
      userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1',
    }),
    'ios'
  );
  assert.equal(
    detectInstallMode({
      isStandalone: false,
      hasBeforeInstallPrompt: false,
      userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/120.0.0.0 Safari/537.36',
    }),
    'none'
  );
});

test('redactDebugText scrubs Bearer, JWT, node tokens, query secrets, and JSON passwords', () => {
  const fakeJwt = ['eyJhbGciOi' + 'JIUzI1NiJ9', 'eyJzdWIiOi' + 'IxMjM0NTY3ODkwIn0', 'signature_part_abcdef'].join('.');
  const fakeNodeTok = 'nt_' + 'abcdef123456' + '7890abcdef';
  const sample = [
    'Authorization: Bearer supersecret_bearer_token_12345',
    `JWT ${fakeJwt}`,
    `X-Cote-Node-Token: ${fakeNodeTok}`,
    'COTE_NODE_TOKEN=cote_secretvalue1234567890',
    'https://hub.example.com/#/login?qr=qr_secret_999&token=abc123',
    '{"password":"my-password","totp_secret":"BASE32SECRET","recovery_codes":["AAAA-BBBB"]}',
  ].join('\n');

  const redacted = redactDebugText(sample);
  assert.ok(!redacted.includes('supersecret_bearer_token_12345'));
  assert.ok(!redacted.includes('signature_part_abcdef'));
  assert.ok(!redacted.includes('nt_abcdef1234567890abcdef'));
  assert.ok(!redacted.includes('cote_secretvalue1234567890'));
  assert.ok(!redacted.includes('qr_secret_999'));
  assert.ok(!redacted.includes('my-password'));
  assert.ok(!redacted.includes('BASE32SECRET'));
  assert.ok(!redacted.includes('AAAA-BBBB'));
  assert.ok(redacted.includes('[REDACTED]'));
  assert.ok(redacted.includes('[REDACTED_JWT]'));
});

test('formatDebugReport outputs valid redacted JSON snapshot', () => {
  const report = formatDebugReport({
    generatedAt: '2026-01-01T00:00:00Z',
    clientInfo: { theme: 'dark', standalone_pwa: true },
    serverDebug: { server_version: '1.2.3', token: 'secret-token-should-redact' },
    logs: [{ ts: '2026-01-01T00:00:00Z', level: 'info', source: 'sse', message: 'Bearer abcdefgh12345678' }],
  });
  assert.ok(!report.includes('secret-token-should-redact'));
  assert.ok(!report.includes('abcdefgh12345678'));
  const parsed = JSON.parse(report);
  assert.equal(parsed.generated_at, '2026-01-01T00:00:00Z');
  assert.equal(parsed.client.theme, 'dark');
  assert.equal(parsed.server.server_version, '1.2.3');
  assert.equal(parsed.server.token, '[REDACTED]');
});

test('FAQ_ITEMS and filterFaqItems cover core topics and filter case-insensitively', () => {
  assert.ok(FAQ_ITEMS.length >= 8);
  assert.equal(filterFaqItems(FAQ_ITEMS, '').length, FAQ_ITEMS.length);

  const qrMatches = filterFaqItems(FAQ_ITEMS, 'iPhone');
  assert.ok(qrMatches.some((item) => item.id === 'mobile-qr-login'));

  const queuedMatches = filterFaqItems(FAQ_ITEMS, 'cote inbox');
  assert.ok(queuedMatches.some((item) => item.id === 'queued-steering'));

  const debugMatches = filterFaqItems(FAQ_ITEMS, 'hook-test');
  assert.ok(debugMatches.some((item) => item.id === 'debugging-mode'));

  assert.equal(filterFaqItems(FAQ_ITEMS, 'nonexistent-xyz-999').length, 0);
});

test('isSafeHttpUrl, sanitizeLinks, and sanitizeTags reject unsafe schemes and deduplicate tags', () => {
  assert.equal(isSafeHttpUrl('https://github.com/org/repo'), true);
  assert.equal(isSafeHttpUrl('http://localhost:3000/docs'), true);
  assert.equal(isSafeHttpUrl('javascript:alert(1)'), false);
  assert.equal(isSafeHttpUrl('data:text/html,<script>alert(1)</script>'), false);
  assert.equal(isSafeHttpUrl('ftp://example.com'), false);
  assert.equal(isSafeHttpUrl(''), false);

  const links = sanitizeLinks([
    { label: 'GitHub', url: 'https://github.com/example/repo' },
    { label: 'Bad', url: 'javascript:alert(1)' },
    { label: '', url: 'https://docs.example.com/guide' },
  ]);
  assert.deepEqual(links, [
    { label: 'GitHub', url: 'https://github.com/example/repo' },
    { label: 'docs.example.com', url: 'https://docs.example.com/guide' },
  ]);

  assert.deepEqual(sanitizeTags(' #backend, ML, backend , , urgent '), ['backend', 'ML', 'urgent']);
});

test('columns and idleProjects sort pinned items first and filter by search query and harness', () => {
  const sessions = [
    {
      id: 's1',
      state: 'working',
      workspace: 'ws-1',
      harness: 'claude-code',
      title: 'Alpha API',
      status: 'Running tests',
      tags: ['backend'],
      pinned: false,
      last_event_at: '2026-01-01T00:20:00Z',
    },
    {
      id: 's2',
      state: 'working',
      workspace: 'ws-1',
      harness: 'antigravity',
      title: 'Beta Web',
      status: 'Deploying UI',
      tags: ['frontend', 'urgent'],
      pinned: true,
      last_event_at: '2026-01-01T00:10:00Z',
    },
    {
      id: 's3',
      state: 'stale',
      workspace: 'ws-1',
      harness: 'codex',
      title: 'Gamma CLI',
      status: 'Idle build',
      tags: ['cli'],
      pinned: false,
      last_event_at: '2026-01-01T00:05:00Z',
    },
  ];

  // Pinned s2 sorts ahead of newer s1
  const all = columns(sessions, {});
  assert.deepEqual(
    all.working.map((s) => s.id),
    ['s2', 's1']
  );

  // Harness filter
  const onlyClaude = columns(sessions, { harness: 'claude-code' });
  assert.deepEqual(
    onlyClaude.working.map((s) => s.id),
    ['s1']
  );
  assert.deepEqual(onlyClaude.stale, []);

  // Search query matches tag
  const byTag = columns(sessions, { query: 'urgent' });
  assert.deepEqual(
    byTag.working.map((s) => s.id),
    ['s2']
  );

  // idleProjects sorts pinned first and respects query
  const projects = [
    { id: 'p1', workspace: 'ws-1', title: 'Alpha', pinned: false, tags: ['ops'] },
    { id: 'p2', workspace: 'ws-1', title: 'Zeta', pinned: true, tags: ['ml'] },
  ];
  const idleAll = idleProjects(projects, [], {});
  assert.deepEqual(
    idleAll.map((p) => p.id),
    ['p2', 'p1']
  );
  const idleFiltered = idleProjects(projects, [], { query: 'ml' });
  assert.deepEqual(
    idleFiltered.map((p) => p.id),
    ['p2']
  );
});

test('renderCard renders pin, node mode, CLI version, tags, safe links, quick-steer chips, and end session', () => {
  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const events = [];
  const card = renderCard(
    doc,
    {
      id: 's-stale',
      projectId: 'p1',
      state: 'stale',
      title: 'Demo Repo',
      pinned: true,
      nodeMode: 'control',
      cliVersion: 'v0.9.0',
      tags: ['backend'],
      links: [
        { label: 'Repo', url: 'https://github.com/org/repo' },
        { label: 'Evil', url: 'javascript:alert(1)' },
      ],
      last_event_at: '2026-01-01T00:00:00Z',
      now: Date.parse('2026-01-01T01:00:00Z'),
    },
    {
      quickPrompts: ['Run tests', 'Post status'],
      onTogglePin: (pid, next) => events.push(['pin', pid, next]),
      onSend: (payload) => events.push(['send', payload.body]),
      onEndSession: (sid) => events.push(['end', sid]),
    }
  );

  assert.ok(card.textContent.includes('control'));
  assert.ok(card.textContent.includes('v0.9.0'));
  assert.ok(card.textContent.includes('#backend'));
  const extLinks = card.querySelectorAll('a.link-chip');
  assert.equal(extLinks.length, 1);
  assert.equal(extLinks[0].getAttribute('href'), 'https://github.com/org/repo');
  assert.equal(extLinks[0].getAttribute('rel'), 'noopener noreferrer');

  const pinBtn = card.querySelector('button.card__pin');
  assert.ok(pinBtn);
  pinBtn.click();
  assert.deepEqual(events[0], ['pin', 'p1', false]);

  const quickChips = card.querySelectorAll('button.chip--quick');
  assert.equal(quickChips.length, 2);
  quickChips[0].click();
  assert.deepEqual(events[1], ['send', 'Run tests']);

  const endBtn = Array.from(card.querySelectorAll('button')).find(
    (b) => b.textContent === 'End session'
  );
  assert.ok(endBtn);
  // First click only opens inline confirmation, does not end session yet
  endBtn.click();
  assert.equal(events.length, 2);
  assert.equal(endBtn.hidden, true);

  // Cancel restores the button without ending
  const cancelBtn = Array.from(card.querySelectorAll('button')).find(
    (b) => b.textContent === 'Cancel'
  );
  assert.ok(cancelBtn);
  cancelBtn.click();
  assert.equal(events.length, 2);
  assert.equal(endBtn.hidden, false);

  // Second click + Confirm end actually ends the session
  endBtn.click();
  const confirmBtn = Array.from(card.querySelectorAll('button')).find(
    (b) => b.textContent === 'Confirm end'
  );
  assert.ok(confirmBtn);
  confirmBtn.click();
  assert.deepEqual(events[2], ['end', 's-stale']);
});

test('Ed25519 crypto.js matches Go signing_test.go known-answer vector byte-for-byte', async () => {
  const seed = hexToBytes('0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f20');
  const kp = await importSeedKeyPair(seed);
  assert.equal(kp.publicKeyB64, 'ebVWLo_mVPlAeLES6KmLp5AfhTrmlb7X4OORC60ElmQ');
  assert.equal(kp.keyId, '65B60673D6ED884B');

  const sig = await signControlMessage(seed, {
    session_id: 'sess-vector-1',
    kind: 'instruct',
    body: 'Run unit tests\nwith coverage',
    choice: '',
    nonce: '00112233445566778899aabbccddeeff',
    nowSec: 1700000000,
    ttlSec: 86400,
  });
  assert.equal(sig.sig_version, 'v1');
  assert.equal(sig.sig_key_id, '65B60673D6ED884B');
  assert.equal(
    sig.signature,
    '9AuLv-K2qDPtvAHpeMWUMKJuP9tC8DX06iWCA3cA7qI5nSsXgPOE5LygcVFZ_nn01sl_hcSxHPlHxpPNNdzKAA'
  );

  const ok = await verifyControlMessage(
    kp.publicKeyB64,
    kp.keyId,
    {
      session_id: 'sess-vector-1',
      kind: 'instruct',
      body: 'Run unit tests\nwith coverage',
      choice: '',
      ...sig,
    },
    1700000100
  );
  assert.equal(ok, true);

  const tampered = await verifyControlMessage(
    kp.publicKeyB64,
    kp.keyId,
    {
      session_id: 'sess-vector-1',
      kind: 'instruct',
      body: 'tampered',
      choice: '',
      ...sig,
    },
    1700000100
  );
  assert.equal(tampered, false);

  // Encrypted backup round-trip + wrong passphrase rejection
  const backup = await encryptSigningBackup(seed, 'strong-backup-pass');
  const restored = await decryptSigningBackup(backup, 'strong-backup-pass');
  assert.equal(restored.publicKeyB64, kp.publicKeyB64);
  assert.equal(restored.keyId, kp.keyId);
  await assert.rejects(() => decryptSigningBackup(backup, 'wrong-passphrase'));
});

test('renderPendingQueue and mergeTimeline show explicit Signed and Unsigned status', () => {
  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const list = renderPendingQueue(
    doc,
    [
      {
        id: 'm1',
        kind: 'instruct',
        body: 'Signed instruction',
        status: 'queued',
        seq: 1,
        sig_version: 'v1',
        sig_key_id: '65B60673D6ED884B',
        signature: 'abc',
      },
      {
        id: 'm2',
        kind: 'instruct',
        body: 'Unsigned instruction',
        status: 'queued',
        seq: 2,
      },
    ],
    { hubSigningEnabled: true }
  );
  assert.ok(list);
  const text = list.textContent;
  assert.ok(text.includes('Signed'));
  assert.ok(text.includes('Unsigned'));

  const tl = mergeTimeline(
    [],
    [
      {
        id: 'm1',
        kind: 'instruct',
        body: 'Signed msg',
        status: 'acked',
        sig_version: 'v1',
        sig_key_id: '65B60673D6ED884B',
        signature: 'abc',
        created: '2026-01-01T00:00:00Z',
      },
      {
        id: 'm2',
        kind: 'instruct',
        body: 'Unsigned msg',
        status: 'acked',
        created: '2026-01-01T00:01:00Z',
      },
    ],
    {}
  );
  assert.equal(tl[0].signed, false);
  assert.equal(tl[1].signed, true);
  assert.equal(tl[1].sigKeyId, '65B60673D6ED884B');
});

test('formatSessionRemaining decodes JWT exp and flags <24h as expiringSoon', () => {
  const makeJwt = (expSec) => {
    const header = Buffer.from(JSON.stringify({ alg: 'HS256', typ: 'JWT' })).toString('base64url');
    const payload = Buffer.from(JSON.stringify({ exp: expSec })).toString('base64url');
    return `${header}.${payload}.sig`;
  };
  const nowMs = Date.parse('2026-01-01T00:00:00Z');
  const sixDays = formatSessionRemaining(makeJwt(Math.floor(nowMs / 1000) + 6 * 86400 + 5 * 3600), nowMs);
  assert.equal(sixDays.valid, true);
  assert.equal(sixDays.label, '6d 5h left');
  assert.equal(sixDays.expiringSoon, false);

  const soon = formatSessionRemaining(makeJwt(Math.floor(nowMs / 1000) + 10 * 3600 + 30 * 60), nowMs);
  assert.equal(soon.valid, true);
  assert.equal(soon.label, '10h 30m left');
  assert.equal(soon.expiringSoon, true);

  const expired = formatSessionRemaining(makeJwt(Math.floor(nowMs / 1000) - 60), nowMs);
  assert.equal(expired.valid, false);
  assert.equal(expired.label, 'Expired');

  const bad = formatSessionRemaining('not-a-jwt', nowMs);
  assert.equal(bad.valid, false);
});

test('renderIdleProjectCard exposes Open, Settings, and two-step Delete confirmation', () => {
  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const deleted = [];
  const card = renderIdleProjectCard(
    doc,
    { id: 'proj-idle-1', title: '<Title>', goal: '<Goal>', status: '<Status>' },
    { onDeleteProject: (p, btn, keepHistory) => deleted.push([p.id, keepHistory]) }
  );
  assert.ok(card.querySelector('a[href="#/p/proj-idle-1"]'));
  assert.ok(card.querySelector('a[href="#/p/proj-idle-1?tab=settings"]'));

  const delBtn = Array.from(card.querySelectorAll('button')).find((b) => b.textContent === 'Delete');
  assert.ok(delBtn);
  delBtn.click();
  assert.equal(deleted.length, 0);

  const cancelBtn = Array.from(card.querySelectorAll('button')).find((b) => b.textContent === 'Cancel');
  assert.ok(cancelBtn);
  cancelBtn.click();
  assert.equal(deleted.length, 0);

  delBtn.click();
  const confirmBtn = Array.from(card.querySelectorAll('button')).find(
    (b) => b.textContent === 'Confirm delete'
  );
  assert.ok(confirmBtn);
  confirmBtn.click();
  assert.deepEqual(deleted, [['proj-idle-1', true]]);
  card.querySelector('input[type="checkbox"]').checked = false;
  confirmBtn.disabled = false;
  confirmBtn.click();
  assert.deepEqual(deleted[1], ['proj-idle-1', false]);
});

test('resolveNavSection and resolveAccountTab map all routes and tabs cleanly', () => {
  assert.equal(resolveNavSection('/'), 'board');
  assert.equal(resolveNavSection(''), 'board');
  assert.equal(resolveNavSection('/p/proj-123'), 'board');
  assert.equal(resolveNavSection('#/p/proj-123?tab=history'), 'board');
  assert.equal(resolveNavSection('/nodes'), 'fleet');
  assert.equal(resolveNavSection('/enroll'), 'fleet');
  assert.equal(resolveNavSection('#/enroll?code=ABCD-1234'), 'fleet');
  assert.equal(resolveNavSection('/workspaces'), 'fleet');
  assert.equal(resolveNavSection('/doctor'), 'system');
  assert.equal(resolveNavSection('/help'), 'system');
  assert.equal(resolveNavSection('/account'), 'account');
  assert.equal(resolveNavSection('#/account?tab=security'), 'account');
  assert.equal(resolveNavSection('/login'), '');
  assert.equal(resolveNavSection('/setup/tok-1'), '');
  assert.equal(resolveNavSection('/unknown-path'), 'board');

  assert.equal(NAV_SECTIONS.fleet.tabs.length, 4);
  assert.equal(NAV_SECTIONS.system.tabs.length, 3);
  assert.equal(resolveNavSection('/security'), 'system');

  assert.equal(resolveAccountTab(''), 'session');
  assert.equal(resolveAccountTab('session'), 'session');
  assert.equal(resolveAccountTab('SECURITY'), 'security');
  assert.equal(resolveAccountTab('alerts'), 'alerts');
  assert.equal(resolveAccountTab('app'), 'app');
  assert.equal(resolveAccountTab('bogus'), 'session');
});

test('TOUR_STEPS, evaluateTourProgress, and local-models FAQ work cleanly', () => {
  assert.equal(TOUR_STEPS.length, 6);
  const empty = evaluateTourProgress(null, false);
  assert.equal(empty.isReadyForBoard, false);
  assert.equal(empty.completedCount, 0);

  const partial = evaluateTourProgress({ counts: { workspaces: 2, active_nodes: 1, projects: 0 } }, false);
  assert.equal(partial.hasWorkspaces, true);
  assert.equal(partial.hasNodes, true);
  assert.equal(partial.hasProjects, false);
  assert.equal(partial.completedCount, 2);
  assert.equal(partial.isReadyForBoard, false);

  const ready = evaluateTourProgress({ counts: { workspaces: 3, active_nodes: 2, projects: 4 } }, true);
  assert.equal(ready.isReadyForBoard, true);
  assert.equal(ready.hasSigning, true);
  assert.equal(ready.completedCount, 3);

  const localHits = filterFaqItems(FAQ_ITEMS, 'ollama');
  assert.ok(localHits.some((item) => item.id === 'local-models'));
});

test('the tour and FAQ cover the newer pages, and only link to pages that exist', () => {
  const pages = new Set(
    Object.values(NAV_SECTIONS).flatMap((s) => [s.defaultRoute, ...(s.tabs || []).map((t) => t.href)])
  );
  const faqRoutes = FAQ_ITEMS.flatMap((i) => i.links.map((l) => l.route));
  const tourRoutes = TOUR_EXPLORE.map((e) => e.route);
  for (const r of [...faqRoutes, ...tourRoutes]) assert.ok(pages.has(r.split('?')[0]), `no page at ${r}`);
  for (const r of ['#/portfolio', '#/chat', '#/resources', '#/security']) {
    assert.ok(tourRoutes.includes(r), `${r} is missing from the tour`);
    assert.ok(faqRoutes.includes(r), `${r} is missing from the FAQ`);
  }
  assert.equal(new Set(FAQ_ITEMS.map((i) => i.id)).size, FAQ_ITEMS.length);
  const sidebar = parseHTML(readFileSync(new URL('./index.html', import.meta.url), 'utf8')).document.querySelector('.sidebar');
  for (const r of pages) assert.ok(sidebar.querySelector(`a[href="${r}"]`), `${r} is missing from the sidebar`);
});

test('renderCard shows harness badge in header and isolates per-session status on multi-harness projects', () => {
  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const sharedProj = {
    id: 'proj-shared',
    title: 'Demo Repo',
    goal: 'Ship v1',
    status: 'Status written by Antigravity',
    env: 'dev',
  };

  // Single-session project without last_status falls back to project.status
  const single = renderCard(doc, {
    id: 's-single',
    state: 'idle',
    expand: { project: sharedProj, node: { machine: 'mbp', harness: 'claude-code', mode_cap: 'control' } },
  });
  const singleHarnessBadge = single.querySelector('.card__header .badge--harness');
  assert.ok(singleHarnessBadge);
  assert.equal(singleHarnessBadge.textContent, 'claude-code');
  assert.equal(single.querySelector('.card__status').textContent, 'Status written by Antigravity');

  // Multi-session project: session with its own last_status renders it; sibling without last_status does not bleed project.status
  const agCard = renderCard(
    doc,
    {
      id: 's-ag',
      state: 'idle',
      last_status: 'Antigravity specific status',
      expand: { project: sharedProj, node: { machine: 'mbp', harness: 'antigravity', mode_cap: 'control' } },
    },
    { multiSessionProject: true }
  );
  assert.equal(agCard.querySelector('.card__header .badge--harness').textContent, 'antigravity');
  assert.equal(agCard.querySelector('.card__status').textContent, 'Antigravity specific status');

  const ccCard = renderCard(
    doc,
    {
      id: 's-cc',
      state: 'idle',
      last_status: '',
      expand: { project: sharedProj, node: { machine: 'mbp', harness: 'claude-code', mode_cap: 'control' } },
    },
    { multiSessionProject: true }
  );
  assert.equal(ccCard.querySelector('.card__header .badge--harness').textContent, 'claude-code');
  assert.equal(ccCard.querySelector('.card__status'), null);
});

test('resolveNavSection handles /chat and renderChatMessageRow renders safely with moderation buttons', () => {
  assert.equal(resolveNavSection('/chat'), 'chat');
  assert.equal(resolveNavSection('#/chat?room=r1'), 'chat');
  assert.ok(NAV_SECTIONS.chat);

  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const decisions = [];

  const pendingRow = renderChatMessageRow(
    doc,
    {
      id: 'rm-1',
      sender_type: 'agent',
      sender_label: '<script>alert(1)</script> claude-code@mbp',
      kind: 'ask',
      body: '<img src=x onerror=alert(1)> hello',
      status: 'pending',
      seq: 0,
      at: new Date().toISOString(),
    },
    { onModerate: (id, dec) => decisions.push([id, dec]) }
  );
  assert.ok(pendingRow.className.includes('chat-msg--pending'));
  assert.equal(pendingRow.querySelector('script'), null);
  assert.equal(pendingRow.querySelector('img'), null);
  assert.ok(pendingRow.textContent.includes('<img src=x onerror=alert(1)> hello'));

  const approveBtn = Array.from(pendingRow.querySelectorAll('button')).find((b) =>
    b.textContent.includes('Approve')
  );
  assert.ok(approveBtn);
  approveBtn.click();
  assert.deepEqual(decisions, [['rm-1', 'approve']]);

  const ownerRow = renderChatMessageRow(doc, {
    id: 'rm-2',
    sender_type: 'owner',
    sender_label: 'Owner',
    kind: 'note',
    body: 'Carry on',
    status: 'published',
    seq: 4,
    at: new Date().toISOString(),
  });
  assert.ok(ownerRow.className.includes('chat-msg--owner'));
  assert.equal(ownerRow.querySelectorAll('button').length, 0);
  assert.ok(ownerRow.textContent.includes('#4'));
});

test('cote-room-sig-v1 matches Go signing_test.go known-answer vector byte-for-byte', async () => {
  const seed = new Uint8Array(32);
  for (let i = 0; i < 32; i++) seed[i] = i + 1;
  const kp = await importSeedKeyPair(seed);

  const env = await signRoomApproval(seed, {
    room_id: 'room-1',
    message_id: 'msg-9',
    seq: 4,
    purpose: 'action-approve',
    body: 'Run integration tests',
    nonce: '0123456789abcdef0123456789abcdef',
    nowSec: 1700000000,
    ttlSec: 86400,
  });

  assert.equal(env.sig_version, 'cote-room-sig-v1');
  assert.equal(
    env.signature,
    'Gh3IiFpC0rvyBv4x-TnkrmzDrrxaCkBbRuYblaYi7yZpGd5D9NHsUImpH-v-t5bXNagDJ8F3a0wniCYumAyACA'
  );
  const ok = await verifyRoomApproval(
    kp.publicKeyB64,
    kp.keyId,
    { ...env, room_id: 'room-1', message_id: 'msg-9', seq: 4, purpose: 'action-approve', body: 'Run integration tests' },
    1700000100
  );
  assert.equal(ok, true);
});

test('resolveNavSection handles /resources, formatQuotaReset, isResourceStale, and chat action/mention badges', () => {
  assert.equal(resolveNavSection('/resources'), 'fleet');
  assert.equal(NAV_SECTIONS.fleet.tabs.length, 4);

  const nowMs = Date.parse('2026-12-15T12:00:00Z');
  assert.equal(formatQuotaReset('2026-12-15T15:30:00Z', nowMs), 'Resets in 3h 30m');
  assert.equal(formatQuotaReset('2026-12-15T11:00:00Z', nowMs), 'Reset due');
  assert.equal(isResourceStale('2026-12-15T11:30:00Z', 60, nowMs), false);
  assert.equal(isResourceStale('2026-12-15T10:30:00Z', 60, nowMs), true);

  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const row = renderChatMessageRow(
    doc,
    {
      id: 'act-1',
      sender_type: 'agent',
      sender_label: 'claude-code@mbp · api',
      kind: 'handoff',
      action_status: 'claimed',
      claimed_by_label: 'antigravity@mbp · api',
      mentions: ['mem-1'],
      sig_version: 'cote-room-sig-v1',
      signature: 'sig-abc',
      body: 'Review PR #4',
      status: 'published',
      seq: 7,
      at: '2026-12-15T11:55:00Z',
    },
    { memberLabels: { 'mem-1': 'API (antigravity)' } }
  );
  assert.ok(row.textContent.includes('claimed by antigravity@mbp · api'));
  assert.ok(row.textContent.includes('Signed approval'));
  assert.ok(row.textContent.includes('@API (antigravity)'));
});

test('buildModerationPayload signs action approvals with the loaded key', async () => {
  const calls = [];
  const sign = async (seed, args) => {
    calls.push({ seed, args });
    return { sig_version: 'cote-room-sig-v1', signature: 'X' };
  };
  const out = await buildModerationPayload({
    messageId: 'm1',
    decision: 'approve',
    msg: { kind: 'action', body: 'Run tests' },
    room: { id: 'r1', last_seq: 4 },
    signing: { enabled: true, hubKeyId: 'ABCD', localKey: { seedB64: 'S', keyId: 'abcd' } },
    sign,
  });
  assert.equal(calls.length, 1);
  assert.equal(calls[0].args.seq, 5);
  assert.equal(calls[0].args.purpose, 'action-approve');
  assert.equal(calls[0].args.body, 'Run tests');
  assert.equal(out.seq, 5);
  assert.equal(out.signature, 'X');
  assert.equal(out.decision, 'approve');
});

test('buildModerationPayload refuses when signing is enabled but no matching key', async () => {
  let called = 0;
  const sign = async () => { called++; return {}; };
  for (const localKey of [null, { seedB64: 'S', keyId: 'OTHER' }, { keyId: 'ABCD' }]) {
    await assert.rejects(
      buildModerationPayload({
        messageId: 'm1',
        decision: 'approve',
        msg: { kind: 'action', body: 'x' },
        room: { id: 'r1', last_seq: 4 },
        signing: { enabled: true, hubKeyId: 'ABCD', localKey },
        sign,
      }),
      { message: 'signing_required' }
    );
  }
  assert.equal(called, 0);
});

test('buildModerationPayload sends unsigned when signing is disabled or not an action', async () => {
  const sign = async () => { throw new Error('must not sign'); };
  const key = { seedB64: 'S', keyId: 'abcd' };
  const base = { messageId: 'm1', decision: 'approve', msg: { kind: 'action', body: 'x' }, room: { last_seq: 1 }, sign };
  const a = await buildModerationPayload({ ...base, signing: { enabled: false, hubKeyId: '', localKey: null } });
  assert.equal(a.signature, undefined);
  assert.equal(a.seq, undefined);
  const b = await buildModerationPayload({ ...base, msg: { kind: 'note', body: 'x' }, signing: { enabled: true, hubKeyId: 'abcd', localKey: key } });
  assert.equal(b.signature, undefined);
  const c = await buildModerationPayload({ ...base, decision: 'reject', signing: { enabled: true, hubKeyId: 'abcd', localKey: key } });
  assert.equal(c.signature, undefined);
});

test('buildModerationPayload with the real signer verifies at seq last_seq+1', async () => {
  const seed = new Uint8Array(32);
  for (let i = 0; i < 32; i++) seed[i] = 200 - i;
  const kp = await importSeedKeyPair(seed);
  const out = await buildModerationPayload({
    messageId: 'msg-1',
    decision: 'approve',
    msg: { kind: 'action', body: 'Run integration tests' },
    room: { id: 'room-1', last_seq: 4 },
    signing: { enabled: true, hubKeyId: kp.keyId, localKey: { seedB64: bytesToBase64Url(seed), keyId: kp.keyId } },
    sign: signRoomApproval,
  });
  assert.equal(out.seq, 5);
  const env = { ...out, room_id: 'room-1', message_id: 'msg-1', purpose: 'action-approve', body: 'Run integration tests' };
  assert.equal(await verifyRoomApproval(kp.publicKeyB64, kp.keyId, env), true);
  assert.equal(await verifyRoomApproval(kp.publicKeyB64, kp.keyId, { ...env, seq: 4 }), false);
});

test('resource filters round-trip through the hash query', () => {
  const f = parseResourceFilters(parseHashQuery('#/resources?kind=local_model&q=demo').query);
  assert.equal(f.kind, 'local_model');
  assert.equal(f.machine, '');
  assert.equal(resourceFiltersToQuery(f), 'kind=local_model&q=demo');
  const whole = parseResourceFilters(parseHashQuery('#/resources?kind=local_model&q=demo'));
  assert.equal(resourceFiltersToQuery(whole), 'kind=local_model&q=demo');
  assert.equal(resourceFiltersToQuery(parseResourceFilters({ gone: '1', status: 'idle' })), 'status=idle&gone=1');
  assert.equal(resourceFiltersToQuery(parseResourceFilters({})), '');
});

test('resourceValueLine covers known, owner edit, unknown and exhausted', () => {
  const now = Date.parse('2026-12-16T12:00:00Z');
  const ago = (m) => new Date(now - m * 60000).toISOString();
  const reset = new Date(2026, 11, 16, 18, 0).toISOString();
  assert.equal(
    resourceValueLine({ remaining_known: true, remaining_pct: 62, reset_at: reset, value_source: 'reported', value_updated_at: ago(12) }, now),
    '62% left · resets 18:00 · reported · 12m ago',
  );
  assert.equal(
    resourceValueLine({ remaining_known: false, credits: '84 CU', value_source: 'owner', value_updated_at: ago(120) }, now),
    '84 CU · edited by you · 2h ago',
  );
  assert.equal(
    resourceValueLine({ remaining_known: false, remaining_pct: 0, value_source: 'reported', value_updated_at: ago(5), stale: true }, now),
    'reported · 5m ago · stale',
  );
  assert.equal(
    resourceValueLine({ remaining_known: true, remaining_pct: 0, value_source: 'reported', value_updated_at: ago(5) }, now),
    'exhausted · reported · 5m ago',
  );
});

test('renderResourceRow shows name, value line, sessions and calls onEdit', () => {
  const { document } = parseHTML('<html><body></body></html>');
  const r = { name: 'Claude plan', remaining_known: true, remaining_pct: 62, value_source: 'reported', sessions: [{}, {}, {}] };
  let got = null;
  const row = renderResourceRow(document, r, { onEdit: (x) => { got = x; } });
  assert.match(row.textContent, /Claude plan/);
  assert.match(row.textContent, /62% left/);
  assert.match(row.textContent, /3 sessions/);
  row.querySelector('button').click();
  assert.equal(got, r);
});

test('resourcesEmptyState tells a new owner to scan when nothing is reported and no filter is set', () => {
  const { document } = parseHTML('<html><body></body></html>');
  const node = resourcesEmptyState(document, () => {}, false);
  assert.match(node.textContent, /Nothing reported yet\. Run cote resources scan --push on each machine\./);
  assert.equal(node.querySelector('button'), null);
});

test('renderResourceRow shows hardware specs, model runtime, in-use and gone markers', () => {
  const { document } = parseHTML('<html><body></body></html>');
  const hw = renderResourceRow(document, { kind: 'hardware', name: 'workstation-a', details: { os: 'linux', arch: 'amd64', cpus: 10, ram_gb: 32, gpus: [{ name: 'demo-gpu', vram_gb: 24 }] }, sessions: [] });
  assert.match(hw.textContent, /linux\/amd64 · 10 CPUs · 32 GB RAM · GPUs: demo-gpu \(24GB\)/);
  const m = renderResourceRow(document, { kind: 'local_model', name: 'demo-model', status: 'in_use', details: { runtime: 'ollama', loaded: true }, sessions: [] });
  assert.match(m.textContent, /ollama/);
  assert.match(m.textContent, /in use/);
  const gone = renderResourceRow(document, { kind: 'cloud_cli', name: 'demo-cli', archived: true, sessions: [] });
  assert.match(gone.textContent, /gone/);
  assert.doesNotMatch(renderResourceRow(document, { kind: 'cloud_cli', name: 'x', sessions: [] }).textContent, /gone/);
});

test('a hosted model row says it runs in the cloud, not idle on the machine', () => {
  const line = resourceDetailLine({ kind: 'hosted_model', details: { runtime: 'ollama', hosted: true } });
  assert.equal(line, 'ollama · runs in the cloud');
});

test('resourceValueLine shows the date when the reset is not today', () => {
  const now = new Date(2026, 11, 16, 12, 0).getTime();
  const line = (d) => resourceValueLine({ remaining_known: false, reset_at: d.toISOString(), value_source: 'reported' }, now);
  assert.match(line(new Date(2026, 11, 16, 18, 0)), /resets 18:00/);
  assert.match(line(new Date(2026, 11, 21, 18, 0)), /resets 21 Dec 18:00/);
});

test('resourceEditBody sends only changed fields', () => {
  const r = { id: 'r1', label: 'Old', limit_text: '5h', remaining_known: true, remaining_pct: 40, credits: '', reset_at: '2026-12-16T18:00:00Z' };
  const same = { label: 'Old', limit_text: '5h', remaining_pct: '40', credits: '', reset_at: r.reset_at };
  assert.deepEqual(resourceEditBody(r, { ...same, label: 'New' }), { id: 'r1', label: 'New' });
  assert.deepEqual(resourceEditBody(r, { ...same, remaining_pct: '' }), { id: 'r1', remaining_pct: null });
  assert.deepEqual(resourceEditBody(r, { ...same, remaining_pct: '55', credits: '9 USD' }), { id: 'r1', remaining_pct: 55, credits: '9 USD' });
  assert.deepEqual(resourceEditBody({ ...r, remaining_known: false }, { ...same, remaining_pct: '' }), { id: 'r1' });
});

test('resourcesEmptyState shows the message and a Clear filters button', () => {
  const { document } = parseHTML('<html><body></body></html>');
  let cleared = 0;
  const node = resourcesEmptyState(document, () => { cleared += 1; }, true);
  assert.match(node.textContent, /No resources match these filters/);
  const btn = node.querySelector('button');
  assert.equal(btn.textContent, 'Clear filters');
  btn.click();
  assert.equal(cleared, 1);
});

test('resourceValueLine omits the age when the timestamp is unparseable', () => {
  const line = resourceValueLine({ remaining_known: false, value_source: 'reported', value_updated_at: 'garbage' }, Date.now());
  assert.equal(line, 'reported');
  assert.ok(!line.includes('\u2014'));
});

test('renderSecurityOverview shows hub and machine layers, one row per machine, read-only', () => {
  const { document } = parseHTML('<html><body></body></html>');
  const el = renderSecurityOverview(document, {
    hub: { default_mode: 'manual', paused: false, signing: { enabled: true, key_id: 'KEY1' } },
    machines: [
      { installation: 'aaaa', label: 'workstation-a', collab_ceiling: 'info', remote_collab_change: 'confirm', require_signed: true, auto_allowed: [], reported_at: '2026-12-16T10:00:00Z', nodes: [{ harness: 'codex', workspace_name: 'Acme', cli_version: '1.0.0', mode_cap: 'act' }] },
      { installation: 'bbbb', label: 'demo-laptop', collab_ceiling: 'off', remote_collab_change: 'never', require_signed: false, auto_allowed: [], nodes: [] },
    ],
    projects: [{ title: 'demo-a', workspace_name: 'Acme', sensitivity: 'isolated' }, { title: 'demo-b', workspace_name: 'Acme', sensitivity: 'standard' }],
  });
  const text = el.textContent;
  assert.match(text, /demo-a \(Acme\): isolated\. Never joins collaboration\./);
  assert.match(text, /demo-b \(Acme\): standard\. Can join collaboration with other projects in its workspace\./);
  assert.doesNotMatch(text, /linked workspaces/);
  assert.match(text, /Hub/);
  assert.match(text, /Machine \(set on the machine\)/);
  assert.match(text, /Signed control required: on\. Unsigned steering is ignored on this machine\./);
  assert.match(text, /Signed control required: off/);
  assert.equal(el.querySelectorAll('[data-machine]').length, 2);
  assert.match(el.querySelector('[data-machine="aaaa"]').textContent, /workstation-a/);
  assert.match(el.querySelector('[data-machine="aaaa"]').textContent, /info/);
  assert.match(text, /collaboration ceiling info\. The cote CLI on this machine lets its agents read team chat and notices, but not claim action cards or tasks\./);
  assert.match(text, /collaboration ceiling off\. The cote CLI on this machine keeps its agents out of collaboration\./);
  assert.match(text, /Remote level changes wait for you to confirm in a terminal on that machine/);
  assert.match(text, /Remote level changes are refused and the refusal is reported/);
  assert.match(text, /demo-a/);
  assert.match(text, /isolated/);
  assert.match(text, /Owner key active/);
  assert.equal(el.querySelectorAll('input,button,select').length, 0);
  assert.ok(!text.includes('\u2014'));
});

test('renderResourceRow titles with the owner label and tidies the os line', () => {
  const { document } = parseHTML('<html><body></body></html>');
  const r = renderResourceRow(document, { kind: 'plan', name: 'codex', label: 'Globex Codex Pro', sessions: [] });
  assert.equal(r.querySelector('.resource-row__name').textContent, 'Globex Codex Pro');
  const hw = (d) => renderResourceRow(document, { kind: 'hardware', name: 'w', details: d, sessions: [] }).textContent;
  assert.match(hw({ os: 'darwin', cpus: 8 }), /darwin · 8 CPUs/);
  assert.match(hw({ os: 'darwin', arch: 'arm64', cpus: 8 }), /darwin\/arm64 · 8 CPUs/);
});

test('editedMessage drops the choice that the new text replaces', () => {
  assert.deepEqual(editedMessage({ kind: 'answer', choice: 'Validation', body: 'Validation' }, 'Both'), {
    kind: 'answer',
    body: 'Both',
    choice: '',
  });
  assert.deepEqual(editedMessage(undefined, 'Go on'), { kind: 'instruct', body: 'Go on', choice: '' });
});

test('a question that only its own terminal can answer offers no reply', () => {
  assert.equal(answerElsewhere({ summary: 'Which?', options: ['a'] }), false);
  assert.equal(answerElsewhere({ summary: 'Which?', options: null }), false);
  assert.equal(answerElsewhere({ summary: '2 questions…', options: { questions: 2 } }), true);
  assert.equal(answerElsewhere({ summary: 'x'.repeat(2000), options: [] }), true);

  const { document: doc } = parseHTML('<!doctype html><html><body></body></html>');
  const card = renderCard(
    doc,
    { id: 's1', state: 'needs_you', question: '2 questions…', questionKind: 'question', requestId: 'r1', answerElsewhere: true, options: ['a'] },
    { onAnswer: () => {}, onSend: () => {} }
  );
  assert.equal(card.querySelector('input[aria-label="Reply to question"]'), null);
  assert.equal(card.querySelector('.card__options button'), null);
  assert.ok(card.textContent.includes("Answer this in the session's own terminal."));
});
