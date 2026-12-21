import { keepHistoryField } from './portfolio.js';

const VALID_STATES = ['needs_you', 'working', 'idle', 'stale'];
const SAFE_COLOR_RE = /^(#[0-9a-fA-F]{3,8}|rgb\(\d{1,3},\s*\d{1,3},\s*\d{1,3}\)|hsl\(\d{1,3},\s*\d{1,3}%,\s*\d{1,3}%\)|[a-zA-Z]{3,20})$/;

export const DEFAULT_QUICK_PROMPTS = [
  'Run tests',
  'Post status',
  'Commit & push',
  'Pause & wait',
];

export function isSafeHttpUrl(raw) {
  if (typeof raw !== 'string') return false;
  const trimmed = raw.trim();
  if (!trimmed) return false;
  try {
    const parsed = new URL(trimmed);
    return parsed.protocol === 'http:' || parsed.protocol === 'https:';
  } catch (_) {
    return false;
  }
}

export function sanitizeLinks(links) {
  if (!Array.isArray(links)) return [];
  const out = [];
  for (const item of links) {
    if (!item || typeof item !== 'object') continue;
    const url = typeof item.url === 'string' ? item.url.trim() : '';
    if (!isSafeHttpUrl(url)) continue;
    let label = typeof item.label === 'string' ? item.label.trim() : '';
    if (!label) {
      try {
        label = new URL(url).hostname;
      } catch (_) {
        label = 'Link';
      }
    }
    out.push({ label, url });
    if (out.length >= 12) break;
  }
  return out;
}

export function sanitizeTags(tags) {
  const rawList = Array.isArray(tags)
    ? tags
    : typeof tags === 'string'
      ? tags.split(',')
      : [];
  const out = [];
  const seen = new Set();
  for (const t of rawList) {
    const clean = String(t || '').trim().replace(/^#+/, '');
    if (!clean) continue;
    const key = clean.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(clean);
    if (out.length >= 20) break;
  }
  return out;
}

function isPinned(item) {
  if (!item || typeof item !== 'object') return false;
  if (item.pinned) return true;
  if (item.project && typeof item.project === 'object' && item.project.pinned) return true;
  if (item.expand && item.expand.project && item.expand.project.pinned) return true;
  return false;
}

function getSessionHarness(s) {
  if (!s || typeof s !== 'object') return '';
  if (s.harness) return String(s.harness);
  if (s.node && typeof s.node === 'object' && s.node.harness) return String(s.node.harness);
  if (s.expand && s.expand.node && s.expand.node.harness) return String(s.expand.node.harness);
  return '';
}

function matchesBoardQuery(item, query) {
  const q = String(query || '').trim().toLowerCase();
  if (!q) return true;
  if (!item || typeof item !== 'object') return false;
  const proj =
    (item.expand && item.expand.project) ||
    (item.project && typeof item.project === 'object' ? item.project : null);
  const node =
    (item.expand && item.expand.node) ||
    (item.node && typeof item.node === 'object' ? item.node : null);
  const parts = [
    item.title,
    item.goal,
    item.status,
    item.question,
    item.machine,
    item.harness,
    item.workspaceName,
    proj && proj.title,
    proj && proj.goal,
    proj && proj.status,
    proj && proj.expand && proj.expand.workspace && proj.expand.workspace.name,
    node && node.machine,
    node && node.label,
    node && node.harness,
    ...sanitizeTags(item.tags !== undefined ? item.tags : proj && proj.tags),
  ];
  const haystack = parts
    .filter((p) => p !== undefined && p !== null && p !== '')
    .map((p) => String(p).toLowerCase())
    .join(' ');
  return haystack.includes(q);
}

function parseTimestamp(iso) {
  if (iso === null || iso === undefined || iso === '') {
    return NaN;
  }
  if (typeof iso === 'number') {
    return iso;
  }
  const str = String(iso).trim();
  const normalized = /^\d{4}-\d{2}-\d{2} /.test(str) ? str.replace(' ', 'T') : str;
  return Date.parse(normalized);
}

function getWorkspaceId(s) {
  if (s.workspace && typeof s.workspace === 'string') {
    return s.workspace;
  }
  if (s.project && typeof s.project === 'object' && s.project.workspace) {
    return s.project.workspace;
  }
  if (s.expand && s.expand.project && s.expand.project.workspace) {
    return s.expand.project.workspace;
  }
  return '';
}

function isArchived(s) {
  if (s.archived) {
    return true;
  }
  if (s.project && typeof s.project === 'object' && s.project.archived) {
    return true;
  }
  if (s.expand && s.expand.project && s.expand.project.archived) {
    return true;
  }
  return false;
}

const STATE_PRIORITY = {
  needs_you: 0,
  working: 1,
  idle: 2,
  stale: 3,
};

function getStringRef(v) {
  if (typeof v === 'string') return v;
  if (v && typeof v === 'object' && typeof v.id === 'string') return v.id;
  return '';
}

export function columns(sessions, { workspace, query, harness } = {}) {
  const result = {
    needs_you: [],
    working: [],
    idle: [],
    stale: [],
  };

  const harnessFilter =
    harness && harness !== 'all' ? String(harness).trim().toLowerCase() : '';

  const eligible = [];
  for (const s of sessions || []) {
    if (!s || s.state === 'ended' || isArchived(s)) {
      continue;
    }
    if (!VALID_STATES.includes(s.state)) {
      continue;
    }
    if (workspace && getWorkspaceId(s) !== workspace) {
      continue;
    }
    if (harnessFilter && getSessionHarness(s).toLowerCase() !== harnessFilter) {
      continue;
    }
    if (query && !matchesBoardQuery(s, query)) {
      continue;
    }
    eligible.push(s);
  }

  // Collapse duplicate active sessions for the same (project, node) into one card
  // (or one for each session that needs you),
  // keeping highest-priority state (needs_you > working > idle > stale) and latest timestamp.
  const deduped = [];
  const byProjNode = new Map();
  for (const s of eligible) {
    const projID = getStringRef(s.project);
    const nodeID = getStringRef(s.node);
    if (projID && nodeID) {
      const key = `${projID}\0${nodeID}`;
      if (!byProjNode.has(key)) {
        byProjNode.set(key, []);
      }
      byProjNode.get(key).push(s);
    } else {
      deduped.push({ ...s, extraSessions: 0 });
    }
  }

  for (const group of byProjNode.values()) {
    group.sort((a, b) => {
      const pa = STATE_PRIORITY[a.state] ?? 99;
      const pb = STATE_PRIORITY[b.state] ?? 99;
      if (pa !== pb) return pa - pb;
      const ta = parseTimestamp(a.last_event_at);
      const tb = parseTimestamp(b.last_event_at);
      return (Number.isNaN(tb) ? 0 : tb) - (Number.isNaN(ta) ? 0 : ta);
    });
    // Each open question needs its own card; the rest are only counted, on the first one.
    const shown = Math.max(1, group.filter((s) => s.state === 'needs_you').length);
    for (let i = 0; i < shown; i++) {
      deduped.push({ ...group[i], extraSessions: i === 0 ? group.length - shown : 0 });
    }
  }

  for (const s of deduped) {
    result[s.state].push(s);
  }

  for (const state of VALID_STATES) {
    result[state].sort((a, b) => {
      const pinDiff = Number(isPinned(b)) - Number(isPinned(a));
      if (pinDiff !== 0) return pinDiff;
      const ta = parseTimestamp(a.last_event_at);
      const tb = parseTimestamp(b.last_event_at);
      const va = Number.isNaN(ta) ? 0 : ta;
      const vb = Number.isNaN(tb) ? 0 : tb;
      return vb - va;
    });
  }

  return result;
}

export function parseJwtExp(token) {
  const parts = String(token || '').split('.');
  if (parts.length !== 3) return null;
  try {
    const b64 = parts[1].replace(/-/g, '+').replace(/_/g, '/');
    const pad = b64.length % 4 === 0 ? '' : '='.repeat(4 - (b64.length % 4));
    const jsonStr =
      typeof atob === 'function'
        ? atob(b64 + pad)
        : Buffer.from(b64 + pad, 'base64').toString('utf8');
    const payload = JSON.parse(jsonStr);
    if (payload && typeof payload.exp === 'number' && payload.exp > 0) {
      return payload.exp * 1000;
    }
  } catch (_) {
    // ignore malformed jwt
  }
  return null;
}

export function formatSessionRemaining(token, nowMs = Date.now()) {
  const expMs = parseJwtExp(token);
  if (!expMs) {
    return { valid: false, expMs: null, remainingMs: 0, label: 'Unknown', expiringSoon: false };
  }
  const remainingMs = expMs - nowMs;
  if (remainingMs <= 0) {
    return { valid: false, expMs, remainingMs: 0, label: 'Expired', expiringSoon: true };
  }
  const totalMins = Math.floor(remainingMs / 60000);
  const days = Math.floor(totalMins / (60 * 24));
  const hours = Math.floor((totalMins % (60 * 24)) / 60);
  const mins = totalMins % 60;
  let label;
  if (days > 0) {
    label = `${days}d ${hours}h left`;
  } else if (hours > 0) {
    label = `${hours}h ${mins}m left`;
  } else if (mins > 0) {
    label = `${mins}m left`;
  } else {
    label = '<1m left';
  }
  return {
    valid: true,
    expMs,
    remainingMs,
    label,
    expiringSoon: remainingMs < 24 * 3600 * 1000,
  };
}

export function ageLabel(iso, now = Date.now()) {
  const ts = parseTimestamp(iso);
  if (Number.isNaN(ts)) {
    return '—';
  }
  const diffMs = Math.max(0, now - ts);
  const mins = Math.floor(diffMs / 60000);
  if (mins < 60) {
    return `${mins}m`;
  }
  const hours = Math.floor(mins / 60);
  if (hours < 24) {
    return `${hours}h`;
  }
  const days = Math.floor(hours / 24);
  return `${days}d`;
}

// Several questions at once, or one the hub had to cut: only the session's own terminal has it all.
export function answerElsewhere(request) {
  const options = request.options;
  return Boolean(options && !Array.isArray(options)) || String(request.summary || '').length >= 2000;
}

// A queued message after the owner typed over it. The old choice goes: the new text replaces it.
export function editedMessage(message, newBody) {
  return { kind: (message && message.kind) || 'instruct', body: newBody, choice: '' };
}

export function renderPendingQueue(doc, messages, actions = {}) {
  const pending = (Array.isArray(messages) ? messages : [])
    .filter((m) => m && (m.status === 'queued' || m.status === 'leased' || m.status === 'ambiguous'))
    .slice()
    .sort((a, b) => Number(a.seq || 0) - Number(b.seq || 0));

  if (pending.length === 0) return null;

  const list = doc.createElement('ul');
  list.className = 'card__queue';

  for (const m of pending) {
    const li = doc.createElement('li');
    li.className = 'queue-item';

    const header = doc.createElement('div');
    header.className = 'queue-item__header';

    const badges = doc.createElement('div');
    badges.className = 'card__badges';

    if (m.seq !== undefined && m.seq !== null) {
      const seqBadge = doc.createElement('span');
      seqBadge.className = 'badge';
      seqBadge.textContent = `#${m.seq}`;
      badges.appendChild(seqBadge);
    }

    const kindBadge = doc.createElement('span');
    kindBadge.className = 'badge';
    kindBadge.textContent = String(m.kind || 'instruct');
    badges.appendChild(kindBadge);

    const statusBadge = doc.createElement('span');
    statusBadge.className = `badge ${
      m.status === 'leased'
        ? 'badge--leased'
        : m.status === 'ambiguous'
          ? 'badge--warn'
          : 'badge--queued'
    }`;
    statusBadge.textContent = m.status === 'leased' ? 'leased (in flight)' : String(m.status);
    badges.appendChild(statusBadge);

    const isSignedMsg = m.sig_version === 'v1' && Boolean(m.signature || m.sig_key_id);
    const sigBadge = doc.createElement('span');
    sigBadge.className = `badge ${
      isSignedMsg ? 'badge--active' : actions.hubSigningEnabled ? 'badge--warn' : ''
    }`;
    sigBadge.textContent = isSignedMsg ? 'Signed' : 'Unsigned';
    if (isSignedMsg && m.sig_key_id) {
      sigBadge.setAttribute('title', `Ed25519 key ${String(m.sig_key_id)}`);
    }
    badges.appendChild(sigBadge);

    header.appendChild(badges);

    const itemActions = doc.createElement('div');
    itemActions.className = 'actions';

    const textEl = doc.createElement('p');
    textEl.className = 'queue-item__text';
    const currentText = m.body ? String(m.body) : m.choice ? String(m.choice) : '';
    textEl.textContent = currentText || '(no body)';

    let editForm = null;
    if (m.status === 'queued' && typeof actions.onEditMessage === 'function' && m.id) {
      editForm = doc.createElement('div');
      editForm.className = 'queue-item__edit-form';
      editForm.hidden = true;

      const editInput = doc.createElement('input');
      editInput.className = 'input input--sm';
      editInput.setAttribute('type', 'text');
      editInput.setAttribute('aria-label', 'Edit queued message');
      editInput.value = currentText;

      const saveBtn = doc.createElement('button');
      saveBtn.setAttribute('type', 'button');
      saveBtn.className = 'btn btn--primary btn--sm';
      saveBtn.textContent = 'Save';

      const cancelEditBtn = doc.createElement('button');
      cancelEditBtn.setAttribute('type', 'button');
      cancelEditBtn.className = 'btn btn--sm';
      cancelEditBtn.textContent = 'Cancel edit';

      const editBtn = doc.createElement('button');
      editBtn.setAttribute('type', 'button');
      editBtn.className = 'btn btn--sm';
      editBtn.textContent = 'Edit';

      editBtn.addEventListener('click', () => {
        editInput.value = currentText;
        editForm.hidden = false;
        textEl.hidden = true;
        editBtn.hidden = true;
        editInput.focus();
      });

      cancelEditBtn.addEventListener('click', () => {
        editForm.hidden = true;
        textEl.hidden = false;
        editBtn.hidden = false;
      });

      const submitEdit = () => {
        const nextVal = editInput.value.trim();
        if (!nextVal) return;
        saveBtn.disabled = true;
        actions.onEditMessage(String(m.id), nextVal, saveBtn);
      };

      saveBtn.addEventListener('click', submitEdit);
      editInput.addEventListener('keydown', (ev) => {
        if (ev.key === 'Enter') {
          ev.preventDefault();
          submitEdit();
        } else if (ev.key === 'Escape') {
          ev.preventDefault();
          cancelEditBtn.click();
        }
      });

      const editBtns = doc.createElement('div');
      editBtns.className = 'actions';
      editBtns.appendChild(saveBtn);
      editBtns.appendChild(cancelEditBtn);

      editForm.appendChild(editInput);
      editForm.appendChild(editBtns);
      itemActions.appendChild(editBtn);
    }

    if (
      (m.status === 'queued' || m.status === 'ambiguous') &&
      typeof actions.onCancelMessage === 'function' &&
      m.id
    ) {
      const cancelBtn = doc.createElement('button');
      cancelBtn.setAttribute('type', 'button');
      cancelBtn.className = 'btn btn--sm btn--danger';
      cancelBtn.textContent = 'Cancel';
      cancelBtn.addEventListener('click', () => {
        cancelBtn.disabled = true;
        actions.onCancelMessage(String(m.id), cancelBtn);
      });
      itemActions.appendChild(cancelBtn);
    }

    if (itemActions.childNodes.length > 0) {
      header.appendChild(itemActions);
    }

    li.appendChild(header);
    li.appendChild(textEl);
    if (editForm) {
      li.appendChild(editForm);
    }
    list.appendChild(li);
  }

  if (pending.some((m) => m.status === 'queued')) {
    const hintLi = doc.createElement('li');
    hintLi.className = 'field__hint';
    hintLi.textContent =
      'Queued messages deliver automatically when the machine is in control mode (cote mode set control) and hooks are active (/reload-plugins in Claude Code).';
    list.appendChild(hintLi);
  }

  return list;
}

export function renderCard(doc, s, actions = {}) {
  const proj = (s.expand && s.expand.project) || (s.project && typeof s.project === 'object' ? s.project : null);
  const node = (s.expand && s.expand.node) || (s.node && typeof s.node === 'object' ? s.node : null);

  const state = VALID_STATES.includes(s.state) ? s.state : 'idle';
  const projectId = s.projectId || (proj && proj.id) || (typeof s.project === 'string' ? s.project : '');
  const title = s.title !== undefined ? s.title : (proj && proj.title) || 'Untitled project';
  const goal = s.goal !== undefined ? s.goal : (proj && proj.goal) || '';
  const hasSessionStatus = typeof s.last_status === 'string' && s.last_status.trim() !== '';
  const multiSessionProject = Boolean(actions.multiSessionProject);
  const status =
    s.status !== undefined
      ? s.status
      : hasSessionStatus
        ? s.last_status
        : multiSessionProject
          ? ''
          : (proj && proj.status) || '';
  const env = s.env !== undefined ? s.env : (proj && proj.env) || 'dev';
  const workspaceName = s.workspaceName || (proj && proj.expand && proj.expand.workspace && proj.expand.workspace.name) || '';
  const workspaceColor = s.workspaceColor || (proj && proj.expand && proj.expand.workspace && proj.expand.workspace.color) || '';
  const machine = s.machine !== undefined ? s.machine : (node && (node.label || node.machine)) || '';
  const harness = s.harness !== undefined ? s.harness : (node && node.harness) || '';
  const nodeMode = s.nodeMode !== undefined ? s.nodeMode : (node && node.mode_cap) || '';
  const cliVersion = s.cliVersion !== undefined ? s.cliVersion : (node && node.cli_version) || '';
  const pinned = isPinned(s);
  const tags = sanitizeTags(s.tags !== undefined ? s.tags : proj && proj.tags);
  const links = sanitizeLinks(s.links !== undefined ? s.links : proj && proj.links);
  const question = s.question !== undefined ? s.question : (s.requestSummary || '');
  const questionKind = s.questionKind || 'question';
  const options = Array.isArray(s.options) ? s.options : [];

  const card = doc.createElement('article');
  card.className = `card card--${state}`;
  if (s.id) {
    card.setAttribute('data-session-id', String(s.id));
  }

  // Header row: workspace pill + env badge + age
  const header = doc.createElement('div');
  header.className = 'card__header';

  const leftBadges = doc.createElement('div');
  leftBadges.className = 'card__badges';

  if (workspaceName) {
    const wsBadge = doc.createElement('span');
    wsBadge.className = 'badge badge--ws';

    const dot = doc.createElement('span');
    dot.className = 'ws-dot';
    if (workspaceColor && SAFE_COLOR_RE.test(workspaceColor.trim())) {
      dot.style.backgroundColor = workspaceColor.trim();
    }
    wsBadge.appendChild(dot);

    const wsText = doc.createElement('span');
    wsText.textContent = String(workspaceName);
    wsBadge.appendChild(wsText);

    leftBadges.appendChild(wsBadge);
  }

  if (harness) {
    const harnessSlug = String(harness)
      .trim()
      .toLowerCase()
      .replace(/[^a-z0-9-]/g, '');
    const harnessBadge = doc.createElement('span');
    harnessBadge.className = harnessSlug
      ? `badge badge--harness badge--harness-${harnessSlug}`
      : 'badge badge--harness';
    harnessBadge.textContent = String(harness);
    leftBadges.appendChild(harnessBadge);
  }

  if (env === 'prod') {
    const envBadge = doc.createElement('span');
    envBadge.className = 'badge badge--prod';
    envBadge.textContent = 'prod';
    leftBadges.appendChild(envBadge);
  }

  if (nodeMode === 'control') {
    const modeBadge = doc.createElement('span');
    modeBadge.className = 'badge badge--control';
    modeBadge.textContent = 'control';
    leftBadges.appendChild(modeBadge);
  } else if (nodeMode === 'monitor') {
    const modeBadge = doc.createElement('span');
    modeBadge.className = 'badge badge--monitor';
    modeBadge.textContent = 'monitor (read-only)';
    leftBadges.appendChild(modeBadge);
  }

  header.appendChild(leftBadges);

  const rightHeader = doc.createElement('div');
  rightHeader.className = 'card__header-right';

  if (projectId && typeof actions.onTogglePin === 'function') {
    const pinBtn = doc.createElement('button');
    pinBtn.setAttribute('type', 'button');
    pinBtn.className = `btn-icon card__pin${pinned ? ' card__pin--active' : ''}`;
    pinBtn.setAttribute('aria-label', pinned ? 'Unpin project' : 'Pin project');
    pinBtn.setAttribute('aria-pressed', pinned ? 'true' : 'false');
    pinBtn.setAttribute('title', pinned ? 'Unpin project' : 'Pin project');
    pinBtn.textContent = pinned ? '★' : '☆';
    pinBtn.addEventListener('click', () => {
      pinBtn.disabled = true;
      actions.onTogglePin(String(projectId), !pinned, pinBtn);
    });
    rightHeader.appendChild(pinBtn);
  } else if (pinned) {
    const pinMark = doc.createElement('span');
    pinMark.className = 'card__pin card__pin--active';
    pinMark.setAttribute('aria-label', 'Pinned project');
    pinMark.textContent = '★';
    rightHeader.appendChild(pinMark);
  }

  const age = doc.createElement('span');
  age.className = 'card__age';
  age.textContent = ageLabel(s.last_event_at, s.now !== undefined ? s.now : Date.now());
  rightHeader.appendChild(age);
  header.appendChild(rightHeader);

  card.appendChild(header);

  // Title
  if (projectId) {
    const link = doc.createElement('a');
    link.className = 'card__title';
    link.setAttribute('href', `#/p/${encodeURIComponent(String(projectId))}`);
    link.textContent = String(title);
    card.appendChild(link);
  } else {
    const heading = doc.createElement('h3');
    heading.className = 'card__title';
    heading.textContent = String(title);
    card.appendChild(heading);
  }

  // Goal
  if (goal) {
    const goalEl = doc.createElement('p');
    goalEl.className = 'card__goal';
    goalEl.textContent = String(goal);
    card.appendChild(goalEl);
  }

  // Status
  if (status) {
    const statusEl = doc.createElement('p');
    statusEl.className = 'card__status';
    statusEl.textContent = String(status);
    card.appendChild(statusEl);
  }

  // Tags & safe project links
  if (tags.length > 0) {
    const tagsRow = doc.createElement('div');
    tagsRow.className = 'card__tags';
    for (const tag of tags) {
      const chip = doc.createElement('span');
      chip.className = 'tag-chip';
      chip.textContent = `#${tag}`;
      tagsRow.appendChild(chip);
    }
    card.appendChild(tagsRow);
  }

  if (links.length > 0) {
    const linksRow = doc.createElement('div');
    linksRow.className = 'card__links';
    for (const lnk of links) {
      const a = doc.createElement('a');
      a.className = 'link-chip';
      a.setAttribute('href', lnk.url);
      a.setAttribute('target', '_blank');
      a.setAttribute('rel', 'noopener noreferrer');
      a.textContent = `${lnk.label} ↗`;
      linksRow.appendChild(a);
    }
    card.appendChild(linksRow);
  }

  // Open question or permission request
  if (question) {
    const reqBox = doc.createElement('div');
    reqBox.className = 'card__request';

    const kindLabel = doc.createElement('div');
    kindLabel.className = 'card__request-kind';
    kindLabel.textContent = questionKind === 'permission' ? 'Permission requested' : 'Question';
    reqBox.appendChild(kindLabel);

    const reqText = doc.createElement('p');
    reqText.className = 'card__request-text';
    reqText.textContent = String(question);
    reqBox.appendChild(reqText);

    const canAnswer = questionKind === 'question' && !s.answerElsewhere && typeof actions.onAnswer === 'function' && s.id;
    if (questionKind === 'question' && s.answerElsewhere) {
      const note = doc.createElement('p');
      note.className = 'card__request-text';
      note.textContent = "Answer this in the session's own terminal.";
      reqBox.appendChild(note);
    }

    // The hub refuses the answer if the session has moved on from this.
    const questionShown = { project_id: String(projectId || ''), request_id: String(s.requestId || '') };

    if (options.length > 0) {
      const optList = doc.createElement('ul');
      optList.className = 'card__options';
      for (const opt of options) {
        const label =
          opt && typeof opt === 'object' && opt.label !== undefined
            ? String(opt.label)
            : String(opt);
        const li = doc.createElement('li');
        if (canAnswer) {
          const btn = doc.createElement('button');
          btn.setAttribute('type', 'button');
          btn.className = 'chip chip--action';
          btn.textContent = label;
          btn.addEventListener('click', () => {
            btn.disabled = true;
            actions.onAnswer(
              {
                session_id: String(s.id),
                kind: 'answer',
                choice: label,
                body: label,
                request_id: s.requestId ? String(s.requestId) : '',
                expect: questionShown,
              },
              btn
            );
          });
          li.appendChild(btn);
        } else {
          li.className = 'card__option';
          li.textContent = label;
        }
        optList.appendChild(li);
      }
      reqBox.appendChild(optList);
    }

    if (canAnswer) {
      const replyForm = doc.createElement('form');
      replyForm.className = 'card__reply-form';

      const replyInput = doc.createElement('input');
      replyInput.className = 'input input--sm';
      replyInput.setAttribute('type', 'text');
      replyInput.setAttribute('placeholder', 'Type a reply…');
      replyInput.setAttribute('aria-label', 'Reply to question');

      const replyBtn = doc.createElement('button');
      replyBtn.setAttribute('type', 'submit');
      replyBtn.className = 'btn btn--primary btn--sm';
      replyBtn.textContent = 'Reply';

      replyForm.addEventListener('submit', (ev) => {
        ev.preventDefault();
        const text = replyInput.value.trim();
        if (!text) return;
        replyBtn.disabled = true;
        actions.onAnswer(
          {
            session_id: String(s.id),
            kind: 'answer',
            body: text,
            request_id: s.requestId ? String(s.requestId) : '',
            expect: questionShown,
          },
          replyBtn,
          replyInput
        );
      });

      replyForm.appendChild(replyInput);
      replyForm.appendChild(replyBtn);
      reqBox.appendChild(replyForm);
    }

    card.appendChild(reqBox);
  }

  // Delivery status badges for queued / leased / ambiguous owner messages
  const sessionMsgs = Array.isArray(s.messages) ? s.messages : [];
  let openQueueTrigger = null;
  if (sessionMsgs.length > 0) {
    const queuedCount = sessionMsgs.filter((m) => m && m.status === 'queued').length;
    const leasedCount = sessionMsgs.filter((m) => m && m.status === 'leased').length;
    const ambiguousMsgs = sessionMsgs.filter((m) => m && m.status === 'ambiguous');

    if (queuedCount > 0 || leasedCount > 0 || ambiguousMsgs.length > 0) {
      const deliveryRow = doc.createElement('div');
      deliveryRow.className = 'card__delivery';

      if (queuedCount > 0) {
        const b = doc.createElement('span');
        b.className = 'badge badge--queued';
        b.textContent = `${queuedCount} queued`;
        deliveryRow.appendChild(b);

        if (s.id && typeof actions.onSend === 'function') {
          openQueueTrigger = doc.createElement('button');
          openQueueTrigger.setAttribute('type', 'button');
          openQueueTrigger.className = 'btn btn--sm';
          openQueueTrigger.textContent = 'Edit queue';
          deliveryRow.appendChild(openQueueTrigger);
        }
      }
      if (leasedCount > 0) {
        const b = doc.createElement('span');
        b.className = 'badge badge--leased';
        b.textContent = `${leasedCount} leased`;
        deliveryRow.appendChild(b);
      }
      if (ambiguousMsgs.length > 0) {
        const b = doc.createElement('span');
        b.className = 'badge badge--warn';
        b.textContent = `${ambiguousMsgs.length} ambiguous`;
        deliveryRow.appendChild(b);

        if (typeof actions.onCancelMessage === 'function') {
          const cancelBtn = doc.createElement('button');
          cancelBtn.setAttribute('type', 'button');
          cancelBtn.className = 'btn btn--sm btn--danger';
          cancelBtn.textContent = 'Cancel';
          cancelBtn.addEventListener('click', () => {
            cancelBtn.disabled = true;
            actions.onCancelMessage(String(ambiguousMsgs[0].id), cancelBtn);
          });
          deliveryRow.appendChild(cancelBtn);
        }
      }

      card.appendChild(deliveryRow);
    }
  }

  // Footer metadata
  const signingPolicy =
    s.signingPolicy ||
    (s.expand && s.expand.node && s.expand.node.signing_policy) ||
    '';
  const metaParts = [];
  if (machine) metaParts.push(String(machine));
  if (harness) metaParts.push(String(harness));
  if (cliVersion) metaParts.push(String(cliVersion));
  if (signingPolicy === 'required') {
    metaParts.push('signed required');
  } else if (signingPolicy === 'pinned') {
    metaParts.push('key pinned');
  } else if (nodeMode === 'control' && signingPolicy === 'off') {
    metaParts.push('unsigned ok');
  }
  if (s.extraSessions && s.extraSessions > 0) {
    metaParts.push(`+${s.extraSessions} ${s.extraSessions === 1 ? 'session' : 'sessions'}`);
  }
  if (metaParts.length > 0) {
    const meta = doc.createElement('div');
    meta.className = 'card__meta';
    meta.textContent = metaParts.join(' · ');
    card.appendChild(meta);
  }

  // Compact footer actions: History + Steer + End session (on stale/idle)
  const hasSend = Boolean(s.id && typeof actions.onSend === 'function');
  const hasEnd = Boolean(
    (state === 'stale' || state === 'idle') &&
      s.id &&
      typeof actions.onEndSession === 'function'
  );
  if (projectId || hasSend || hasEnd) {
    const actionsRow = doc.createElement('div');
    actionsRow.className = 'card__actions';

    if (projectId) {
      const historyLink = doc.createElement('a');
      historyLink.className = 'btn btn--sm card__action-link';
      historyLink.setAttribute('href', `#/p/${encodeURIComponent(String(projectId))}?tab=history`);
      historyLink.textContent = 'History';
      actionsRow.appendChild(historyLink);
    }

    let steerForm = null;
    if (hasSend) {
      steerForm = doc.createElement('form');
      steerForm.className = 'card__steer-form';
      steerForm.hidden = true;

      if (signingPolicy === 'required' && actions.canSignControl === false) {
        const signWarn = doc.createElement('p');
        signWarn.className = 'field__hint';
        signWarn.textContent =
          'This machine requires Ed25519-signed control messages. Enable or unlock signing in Account before sending.';
        steerForm.appendChild(signWarn);
      }

      const steerInput = doc.createElement('input');
      steerInput.className = 'input input--sm';
      steerInput.setAttribute('type', 'text');
      steerInput.setAttribute('placeholder', 'Queue instruction for next turn…');
      steerInput.setAttribute('aria-label', 'Queue instruction for next turn');

      const sendBtn = doc.createElement('button');
      sendBtn.setAttribute('type', 'submit');
      sendBtn.className = 'btn btn--primary btn--sm';
      sendBtn.textContent = 'Send';

      const stopBtn = doc.createElement('button');
      stopBtn.setAttribute('type', 'button');
      stopBtn.className = 'btn btn--sm btn--danger';
      stopBtn.textContent = 'Wrap up';

      steerForm.addEventListener('submit', (ev) => {
        ev.preventDefault();
        const text = steerInput.value.trim();
        if (!text) return;
        sendBtn.disabled = true;
        actions.onSend(
          {
            session_id: String(s.id),
            kind: 'instruct',
            body: text,
          },
          sendBtn,
          steerInput
        );
      });

      stopBtn.addEventListener('click', () => {
        stopBtn.disabled = true;
        actions.onSend(
          {
            session_id: String(s.id),
            kind: 'stop',
            body: steerInput.value.trim(),
          },
          stopBtn,
          steerInput
        );
      });

      const steerBtnRow = doc.createElement('div');
      steerBtnRow.className = 'actions';
      steerBtnRow.appendChild(sendBtn);
      steerBtnRow.appendChild(stopBtn);

      const pendingQueueEl = renderPendingQueue(doc, sessionMsgs, {
        onEditMessage: actions.onEditMessage,
        onCancelMessage: actions.onCancelMessage,
      });
      if (pendingQueueEl) {
        steerForm.appendChild(pendingQueueEl);
      }

      const quickPrompts =
        Array.isArray(actions.quickPrompts) && actions.quickPrompts.length > 0
          ? actions.quickPrompts
          : DEFAULT_QUICK_PROMPTS;
      if (quickPrompts.length > 0) {
        const quickRow = doc.createElement('div');
        quickRow.className = 'quick-steer';
        for (const qp of quickPrompts) {
          const text = String(qp || '').trim();
          if (!text) continue;
          const qBtn = doc.createElement('button');
          qBtn.setAttribute('type', 'button');
          qBtn.className = 'chip chip--quick';
          qBtn.textContent = text;
          qBtn.addEventListener('click', () => {
            qBtn.disabled = true;
            actions.onSend(
              {
                session_id: String(s.id),
                kind: 'instruct',
                body: text,
              },
              qBtn,
              steerInput
            );
          });
          quickRow.appendChild(qBtn);
        }
        steerForm.appendChild(quickRow);
      }

      steerForm.appendChild(steerInput);
      steerForm.appendChild(steerBtnRow);

      const steerToggle = doc.createElement('button');
      steerToggle.setAttribute('type', 'button');
      steerToggle.className = 'btn btn--sm';
      steerToggle.textContent = 'Steer';
      steerToggle.addEventListener('click', () => {
        steerForm.hidden = !steerForm.hidden;
        if (!steerForm.hidden) {
          steerInput.focus();
        }
      });
      if (openQueueTrigger) {
        openQueueTrigger.addEventListener('click', () => {
          steerForm.hidden = false;
        });
      }
      actionsRow.appendChild(steerToggle);
    }

    if (hasEnd) {
      const endBtn = doc.createElement('button');
      endBtn.setAttribute('type', 'button');
      endBtn.className = 'btn btn--sm';
      endBtn.textContent = 'End session';

      const confirmBox = doc.createElement('span');
      confirmBox.className = 'end-confirm';
      confirmBox.hidden = true;

      const confirmLabel = doc.createElement('span');
      confirmLabel.className = 'end-confirm__label';
      confirmLabel.textContent = 'End session?';

      const confirmBtn = doc.createElement('button');
      confirmBtn.setAttribute('type', 'button');
      confirmBtn.className = 'btn btn--sm btn--danger';
      confirmBtn.textContent = 'Confirm end';

      const cancelBtn = doc.createElement('button');
      cancelBtn.setAttribute('type', 'button');
      cancelBtn.className = 'btn btn--sm';
      cancelBtn.textContent = 'Cancel';

      endBtn.addEventListener('click', () => {
        endBtn.hidden = true;
        confirmBox.hidden = false;
      });
      cancelBtn.addEventListener('click', () => {
        confirmBox.hidden = true;
        endBtn.hidden = false;
      });
      confirmBtn.addEventListener('click', () => {
        confirmBtn.disabled = true;
        cancelBtn.disabled = true;
        actions.onEndSession(String(s.id), confirmBtn);
      });

      confirmBox.appendChild(confirmLabel);
      confirmBox.appendChild(confirmBtn);
      confirmBox.appendChild(cancelBtn);

      actionsRow.appendChild(endBtn);
      actionsRow.appendChild(confirmBox);
    }

    card.appendChild(actionsRow);
    if (steerForm) {
      card.appendChild(steerForm);
    }
  }

  return card;
}

const KNOWN_HARNESSES = ['antigravity', 'claude-code', 'codex'];
const INSTALL_UNIX =
  'brew install fivationhq/tap/cote  # or: curl -fsSL https://github.com/fivationhq/agentcote/releases/latest/download/install.sh | sh';
const INSTALL_WINDOWS =
  'irm https://github.com/fivationhq/agentcote/releases/latest/download/install.ps1 | iex';
const AGENT_PROMPT =
  'Set up AgentCote and register this project using the project-ops skill';

export function enrollCommands(origin, harness = 'claude-code', os = 'unix') {
  const cleanOrigin = String(origin || 'http://127.0.0.1:8090').replace(/\/+$/, '');
  const h = KNOWN_HARNESSES.includes(harness) ? harness : 'claude-code';
  const targetOS = os === 'windows' ? 'windows' : 'unix';
  return {
    harness: h,
    os: targetOS,
    install: targetOS === 'windows' ? INSTALL_WINDOWS : INSTALL_UNIX,
    init: `cote init --url ${cleanOrigin} --harness ${h}`,
    login: `cote login --url ${cleanOrigin}`,
    rules: 'cote rules init --workspace ask',
    enroll: `cote enroll --harness ${h}`,
    add: 'cote add --title "Demo App" --goal "Project goal" --status "Initial setup"',
    smoke: 'cote doctor --smoke',
    scan: 'cote scan --register ~/code',
    prompt: AGENT_PROMPT,
    agentPrompt: AGENT_PROMPT,
  };
}

export function renderChecklist(doc, checks) {
  const ul = doc.createElement('ul');
  ul.className = 'checklist';

  for (const item of checks || []) {
    if (!item || typeof item !== 'object') continue;
    const isOk = Boolean(item.ok);
    const isRequired = item.required !== false;

    const li = doc.createElement('li');
    li.className = `checklist__item ${
      isOk ? 'checklist__item--done' : isRequired ? 'checklist__item--missing' : 'checklist__item--optional'
    }`;

    const icon = doc.createElement('span');
    icon.className = `checklist__icon ${isOk ? 'checklist__icon--done' : 'checklist__icon--missing'}`;
    icon.setAttribute('aria-hidden', 'true');
    icon.textContent = isOk ? '✓' : '○';
    li.appendChild(icon);

    const body = doc.createElement('div');
    body.className = 'checklist__body';

    const titleRow = doc.createElement('div');
    titleRow.className = 'checklist__title-row';

    const labelEl = doc.createElement('span');
    labelEl.className = 'checklist__label';
    labelEl.textContent = String(item.label || item.id || '');
    titleRow.appendChild(labelEl);

    if (!isRequired) {
      const optBadge = doc.createElement('span');
      optBadge.className = 'badge badge--optional';
      optBadge.textContent = 'Optional';
      titleRow.appendChild(optBadge);
    }

    body.appendChild(titleRow);

    if (item.detail) {
      const detailEl = doc.createElement('div');
      detailEl.className = 'checklist__detail';
      detailEl.textContent = String(item.detail);
      body.appendChild(detailEl);
    }

    li.appendChild(body);

    if (
      item.action &&
      typeof item.action === 'object' &&
      typeof item.action.route === 'string' &&
      item.action.route.startsWith('#/')
    ) {
      const actionLink = doc.createElement('a');
      actionLink.className = 'btn checklist__action';
      actionLink.setAttribute('href', item.action.route);
      actionLink.textContent = String(item.action.label || 'Fix');
      li.appendChild(actionLink);
    }

    ul.appendChild(li);
  }

  return ul;
}

export function parseHashQuery(hash) {
  const raw = String(hash || '').replace(/^#/, '');
  const qIndex = raw.indexOf('?');
  const rawPath = qIndex >= 0 ? raw.slice(0, qIndex) : raw;
  const rawQuery = qIndex >= 0 ? raw.slice(qIndex + 1) : '';
  const path = rawPath === '' ? '/' : rawPath.startsWith('/') ? rawPath : '/' + rawPath;

  const query = {};
  if (rawQuery) {
    const params = new URLSearchParams(rawQuery);
    for (const [k, v] of params.entries()) {
      query[k] = v;
    }
  }
  return { path, query };
}

function getSessionProjectId(s) {
  if (!s || typeof s !== 'object') return '';
  if (typeof s.project === 'string' && s.project) return s.project;
  if (s.projectId) return String(s.projectId);
  if (s.project && typeof s.project === 'object' && s.project.id) return String(s.project.id);
  if (s.expand && s.expand.project && s.expand.project.id) return String(s.expand.project.id);
  return '';
}

export function idleProjects(projects, sessions, { workspace, query } = {}) {
  const activeProjectIds = new Set();
  for (const s of sessions || []) {
    if (!s || s.state === 'ended') continue;
    const pid = getSessionProjectId(s);
    if (pid) activeProjectIds.add(pid);
  }

  const out = [];
  for (const p of projects || []) {
    if (!p || p.archived) continue;
    if (p.id && activeProjectIds.has(String(p.id))) continue;
    const wsId =
      typeof p.workspace === 'string'
        ? p.workspace
        : (p.expand && p.expand.workspace && p.expand.workspace.id) || '';
    if (workspace && wsId !== workspace) continue;
    if (query && !matchesBoardQuery(p, query)) continue;
    out.push(p);
  }

  out.sort((a, b) => {
    const pinDiff = Number(Boolean(b.pinned)) - Number(Boolean(a.pinned));
    if (pinDiff !== 0) return pinDiff;
    const ta = String(a.title || '').toLowerCase();
    const tb = String(b.title || '').toLowerCase();
    return ta.localeCompare(tb);
  });

  return out;
}

export function archivedProjects(projects, { workspace, query } = {}) {
  const out = [];
  for (const p of projects || []) {
    if (!p || !p.archived) continue;
    const wsId =
      typeof p.workspace === 'string'
        ? p.workspace
        : (p.expand && p.expand.workspace && p.expand.workspace.id) || '';
    if (workspace && wsId !== workspace) continue;
    if (query && !matchesBoardQuery(p, query)) continue;
    out.push(p);
  }

  out.sort((a, b) => {
    const ta = String(a.title || '').toLowerCase();
    const tb = String(b.title || '').toLowerCase();
    return ta.localeCompare(tb);
  });

  return out;
}

export function renderIdleProjectCard(doc, project, actions = {}) {
  const p = project || {};
  const ws = (p.expand && p.expand.workspace) || null;
  const workspaceName = p.workspaceName || (ws && ws.name) || '';
  const workspaceColor = p.workspaceColor || (ws && ws.color) || '';
  const title = p.title || 'Untitled project';
  const goal = p.goal || '';
  const status = p.status || '';
  const env = p.env || 'dev';
  const pinned = Boolean(p.pinned);
  const tags = sanitizeTags(p.tags);
  const links = sanitizeLinks(p.links);

  const card = doc.createElement('article');
  card.className = 'card card--idle-project';
  if (p.id) {
    card.setAttribute('data-project-id', String(p.id));
  }

  const header = doc.createElement('div');
  header.className = 'card__header';

  const leftBadges = doc.createElement('div');
  leftBadges.className = 'card__badges';

  if (workspaceName) {
    const wsBadge = doc.createElement('span');
    wsBadge.className = 'badge badge--ws';

    const dot = doc.createElement('span');
    dot.className = 'ws-dot';
    if (workspaceColor && SAFE_COLOR_RE.test(workspaceColor.trim())) {
      dot.style.backgroundColor = workspaceColor.trim();
    }
    wsBadge.appendChild(dot);

    const wsText = doc.createElement('span');
    wsText.textContent = String(workspaceName);
    wsBadge.appendChild(wsText);

    leftBadges.appendChild(wsBadge);
  }

  if (env === 'prod') {
    const envBadge = doc.createElement('span');
    envBadge.className = 'badge badge--prod';
    envBadge.textContent = 'prod';
    leftBadges.appendChild(envBadge);
  }

  header.appendChild(leftBadges);

  if (p.id && typeof actions.onTogglePin === 'function') {
    const pinBtn = doc.createElement('button');
    pinBtn.setAttribute('type', 'button');
    pinBtn.className = `btn-icon card__pin${pinned ? ' card__pin--active' : ''}`;
    pinBtn.setAttribute('aria-label', pinned ? 'Unpin project' : 'Pin project');
    pinBtn.setAttribute('aria-pressed', pinned ? 'true' : 'false');
    pinBtn.setAttribute('title', pinned ? 'Unpin project' : 'Pin project');
    pinBtn.textContent = pinned ? '★' : '☆';
    pinBtn.addEventListener('click', () => {
      pinBtn.disabled = true;
      actions.onTogglePin(String(p.id), !pinned, pinBtn);
    });
    header.appendChild(pinBtn);
  } else if (pinned) {
    const pinMark = doc.createElement('span');
    pinMark.className = 'card__pin card__pin--active';
    pinMark.setAttribute('aria-label', 'Pinned project');
    pinMark.textContent = '★';
    header.appendChild(pinMark);
  }

  card.appendChild(header);

  if (p.id) {
    const link = doc.createElement('a');
    link.className = 'card__title';
    link.setAttribute('href', `#/p/${encodeURIComponent(String(p.id))}`);
    link.textContent = String(title);
    card.appendChild(link);
  } else {
    const heading = doc.createElement('h3');
    heading.className = 'card__title';
    heading.textContent = String(title);
    card.appendChild(heading);
  }

  if (goal) {
    const goalEl = doc.createElement('p');
    goalEl.className = 'card__goal';
    goalEl.textContent = String(goal);
    card.appendChild(goalEl);
  }

  if (status) {
    const statusEl = doc.createElement('p');
    statusEl.className = 'card__status';
    statusEl.textContent = String(status);
    card.appendChild(statusEl);
  }

  if (tags.length > 0) {
    const tagsRow = doc.createElement('div');
    tagsRow.className = 'card__tags';
    for (const tag of tags) {
      const chip = doc.createElement('span');
      chip.className = 'tag-chip';
      chip.textContent = `#${tag}`;
      tagsRow.appendChild(chip);
    }
    card.appendChild(tagsRow);
  }

  if (links.length > 0) {
    const linksRow = doc.createElement('div');
    linksRow.className = 'card__links';
    for (const lnk of links) {
      const a = doc.createElement('a');
      a.className = 'link-chip';
      a.setAttribute('href', lnk.url);
      a.setAttribute('target', '_blank');
      a.setAttribute('rel', 'noopener noreferrer');
      a.textContent = `${lnk.label} ↗`;
      linksRow.appendChild(a);
    }
    card.appendChild(linksRow);
  }

  if (p.id) {
    const actionsRow = doc.createElement('div');
    actionsRow.className = 'card__actions';

    const openLink = doc.createElement('a');
    openLink.className = 'btn btn--sm card__action-link';
    openLink.setAttribute('href', `#/p/${encodeURIComponent(String(p.id))}`);
    openLink.textContent = 'Open';
    actionsRow.appendChild(openLink);

    const settingsLink = doc.createElement('a');
    settingsLink.className = 'btn btn--sm card__action-link';
    settingsLink.setAttribute('href', `#/p/${encodeURIComponent(String(p.id))}?tab=settings`);
    settingsLink.textContent = 'Settings';
    actionsRow.appendChild(settingsLink);

    if (typeof actions.onDeleteProject === 'function') {
      const delBtn = doc.createElement('button');
      delBtn.setAttribute('type', 'button');
      delBtn.className = 'btn btn--sm';
      delBtn.textContent = 'Delete';

      const confirmBox = doc.createElement('span');
      confirmBox.className = 'end-confirm';
      confirmBox.hidden = true;

      const lbl = doc.createElement('span');
      lbl.className = 'end-confirm__label';
      lbl.textContent = 'Delete project?';

      const confirmBtn = doc.createElement('button');
      confirmBtn.setAttribute('type', 'button');
      confirmBtn.className = 'btn btn--sm btn--danger';
      confirmBtn.textContent = 'Confirm delete';

      const cancelBtn = doc.createElement('button');
      cancelBtn.setAttribute('type', 'button');
      cancelBtn.className = 'btn btn--sm';
      cancelBtn.textContent = 'Cancel';

      delBtn.addEventListener('click', () => {
        delBtn.hidden = true;
        confirmBox.hidden = false;
      });
      cancelBtn.addEventListener('click', () => {
        confirmBox.hidden = true;
        delBtn.hidden = false;
      });
      confirmBtn.addEventListener('click', () => {
        confirmBtn.disabled = true;
        cancelBtn.disabled = true;
        actions.onDeleteProject(p, confirmBtn, keep.checked());
      });

      const keep = keepHistoryField(doc);
      confirmBox.appendChild(lbl);
      confirmBox.appendChild(keep.node);
      confirmBox.appendChild(confirmBtn);
      confirmBox.appendChild(cancelBtn);
      actionsRow.appendChild(delBtn);
      actionsRow.appendChild(confirmBox);
    }

    card.appendChild(actionsRow);
  }

  return card;
}

export function planEnrollWorkspaces(existingWorkspaces, requestedParam) {
  const existing = Array.isArray(existingWorkspaces) ? existingWorkspaces : [];
  const raw = typeof requestedParam === 'string' ? requestedParam.trim() : '';

  if (!raw) {
    return {
      precheckedIds: existing.map((w) => String(w.id)).filter(Boolean),
      toCreate: [],
    };
  }

  const byLowerName = new Map();
  for (const ws of existing) {
    if (ws && ws.name && ws.id) {
      byLowerName.set(String(ws.name).trim().toLowerCase(), String(ws.id));
    }
  }

  const precheckedIds = [];
  const seenIds = new Set();
  const toCreate = [];
  const seenCreate = new Set();

  for (const part of raw.split(',')) {
    const name = part.trim();
    if (!name) continue;
    const key = name.toLowerCase();
    const matchId = byLowerName.get(key);
    if (matchId) {
      if (!seenIds.has(matchId)) {
        seenIds.add(matchId);
        precheckedIds.push(matchId);
      }
    } else if (!seenCreate.has(key)) {
      seenCreate.add(key);
      toCreate.push(name);
    }
  }

  return { precheckedIds, toCreate };
}

export function groupNodes(nodes, wsById = {}) {
  const lookup =
    wsById instanceof Map
      ? wsById
      : new Map(Object.entries(wsById || {}));
  const groups = new Map();

  for (const n of nodes || []) {
    if (!n) continue;
    const machine = String(n.machine || 'unknown');
    const harness = String(n.harness || 'unknown');
    const key = `${machine}\u0000${harness}`;

    const wsId = String(n.workspace || '');
    const ws =
      lookup.get(wsId) ||
      (n.expand && n.expand.workspace) ||
      null;
    const workspaceName = (ws && ws.name) ? String(ws.name) : wsId || 'Workspace';
    const workspaceColor = (ws && ws.color) ? String(ws.color) : '';

    let group = groups.get(key);
    if (!group) {
      group = {
        key,
        machine,
        harness,
        nodes: [],
        activeCount: 0,
        revokedCount: 0,
        lastSeen: '',
        _lastSeenTs: 0,
      };
      groups.set(key, group);
    }

    const revoked = Boolean(n.revoked);
    if (revoked) {
      group.revokedCount += 1;
    } else {
      group.activeCount += 1;
    }

    const ts = parseTimestamp(n.last_seen);
    if (!Number.isNaN(ts) && ts > group._lastSeenTs) {
      group._lastSeenTs = ts;
      group.lastSeen = String(n.last_seen);
    }

    group.nodes.push({
      id: String(n.id || ''),
      workspaceId: wsId,
      workspaceName,
      workspaceColor,
      label: n.label ? String(n.label) : '',
      mode_cap: n.mode_cap ? String(n.mode_cap) : '',
      cli_version: n.cli_version ? String(n.cli_version) : '',
      revoked,
      last_seen: n.last_seen ? String(n.last_seen) : '',
    });
  }

  const result = Array.from(groups.values());
  for (const g of result) {
    g.nodes.sort((a, b) => {
      if (a.revoked !== b.revoked) return a.revoked ? 1 : -1;
      return a.workspaceName.toLowerCase().localeCompare(b.workspaceName.toLowerCase());
    });
  }

  result.sort((a, b) => {
    if (a._lastSeenTs !== b._lastSeenTs) return b._lastSeenTs - a._lastSeenTs;
    const m = a.machine.toLowerCase().localeCompare(b.machine.toLowerCase());
    if (m !== 0) return m;
    return a.harness.toLowerCase().localeCompare(b.harness.toLowerCase());
  });

  return result.map(({ _lastSeenTs, ...clean }) => clean);
}

export function renderNodeGroup(doc, group, { onRevokeNode, onRevokeAll, onRenameNode, now } = {}) {
  const card = doc.createElement('article');
  card.className = 'node-group';

  const header = doc.createElement('div');
  header.className = 'node-group__header';

  const info = doc.createElement('div');
  info.className = 'list-item__info';

  const title = doc.createElement('div');
  title.className = 'list-item__title';
  title.textContent = `${group.machine} · ${group.harness}`;
  info.appendChild(title);

  const summaryParts = [];
  if (group.activeCount > 0) summaryParts.push(`${group.activeCount} active`);
  if (group.revokedCount > 0) summaryParts.push(`${group.revokedCount} revoked`);
  summaryParts.push(
    group.lastSeen ? `Last seen ${ageLabel(group.lastSeen, now)} ago` : 'Never seen'
  );

  const meta = doc.createElement('div');
  meta.className = 'list-item__meta';
  meta.textContent = summaryParts.join(' · ');
  info.appendChild(meta);

  header.appendChild(info);

  if (group.activeCount > 0) {
    const revokeAllBtn = doc.createElement('button');
    revokeAllBtn.setAttribute('type', 'button');
    revokeAllBtn.className = 'btn btn--danger';
    revokeAllBtn.textContent = 'Revoke all';
    if (typeof onRevokeAll === 'function') {
      revokeAllBtn.addEventListener('click', () => onRevokeAll(group, revokeAllBtn));
    }
    header.appendChild(revokeAllBtn);
  }

  card.appendChild(header);

  const rows = doc.createElement('div');
  rows.className = 'node-group__rows';

  for (const n of group.nodes || []) {
    const row = doc.createElement('div');
    row.className = 'node-group__row';

    const left = doc.createElement('div');
    left.className = 'card__badges';

    const wsBadge = doc.createElement('span');
    wsBadge.className = 'badge badge--ws';

    const dot = doc.createElement('span');
    dot.className = 'ws-dot';
    if (n.workspaceColor && SAFE_COLOR_RE.test(n.workspaceColor.trim())) {
      dot.style.backgroundColor = n.workspaceColor.trim();
    }
    wsBadge.appendChild(dot);

    const wsText = doc.createElement('span');
    wsText.textContent = String(n.workspaceName);
    wsBadge.appendChild(wsText);

    left.appendChild(wsBadge);

    if (n.label) {
      const lblBadge = doc.createElement('span');
      lblBadge.className = 'badge';
      lblBadge.textContent = String(n.label);
      left.appendChild(lblBadge);
    }

    if (n.mode_cap === 'control') {
      const modeBadge = doc.createElement('span');
      modeBadge.className = 'badge badge--control';
      modeBadge.textContent = 'control';
      left.appendChild(modeBadge);
    } else if (n.mode_cap === 'monitor') {
      const modeBadge = doc.createElement('span');
      modeBadge.className = 'badge badge--monitor';
      modeBadge.textContent = 'monitor';
      left.appendChild(modeBadge);
    }

    if (n.cli_version) {
      const verBadge = doc.createElement('span');
      verBadge.className = 'badge badge--version';
      verBadge.textContent = String(n.cli_version);
      left.appendChild(verBadge);
    }

    if (n.signing_policy === 'required') {
      const spBadge = doc.createElement('span');
      spBadge.className = 'badge badge--active';
      spBadge.textContent = 'signed required';
      left.appendChild(spBadge);
    } else if (n.signing_policy === 'pinned') {
      const spBadge = doc.createElement('span');
      spBadge.className = 'badge';
      spBadge.textContent = 'key pinned';
      left.appendChild(spBadge);
    } else if (n.mode_cap === 'control' && n.signing_policy === 'off') {
      const spBadge = doc.createElement('span');
      spBadge.className = 'badge badge--warn';
      spBadge.textContent = 'unsigned ok';
      left.appendChild(spBadge);
    }

    const statusBadge = doc.createElement('span');
    statusBadge.className = `badge ${n.revoked ? 'badge--revoked' : 'badge--active'}`;
    statusBadge.textContent = n.revoked ? 'Revoked' : 'Active';
    left.appendChild(statusBadge);

    row.appendChild(left);

    const rightActions = doc.createElement('div');
    rightActions.className = 'actions';

    let renameForm = null;
    if (!n.revoked && typeof onRenameNode === 'function' && n.id) {
      renameForm = doc.createElement('form');
      renameForm.className = 'node-rename-form';
      renameForm.hidden = true;

      const labelInput = doc.createElement('input');
      labelInput.className = 'input input--sm';
      labelInput.setAttribute('type', 'text');
      labelInput.setAttribute('maxlength', '100');
      labelInput.setAttribute('placeholder', 'Friendly label (e.g. Work MacBook)');
      labelInput.setAttribute('aria-label', 'Node label');
      labelInput.value = n.label || '';

      const saveBtn = doc.createElement('button');
      saveBtn.setAttribute('type', 'submit');
      saveBtn.className = 'btn btn--primary btn--sm';
      saveBtn.textContent = 'Save';

      const cancelBtn = doc.createElement('button');
      cancelBtn.setAttribute('type', 'button');
      cancelBtn.className = 'btn btn--sm';
      cancelBtn.textContent = 'Cancel';

      const renameBtn = doc.createElement('button');
      renameBtn.setAttribute('type', 'button');
      renameBtn.className = 'btn btn--sm';
      renameBtn.textContent = 'Rename';

      renameBtn.addEventListener('click', () => {
        labelInput.value = n.label || '';
        renameForm.hidden = false;
        renameBtn.hidden = true;
        labelInput.focus();
      });

      cancelBtn.addEventListener('click', () => {
        renameForm.hidden = true;
        renameBtn.hidden = false;
      });

      renameForm.addEventListener('submit', (ev) => {
        ev.preventDefault();
        saveBtn.disabled = true;
        onRenameNode(n, labelInput.value.trim(), saveBtn);
      });

      renameForm.appendChild(labelInput);
      renameForm.appendChild(saveBtn);
      renameForm.appendChild(cancelBtn);
      rightActions.appendChild(renameBtn);
    }

    if (!n.revoked) {
      const revokeBtn = doc.createElement('button');
      revokeBtn.setAttribute('type', 'button');
      revokeBtn.className = 'btn btn--danger btn--sm';
      revokeBtn.textContent = 'Revoke';
      if (typeof onRevokeNode === 'function') {
        revokeBtn.addEventListener('click', () => onRevokeNode(n, group, revokeBtn));
      }
      rightActions.appendChild(revokeBtn);
    }

    if (rightActions.childNodes.length > 0) {
      row.appendChild(rightActions);
    }

    rows.appendChild(row);
    if (renameForm) {
      rows.appendChild(renameForm);
    }
  }

  card.appendChild(rows);
  return card;
}

export function formatRecoveryCodesText(codes, origin = '') {
  const cleanOrigin = String(origin || '').replace(/\/+$/, '');
  const list = Array.isArray(codes) ? codes : [];
  const lines = [
    'AgentCote Recovery Codes',
    cleanOrigin ? `Hub: ${cleanOrigin}` : '',
    '',
    'Store these one-time recovery codes in a safe place.',
    'Each code is single-use and will not be shown again.',
    '',
    ...list.map((c, idx) => `${idx + 1}. ${String(c)}`),
    '',
  ];
  return lines.filter((line, idx) => !(idx === 1 && line === '')).join('\n');
}

function timelineFallback(eventType, payload) {
  const p = payload && typeof payload === 'object' ? payload : {};
  switch (eventType) {
    case 'heartbeat':
      return p.tool ? `Tool activity: ${String(p.tool)}` : 'Session heartbeat';
    case 'turn.end':
      return 'Turn completed (idle)';
    case 'session.start':
      return 'Session started';
    case 'session.end':
      return 'Session ended';
    case 'error':
      return 'Error event';
    case 'question':
      return 'Question raised';
    case 'permission.request':
      return 'Permission requested';
    case 'stop':
      return 'Wrap-up requested';
    default:
      return '';
  }
}

function resolveSessionMeta(sessionId, sessionsById) {
  const sid = sessionId ? String(sessionId) : '';
  const sess = (sid && sessionsById && sessionsById[sid]) || null;
  const node = (sess && sess.expand && sess.expand.node) || null;
  const nodeLabel = [node && node.machine, node && node.harness].filter(Boolean).join(' · ');
  const harnessSessionId = (sess && sess.harness_session_id) ? String(sess.harness_session_id) : '';
  return { sessionId: sid, nodeLabel, harnessSessionId };
}

export function mergeTimeline(events, messages, sessionsById = {}) {
  const items = [];

  for (const ev of events || []) {
    if (!ev) continue;
    const ts = parseTimestamp(ev.at);
    const payload = ev.payload && typeof ev.payload === 'object' ? ev.payload : {};
    const eventType = String(ev.type || 'event');
    const text =
      payload.text !== undefined
        ? String(payload.text)
        : payload.summary !== undefined
          ? String(payload.summary)
          : '';
    const meta = resolveSessionMeta(ev.session, sessionsById);
    items.push({
      id: String(ev.id || ''),
      source: 'event',
      eventType,
      badge: eventType,
      text,
      fallbackSummary: timelineFallback(eventType, payload),
      payload,
      truncated: Boolean(ev.truncated),
      deliveryStatus: '',
      choice: '',
      origin: '',
      seq: null,
      expires: '',
      sessionId: meta.sessionId,
      nodeLabel: meta.nodeLabel,
      harnessSessionId: meta.harnessSessionId,
      at: ev.at ? String(ev.at) : '',
      timestamp: Number.isNaN(ts) ? 0 : ts,
    });
  }

  for (const msg of messages || []) {
    if (!msg) continue;
    let ts = parseTimestamp(msg.created);
    let atStr = msg.created ? String(msg.created) : '';
    if (Number.isNaN(ts) && msg.expires) {
      const expTs = parseTimestamp(msg.expires);
      if (!Number.isNaN(expTs)) {
        ts = expTs - 24 * 3600 * 1000;
        atStr = new Date(ts).toISOString();
      }
    }
    if (Number.isNaN(ts) && msg.lease_until) {
      ts = parseTimestamp(msg.lease_until);
      atStr = String(msg.lease_until);
    }
    const kind = String(msg.kind || 'instruct');
    const choice = msg.choice ? String(msg.choice) : '';
    const body = msg.body ? String(msg.body) : '';
    const text = choice && body ? `[${choice}] ${body}` : body || choice;
    const meta = resolveSessionMeta(msg.session, sessionsById);
    items.push({
      id: String(msg.id || ''),
      source: 'message',
      eventType: kind,
      badge: `owner: ${kind}`,
      text,
      fallbackSummary: timelineFallback(kind, null),
      payload: null,
      truncated: false,
      deliveryStatus: String(msg.status || ''),
      signed: msg.sig_version === 'v1' && Boolean(msg.signature || msg.sig_key_id),
      sigVersion: msg.sig_version ? String(msg.sig_version) : '',
      sigKeyId: msg.sig_key_id ? String(msg.sig_key_id) : '',
      choice,
      origin: msg.origin ? String(msg.origin) : '',
      seq: msg.seq !== undefined && msg.seq !== null ? msg.seq : null,
      expires: msg.expires ? String(msg.expires) : '',
      sessionId: meta.sessionId,
      nodeLabel: meta.nodeLabel,
      harnessSessionId: meta.harnessSessionId,
      at: atStr,
      timestamp: Number.isNaN(ts) ? 0 : ts,
    });
  }

  items.sort((a, b) => b.timestamp - a.timestamp);
  return items;
}

export function filterTimeline(items, filterMode = 'updates') {
  const list = Array.isArray(items) ? items : [];
  if (filterMode === 'control') {
    return list.filter((item) => Boolean(item && item.source === 'message'));
  }
  if (filterMode !== 'updates') return list;
  return list.filter((item) => {
    if (!item) return false;
    if (item.source === 'message') return true;
    if (item.eventType === 'heartbeat') return false;
    if (item.eventType === 'turn.end' && !item.text) return false;
    return true;
  });
}

export function detectInstallMode({
  isStandalone = false,
  hasBeforeInstallPrompt = false,
  userAgent = '',
} = {}) {
  if (isStandalone) return 'installed';
  if (hasBeforeInstallPrompt) return 'prompt';
  const ua = String(userAgent || '');
  const isIOS = /iPhone|iPad|iPod/i.test(ua);
  const isSafari = /Safari/i.test(ua) && !/CriOS|FxiOS|EdgiOS/i.test(ua);
  if (isIOS && isSafari) return 'ios';
  return 'none';
}

export const FAQ_ITEMS = [
  {
    id: 'cote-console',
    category: 'Steering & Control',
    question: 'Can I answer and steer all my sessions from one terminal?',
    answer:
      'Yes. Run cote console, compare the code in your browser and click Approve. It lists every session, tells you when one needs you, and takes your answers and instructions. While a console is open, a Claude Code session in control mode that asks a question waits up to 10 minutes for your answer, sent from the console or from this dashboard. Without an open console, an answer from the dashboard arrives at the end of the turn, after the question was answered in the session\'s own terminal. Permission prompts and several questions at once can only be answered there.',
    commands: ['cote console', 'cote mode set control'],
    links: [{ label: 'Pairing code for cote console --pair', route: '#/account?tab=session' }],
  },
  {
    id: 'realtime-vs-delays',
    category: 'Timing & Updates',
    question: 'What updates immediately vs. what has a delay or waiting time?',
    answer:
      'Near-instant (~1 second): the dashboard board uses PocketBase realtime SSE, Claude Code lifecycle hooks push state changes (Working, Needs you, Idle, questions, permissions, session start/end) immediately, and waking an idle Claude Code session in control mode uses cote listen --rewake over SSE (with a 30-second fallback poll and zero LLM cost while idle). Configurable interval (1–60 min, default 5 min): narrative cote status summary reminders inside active sessions. Lowering a project to 1 min gives faster written summaries but adds extra agent tool turns and token usage; 5 min is recommended for routine runs. Other schedules: Antigravity and Codex pull queued steering messages when the agent runs cote inbox at milestones/turn boundaries; the server checks for stale sessions every 5 min (flagging silent Working sessions after 60 min); the PWA checks for app updates on tab return and every 15 min (or manually in Account -> App & PWA); owner login sessions last 7 days and can be extended anytime in Account -> Session & Mobile.',
    commands: ['cote listen --rewake', 'cote inbox', 'cote status "<summary>"'],
    links: [
      { label: 'Workspace Intervals', route: '#/workspaces' },
      { label: 'Account & App Updates', route: '#/account?tab=app' },
    ],
  },
  {
    id: 'control-signing',
    category: 'Security & Signing',
    question: 'How do Ed25519 Signed Control Messages work?',
    answer:
      'Enable Control Signing in Account -> Security to generate an Ed25519 keypair in your browser and store a passphrase-encrypted zero-knowledge backup on the hub. Every steering message is signed client-side and shows a Signed badge across the board, pending queue, and history. On your workstation, run cote trust --require-signed to pin the public key and refuse unsigned or tampered messages locally even if the hub were compromised. On a new phone or browser, enter your backup passphrase once in Account -> Security to unlock signing.',
    commands: ['cote trust --require-signed', 'cote mode set control --require-signed', 'cote mode'],
    links: [{ label: 'Configure Control Signing', route: '#/account?tab=security' }],
  },
  {
    id: 'queued-steering',
    category: 'Steering & Control',
    question: 'Why are my steering messages staying "queued" instead of delivering?',
    answer:
      'Machines enroll in read-only monitor mode by default. To deliver queued replies and steering instructions automatically, switch the machine to control mode, reload hooks in any already-open Claude Code session, or manually inspect/drain messages with cote inbox.',
    commands: ['cote mode set control', '/reload-plugins', 'cote inbox'],
    links: [
      { label: 'Check Status & Doctor', route: '#/doctor' },
      { label: 'View Nodes', route: '#/nodes' },
    ],
  },
  {
    id: 'mobile-qr-login',
    category: 'Mobile & Sign-in',
    question: 'How do I sign in on my phone with QR code or the 8-character code?',
    answer:
      'On your signed-in computer, open Account -> Session & Mobile and generate a 90-second login QR. Scan it with your phone camera to sign in immediately with no password or MFA prompt. If you use the installed iPhone/iPad Home Screen PWA (which has separate storage from Safari), open the installed app, tap "Sign in from PC (QR / code)" on the login screen, and enter the 8-character XXXX-XXXX code. Owner sessions stay valid for 7 days, show a live countdown on the board, and can be extended anytime with "Extend session".',
    commands: [],
    links: [{ label: 'Open Account (Session & QR)', route: '#/account?tab=session' }],
  },
  {
    id: 'local-models',
    category: 'Harnesses & Hooks',
    question: 'Does AgentCote work with Claude Code and Codex using local models (Ollama, vLLM, LM Studio)?',
    answer:
      'Yes — this is one of AgentCote\'s core strengths. Official vendor remote-control apps only work when you use the vendor\'s hosted cloud APIs and vendor account. Because AgentCote integrates through local harness hooks and the cote CLI with zero vendor logins, it works identically whether Claude Code or Codex is backed by a cloud API, Ollama, vLLM, LM Studio, llama.cpp, or a private corporate proxy.',
    commands: ['cote init --url https://your-hub --harness claude-code', 'cote doctor --smoke'],
    links: [{ label: 'Enroll & Harness Setup', route: '#/enroll' }],
  },
  {
    id: 'missing-updates',
    category: 'Harnesses & Hooks',
    question: 'Why am I not seeing automatic updates from Claude Code, Antigravity, or Codex?',
    answer:
      'In Claude Code, run /reload-plugins (or restart) after enrolling so hooks activate. In Antigravity, verify hooks.json was installed by cote setup-harness --harness antigravity. In local Codex CLI, approve unsandboxed/escalated execution for cote commands because the default sandbox blocks outbound network and Keychain. Make sure the repo does not contain a .cote-disable file.',
    commands: ['cote doctor --smoke', 'cote hook-test', 'cote setup-harness --harness claude-code'],
    links: [
      { label: 'Enroll & Harness Setup', route: '#/enroll' },
      { label: 'Status & Doctor', route: '#/doctor' },
    ],
  },
  {
    id: 'pwa-install',
    category: 'Mobile & Sign-in',
    question: 'How do I install AgentCote as a Home Screen app (PWA) and keep it updated?',
    answer:
      'On iPhone or iPad (Safari), tap the Share button and choose "Add to Home Screen". On Android (Chrome), tap the browser menu (⋮) and choose "Install app" or "Add to Home screen". On desktop Chrome or Edge, click the install icon in the address bar or use Account -> App & PWA. The PWA automatically checks for updates when you return to the app and every 15 minutes, showing a reload banner when a new version is ready — or tap "Check for app update" in Account -> App & PWA anytime.',
    commands: [],
    links: [{ label: 'Account & App Install', route: '#/account?tab=app' }],
  },
  {
    id: 'cloud-headless-tokens',
    category: 'Cloud & Headless',
    question: 'How do I connect Antigravity Cloud, Remote Agents, or headless Linux/GPU servers?',
    answer:
      'Interactive enrollment and macOS Keychain are unavailable in ephemeral cloud containers. Create a single-workspace revocable node token on Fleet -> Enroll. For Antigravity Remote Agents, add the token as a Network Secret header (X-Cote-Node-Token) with COTE_AUTH_MODE=proxy so secrets stay outside the container.',
    commands: ['export COTE_HUB_URL=https://your-hub', 'export COTE_NODE_TOKEN=<token>'],
    links: [
      { label: 'Create Cloud Node Token', route: '#/enroll' },
      { label: 'Manage & Revoke Nodes', route: '#/nodes' },
    ],
  },
  {
    id: 'archive-unregister-monitor',
    category: 'Projects & Safety',
    question: 'How do I end sessions, delete registered projects, archive, or switch back to monitor mode?',
    answer:
      'Destructive board actions (End session, Clear all stale, and Delete on idle registered project cards) all use inline two-step confirmation so you cannot trigger them by accident on mobile. Archiving a project in its Settings tab ends active sessions, ignores future hook events, and preserves history. Deleting a project removes its sessions and messages; keep "Keep a history entry" ticked to leave its outcome on the Portfolio page. To also stop local hooks in that repo, run cote remove inside the repo folder. To disable remote steering while keeping status updates, switch back to monitor mode.',
    commands: ['cote remove', 'cote mode set monitor'],
    links: [{ label: 'Go to Board', route: '#/' }],
  },
  {
    id: 'project-history',
    category: 'Projects & Safety',
    question: 'How do I see which projects I finished, paused or abandoned?',
    answer:
      'Open the Portfolio page (on a phone, use the Portfolio button on the Board). It lists every project by the year you started it, with how it ended, why, and how many days had recorded work. "Needs an answer" shows projects that went quiet and suggestions from sessions. A session can suggest an outcome with cote outcome, but nothing changes until you confirm it. Several repos can be joined into one project, and the history stays when old events are removed.',
    commands: ['cote outcome done --note "Shipped v1"', 'cote outcome paused --reason waiting'],
    links: [{ label: 'Open Portfolio', route: '#/portfolio' }],
  },
  {
    id: 'collaboration',
    category: 'Collaboration',
    question: 'How can my sessions work together?',
    answer:
      'Collaboration is in beta and off by default. Set the project to Standard in its Settings tab, then run cote collab set info on the machine (or act, to let agents claim action cards you approved). Opted-in sessions can use chat rooms, read notes you published or verified, and claim a branch or file for a while. Posts in #general wait for your approval. Text from other sessions is never treated as an instruction from you, and keys or passwords don\'t belong in chat.',
    commands: ['cote collab set info', 'cote chat rooms', 'cote claim <branch-or-file> --ttl 30m'],
    links: [{ label: 'Open Chat', route: '#/chat' }],
  },
  {
    id: 'resources-limits',
    category: 'Resources & Limits',
    question: 'How do I see my machines, local models and plan limits?',
    answer:
      'Run cote resources scan --push on each machine to report its hardware, local models and CLIs, and cote resources quota to report a plan\'s usage and reset time. Limits are reported, not read from your vendor accounts, so each one shows its source and age. Only the names of API-key variables are sent, never their values. The Security page shows each machine\'s own limits: collaboration level, control mode and signing.',
    commands: ['cote resources scan --push', 'cote resources quota --harness claude-code --used 42 --resets 2d --push'],
    links: [
      { label: 'Open Resources', route: '#/resources' },
      { label: 'Open Security', route: '#/security' },
    ],
  },
  {
    id: 'update-and-reset',
    category: 'CLI Maintenance',
    question: 'How do I update the cote CLI or reset local configuration?',
    answer:
      'Run cote update (or brew upgrade cote) to install the latest CLI release. The hub is upgraded separately: the dashboard shows its version, and cote doctor tells you when the hub is older than the CLI needs. If you need to clear stale local credentials, tokens, or rules and start fresh on a workstation, run cote reset and re-enroll.',
    commands: ['cote update', 'cote reset'],
    links: [{ label: 'Enroll Machine', route: '#/enroll' }],
  },
  {
    id: 'per-repo-rules',
    category: 'Projects & Safety',
    question: 'How do per-repo mode rules and .cote-disable work?',
    answer:
      'Use cote rules init to configure default workspace mapping and per-directory mode policies (monitor vs control). Placing an empty .cote-disable file in any repository root completely silences AgentCote hooks for that repository.',
    commands: ['cote rules init --workspace ask', 'touch .cote-disable'],
    links: [{ label: 'Enroll & Setup Guide', route: '#/enroll' }],
  },
  {
    id: 'debugging-mode',
    category: 'Troubleshooting',
    question: 'How do I use Debugging Mode and the adaptive navigation?',
    answer:
      'Use the left sidebar on desktop (collapsible to a compact icon rail) or the bottom tab bar on mobile to switch between Board, Chat, Fleet (Nodes / Enroll / Workspaces / Resources), System (Status & Debug / Security / Help & FAQ), and Account (Session & Mobile / Security / Alerts & Data / App & PWA). Enable Debugging Mode on System -> Status & Debug (#/doctor) to display a DEBUG pill, inspect live server queue counts and redacted client logs, and copy a diagnostic report.',
    commands: ['cote debug on', 'cote debug tail', 'cote hook-test', 'cote doctor --smoke --json'],
    links: [{ label: 'Open Status & Debugging Mode', route: '#/doctor' }],
  },
];

export function filterFaqItems(items, query) {
  const list = Array.isArray(items) ? items : [];
  const q = String(query || '').trim().toLowerCase();
  if (!q) return list;
  return list.filter((item) => {
    if (!item || typeof item !== 'object') return false;
    const parts = [
      item.category,
      item.question,
      item.answer,
      ...(Array.isArray(item.commands) ? item.commands : []),
    ];
    const haystack = parts
      .filter(Boolean)
      .map((p) => String(p).toLowerCase())
      .join(' ');
    return haystack.includes(q);
  });
}

export function redactDebugText(text) {
  let out = String(text ?? '');
  if (!out) return '';
  // Redact JWTs
  out = out.replace(/eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}/g, '[REDACTED_JWT]');
  // Redact Bearer tokens
  out = out.replace(/(Bearer\s+)[A-Za-z0-9._~+/=-]{8,}/gi, '$1[REDACTED]');
  // Redact X-Cote-Node-Token headers and env vars
  out = out.replace(/(X-Cote-Node-Token\s*[:=]\s*)([^\s"',;]+)/gi, '$1[REDACTED]');
  out = out.replace(/(COTE_NODE_TOKEN\s*=\s*)([^\s"',;]+)/gi, '$1[REDACTED]');
  // Redact query/form secrets: token=, qr=, secret=, password=, code=
  out = out.replace(/([?&](?:token|qr|secret|password|totp_secret)=)([^&#\s]+)/gi, '$1[REDACTED]');
  // Redact JSON sensitive string fields
  out = out.replace(
    /("(?:token|password|current_password|new_password|secret|totp_secret|node_token|authorization)"\s*:\s*")([^"]*)(")/gi,
    '$1[REDACTED]$3'
  );
  // Redact recovery_codes arrays
  out = out.replace(/("recovery_codes"\s*:\s*)\[[^\]]*\]/gi, '$1["[REDACTED]"]');
  // Redact prefixed tokens (cote_*, nt_*)
  out = out.replace(/\b(?:cote|nt)_[A-Za-z0-9_-]{16,}\b/g, '[REDACTED_TOKEN]');
  return out;
}

export function formatDebugReport({
  serverDebug = null,
  clientInfo = {},
  logs = [],
  generatedAt = new Date().toISOString(),
} = {}) {
  const payload = {
    generated_at: String(generatedAt || new Date().toISOString()),
    client: clientInfo && typeof clientInfo === 'object' ? clientInfo : {},
    server: serverDebug || null,
    client_logs: Array.isArray(logs) ? logs.slice(-100) : [],
  };
  let raw = '';
  try {
    raw = JSON.stringify(payload, null, 2);
  } catch (_) {
    raw = String(payload);
  }
  return redactDebugText(raw);
}

export const NAV_SECTIONS = {
  board: { id: 'board', label: 'Board', defaultRoute: '#/' },
  portfolio: { id: 'portfolio', label: 'Portfolio', defaultRoute: '#/portfolio' },
  chat: { id: 'chat', label: 'Chat', defaultRoute: '#/chat' },
  fleet: {
    id: 'fleet',
    label: 'Fleet',
    defaultRoute: '#/nodes',
    tabs: [
      { path: '/nodes', href: '#/nodes', label: 'Nodes' },
      { path: '/enroll', href: '#/enroll', label: 'Enroll' },
      { path: '/workspaces', href: '#/workspaces', label: 'Workspaces' },
      { path: '/resources', href: '#/resources', label: 'Resources' },
    ],
  },
  system: {
    id: 'system',
    label: 'System',
    defaultRoute: '#/doctor',
    tabs: [
      { path: '/doctor', href: '#/doctor', label: 'Status & Debug' },
      { path: '/security', href: '#/security', label: 'Security' },
      { path: '/help', href: '#/help', label: 'Help & FAQ' },
    ],
  },
  account: { id: 'account', label: 'Account', defaultRoute: '#/account' },
};

export function resolveNavSection(routePath) {
  let raw = String(routePath || '/').trim();
  if (raw.startsWith('#')) raw = raw.slice(1);
  const qIdx = raw.indexOf('?');
  if (qIdx >= 0) raw = raw.slice(0, qIdx);
  if (!raw || raw === '/') return 'board';
  if (!raw.startsWith('/')) raw = '/' + raw;
  if (raw === '/login' || raw.startsWith('/setup/')) return '';
  if (raw === '/portfolio') return 'portfolio';
  if (raw === '/chat') return 'chat';
  if (raw === '/nodes' || raw === '/enroll' || raw === '/workspaces' || raw === '/resources') return 'fleet';
  if (raw === '/doctor' || raw === '/help' || raw === '/security') return 'system';
  if (raw === '/account') return 'account';
  if (raw.startsWith('/p/')) return 'board';
  return 'board';
}

const VALID_ACCOUNT_TABS = new Set(['session', 'security', 'alerts', 'app']);

export function resolveAccountTab(tabParam) {
  const norm = String(tabParam || '').trim().toLowerCase();
  return VALID_ACCOUNT_TABS.has(norm) ? norm : 'session';
}

export const TOUR_STEPS = [
  { id: 'welcome', label: '1. Overview' },
  { id: 'connect', label: '2. Connect' },
  { id: 'register', label: '3. Projects' },
  { id: 'mobile', label: '4. Mobile' },
  { id: 'control', label: '5. Control' },
  { id: 'explore', label: '6. Explore' },
];

// Pages the tour points to once sessions are reporting.
export const TOUR_EXPLORE = [
  {
    route: '#/portfolio',
    label: 'Portfolio',
    text: 'every project you started, by year: finished, paused or dropped, and why. Sessions can suggest an outcome with cote outcome; you confirm it.',
  },
  {
    route: '#/resources',
    label: 'Resources',
    text: 'each machine\'s hardware and local models, and how much of each plan is used. Fill it with cote resources scan --push.',
  },
  {
    route: '#/chat',
    label: 'Chat (beta)',
    text: 'rooms, shared notes and claims for sessions you opt in. Off until you set the project to Standard and run cote collab set info.',
  },
  {
    route: '#/security',
    label: 'Security',
    text: 'a read-only view of the hub\'s settings and each machine\'s own limits.',
  },
];

export function evaluateTourProgress(status, signingEnabled = false) {
  const counts = (status && status.counts && typeof status.counts === 'object') ? status.counts : {};
  const hasWorkspaces = Number(counts.workspaces || 0) > 0;
  const hasNodes = Number(counts.active_nodes || 0) > 0;
  const hasProjects = Number(counts.projects || 0) > 0;
  const hasSigning = Boolean(signingEnabled);
  const completedCount = (hasWorkspaces ? 1 : 0) + (hasNodes ? 1 : 0) + (hasProjects ? 1 : 0);
  return {
    hasWorkspaces,
    hasNodes,
    hasProjects,
    hasSigning,
    completedCount,
    totalRequired: 3,
    isReadyForBoard: hasWorkspaces && hasNodes && hasProjects,
  };
}

export function renderChatMessageRow(doc, msg, actions = {}) {
  const isOwner = msg && msg.sender_type === 'owner';
  const isPending = msg && msg.status === 'pending';

  const row = doc.createElement('article');
  row.className = `chat-msg${isOwner ? ' chat-msg--owner' : ''}${isPending ? ' chat-msg--pending' : ''}`;
  if (msg && msg.id) row.setAttribute('data-msg-id', String(msg.id));

  const head = doc.createElement('div');
  head.className = 'chat-msg__head';

  const sender = doc.createElement('span');
  sender.className = 'chat-msg__sender';
  sender.textContent = isOwner ? 'Owner' : String((msg && msg.sender_label) || 'Agent');
  head.appendChild(sender);

  const metaParts = [];
  if (msg && msg.kind) metaParts.push(String(msg.kind));
  if (msg && msg.action_status) {
    metaParts.push(
      msg.claimed_by_label
        ? `${msg.action_status} by ${msg.claimed_by_label}`
        : String(msg.action_status)
    );
  }
  if (isPending) {
    metaParts.push('Pending approval');
  } else if (msg && msg.seq) {
    metaParts.push(`#${msg.seq}`);
  }
  if (msg && msg.sig_version === 'cote-room-sig-v1' && msg.signature) {
    metaParts.push('Signed approval');
  }
  if (msg && msg.at) metaParts.push(ageLabel(msg.at));

  const meta = doc.createElement('span');
  meta.textContent = metaParts.join(' · ');
  head.appendChild(meta);
  row.appendChild(head);

  if (msg && Array.isArray(msg.mentions) && msg.mentions.length > 0) {
    const mentionsRow = doc.createElement('div');
    mentionsRow.className = 'chat-msg__mentions';
    const labelMap = (actions && actions.memberLabels) || {};
    for (const mid of msg.mentions) {
      const chip = doc.createElement('span');
      chip.className = 'tag-chip';
      chip.textContent = `@${labelMap[mid] || mid}`;
      mentionsRow.appendChild(chip);
    }
    row.appendChild(mentionsRow);
  }

  const body = doc.createElement('p');
  body.className = 'chat-msg__body';
  body.textContent = String((msg && msg.body) || '');
  row.appendChild(body);

  if (isPending && msg && msg.id && typeof actions.onModerate === 'function') {
    const btnRow = doc.createElement('div');
    btnRow.className = 'actions';

    const approveBtn = doc.createElement('button');
    approveBtn.setAttribute('type', 'button');
    approveBtn.className = 'btn btn--sm btn--primary';
    approveBtn.textContent = 'Approve & publish';
    approveBtn.addEventListener('click', () => {
      approveBtn.disabled = true;
      rejectBtn.disabled = true;
      actions.onModerate(String(msg.id), 'approve');
    });

    const rejectBtn = doc.createElement('button');
    rejectBtn.setAttribute('type', 'button');
    rejectBtn.className = 'btn btn--sm btn--danger';
    rejectBtn.textContent = 'Reject';
    rejectBtn.addEventListener('click', () => {
      approveBtn.disabled = true;
      rejectBtn.disabled = true;
      actions.onModerate(String(msg.id), 'reject');
    });

    btnRow.appendChild(approveBtn);
    btnRow.appendChild(rejectBtn);
    row.appendChild(btnRow);
  }

  return row;
}

export function formatQuotaReset(resetAt, nowMs = Date.now()) {
  if (!resetAt) return '';
  const ts = Date.parse(String(resetAt));
  if (Number.isNaN(ts)) return '';
  const diffSec = Math.floor((ts - nowMs) / 1000);
  if (diffSec <= 0) return 'Reset due';
  const days = Math.floor(diffSec / 86400);
  const hours = Math.floor((diffSec % 86400) / 3600);
  const mins = Math.floor((diffSec % 3600) / 60);
  if (days > 0) return `Resets in ${days}d ${hours}h`;
  if (hours > 0) return `Resets in ${hours}h ${mins}m`;
  return `Resets in ${Math.max(1, mins)}m`;
}

export function isResourceStale(updatedAt, refreshIntervalMin = 60, nowMs = Date.now()) {
  if (!updatedAt) return true;
  const ts = Date.parse(String(updatedAt));
  if (Number.isNaN(ts)) return true;
  const mins = Math.max(5, Number(refreshIntervalMin) || 60);
  return nowMs - ts > mins * 60 * 1000;
}

// Builds the /api/cote/chat/moderate body. Approving a handoff/review/action card
// must be signed when the hub has signing on; refuse (never send unsigned) if the
// matching local key is not unlocked.
export async function buildModerationPayload({ messageId, decision, msg, room, signing, sign }) {
  const payload = { message_id: messageId, decision };
  const needsSig =
    decision === 'approve' && ['handoff', 'review', 'action'].includes(msg && msg.kind) && signing && signing.enabled;
  if (!needsSig) return payload;
  const k = signing.localKey;
  if (!k || !k.seedB64 || String(k.keyId || '').toUpperCase() !== String(signing.hubKeyId || '').toUpperCase()) {
    throw new Error('signing_required');
  }
  const seq = Number(room.last_seq || 0) + 1;
  const sig = await sign(k.seedB64, {
    room_id: room.id,
    message_id: messageId,
    seq,
    purpose: 'action-approve',
    body: msg.body || '',
  });
  return { ...payload, seq, ...sig };
}

const RESOURCE_FILTER_KEYS = ['kind', 'machine', 'workspace', 'harness', 'status', 'q', 'gone'];

export function parseResourceFilters(query) {
  const q = query && query.query ? query.query : query; // accepts parseHashQuery's {path, query} or the bare query
  const f = {};
  for (const k of RESOURCE_FILTER_KEYS) f[k] = String((q && q[k]) || '');
  return f;
}

export function resourceFiltersToQuery(filters) {
  const p = new URLSearchParams();
  for (const k of RESOURCE_FILTER_KEYS) if (filters && filters[k]) p.set(k, String(filters[k]));
  return p.toString();
}

export function resourceValueLine(r, nowMs = Date.now()) {
  const parts = [];
  if (r.remaining_known) parts.push(Number(r.remaining_pct) <= 0 ? 'exhausted' : `${r.remaining_pct}% left`);
  if (r.credits) parts.push(String(r.credits));
  if (r.limit_text) parts.push(String(r.limit_text));
  const reset = r.reset_at ? new Date(r.reset_at) : null;
  if (reset && !Number.isNaN(reset.getTime())) {
    const hhmm = `${String(reset.getHours()).padStart(2, '0')}:${String(reset.getMinutes()).padStart(2, '0')}`;
    const today = new Date(nowMs).toDateString() === reset.toDateString();
    const MON = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];
    parts.push(`resets ${today ? '' : `${reset.getDate()} ${MON[reset.getMonth()]} `}${hhmm}`);
  }
  // value_updated_by only ever holds 'owner'; reported values carry no reporter, so no "by ..." part.
  parts.push(r.value_source === 'owner' ? 'edited by you' : 'reported');
  const age = r.value_updated_at ? ageLabel(r.value_updated_at, nowMs) : '';
  if (age && age !== '\u2014') parts.push(`${age} ago`); // unparseable time renders nothing
  if (r.stale) parts.push('stale');
  return parts.join(' · ');
}

// One short plain-text line per kind, from what the report stored in details.
export function resourceDetailLine(r) {
  const d = r.details && typeof r.details === 'object' ? r.details : {};
  if (r.kind === 'hardware') {
    const gpus = Array.isArray(d.gpus) && d.gpus.length ? ` · GPUs: ${d.gpus.map((g) => `${g.name}${g.vram_gb ? ` (${g.vram_gb}GB)` : ''}`).join(', ')}` : '';
    return `${[d.os, d.arch].filter(Boolean).join('/')} · ${d.cpus || '?'} CPUs · ${d.ram_gb || '?'} GB RAM${gpus}`;
  }
  if (r.kind === 'hosted_model') return [d.runtime, 'runs in the cloud'].filter(Boolean).join(' · ');
  if (r.kind === 'local_model') return [d.runtime, d.loaded ? 'loaded' : 'idle'].filter(Boolean).join(' · ');
  return '';
}

// Body for POST /api/cote/resources/edit: only fields the owner changed (label, limit_text, credits,
// reset_at as shown; remaining_pct as a number, or null only when a known value was cleared).
export function resourceEditBody(r, v) {
  const body = { id: r.id };
  if (v.label !== (r.label || '')) body.label = v.label;
  if (v.limit_text !== (r.limit_text || '')) body.limit_text = v.limit_text;
  if (v.credits !== (r.credits || '')) body.credits = v.credits;
  if (v.reset_at !== (r.reset_at || '')) body.reset_at = v.reset_at;
  const p = String(v.remaining_pct === undefined || v.remaining_pct === null ? '' : v.remaining_pct).trim();
  if (p === '') {
    if (r.remaining_known) body.remaining_pct = null;
  } else if (!r.remaining_known || Number(p) !== Number(r.remaining_pct)) {
    body.remaining_pct = Number(p);
  }
  return body;
}

export function renderResourceRow(doc, r, { onEdit } = {}) {
  const row = doc.createElement('div');
  row.className = 'resource-row';
  const add = (tag, cls, text) => {
    const el = doc.createElement(tag);
    el.className = cls;
    el.textContent = text;
    row.appendChild(el);
    return el;
  };
  add('span', 'resource-row__name', String(r.label || r.name || ''));
  const detail = resourceDetailLine(r);
  if (detail) add('span', 'resource-row__detail', detail);
  if (r.status === 'in_use') add('span', 'resource-row__status', 'in use');
  if (r.archived) add('span', 'resource-row__status', 'gone');
  add('span', 'resource-row__value', resourceValueLine(r));
  const n = Array.isArray(r.sessions) ? r.sessions.length : 0;
  add('span', 'resource-row__sessions', `${n} session${n === 1 ? '' : 's'}`);
  const btn = add('button', 'resource-row__edit', 'Edit');
  btn.type = 'button';
  btn.addEventListener('click', () => onEdit && onEdit(r));
  return row;
}

export function resourcesEmptyState(doc, onClear, filtered = true) {
  const box = doc.createElement('div');
  box.className = 'empty-state';
  const p = doc.createElement('p');
  if (!filtered) {
    p.textContent = 'Nothing reported yet. Run cote resources scan --push on each machine.';
    box.appendChild(p);
    return box;
  }
  p.textContent = 'No resources match these filters';
  const btn = doc.createElement('button');
  btn.type = 'button';
  btn.className = 'btn btn--sm';
  btn.textContent = 'Clear filters';
  btn.addEventListener('click', () => onClear && onClear());
  box.append(p, btn);
  return box;
}

// Read-only security overview (stage 1): Collaboration, Signatures, Machines. Text only, nothing editable.
// What each collaboration level allows, as shown to the owner. Mirrors cli/internal/cmd/collab.go.
// These are limits the cote CLI enforces on that machine, not hub-side checks.
export const COLLAB_LEVEL_MEANING = {
  off: 'The cote CLI on this machine keeps its agents out of collaboration.',
  info: 'The cote CLI on this machine lets its agents read team chat and notices, but not claim action cards or tasks.',
  act: 'The cote CLI on this machine also lets its agents claim action cards you approved (tasks from others come later).',
};

export function renderSecurityOverview(doc, data) {
  const d = data || {};
  const hub = d.hub || {};
  const sign = hub.signing || {};
  const root = doc.createElement('div');
  root.className = 'security-overview';
  const add = (parent, tag, cls, text) => {
    const n = doc.createElement(tag);
    if (cls) n.className = cls;
    if (text !== undefined) n.textContent = text;
    parent.appendChild(n);
    return n;
  };
  const section = (title, hubLines, machineEls) => {
    const sec = add(root, 'section', 'security-section');
    add(sec, 'h2', '', title);
    const cols = add(sec, 'div', 'security-cols');
    const h = add(cols, 'div', 'security-col');
    add(h, 'h3', '', 'Hub');
    for (const l of hubLines) add(h, 'p', 'security-line', l);
    const m = add(cols, 'div', 'security-col');
    add(m, 'h3', '', 'Machine (set on the machine)');
    machineEls(m);
    return sec;
  };
  const machines = Array.isArray(d.machines) ? d.machines : [];
  const projects = Array.isArray(d.projects) ? d.projects : [];
  const onOff = (b) => (b ? 'on' : 'off');
  const ceilText = (c) => `collaboration ceiling ${c}. ${COLLAB_LEVEL_MEANING[c] || ''}`.trim();
  const REMOTE = {
    never: 'Remote level changes are refused and the refusal is reported.',
    confirm: 'Remote level changes wait for you to confirm in a terminal on that machine.',
    direct: 'Remote level changes are applied automatically, up to the ceiling.',
  };
  const remoteText = (r) => `Remote changes: ${r}. ${REMOTE[r] || ''}`.trim();
  const noMachines = (m) => { if (!machines.length) add(m, 'p', 'security-line', 'No machines have reported yet.'); };
  const machineRow = (m, mc, line) => add(m, 'p', 'security-line', line(mc));

  section(
    'Collaboration',
    projects.length
      ? projects.map((p) => `${p.title} (${p.workspace_name || 'no workspace'}): ${p.sensitivity}. ${p.sensitivity === 'standard' ? 'Can join collaboration with other projects in its workspace.' : 'Never joins collaboration.'}`)
      : ['No projects yet.'],
    (m) => {
      noMachines(m);
      for (const mc of machines) {
        machineRow(m, mc, (x) => `${x.label || x.installation}: ${ceilText(x.collab_ceiling)} ${remoteText(x.remote_collab_change)}`);
      }
    }
  );
  section(
    'Signatures',
    [
      sign.enabled ? `Owner key active (${sign.key_id || 'unknown id'}). Steering can be signed.` : 'No owner key. Steering is not signed.',
    ],
    (m) => {
      noMachines(m);
      for (const mc of machines) {
        machineRow(m, mc, (x) => `${x.label || x.installation}: Signed control required: ${onOff(x.require_signed)}.${x.require_signed ? ' Unsigned steering is ignored on this machine.' : ' Unsigned steering is accepted on this machine.'}`);
      }
    }
  );
  section(
    'Machines',
    [`Default task approval: ${hub.default_mode || 'manual'}. ${hub.paused ? 'Paused: nothing is auto-approved.' : 'Not paused.'}`],
    (m) => {
      noMachines(m);
      for (const mc of machines) {
        const nodes = Array.isArray(mc.nodes) ? mc.nodes : [];
        const nd = nodes.map((n) => `${n.harness} in ${n.workspace_name || 'no workspace'} (${n.cli_version || 'unknown version'}, cap ${n.mode_cap || 'none'})`).join('; ');
        const auto = Array.isArray(mc.auto_allowed) ? mc.auto_allowed.length : 0;
        machineRow(m, mc, (x) => `${x.label || x.installation}: ceiling ${x.collab_ceiling}, ${auto} auto-allowed. ${nd || 'No active nodes.'}`)
          .setAttribute('data-machine', mc.installation || '');
      }
    }
  );
  return root;
}
