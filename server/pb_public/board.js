const VALID_STATES = ['needs_you', 'working', 'idle', 'stale'];
const SAFE_COLOR_RE = /^(#[0-9a-fA-F]{3,8}|rgb\(\d{1,3},\s*\d{1,3},\s*\d{1,3}\)|hsl\(\d{1,3},\s*\d{1,3}%,\s*\d{1,3}%\)|[a-zA-Z]{3,20})$/;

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

export function columns(sessions, { workspace } = {}) {
  const result = {
    needs_you: [],
    working: [],
    idle: [],
    stale: [],
  };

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
    result[s.state].push(s);
  }

  for (const state of VALID_STATES) {
    result[state].sort((a, b) => {
      const ta = parseTimestamp(a.last_event_at);
      const tb = parseTimestamp(b.last_event_at);
      const va = Number.isNaN(ta) ? 0 : ta;
      const vb = Number.isNaN(tb) ? 0 : tb;
      return vb - va;
    });
  }

  return result;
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

export function renderCard(doc, s) {
  const proj = (s.expand && s.expand.project) || (s.project && typeof s.project === 'object' ? s.project : null);
  const node = (s.expand && s.expand.node) || (s.node && typeof s.node === 'object' ? s.node : null);

  const state = VALID_STATES.includes(s.state) ? s.state : 'idle';
  const projectId = s.projectId || (proj && proj.id) || (typeof s.project === 'string' ? s.project : '');
  const title = s.title !== undefined ? s.title : (proj && proj.title) || 'Untitled project';
  const goal = s.goal !== undefined ? s.goal : (proj && proj.goal) || '';
  const status = s.status !== undefined ? s.status : (proj && proj.status) || '';
  const env = s.env !== undefined ? s.env : (proj && proj.env) || 'dev';
  const workspaceName = s.workspaceName || (proj && proj.expand && proj.expand.workspace && proj.expand.workspace.name) || '';
  const workspaceColor = s.workspaceColor || (proj && proj.expand && proj.expand.workspace && proj.expand.workspace.color) || '';
  const machine = s.machine !== undefined ? s.machine : (node && node.machine) || '';
  const harness = s.harness !== undefined ? s.harness : (node && node.harness) || '';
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

  if (env === 'prod') {
    const envBadge = doc.createElement('span');
    envBadge.className = 'badge badge--prod';
    envBadge.textContent = 'prod';
    leftBadges.appendChild(envBadge);
  }

  header.appendChild(leftBadges);

  const age = doc.createElement('span');
  age.className = 'card__age';
  age.textContent = ageLabel(s.last_event_at, s.now !== undefined ? s.now : Date.now());
  header.appendChild(age);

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

    if (options.length > 0) {
      const optList = doc.createElement('ul');
      optList.className = 'card__options';
      for (const opt of options) {
        const li = doc.createElement('li');
        li.className = 'card__option';
        if (opt && typeof opt === 'object' && opt.label !== undefined) {
          li.textContent = String(opt.label);
        } else {
          li.textContent = String(opt);
        }
        optList.appendChild(li);
      }
      reqBox.appendChild(optList);
    }

    card.appendChild(reqBox);
  }

  // Footer metadata
  const metaParts = [];
  if (machine) metaParts.push(String(machine));
  if (harness) metaParts.push(String(harness));
  if (metaParts.length > 0) {
    const meta = doc.createElement('div');
    meta.className = 'card__meta';
    meta.textContent = metaParts.join(' · ');
    card.appendChild(meta);
  }

  return card;
}

const KNOWN_HARNESSES = ['antigravity', 'claude-code', 'codex', 'opencode'];
const INSTALL_UNIX =
  'brew install farhad-abtahi/tap/cote  # or: curl -fsSL https://github.com/farhad-abtahi/agentcote/releases/latest/download/install.sh | sh';
const INSTALL_WINDOWS =
  'irm https://github.com/farhad-abtahi/agentcote/releases/latest/download/install.ps1 | iex';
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
    add: `cote add --harness ${h} --title "Demo App" --goal "Project goal" --status "Initial setup"`,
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

export function idleProjects(projects, sessions, { workspace } = {}) {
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
    out.push(p);
  }

  out.sort((a, b) => {
    const ta = String(a.title || '').toLowerCase();
    const tb = String(b.title || '').toLowerCase();
    return ta.localeCompare(tb);
  });

  return out;
}

export function renderIdleProjectCard(doc, project) {
  const p = project || {};
  const ws = (p.expand && p.expand.workspace) || null;
  const workspaceName = p.workspaceName || (ws && ws.name) || '';
  const workspaceColor = p.workspaceColor || (ws && ws.color) || '';
  const title = p.title || 'Untitled project';
  const goal = p.goal || '';
  const status = p.status || '';
  const env = p.env || 'dev';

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

  return card;
}
