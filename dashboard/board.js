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

export function columns(sessions, { workspace } = {}) {
  const result = {
    needs_you: [],
    working: [],
    idle: [],
    stale: [],
  };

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
    eligible.push(s);
  }

  // Collapse duplicate active sessions for the same (project, node) into one card,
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
    deduped.push({ ...group[0], extraSessions: group.length - 1 });
  }

  for (const s of deduped) {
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
        const label =
          opt && typeof opt === 'object' && opt.label !== undefined
            ? String(opt.label)
            : String(opt);
        const li = doc.createElement('li');
        if (questionKind === 'question' && typeof actions.onAnswer === 'function' && s.id) {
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

    if (questionKind === 'question' && typeof actions.onAnswer === 'function' && s.id) {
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
  const metaParts = [];
  if (machine) metaParts.push(String(machine));
  if (harness) metaParts.push(String(harness));
  if (s.extraSessions && s.extraSessions > 0) {
    metaParts.push(`+${s.extraSessions} ${s.extraSessions === 1 ? 'session' : 'sessions'}`);
  }
  if (metaParts.length > 0) {
    const meta = doc.createElement('div');
    meta.className = 'card__meta';
    meta.textContent = metaParts.join(' · ');
    card.appendChild(meta);
  }

  // Compact footer actions: History + Steer
  const hasSend = Boolean(s.id && typeof actions.onSend === 'function');
  if (projectId || hasSend) {
    const actionsRow = doc.createElement('div');
    actionsRow.className = 'card__actions';

    if (projectId) {
      const historyLink = doc.createElement('a');
      historyLink.className = 'btn btn--sm card__action-link';
      historyLink.setAttribute('href', `#/p/${encodeURIComponent(String(projectId))}`);
      historyLink.textContent = 'History';
      actionsRow.appendChild(historyLink);
    }

    let steerForm = null;
    if (hasSend) {
      steerForm = doc.createElement('form');
      steerForm.className = 'card__steer-form';
      steerForm.hidden = true;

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

export function archivedProjects(projects, { workspace } = {}) {
  const out = [];
  for (const p of projects || []) {
    if (!p || !p.archived) continue;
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

export function renderNodeGroup(doc, group, { onRevokeNode, onRevokeAll, now } = {}) {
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

    const statusBadge = doc.createElement('span');
    statusBadge.className = `badge ${n.revoked ? 'badge--revoked' : 'badge--active'}`;
    statusBadge.textContent = n.revoked ? 'Revoked' : 'Active';
    left.appendChild(statusBadge);

    row.appendChild(left);

    if (!n.revoked) {
      const revokeBtn = doc.createElement('button');
      revokeBtn.setAttribute('type', 'button');
      revokeBtn.className = 'btn btn--danger';
      revokeBtn.textContent = 'Revoke';
      if (typeof onRevokeNode === 'function') {
        revokeBtn.addEventListener('click', () => onRevokeNode(n, group, revokeBtn));
      }
      row.appendChild(revokeBtn);
    }

    rows.appendChild(row);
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
