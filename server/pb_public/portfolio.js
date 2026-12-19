// Portfolio page: pure rendering. Titles, notes and machine names can come from a session, so
// everything is set as text. `on` holds the page's callbacks; a missing one does nothing.

export const REASONS = [
  ['too_hard', 'Too hard for the model'],
  ['too_expensive', 'Too expensive'],
  ['waiting', 'Waiting for someone'],
  ['no_demand', 'No demand or lost interest'],
  ['no_time', 'No time'],
  ['replaced', 'Replaced by something else'],
  ['other', 'Other reason'],
];

export const STATES = [['active', 'Active'], ['quiet', 'Quiet'], ['paused', 'Paused'], ['dropped', 'Dropped'], ['done', 'Done'], ['hidden', 'Hidden']];

const LOG_TEXT = { started: 'Started', paused: 'Paused', dropped: 'Dropped', done: 'Done', revived: 'Back to active', hidden: 'Hidden', joined: 'Joined with another project', split: 'A repo was split off' };
const LOG_BY = { owner: 'by you', session: 'suggested by a session', hub: '' };
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

const ERRORS = {
  proposal_changed: 'The suggestion changed since you opened this page. Check the new one.',
  reason_required: 'Choose a reason.',
  no_repo: 'None of its repos are on the hub, so it cannot be active.',
  has_repo: 'Its repo is still on the hub. Delete the project first.',
  different_workspace: 'Projects in different workspaces cannot be joined.',
  invalid_date: 'Enter a real date that is not in the future.',
  title_required: 'Enter a title. There is no repo to take one from.',
  secret_rejected: 'That text looks like it contains a key or token. Remove it and try again.',
  not_found: 'This project is no longer in the portfolio.',
};

export function portfolioError(code) {
  return ERRORS[code] || String(code || 'Request failed');
}

function make(doc, tag, className, text, children = []) {
  const n = doc.createElement(tag);
  if (className) n.className = className;
  if (text !== undefined && text !== null) n.textContent = String(text);
  for (const c of children) if (c) n.appendChild(c);
  return n;
}

function button(doc, text, title, onClick, className = 'btn btn--sm') {
  const b = make(doc, 'button', className, text);
  b.type = 'button';
  b.setAttribute('aria-label', `${text.replace('…', '')}: ${title}`);
  b.addEventListener('click', () => onClick && onClick());
  return b;
}

const plural = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;
const hasRepo = (item) => (item.repos || []).some((r) => !r.deleted);

// "3 May", with the year when it is not this year. Days are UTC, like the counts.
export function fmtDay(value, nowMs = Date.now()) {
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(String(value || ''));
  if (!m) return '';
  const year = m[1] === String(new Date(nowMs).getUTCFullYear()) ? '' : ` ${m[1]}`;
  return `${Number(m[3])} ${MONTHS[Number(m[2]) - 1]}${year}`;
}

function reasonText(reason) {
  const r = REASONS.find(([v]) => v === reason);
  return r ? r[1].toLowerCase() : '';
}

function stateText(item, nowMs) {
  if (item.state === 'active') return item.quiet ? 'quiet' : 'active';
  return [item.state, fmtDay(item.state_at, nowMs)].filter(Boolean).join(' ');
}

export function stateLine(item, nowMs = Date.now()) {
  const parts = [item.workspace, stateText(item, nowMs)];
  if (item.reason) parts.push(reasonText(item.reason));
  if (item.state === 'active') {
    parts.push(item.started_on ? `since ${item.started_estimated ? 'about ' : ''}${fmtDay(item.started_on, nowMs)}` : 'start unknown');
  }
  // After an upgrade, old projects have no stored work days but do have a last session.
  if (item.work_days) parts.push(plural(item.work_days, 'work day'));
  else parts.push(item.last_work_at ? `last work ${fmtDay(item.last_work_at, nowMs)}` : 'no recorded work');
  if ((item.repos || []).length > 1) parts.push(`${item.repos.length} repos`);
  return parts.filter(Boolean).join(' · ');
}

export function askLine(item, nowMs = Date.now()) {
  if (item.ask === 'quiet') return item.last_work_at ? `quiet for ${plural(item.quiet_days, 'day')}` : 'no recorded work';
  if (item.ask === 'archived') return 'all its repos are archived';
  if (item.ask === 'revive') return `${stateText(item, nowMs)}, but there is new work`;
  if (item.ask === 'proposal') {
    const p = item.proposal || {};
    const what = [p.state, reasonText(p.reason), p.note ? `"${p.note}"` : ''].filter(Boolean).join(', ');
    return `a session${p.machine ? ` on ${p.machine}` : ''} suggests: ${what}`;
  }
  return '';
}

export function renderCounts(doc, data) {
  const c = data.counts || {};
  const stats = [['started', 'Started'], ['done', 'Done'], ['active', 'Active'], ['quiet', 'Quiet'], ['paused', 'Paused'], ['dropped', 'Dropped']];
  const grid = make(doc, 'div', 'res-summary-grid pf-counts', null, stats.map(([k, label]) =>
    make(doc, 'div', 'res-stat', null, [make(doc, 'div', 'res-stat__value', c[k] || 0), make(doc, 'div', 'res-stat__label', label)])));
  const unknown = data.unknown_start
    ? make(doc, 'p', 'field__hint pf-unknown', `Start unknown: ${plural(data.unknown_start, 'older project')}. Set a start date to count them in a year.`)
    : null;
  return make(doc, 'div', '', null, [grid, unknown]);
}

// Title, one line of detail, and the buttons that fit.
function row(doc, title, line, buttons, extra) {
  return make(doc, 'div', 'pf-row', null, [
    make(doc, 'div', 'pf-row__text', null, [make(doc, 'div', 'pf-row__title', title), make(doc, 'div', 'pf-row__line', line), extra]),
    buttons.length ? make(doc, 'div', 'pf-row__actions', null, buttons) : null,
  ]);
}

export function renderAsk(doc, item, on = {}, nowMs = Date.now()) {
  const act = (text, fn, cls) => button(doc, text, item.title, () => fn && fn(item), cls);
  const primary = 'btn btn--sm btn--primary';
  let buttons;
  if (item.ask === 'proposal') {
    buttons = [act('Confirm', on.confirm, primary), act('Dismiss', on.dismiss)];
  } else if (item.ask === 'revive') {
    buttons = [act('Revive', on.revive, primary), act('Not now', on.dismiss)];
  } else {
    buttons = [act('Continue', on.keep, primary), act('Pause…', on.pause), act('Drop…', on.drop), act('Done', on.done), act('Hide', on.hide)];
  }
  return row(doc, item.title, [item.workspace, askLine(item, nowMs)].filter(Boolean).join(' · '), buttons);
}

export function renderStopped(doc, item, on = {}, nowMs = Date.now()) {
  const effort = item.work_days ? `worked on ${fmtDay(item.first_day, nowMs)}${item.last_day !== item.first_day ? ` to ${fmtDay(item.last_day, nowMs)}` : ''}` : '';
  const more = [effort, item.note ? `"${item.note}"` : ''].filter(Boolean).join(' · ');
  return row(
    doc, item.title, stateLine(item, nowMs),
    hasRepo(item) ? [button(doc, 'Revive', item.title, () => on.revive && on.revive(item))] : [],
    more ? make(doc, 'div', 'pf-row__line', more) : null
  );
}

function repoRow(doc, item, repo, on) {
  const state = repo.deleted ? 'deleted from the hub' : repo.archived ? 'archived' : '';
  return make(doc, 'div', 'pf-detail', null, [
    make(doc, 'span', 'pf-row__line', [repo.title, repo.key !== repo.title ? repo.key : '', state].filter(Boolean).join(' · ')),
    item.repos.length > 1 ? button(doc, 'Split off', repo.title || repo.key, () => on.split && on.split(item, repo.key)) : null,
  ]);
}

function logRow(doc, entry, nowMs) {
  const what = [LOG_TEXT[entry.type] || entry.type, reasonText(entry.reason), LOG_BY[entry.source]].filter(Boolean).join(', ');
  const parts = [fmtDay(entry.at, nowMs), what, entry.note ? `"${entry.note}"` : ''];
  return make(doc, 'div', 'pf-row__line', parts.filter(Boolean).join(' · '));
}

// A row that opens to show its repos, its history and everything the owner can do with it.
// With on.pick it also gets a checkbox, for joining two projects.
export function renderPortfolioProject(doc, item, on = {}, nowMs = Date.now()) {
  const act = (text, fn, cls) => button(doc, text, item.title, () => fn && fn(item), cls);
  const live = hasRepo(item);
  const actions = [];
  if (item.state !== 'active' && live) actions.push(act('Revive', on.revive));
  if (item.state !== 'paused') actions.push(act('Pause…', on.pause));
  if (item.state !== 'dropped') actions.push(act('Drop…', on.drop));
  if (item.state !== 'done') actions.push(act('Done', on.done));
  if (item.state !== 'hidden') actions.push(act('Hide', on.hide));
  actions.push(act('Edit…', on.edit));
  if (!live) actions.push(act('Erase…', on.erase, 'btn btn--sm btn--danger'));

  const details = make(doc, 'details', 'pf-project', null, [
    make(doc, 'summary', '', null, [make(doc, 'span', 'pf-row__title', item.title), make(doc, 'span', 'pf-row__line', stateLine(item, nowMs))]),
    make(doc, 'div', 'pf-project__body', null, [
      item.note ? make(doc, 'p', 'pf-note', item.note) : null,
      ...(item.repos || []).map((r) => repoRow(doc, item, r, on)),
      ...(item.log || []).map((l) => logRow(doc, l, nowMs)),
      make(doc, 'div', 'pf-row__actions', null, actions),
    ]),
  ]);
  if (!on.pick) return details;
  const box = make(doc, 'input');
  box.type = 'checkbox';
  box.setAttribute('aria-label', `Join: ${item.title}`);
  box.addEventListener('change', () => on.pick(item, box.checked, box));
  return make(doc, 'div', 'pf-pick', null, [box, details]);
}

export function filterProjects(items, { q = '', state = '', workspace = '' } = {}) {
  const needle = q.trim().toLowerCase();
  return (items || []).filter((i) => {
    if (state ? (i.state === 'active' && i.quiet ? 'quiet' : i.state) !== state : i.state === 'hidden') return false;
    if (workspace && i.workspace !== workspace) return false;
    return !needle || [i.title, i.note, ...(i.repos || []).flatMap((r) => [r.key, r.title])].some((v) => String(v || '').toLowerCase().includes(needle));
  });
}

// The checkbox in every dialog that deletes a project or workspace.
export function keepHistoryField(doc) {
  const box = make(doc, 'input');
  box.type = 'checkbox';
  box.setAttribute('checked', '');
  box.checked = true;
  const node = make(doc, 'label', 'pf-keep', null, [
    box,
    make(doc, 'span', '', null, [
      make(doc, 'span', '', 'Keep a history entry (title, repo, dates, outcome, notes)'),
      make(doc, 'span', 'field__hint', 'Untick to erase its history too. Active projects are recorded as dropped.'),
    ]),
  ]);
  return { node, checked: () => Boolean(box.checked) };
}
