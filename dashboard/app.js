import PocketBase from './vendor/pocketbase.es.mjs';
import {
  columns,
  ageLabel,
  renderCard,
  renderPendingQueue,
  enrollCommands,
  renderChecklist,
  parseHashQuery,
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
  DEFAULT_QUICK_PROMPTS,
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
  parseResourceFilters,
  resourceFiltersToQuery,
  renderResourceRow,
  resourcesEmptyState,
  resourceEditBody,
  renderSecurityOverview,
  buildModerationPayload,
  answerElsewhere,
  editedMessage,
} from './board.js';
import { REASONS, STATES, portfolioError, renderCounts, renderAsk, renderStopped, renderPortfolioProject, filterProjects, keepHistoryField } from './portfolio.js';
import { callbackURL, keepReturn, matchCode, parseConsoleLink, renderConsoleLogin, takeReturn } from './consolelogin.js';
import {
  isEd25519Supported,
  formatKeyId,
  generateSigningKeyPair,
  signControlMessage,
  signRoomApproval,
  encryptSigningBackup,
  decryptSigningBackup,
  saveLocalSigningKey,
  loadLocalSigningKey,
  clearLocalSigningKey,
} from './crypto.js';

const pb = new PocketBase(window.location.origin);
const FOCUS_KEY = 'cote.focus';
const PWA_DISMISS_KEY = 'cote.pwa.dismissed';
const THEME_KEY = 'cote.theme';
const DEBUG_KEY = 'cote.debug';
const NOTIFY_KEY = 'cote.notify';
const QUICK_PROMPTS_KEY = 'cote.quick_prompts';
const FRESH_LOGIN_KEY = 'cote.fresh_login';

let hubSigningInfo = { enabled: false, key_id: '', public_key: '', has_backup: false, encrypted_backup: '' };
let localSigningKey = null;

function canSignControlNow() {
  return Boolean(
    hubSigningInfo &&
      hubSigningInfo.enabled &&
      localSigningKey &&
      localSigningKey.seedB64 &&
      String(localSigningKey.keyId || '').toUpperCase() === String(hubSigningInfo.key_id || '').toUpperCase()
  );
}

async function refreshSigningState() {
  if (!pb.authStore.isValid) {
    hubSigningInfo = { enabled: false, key_id: '', public_key: '', has_backup: false, encrypted_backup: '' };
    return;
  }
  try {
    const [res, localKey] = await Promise.all([
      fetch('/api/cote/signing-key', {
        method: 'GET',
        headers: { Authorization: `Bearer ${pb.authStore.token}` },
      }),
      loadLocalSigningKey().catch(() => null),
    ]);
    localSigningKey = localKey || null;
    if (res && res.ok) {
      const data = await res.json().catch(() => null);
      if (data && typeof data === 'object') {
        hubSigningInfo = {
          enabled: Boolean(data.enabled),
          key_id: String(data.key_id || ''),
          public_key: String(data.public_key || ''),
          has_backup: Boolean(data.has_backup),
          encrypted_backup: String(data.encrypted_backup || ''),
          rotated_at: String(data.rotated_at || ''),
        };
      }
    }
  } catch (_) {
    // non-fatal
  }
}

async function maybeSignControlPayload({ session_id, kind, body = '', choice = '' }) {
  if (!canSignControlNow()) return {};
  try {
    return await signControlMessage(localSigningKey, {
      session_id: String(session_id || ''),
      kind: String(kind || 'instruct'),
      body: String(body || ''),
      choice: String(choice || ''),
    });
  } catch (err) {
    logDebug('crypto.sign', `Signing failed: ${err && err.message ? err.message : String(err)}`, 'error');
    return {};
  }
}

function markFreshLogin() {
  try {
    sessionStorage.setItem(FRESH_LOGIN_KEY, '1');
  } catch (_) {
    // ignore storage errors
  }
}

let deferredInstallPrompt = null;
const pwaListeners = new Set();

const DEBUG_LOG_MAX = 100;
const debugLogs = [];
let currentSseState = 'idle';

function isDebugEnabled() {
  return localStorage.getItem(DEBUG_KEY) === '1';
}

function logDebug(source, message, level = 'info') {
  const entry = {
    ts: new Date().toISOString(),
    level: String(level || 'info'),
    source: String(source || 'app'),
    message: redactDebugText(String(message || '')),
  };
  debugLogs.push(entry);
  if (debugLogs.length > DEBUG_LOG_MAX) {
    debugLogs.splice(0, debugLogs.length - DEBUG_LOG_MAX);
  }
}

window.addEventListener('error', (ev) => {
  logDebug('window.error', ev && ev.message ? ev.message : 'Uncaught error', 'error');
});

window.addEventListener('unhandledrejection', (ev) => {
  const reason = ev && ev.reason ? (ev.reason.message || String(ev.reason)) : 'Unhandled rejection';
  logDebug('window.rejection', reason, 'error');
});

function getSavedTheme() {
  const v = localStorage.getItem(THEME_KEY);
  return v === 'light' || v === 'dark' || v === 'system' ? v : 'system';
}

function getQuickPrompts() {
  try {
    const raw = localStorage.getItem(QUICK_PROMPTS_KEY);
    if (!raw) return DEFAULT_QUICK_PROMPTS.slice();
    const parsed = JSON.parse(raw);
    if (Array.isArray(parsed)) {
      const cleaned = parsed.map((s) => String(s || '').trim()).filter(Boolean).slice(0, 10);
      if (cleaned.length > 0) return cleaned;
    }
  } catch (_) {
    // ignore malformed localStorage
  }
  return DEFAULT_QUICK_PROMPTS.slice();
}

function saveQuickPrompts(list) {
  const cleaned = (Array.isArray(list) ? list : [])
    .map((s) => String(s || '').trim())
    .filter(Boolean)
    .slice(0, 10);
  if (cleaned.length === 0) {
    localStorage.removeItem(QUICK_PROMPTS_KEY);
    return DEFAULT_QUICK_PROMPTS.slice();
  }
  localStorage.setItem(QUICK_PROMPTS_KEY, JSON.stringify(cleaned));
  return cleaned;
}

function isNotifyEnabled() {
  return (
    localStorage.getItem(NOTIFY_KEY) === '1' &&
    typeof Notification !== 'undefined' &&
    Notification.permission === 'granted'
  );
}

function updateAppBadge(needsYouCount) {
  const count = Math.max(0, Number(needsYouCount) || 0);
  document.title = count > 0 ? `(${count}) AgentCote` : 'AgentCote';
  const badgeText = count > 99 ? '99+' : String(count);
  for (const id of ['nav-needs-badge-desktop', 'nav-needs-badge-mobile']) {
    const badgeEl = document.getElementById(id);
    if (badgeEl) {
      badgeEl.textContent = badgeText;
      badgeEl.hidden = count <= 0;
    }
  }
  try {
    if (count > 0 && typeof navigator.setAppBadge === 'function') {
      navigator.setAppBadge(count).catch(() => {});
    } else if (count === 0 && typeof navigator.clearAppBadge === 'function') {
      navigator.clearAppBadge().catch(() => {});
    }
  } catch (_) {
    // ignore unsupported badge API
  }
}

function isStandalonePWA() {
  return Boolean(
    (window.matchMedia && window.matchMedia('(display-mode: standalone)').matches) ||
      window.navigator.standalone === true
  );
}

function currentInstallMode() {
  return detectInstallMode({
    isStandalone: isStandalonePWA(),
    hasBeforeInstallPrompt: Boolean(deferredInstallPrompt),
    userAgent: navigator.userAgent || '',
  });
}

function notifyPWAChange() {
  for (const fn of pwaListeners) {
    try {
      fn();
    } catch (_) {
      // ignore listener errors
    }
  }
}

window.addEventListener('beforeinstallprompt', (ev) => {
  ev.preventDefault();
  deferredInstallPrompt = ev;
  notifyPWAChange();
});

window.addEventListener('appinstalled', () => {
  deferredInstallPrompt = null;
  notifyPWAChange();
});

let swRegistration = null;
let swUpdateReady = false;
let swRefreshing = false;
let lastSwCheckAt = 0;
let swBannerEl = null;

function applySwUpdate() {
  if (swRegistration && swRegistration.waiting) {
    swRegistration.waiting.postMessage({ type: 'SKIP_WAITING' });
    return;
  }
  window.location.reload();
}

function showSwUpdateBanner() {
  if (!document.body) return;
  if (swBannerEl && swBannerEl.parentNode) {
    swBannerEl.hidden = false;
    return;
  }
  const reloadBtn = document.createElement('button');
  reloadBtn.type = 'button';
  reloadBtn.className = 'btn btn--primary btn--sm';
  reloadBtn.textContent = 'Reload to update';
  reloadBtn.addEventListener('click', () => {
    reloadBtn.disabled = true;
    reloadBtn.textContent = 'Updating…';
    applySwUpdate();
  });

  const laterBtn = document.createElement('button');
  laterBtn.type = 'button';
  laterBtn.className = 'btn btn--sm';
  laterBtn.textContent = 'Later';
  laterBtn.addEventListener('click', () => {
    if (swBannerEl) swBannerEl.hidden = true;
  });

  const textSpan = document.createElement('span');
  textSpan.className = 'update-banner__text';
  textSpan.textContent = 'A new version of AgentCote is available.';

  const actionsDiv = document.createElement('div');
  actionsDiv.className = 'update-banner__actions';
  actionsDiv.appendChild(reloadBtn);
  actionsDiv.appendChild(laterBtn);

  const banner = document.createElement('div');
  banner.id = 'pwa-update-banner';
  banner.className = 'update-banner';
  banner.setAttribute('role', 'status');
  banner.appendChild(textSpan);
  banner.appendChild(actionsDiv);

  const appNode = document.getElementById('app');
  if (appNode && appNode.parentNode) {
    appNode.parentNode.insertBefore(banner, appNode);
  } else {
    document.body.prepend(banner);
  }
  swBannerEl = banner;
}

function watchInstallingWorker(worker) {
  if (!worker) return;
  worker.addEventListener('statechange', () => {
    if (worker.state === 'installed' && navigator.serviceWorker.controller) {
      swUpdateReady = true;
      logDebug('pwa.sw', 'New app version installed and waiting');
      showSwUpdateBanner();
      notifyPWAChange();
    }
  });
}

async function checkForAppUpdate(force = false) {
  if (!('serviceWorker' in navigator) || !swRegistration) {
    return 'unsupported';
  }
  const now = Date.now();
  if (!force && now - lastSwCheckAt < 60 * 1000) {
    return swUpdateReady || swRegistration.waiting ? 'update_ready' : 'throttled';
  }
  lastSwCheckAt = now;
  try {
    await swRegistration.update();
    if (swRegistration.waiting) {
      swUpdateReady = true;
      showSwUpdateBanner();
      notifyPWAChange();
      return 'update_ready';
    }
    if (swRegistration.installing) {
      watchInstallingWorker(swRegistration.installing);
      return 'installing';
    }
    return 'up_to_date';
  } catch (err) {
    logDebug('pwa.sw', `Update check failed: ${err && err.message ? err.message : String(err)}`, 'error');
    return 'error';
  }
}

if ('serviceWorker' in navigator) {
  navigator.serviceWorker.addEventListener('controllerchange', () => {
    if (swRefreshing) return;
    swRefreshing = true;
    window.location.reload();
  });

  window.addEventListener('load', () => {
    navigator.serviceWorker
      .register('./sw.js')
      .then((reg) => {
        swRegistration = reg;
        if (reg.waiting && navigator.serviceWorker.controller) {
          swUpdateReady = true;
          showSwUpdateBanner();
          notifyPWAChange();
        }
        reg.addEventListener('updatefound', () => {
          watchInstallingWorker(reg.installing);
        });
      })
      .catch(() => {});
  });

  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'visible') {
      checkForAppUpdate(false);
    }
  });

  setInterval(() => {
    if (document.visibilityState === 'visible') {
      checkForAppUpdate(false);
    }
  }, 15 * 60 * 1000);
}
const OS_TABS = [
  { id: 'unix', label: 'macOS / Linux' },
  { id: 'windows', label: 'Windows' },
];
const HARNESS_TABS = [
  { id: 'antigravity', label: 'Antigravity' },
  { id: 'claude-code', label: 'Claude Code' },
  { id: 'codex', label: 'Codex' },
];
const COLUMN_DEFS = [
  { key: 'needs_you', label: 'Needs you' },
  { key: 'working', label: 'Working' },
  { key: 'idle', label: 'Idle' },
  { key: 'stale', label: 'Stale' },
];

const SIDEBAR_COLLAPSED_KEY = 'agentcote.sidebar.collapsed';
const TOUR_DISMISSED_KEY = 'agentcote.tour.dismissed';
const appEl = document.getElementById('app');
const sidebarEl = document.getElementById('sidebar');
const sidebarToggleBtn = document.getElementById('sidebar-toggle');
const topbarEl = document.getElementById('topbar');
const bottomNavEl = document.getElementById('bottom-nav');
const signoutBtns = Array.from(document.querySelectorAll('[data-signout]'));
const debugPillEls = Array.from(document.querySelectorAll('[data-debug-pill]'));
const themeToggleBtns = Array.from(document.querySelectorAll('[data-theme-toggle]'));

let activeCleanup = null;

function applySidebarCollapsed(collapsed) {
  const isCollapsed = Boolean(collapsed);
  document.body.classList.toggle('sidebar-collapsed', isCollapsed);
  try {
    localStorage.setItem(SIDEBAR_COLLAPSED_KEY, isCollapsed ? '1' : '0');
  } catch (_) {
    // ignore storage errors
  }
  if (sidebarToggleBtn) {
    sidebarToggleBtn.setAttribute('aria-expanded', isCollapsed ? 'false' : 'true');
    const label = isCollapsed ? 'Expand sidebar' : 'Collapse sidebar';
    sidebarToggleBtn.setAttribute('aria-label', label);
    sidebarToggleBtn.setAttribute('title', label);
  }
}

if (sidebarToggleBtn) {
  sidebarToggleBtn.addEventListener('click', () => {
    applySidebarCollapsed(!document.body.classList.contains('sidebar-collapsed'));
  });
}

try {
  applySidebarCollapsed(localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1');
} catch (_) {
  applySidebarCollapsed(false);
}

function syncDebugPill() {
  const enabled = isDebugEnabled();
  for (const pill of debugPillEls) {
    pill.hidden = !enabled;
  }
}

function applyTheme(theme) {
  const mode = theme === 'light' || theme === 'dark' ? theme : 'system';
  localStorage.setItem(THEME_KEY, mode);
  if (mode === 'system') {
    document.documentElement.removeAttribute('data-theme');
  } else {
    document.documentElement.setAttribute('data-theme', mode);
  }
  const prefersDark =
    window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches;
  const effectiveDark = mode === 'dark' || (mode === 'system' && prefersDark);
  const metaTheme = document.querySelector('meta[name="theme-color"]');
  if (metaTheme) {
    metaTheme.setAttribute('content', effectiveDark ? '#0F141A' : '#1F2A37');
  }
  const label = mode === 'dark' ? 'Dark' : mode === 'light' ? 'Light' : 'Auto';
  for (const btn of themeToggleBtns) {
    btn.textContent = label;
    btn.setAttribute('title', `Theme: ${label} (click to switch)`);
    btn.setAttribute('aria-label', `Theme: ${label}. Click to switch.`);
  }
}

for (const btn of themeToggleBtns) {
  btn.addEventListener('click', () => {
    const cur = getSavedTheme();
    const next = cur === 'system' ? 'light' : cur === 'light' ? 'dark' : 'system';
    applyTheme(next);
  });
}

if (window.matchMedia) {
  const darkMq = window.matchMedia('(prefers-color-scheme: dark)');
  const onMqChange = () => {
    if (getSavedTheme() === 'system') {
      applyTheme('system');
    }
  };
  if (typeof darkMq.addEventListener === 'function') {
    darkMq.addEventListener('change', onMqChange);
  }
}

applyTheme(getSavedTheme());
syncDebugPill();

function el(tag, attrs = {}, children = []) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'className') {
      node.className = v;
    } else if (k === 'text') {
      node.textContent = String(v);
    } else if (k === 'value') {
      node.value = String(v);
    } else if (k === 'checked') {
      node.checked = Boolean(v);
    } else if (k === 'disabled') {
      node.disabled = Boolean(v);
    } else if (k === 'onClick') {
      node.addEventListener('click', v);
    } else if (k === 'onSubmit') {
      node.addEventListener('submit', v);
    } else if (k === 'style' && typeof v === 'object') {
      Object.assign(node.style, v);
    } else {
      node.setAttribute(k, String(v));
    }
  }
  const list = Array.isArray(children) ? children : [children];
  for (const child of list) {
    if (child === null || child === undefined || child === false) continue;
    if (typeof child === 'string') {
      node.appendChild(document.createTextNode(child));
    } else {
      node.appendChild(child);
    }
  }
  return node;
}

function showAlert(container, kind, text) {
  container.replaceChildren();
  if (!text) return;
  container.appendChild(el('div', { className: `alert alert--${kind}`, text }));
}

function countRemainingRequired(checks) {
  let remaining = 0;
  for (const c of checks || []) {
    if (c && c.required !== false && !c.ok) {
      remaining += 1;
    }
  }
  return remaining;
}

function copyTextToClipboard(text) {
  if (navigator.clipboard && navigator.clipboard.writeText) {
    return navigator.clipboard.writeText(text);
  }
  const ta = el('textarea', { value: text });
  ta.style.position = 'fixed';
  ta.style.opacity = '0';
  document.body.appendChild(ta);
  ta.select();
  document.execCommand('copy');
  document.body.removeChild(ta);
  return Promise.resolve();
}

function createCommandBlock(commandText) {
  const codeEl = el('code', { className: 'cmd-block__code', text: commandText });
  const copyBtn = el('button', {
    type: 'button',
    className: 'btn cmd-block__copy',
    text: 'Copy',
    onClick: async () => {
      try {
        await copyTextToClipboard(commandText);
        copyBtn.textContent = 'Copied';
        setTimeout(() => {
          copyBtn.textContent = 'Copy';
        }, 1500);
      } catch (_) {
        copyBtn.textContent = 'Failed';
        setTimeout(() => {
          copyBtn.textContent = 'Copy';
        }, 1500);
      }
    },
  });
  return el('div', { className: 'cmd-block' }, [codeEl, copyBtn]);
}

function errorMessage(err, fallback = 'Request failed') {
  if (!err) return fallback;
  if (err.response && typeof err.response === 'object') {
    if (err.response.error) return String(err.response.error);
    if (err.response.message) return String(err.response.message);
  }
  if (err.message) return String(err.message);
  return fallback;
}

// Show the hub's release version in the sidebar and mobile top bar.
fetch('/api/cote/version')
  .then((r) => (r.ok ? r.json() : null))
  .then((v) => {
    const ver = v && String(v.server_version || '').trim();
    if (!ver) return;
    for (const node of document.querySelectorAll('[data-hub-version]')) {
      node.textContent = ver === 'dev' ? 'dev build' : `v${ver}`;
      node.hidden = false;
    }
  })
  .catch(() => {});

function setNavState(routePath) {
  const isPublic = routePath === '/login' || routePath.startsWith('/setup/');
  const showNav = !isPublic && pb.authStore.isValid;
  if (sidebarEl) sidebarEl.hidden = !showNav;
  if (topbarEl) topbarEl.hidden = !showNav;
  if (bottomNavEl) bottomNavEl.hidden = !showNav;
  document.body.classList.toggle('nav-active', showNav);

  const activeSection = showNav ? resolveNavSection(routePath) : '';

  if (sidebarEl) {
    for (const item of sidebarEl.querySelectorAll('.sidebar__item[data-section]')) {
      const isActive = item.getAttribute('data-section') === activeSection;
      item.classList.toggle('sidebar__item--active', isActive);
      if (isActive) {
        item.setAttribute('aria-current', 'page');
      } else {
        item.removeAttribute('aria-current');
      }
    }
    for (const sub of sidebarEl.querySelectorAll('.sidebar__subitem[data-route]')) {
      const isExact = sub.getAttribute('data-route') === routePath;
      sub.classList.toggle('sidebar__subitem--active', isExact);
      if (isExact) {
        sub.setAttribute('aria-current', 'page');
      } else {
        sub.removeAttribute('aria-current');
      }
    }
  }

  if (bottomNavEl) {
    for (const item of bottomNavEl.querySelectorAll('.bottom-nav__item[data-section]')) {
      const isActive = item.getAttribute('data-section') === activeSection;
      item.classList.toggle('bottom-nav__item--active', isActive);
      if (isActive) {
        item.setAttribute('aria-current', 'page');
      } else {
        item.removeAttribute('aria-current');
      }
    }
  }
}

function renderSectionSubnav(sectionId, activePath) {
  const sec = NAV_SECTIONS[sectionId];
  if (!sec || !Array.isArray(sec.tabs) || sec.tabs.length === 0) return null;
  return el(
    'nav',
    { className: 'tabs section-subnav', 'aria-label': `${sec.label} sections` },
    sec.tabs.map((t) => {
      const isActive = t.path === activePath;
      return el('a', {
        className: isActive ? 'tab tab--active' : 'tab',
        href: t.href,
        'aria-current': isActive ? 'page' : false,
        text: t.label,
      });
    })
  );
}

function parseRoute() {
  const { path, query } = parseHashQuery(window.location.hash || '#/');

  if (path.startsWith('/setup/')) {
    return { name: 'setup', token: decodeURIComponent(path.slice('/setup/'.length)), path, query };
  }
  if (path === '/login') {
    return { name: 'login', path, query };
  }
  if (path === '/enroll') {
    return { name: 'enroll', path, query };
  }
  if (path.startsWith('/p/')) {
    return { name: 'project', id: decodeURIComponent(path.slice('/p/'.length)), path, query };
  }
  if (path === '/console') {
    return { name: 'console', path, query };
  }
  if (path === '/nodes') {
    return { name: 'nodes', path, query };
  }
  if (path === '/chat') {
    return { name: 'chat', path, query };
  }
  if (path === '/portfolio') {
    return { name: 'portfolio', path, query };
  }
  if (path === '/resources') {
    return { name: 'resources', path, query };
  }
  if (path === '/security') {
    return { name: 'security', path, query };
  }
  if (path === '/workspaces') {
    return { name: 'workspaces', path, query };
  }
  if (path === '/doctor') {
    return { name: 'doctor', path, query };
  }
  if (path === '/help') {
    return { name: 'help', path, query };
  }
  if (path === '/account') {
    return { name: 'account', path, query };
  }
  return { name: 'board', path: '/', query };
}

function renderSetup(token) {
  const msgBox = el('div');
  const mfaSectionHost = el('div');

  const nameInput = el('input', {
    className: 'input',
    type: 'text',
    name: 'name',
    placeholder: 'Owner',
    autocomplete: 'name',
  });
  const emailInput = el('input', {
    className: 'input',
    type: 'email',
    name: 'email',
    required: true,
    placeholder: 'owner@example.com',
    autocomplete: 'email',
  });
  const passInput = el('input', {
    className: 'input',
    type: 'password',
    name: 'password',
    required: true,
    minlength: '8',
    autocomplete: 'new-password',
  });
  const starterWsInput = el('input', {
    className: 'input',
    type: 'text',
    name: 'workspaces',
    value: 'Personal, Work',
    placeholder: 'Personal, Work',
  });

  let setupInfo = {
    local_no_mfa: false,
    smtp_configured: false,
    default_mfa_method: 'totp',
  };
  let selectedMfa = 'totp';
  let totpInit = null;
  let totpCodeInput = null;

  const smtpBtn = el('button', {
    type: 'button',
    className: 'btn',
    text: 'Test SMTP',
    onClick: async () => {
      smtpBtn.disabled = true;
      showAlert(msgBox, 'info', 'Sending SMTP check email…');
      try {
        const res = await fetch('/api/cote/setup/smtp-check', {
          method: 'GET',
          headers: { 'X-Setup-Token': token },
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok) {
          showAlert(msgBox, 'error', `SMTP check failed: ${data.error || res.status}`);
        } else {
          showAlert(msgBox, 'success', 'SMTP configuration verified.');
        }
      } catch (err) {
        showAlert(msgBox, 'error', errorMessage(err, 'SMTP check failed'));
      } finally {
        smtpBtn.disabled = false;
      }
    },
  });

  async function initTotpQR() {
    try {
      const res = await fetch('/api/cote/setup/totp-init', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'X-Setup-Token': token,
        },
        body: JSON.stringify({
          token,
          email: emailInput.value.trim() || 'owner',
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        showAlert(msgBox, 'error', `Could not initialize authenticator QR: ${data.error || res.status}`);
        return;
      }
      totpInit = data;
      drawMfaSection();
    } catch (err) {
      showAlert(msgBox, 'error', errorMessage(err, 'Could not initialize authenticator QR'));
    }
  }

  function drawMfaSection() {
    if (setupInfo.local_no_mfa) {
      totpCodeInput = null;
      mfaSectionHost.replaceChildren();
      return;
    }

    const tabs = el('div', { className: 'mfa-tabs', role: 'tablist', 'aria-label': 'MFA method' }, [
      el('button', {
        type: 'button',
        className: `tab ${selectedMfa === 'totp' ? 'tab--active' : ''}`,
        'aria-pressed': selectedMfa === 'totp' ? 'true' : 'false',
        text: 'Authenticator App (QR code)',
        onClick: () => {
          selectedMfa = 'totp';
          drawMfaSection();
          if (!totpInit) {
            initTotpQR();
          }
        },
      }),
      el('button', {
        type: 'button',
        className: `tab ${selectedMfa === 'email_otp' ? 'tab--active' : ''}`,
        'aria-pressed': selectedMfa === 'email_otp' ? 'true' : 'false',
        text: 'Email OTP (SMTP)',
        onClick: () => {
          selectedMfa = 'email_otp';
          drawMfaSection();
        },
      }),
    ]);

    if (selectedMfa === 'totp') {
      const qrBoxChildren = [];
      if (totpInit && totpInit.qr_svg_data_url) {
        qrBoxChildren.push(
          el('img', {
            className: 'qr-img',
            src: totpInit.qr_svg_data_url,
            alt: 'Authenticator QR code',
            width: '220',
            height: '220',
          })
        );
      } else {
        qrBoxChildren.push(
          el('p', { className: 'field__hint', text: 'Generating authenticator QR code…' })
        );
      }

      const refreshQrBtn = el('button', {
        type: 'button',
        className: 'btn',
        text: 'Refresh QR',
        onClick: () => initTotpQR(),
      });
      qrBoxChildren.push(refreshQrBtn);

      const totpFields = [
        el('div', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Scan with your authenticator app (zero SMTP required)' }),
          el('div', { className: 'qr-box' }, qrBoxChildren),
        ]),
      ];

      if (totpInit && totpInit.secret) {
        totpFields.push(
          el('div', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Or enter setup key manually' }),
            createCommandBlock(totpInit.secret),
          ])
        );
      }

      totpCodeInput = el('input', {
        className: 'input input--code',
        type: 'text',
        inputmode: 'numeric',
        autocomplete: 'one-time-code',
        required: true,
        placeholder: '123456',
      });
      totpFields.push(
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: '6-digit authenticator code' }),
          totpCodeInput,
        ])
      );

      mfaSectionHost.replaceChildren(tabs, el('div', { className: 'form' }, totpFields));
    } else {
      totpCodeInput = null;
      mfaSectionHost.replaceChildren(
        tabs,
        el('div', { className: 'field' }, [
          el('span', {
            className: 'field__hint',
            text: setupInfo.smtp_configured
              ? 'SMTP is configured. Test delivery before creating the owner account.'
              : 'SMTP is not configured on this server. Configure SMTP_* env vars or use Authenticator App above.',
          }),
          el('div', { className: 'actions' }, [smtpBtn]),
        ])
      );
    }
  }

  function renderRecoveryCodesScreen(codes, message) {
    const recoveryMsg = el('div');
    const codeItems = codes.map((c) => el('li', { className: 'recovery-code', text: String(c) }));
    const grid = el('ul', { className: 'recovery-grid' }, codeItems);

    const copyBtn = el('button', {
      type: 'button',
      className: 'btn',
      text: 'Copy all codes',
      onClick: async () => {
        try {
          await copyTextToClipboard(formatRecoveryCodesText(codes, window.location.origin));
          copyBtn.textContent = 'Copied';
          setTimeout(() => {
            copyBtn.textContent = 'Copy all codes';
          }, 1500);
        } catch (_) {
          showAlert(recoveryMsg, 'error', 'Could not copy recovery codes.');
        }
      },
    });

    const downloadBtn = el('button', {
      type: 'button',
      className: 'btn',
      text: 'Download agentcote-recovery-codes.txt',
      onClick: () => {
        const text = formatRecoveryCodesText(codes, window.location.origin);
        const blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
        const url = URL.createObjectURL(blob);
        const a = el('a', {
          href: url,
          download: 'agentcote-recovery-codes.txt',
        });
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      },
    });

    const continueBtn = el('button', {
      type: 'button',
      className: 'btn btn--primary',
      disabled: true,
      text: 'Continue to Sign in',
      onClick: () => {
        window.location.hash = '#/login';
      },
    });

    const savedCheckbox = el('input', { type: 'checkbox' });
    savedCheckbox.addEventListener('change', () => {
      continueBtn.disabled = !savedCheckbox.checked;
    });

    const donePanel = el('section', { className: 'panel' }, [
      el('h1', { className: 'page-title', text: 'Save your recovery codes' }),
      el('div', {
        className: 'alert alert--warn',
        text: 'These 8 one-time recovery codes will NOT be shown again. Store them in your password manager or download them now.',
      }),
      message ? el('div', { className: 'alert alert--success', text: message }) : null,
      recoveryMsg,
      grid,
      el('div', { className: 'actions', style: { marginBottom: '16px' } }, [copyBtn, downloadBtn]),
      el('label', { className: 'checkbox-row', style: { marginBottom: '16px' } }, [
        savedCheckbox,
        el('span', { text: 'I have saved these recovery codes in a safe place' }),
      ]),
      el('div', { className: 'actions' }, [continueBtn]),
    ]);
    appEl.replaceChildren(donePanel);
  }

  const submitBtn = el('button', {
    type: 'submit',
    className: 'btn btn--primary',
    text: 'Create owner account',
  });

  const form = el(
    'form',
    {
      className: 'form',
      onSubmit: async (ev) => {
        ev.preventDefault();
        submitBtn.disabled = true;
        showAlert(msgBox, 'info', 'Creating owner account…');
        try {
          const starterWorkspaces = starterWsInput.value
            .split(',')
            .map((s) => s.trim())
            .filter(Boolean);
          const payload = {
            token,
            name: nameInput.value.trim(),
            email: emailInput.value.trim(),
            password: passInput.value,
            workspaces: starterWorkspaces,
          };
          if (!setupInfo.local_no_mfa) {
            payload.mfa_method = selectedMfa;
            if (selectedMfa === 'totp') {
              if (!totpInit || !totpInit.secret) {
                showAlert(msgBox, 'error', 'Authenticator QR is not ready yet. Click Refresh QR.');
                submitBtn.disabled = false;
                return;
              }
              payload.totp_secret = totpInit.secret;
              payload.totp_code = totpCodeInput ? totpCodeInput.value.trim() : '';
            }
          }
          const res = await fetch('/api/cote/setup', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(payload),
          });
          const data = await res.json().catch(() => ({}));
          if (!res.ok) {
            showAlert(msgBox, 'error', `Setup failed: ${data.error || res.status}`);
            submitBtn.disabled = false;
            return;
          }
          if (Array.isArray(data.recovery_codes) && data.recovery_codes.length > 0) {
            renderRecoveryCodesScreen(data.recovery_codes, data.message || '');
            return;
          }
          const donePanel = el('section', { className: 'panel' }, [
            el('h1', { className: 'page-title', text: 'Owner account created' }),
            el('div', {
              className: 'alert alert--success',
              text: data.message || 'Owner created. You can now sign in.',
            }),
            el('div', { className: 'actions' }, [
              el('a', { className: 'btn btn--primary', href: '#/login', text: 'Continue to Sign in' }),
            ]),
          ]);
          appEl.replaceChildren(donePanel);
        } catch (err) {
          showAlert(msgBox, 'error', errorMessage(err, 'Setup failed'));
          submitBtn.disabled = false;
        }
      },
    },
    [
      el('label', { className: 'field' }, [
        el('span', { className: 'field__label', text: 'Name' }),
        nameInput,
      ]),
      el('label', { className: 'field' }, [
        el('span', { className: 'field__label', text: 'Email' }),
        emailInput,
      ]),
      el('label', { className: 'field' }, [
        el('span', { className: 'field__label', text: 'Password' }),
        passInput,
        el('span', {
          className: 'field__hint',
          text: 'Minimum 8 characters. MFA protects deployments beyond localhost.',
        }),
      ]),
      el('label', { className: 'field' }, [
        el('span', { className: 'field__label', text: 'Starter workspaces (comma-separated, optional)' }),
        starterWsInput,
      ]),
      mfaSectionHost,
      el('div', { className: 'actions' }, [submitBtn]),
    ]
  );

  const panel = el('section', { className: 'panel' }, [
    el('h1', { className: 'page-title', text: 'AgentCote Setup' }),
    el('p', {
      className: 'page-subtitle',
      text: 'Create the owner account and choose your MFA method.',
    }),
    msgBox,
    form,
  ]);

  appEl.replaceChildren(panel);

  fetch('/api/cote/setup/info', {
    method: 'GET',
    headers: { 'X-Setup-Token': token },
  })
    .then(async (res) => {
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        showAlert(msgBox, 'error', `Setup unavailable: ${data.error || res.status}`);
        return;
      }
      setupInfo = data;
      selectedMfa = data.default_mfa_method === 'email_otp' ? 'email_otp' : 'totp';
      drawMfaSection();
      if (!setupInfo.local_no_mfa && selectedMfa === 'totp') {
        initTotpQR();
      }
    })
    .catch(() => {
      drawMfaSection();
      initTotpQR();
    });
}

function renderLogin(initialQrToken = '') {
  const msgBox = el('div');
  const formHost = el('div');

  let pendingEmail = '';
  let pendingMfaId = '';
  let pendingOtpId = '';
  let mfaMethods = { totp: false, email_otp: true, local_no_mfa: false };

  fetch('/api/cote/auth/mfa-methods', { method: 'GET' })
    .then((res) => (res.ok ? res.json() : null))
    .then((data) => {
      if (data && typeof data === 'object') {
        mfaMethods = {
          totp: Boolean(data.totp),
          email_otp: Boolean(data.email_otp),
          local_no_mfa: Boolean(data.local_no_mfa),
        };
      }
    })
    .catch(() => {});

  async function redeemQr(payload, onFail) {
    showAlert(msgBox, 'info', 'Signing in with mobile login code…');
    try {
      const res = await fetch('/api/cote/auth/qr/redeem', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });
      const data = await res.json().catch(() => ({}));
      if (res.status === 429 || data.error === 'qr_code_locked') {
        logDebug('qr.redeem', 'Locked (429 qr_code_locked)', 'error');
        showAlert(msgBox, 'error', 'Too many invalid attempts. Generate a new QR code on your computer.');
        if (onFail) onFail();
        return;
      }
      if (!res.ok || !data.token || !data.record) {
        const errText = data.error || `HTTP ${res.status}`;
        logDebug('qr.redeem', `Failed: ${errText}`, 'error');
        showAlert(
          msgBox,
          'error',
          errText === 'invalid_or_expired_qr'
            ? 'This QR code or login code is invalid or expired. Generate a fresh one on your PC.'
            : `QR sign-in failed: ${errText}`
        );
        if (onFail) onFail();
        return;
      }
      logDebug('qr.redeem', 'Success: signed in via QR/code', 'info');
      pb.authStore.save(data.token, data.record);
      markFreshLogin();
      window.location.hash = '#/';
    } catch (err) {
      logDebug('qr.redeem', `Network error: ${errorMessage(err)}`, 'error');
      showAlert(msgBox, 'error', errorMessage(err, 'QR sign-in failed'));
      if (onFail) onFail();
    }
  }

  function showQrCodeStep() {
    const codeInput = el('input', {
      className: 'input input--code',
      type: 'text',
      required: true,
      autocomplete: 'off',
      autocapitalize: 'characters',
      spellcheck: 'false',
      placeholder: 'XXXX-XXXX',
      'aria-label': '8-character mobile login code',
    });
    codeInput.addEventListener('input', () => {
      const pos = codeInput.selectionStart;
      codeInput.value = codeInput.value.toUpperCase();
      if (pos !== null) {
        try {
          codeInput.setSelectionRange(pos, pos);
        } catch (_) {
          // ignore
        }
      }
    });

    const submitBtn = el('button', {
      type: 'submit',
      className: 'btn btn--primary',
      text: 'Sign in with code',
    });
    const backBtn = el('button', {
      type: 'button',
      className: 'btn',
      text: 'Use email & password',
      onClick: () => {
        showAlert(msgBox, '', '');
        showPasswordStep();
      },
    });

    const form = el(
      'form',
      {
        className: 'form',
        onSubmit: async (ev) => {
          ev.preventDefault();
          const code = codeInput.value.trim().toUpperCase();
          if (!code) return;
          submitBtn.disabled = true;
          await redeemQr({ code }, () => {
            submitBtn.disabled = false;
          });
        },
      },
      [
        el('p', {
          className: 'field__hint',
          text: 'On your signed-in computer, open Account -> "Sign in on mobile (QR code)" and enter the 8-character code shown below the QR. No password or MFA required.',
        }),
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: '8-character login code' }),
          codeInput,
        ]),
        el('div', { className: 'actions' }, [submitBtn, backBtn]),
      ]
    );

    formHost.replaceChildren(form);
    codeInput.focus();
  }

  function showPasswordStep() {
    const emailInput = el('input', {
      className: 'input',
      type: 'email',
      required: true,
      autocomplete: 'email',
      value: pendingEmail,
      placeholder: 'owner@example.com',
    });
    const passInput = el('input', {
      className: 'input',
      type: 'password',
      required: true,
      autocomplete: 'current-password',
    });
    const submitBtn = el('button', {
      type: 'submit',
      className: 'btn btn--primary',
      text: 'Sign in',
    });

    const form = el(
      'form',
      {
        className: 'form',
        onSubmit: async (ev) => {
          ev.preventDefault();
          submitBtn.disabled = true;
          showAlert(msgBox, 'info', 'Signing in…');
          const email = emailInput.value.trim();
          const password = passInput.value;

          try {
            await pb.collection('users').authWithPassword(email, password);
            markFreshLogin();
            window.location.hash = '#/';
          } catch (err) {
            const mfaId = err && err.response && err.response.mfaId;
            if (err && err.status === 401 && mfaId) {
              pendingEmail = email;
              pendingMfaId = mfaId;
              if (mfaMethods.totp) {
                showAlert(msgBox, 'info', 'Enter the 6-digit code from your authenticator app or a recovery code.');
                showTotpStep();
                return;
              }
              try {
                const otpRes = await pb.collection('users').requestOTP(email);
                pendingOtpId = otpRes.otpId;
                showAlert(msgBox, 'success', 'One-time code sent to your email.');
                showOtpStep();
              } catch (otpErr) {
                showAlert(msgBox, 'error', `Failed to send OTP: ${errorMessage(otpErr)}`);
                submitBtn.disabled = false;
              }
              return;
            }
            showAlert(msgBox, 'error', errorMessage(err, 'Invalid email or password'));
            submitBtn.disabled = false;
          }
        },
      },
      [
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Email' }),
          emailInput,
        ]),
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Password' }),
          passInput,
        ]),
        el('div', { className: 'actions' }, [
          submitBtn,
          el('button', {
            type: 'button',
            className: 'btn',
            text: 'Sign in from PC (QR / code)',
            onClick: () => {
              showAlert(msgBox, '', '');
              showQrCodeStep();
            },
          }),
        ]),
      ]
    );

    formHost.replaceChildren(form);
  }

  function showTotpStep() {
    const codeInput = el('input', {
      className: 'input input--code',
      type: 'text',
      autocomplete: 'one-time-code',
      required: true,
      placeholder: '123456 or XXXX-XXXX',
    });
    const verifyBtn = el('button', {
      type: 'submit',
      className: 'btn btn--primary',
      text: 'Verify code',
    });
    const backBtn = el('button', {
      type: 'button',
      className: 'btn',
      text: 'Back',
      onClick: () => {
        showAlert(msgBox, '', '');
        showPasswordStep();
      },
    });

    const actionButtons = [verifyBtn];
    if (mfaMethods.email_otp) {
      const emailFallbackBtn = el('button', {
        type: 'button',
        className: 'btn',
        text: 'Use email code instead',
        onClick: async () => {
          emailFallbackBtn.disabled = true;
          try {
            const otpRes = await pb.collection('users').requestOTP(pendingEmail);
            pendingOtpId = otpRes.otpId;
            showAlert(msgBox, 'success', 'One-time code sent to your email.');
            showOtpStep();
          } catch (otpErr) {
            showAlert(msgBox, 'error', `Failed to send OTP: ${errorMessage(otpErr)}`);
            emailFallbackBtn.disabled = false;
          }
        },
      });
      actionButtons.push(emailFallbackBtn);
    }
    actionButtons.push(backBtn);

    const form = el(
      'form',
      {
        className: 'form',
        onSubmit: async (ev) => {
          ev.preventDefault();
          verifyBtn.disabled = true;
          showAlert(msgBox, 'info', 'Verifying code…');
          try {
            const res = await fetch('/api/cote/auth/totp', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({
                mfaId: pendingMfaId,
                code: codeInput.value.trim(),
              }),
            });
            const data = await res.json().catch(() => ({}));
            if (res.status === 429 || data.error === 'mfa_locked') {
              showAlert(
                msgBox,
                'error',
                'Too many invalid attempts. Please sign in with your password again.'
              );
              showPasswordStep();
              return;
            }
            if (!res.ok) {
              showAlert(msgBox, 'error', data.error || 'Invalid or expired code');
              verifyBtn.disabled = false;
              return;
            }
            pb.authStore.save(data.token, data.record);
            markFreshLogin();
            window.location.hash = '#/';
          } catch (err) {
            showAlert(msgBox, 'error', errorMessage(err, 'Verification failed'));
            verifyBtn.disabled = false;
          }
        },
      },
      [
        el('label', { className: 'field' }, [
          el('span', {
            className: 'field__label',
            text: `Authenticator or recovery code for ${pendingEmail}`,
          }),
          codeInput,
        ]),
        el('div', { className: 'actions' }, actionButtons),
      ]
    );

    formHost.replaceChildren(form);
    codeInput.focus();
  }

  function showOtpStep() {
    const codeInput = el('input', {
      className: 'input input--code',
      type: 'text',
      inputmode: 'numeric',
      autocomplete: 'one-time-code',
      required: true,
      placeholder: '123456',
    });
    const verifyBtn = el('button', {
      type: 'submit',
      className: 'btn btn--primary',
      text: 'Verify code',
    });
    const resendBtn = el('button', {
      type: 'button',
      className: 'btn',
      text: 'Resend code',
      onClick: async () => {
        resendBtn.disabled = true;
        try {
          const otpRes = await pb.collection('users').requestOTP(pendingEmail);
          pendingOtpId = otpRes.otpId;
          showAlert(msgBox, 'success', 'A new one-time code has been sent.');
        } catch (err) {
          showAlert(msgBox, 'error', `Resend failed: ${errorMessage(err)}`);
        } finally {
          resendBtn.disabled = false;
        }
      },
    });
    const backBtn = el('button', {
      type: 'button',
      className: 'btn',
      text: 'Back',
      onClick: () => {
        showAlert(msgBox, '', '');
        showPasswordStep();
      },
    });

    const form = el(
      'form',
      {
        className: 'form',
        onSubmit: async (ev) => {
          ev.preventDefault();
          verifyBtn.disabled = true;
          showAlert(msgBox, 'info', 'Verifying code…');
          try {
            await pb.collection('users').authWithOTP(pendingOtpId, codeInput.value.trim(), {
              mfaId: pendingMfaId,
            });
            markFreshLogin();
            window.location.hash = '#/';
          } catch (err) {
            showAlert(msgBox, 'error', errorMessage(err, 'Invalid or expired code'));
            verifyBtn.disabled = false;
          }
        },
      },
      [
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: `One-time code for ${pendingEmail}` }),
          codeInput,
        ]),
        el('div', { className: 'actions' }, [verifyBtn, resendBtn, backBtn]),
      ]
    );

    formHost.replaceChildren(form);
    codeInput.focus();
  }

  showPasswordStep();

  const panel = el('section', { className: 'panel' }, [
    el('h1', { className: 'page-title', text: 'Sign in to AgentCote' }),
    el('p', {
      className: 'page-subtitle',
      text: 'Sign in with your owner password, or scan/enter a one-time mobile QR code from your signed-in PC.',
    }),
    msgBox,
    formHost,
  ]);
  appEl.replaceChildren(panel);

  const qrToken = String(initialQrToken || '').trim();
  if (qrToken) {
    try {
      window.history.replaceState(null, '', '#/login');
    } catch (_) {
      // ignore
    }
    redeemQr({ token: qrToken });
  }
}

function renderBoard() {
  const bannerBox = el('div');
  const installBannerBox = el('div');
  const msgBox = el('div');
  const tabsEl = el('div', { className: 'tabs', role: 'tablist', 'aria-label': 'Workspace focus' });
  const filterChipsEl = el('div', { className: 'board-filter-chips', role: 'group', 'aria-label': 'Harness filter' });
  const boardEl = el('div', { className: 'board' });
  const idleProjectsEl = el('section', { className: 'idle-projects', hidden: true });
  const archivedProjectsEl = el('section', { className: 'archived-projects', hidden: true });

  const sseDot = el('span', { className: 'sse-dot' });
  const sseText = el('span', { text: 'Connecting…' });
  const sseStatusEl = el('span', { className: 'sse-status', 'aria-live': 'polite' }, [sseDot, sseText]);
  const signingPillEl = el('a', {
    className: 'badge board-status-pill',
    href: '#/account?tab=security',
    text: 'Unsigned',
  });
  const sessionPillEl = el('a', {
    className: 'badge board-status-pill',
    href: '#/account?tab=session',
    text: '',
    hidden: true,
  });
  const signingBannerBox = el('div');

  function updateBoardStatusPills() {
    if (hubSigningInfo && hubSigningInfo.enabled) {
      if (canSignControlNow()) {
        const shortId = String(hubSigningInfo.key_id || '').slice(0, 4);
        signingPillEl.className = 'badge badge--active board-status-pill';
        signingPillEl.textContent = shortId ? `Signed (${shortId}…)` : 'Signed';
        signingPillEl.setAttribute(
          'title',
          `Ed25519 control signing active (${formatKeyId(hubSigningInfo.key_id)})`
        );
        signingBannerBox.replaceChildren();
      } else {
        signingPillEl.className = 'badge badge--warn board-status-pill';
        signingPillEl.textContent = 'Signing locked';
        signingPillEl.setAttribute('title', 'Unlock your signing key in Account to sign control messages');
        signingBannerBox.replaceChildren(
          el('div', { className: 'setup-banner' }, [
            el('span', {
              className: 'setup-banner__text',
              text: 'Control signing is enabled on this hub, but locked on this device. Unlock it with your backup passphrase so your steering messages are signed.',
            }),
            el('div', { className: 'actions' }, [
              el('a', { className: 'btn btn--primary btn--sm', href: '#/account?tab=security', text: 'Unlock signing' }),
            ]),
          ])
        );
      }
    } else {
      signingPillEl.className = 'badge board-status-pill';
      signingPillEl.textContent = 'Unsigned';
      signingPillEl.setAttribute('title', 'Enable Ed25519 control signing in Account');
      signingBannerBox.replaceChildren();
    }

    const rem = formatSessionRemaining(pb.authStore.token);
    if (rem.valid) {
      sessionPillEl.hidden = false;
      sessionPillEl.className = `badge board-status-pill${rem.expiringSoon ? ' badge--warn' : ''}`;
      sessionPillEl.textContent = `Session: ${rem.label}`;
      sessionPillEl.setAttribute(
        'title',
        rem.expMs ? `Next sign-in required ${new Date(rem.expMs).toLocaleString()}` : ''
      );
    } else {
      sessionPillEl.hidden = true;
    }
  }

  let workspaces = [];
  let enrichedSessions = [];
  let allProjects = [];
  let activeFocus = localStorage.getItem(FOCUS_KEY) || '';
  let searchQuery = '';
  let harnessFilter = 'all';
  let showArchived = false;
  let refreshTimer = null;
  let disposed = false;
  let hasLoadedOnce = false;
  let tourAutoChecked = false;
  const knownNeedsYouIds = new Set();

  function setSseState(state) {
    currentSseState = state;
    if (state === 'live') {
      sseDot.className = 'sse-dot sse-dot--live';
      sseText.textContent = 'Live';
    } else if (state === 'reconnecting') {
      sseDot.className = 'sse-dot sse-dot--reconnecting';
      sseText.textContent = 'Reconnecting';
    } else {
      sseDot.className = 'sse-dot';
      sseText.textContent = 'Connecting…';
    }
  }

  const searchInput = el('input', {
    className: 'input input--sm board-search',
    type: 'search',
    placeholder: 'Search projects, status, or #tags…',
    'aria-label': 'Search board',
  });
  searchInput.addEventListener('input', () => {
    searchQuery = searchInput.value;
    drawColumns();
    drawIdleProjects();
    drawArchivedProjects();
  });

  const BOARD_HARNESS_FILTERS = [
    { id: 'all', label: 'All' },
    { id: 'claude-code', label: 'claude-code' },
    { id: 'antigravity', label: 'antigravity' },
    { id: 'codex', label: 'codex' },
  ];

  function drawHarnessFilters() {
    const btns = BOARD_HARNESS_FILTERS.map((h) => {
      const active = harnessFilter === h.id;
      return el('button', {
        type: 'button',
        className: `chip ${active ? 'tab--active' : ''}`,
        'aria-pressed': active ? 'true' : 'false',
        text: h.label,
        onClick: () => {
          harnessFilter = h.id;
          drawHarnessFilters();
          drawColumns();
        },
      });
    });
    filterChipsEl.replaceChildren(...btns);
  }

  const toolbarEl = el('div', { className: 'board-toolbar' }, [searchInput, filterChipsEl]);

  function drawTabs() {
    const items = [];
    const allBtn = el('button', {
      type: 'button',
      className: `tab ${activeFocus === '' ? 'tab--active' : ''}`,
      'aria-pressed': activeFocus === '' ? 'true' : 'false',
      text: 'All',
      onClick: () => {
        activeFocus = '';
        localStorage.setItem(FOCUS_KEY, '');
        drawTabs();
        drawColumns();
        drawIdleProjects();
        drawArchivedProjects();
      },
    });
    items.push(allBtn);

    for (const ws of workspaces) {
      const isSelected = activeFocus === ws.id;
      const dot = el('span', {
        className: 'ws-dot',
        style: ws.color ? { backgroundColor: ws.color } : undefined,
      });
      const btn = el(
        'button',
        {
          type: 'button',
          className: `tab ${isSelected ? 'tab--active' : ''}`,
          'aria-pressed': isSelected ? 'true' : 'false',
          onClick: () => {
            activeFocus = ws.id;
            localStorage.setItem(FOCUS_KEY, ws.id);
            drawTabs();
            drawColumns();
            drawIdleProjects();
            drawArchivedProjects();
          },
        },
        [dot, el('span', { text: ws.name })]
      );
      items.push(btn);
    }

    tabsEl.replaceChildren(...items);
  }

  async function handleTogglePin(projectId, nextPinned, btn) {
    try {
      await pb.collection('projects').update(projectId, { pinned: Boolean(nextPinned) });
      await loadBoardData();
    } catch (err) {
      logDebug('board.pin', `Pin failed: ${errorMessage(err)}`, 'error');
      showAlert(msgBox, 'error', `Pin update failed: ${errorMessage(err)}`);
      if (btn) btn.disabled = false;
    }
  }

  function drawColumns() {
    const grouped = columns(enrichedSessions, {
      workspace: activeFocus || undefined,
      query: searchQuery || undefined,
      harness: harnessFilter,
    });
    const colEls = [];

    const cardActions = {
      quickPrompts: getQuickPrompts(),
      hubSigningEnabled: Boolean(hubSigningInfo && hubSigningInfo.enabled),
      canSignControl: canSignControlNow(),
      onTogglePin: handleTogglePin,
      onAnswer: async (payload, btn, inputEl) => {
        try {
          const sigFields = await maybeSignControlPayload(payload);
          await pb.send('/api/cote/message', { method: 'POST', body: { ...payload, ...sigFields } });
          if (inputEl) inputEl.value = '';
          showAlert(
            msgBox,
            'success',
            sigFields.sig_version ? 'Signed reply queued for the agent.' : 'Reply queued for the agent.'
          );
          await loadBoardData();
        } catch (err) {
          logDebug('board.answer', errorMessage(err), 'error');
          if (err && err.status === 409) {
            showAlert(msgBox, 'error', 'This question has changed. Nothing was sent.');
            await loadBoardData();
          } else {
            showAlert(msgBox, 'error', `Reply failed: ${errorMessage(err)}`);
          }
          if (btn) btn.disabled = false;
        }
      },
      onSend: async (payload, btn, inputEl) => {
        try {
          const effectiveBody =
            payload.kind === 'stop' && !String(payload.body || '').trim()
              ? 'Wrap up the current task and report final status.'
              : String(payload.body || '').trim();
          const sigFields = await maybeSignControlPayload({ ...payload, body: effectiveBody });
          await pb.send('/api/cote/message', {
            method: 'POST',
            body: { ...payload, body: effectiveBody, ...sigFields },
          });
          if (inputEl) inputEl.value = '';
          showAlert(
            msgBox,
            'success',
            payload.kind === 'stop'
              ? sigFields.sig_version
                ? 'Signed wrap-up request queued for the agent.'
                : 'Wrap-up request queued for the agent.'
              : sigFields.sig_version
                ? 'Signed instruction queued for the agent.'
                : 'Instruction queued for the agent.'
          );
          await loadBoardData();
        } catch (err) {
          logDebug('board.send', errorMessage(err), 'error');
          showAlert(msgBox, 'error', `Send failed: ${errorMessage(err)}`);
          if (btn) btn.disabled = false;
        }
      },
      onEditMessage: async (messageId, newBody, btn) => {
        try {
          let sigFields = {};
          for (const s of enrichedSessions) {
            const match = (s.messages || []).find((m) => m && m.id === messageId);
            if (match) {
              sigFields = await maybeSignControlPayload({ session_id: s.id, ...editedMessage(match, newBody) });
              break;
            }
          }
          await pb.send('/api/cote/message/update', {
            method: 'POST',
            body: { message_id: messageId, body: newBody, choice: '', ...sigFields },
          });
          showAlert(
            msgBox,
            'success',
            sigFields.sig_version ? 'Queued message updated & re-signed.' : 'Queued message updated.'
          );
          await loadBoardData();
        } catch (err) {
          logDebug('board.editMsg', errorMessage(err), 'error');
          showAlert(msgBox, 'error', `Edit failed: ${errorMessage(err)}`);
          if (btn) btn.disabled = false;
        }
      },
      onCancelMessage: async (messageId, btn) => {
        try {
          await pb.send('/api/cote/message/cancel', {
            method: 'POST',
            body: { message_id: messageId },
          });
          showAlert(msgBox, 'success', 'Message cancelled.');
          await loadBoardData();
        } catch (err) {
          logDebug('board.cancelMsg', errorMessage(err), 'error');
          showAlert(msgBox, 'error', `Cancel failed: ${errorMessage(err)}`);
          if (btn) btn.disabled = false;
        }
      },
      onEndSession: async (sessionId, btn) => {
        try {
          await pb.send('/api/cote/session/end', {
            method: 'POST',
            body: { session_id: sessionId },
          });
          showAlert(msgBox, 'success', 'Session ended.');
          await loadBoardData();
        } catch (err) {
          logDebug('board.endSession', errorMessage(err), 'error');
          showAlert(msgBox, 'error', `End session failed: ${errorMessage(err)}`);
          if (btn) btn.disabled = false;
        }
      },
    };

    const projectSessionCounts = new Map();
    for (const def of COLUMN_DEFS) {
      for (const s of grouped[def.key] || []) {
        const pid = (s.expand && s.expand.project && s.expand.project.id) || (typeof s.project === 'string' ? s.project : '');
        if (pid) projectSessionCounts.set(pid, (projectSessionCounts.get(pid) || 0) + 1);
      }
    }

    for (const def of COLUMN_DEFS) {
      const list = grouped[def.key] || [];
      const headerRightChildren = [];
      if (def.key === 'stale' && list.length > 0) {
        const clearStaleBtn = el('button', {
          type: 'button',
          className: 'btn btn--sm',
          text: 'Clear all stale',
        });
        const confirmClearBtn = el('button', {
          type: 'button',
          className: 'btn btn--sm btn--danger',
          text: `Confirm (${list.length})`,
        });
        const cancelClearBtn = el('button', {
          type: 'button',
          className: 'btn btn--sm',
          text: 'Cancel',
        });
        const clearConfirmBox = el(
          'span',
          { className: 'end-confirm', hidden: true },
          [
            el('span', { className: 'end-confirm__label', text: 'Clear stale?' }),
            confirmClearBtn,
            cancelClearBtn,
          ]
        );
        clearStaleBtn.addEventListener('click', () => {
          clearStaleBtn.hidden = true;
          clearConfirmBox.hidden = false;
        });
        cancelClearBtn.addEventListener('click', () => {
          clearConfirmBox.hidden = true;
          clearStaleBtn.hidden = false;
        });
        confirmClearBtn.addEventListener('click', async () => {
          confirmClearBtn.disabled = true;
          cancelClearBtn.disabled = true;
          try {
            const body = activeFocus ? { workspace_id: activeFocus } : {};
            const res = await pb.send('/api/cote/sessions/clear-stale', {
              method: 'POST',
              body,
            });
            showAlert(
              msgBox,
              'success',
              `Cleared ${res && res.ended !== undefined ? res.ended : list.length} stale session(s).`
            );
            await loadBoardData();
          } catch (err) {
            logDebug('board.clearStale', errorMessage(err), 'error');
            showAlert(msgBox, 'error', `Clear stale failed: ${errorMessage(err)}`);
            confirmClearBtn.disabled = false;
            cancelClearBtn.disabled = false;
          }
        });
        headerRightChildren.push(clearStaleBtn, clearConfirmBox);
      }
      headerRightChildren.push(
        el('span', { className: 'column__count', text: String(list.length) })
      );

      const header = el('div', { className: 'column__header' }, [
        el('h2', { className: 'column__title' }, [
          el('span', { className: `column__dot column__dot--${def.key}` }),
          el('span', { text: def.label }),
        ]),
        el('div', { className: 'column__header-right' }, headerRightChildren),
      ]);

      const children = [header];
      if (list.length === 0) {
        children.push(el('p', { className: 'column__empty', text: 'None' }));
      } else {
        for (const s of list) {
          const pid = (s.expand && s.expand.project && s.expand.project.id) || (typeof s.project === 'string' ? s.project : '');
          const multi = Boolean(pid && (projectSessionCounts.get(pid) || 0) > 1);
          children.push(
            renderCard(document, s, multi ? { ...cardActions, multiSessionProject: true } : cardActions)
          );
        }
      }

      colEls.push(
        el(
          'section',
          { className: `column${list.length === 0 ? ' column--empty' : ''}` },
          children
        )
      );
    }

    boardEl.replaceChildren(...colEls);
  }

  function drawIdleProjects() {
    const list = idleProjects(allProjects, enrichedSessions, {
      workspace: activeFocus || undefined,
      query: searchQuery || undefined,
    });
    if (list.length === 0) {
      idleProjectsEl.hidden = true;
      idleProjectsEl.replaceChildren();
      return;
    }
    idleProjectsEl.hidden = false;
    const header = el('div', { className: 'idle-projects__header' }, [
      el('h2', {
        className: 'idle-projects__title',
        text: 'Registered projects (no active session yet)',
      }),
      el('span', { className: 'column__count', text: String(list.length) }),
    ]);
    const grid = el(
      'div',
      { className: 'idle-projects__grid' },
      list.map((p) =>
        renderIdleProjectCard(document, p, {
          onTogglePin: handleTogglePin,
          onDeleteProject: async (proj, btn, keepHistory) => {
            try {
              await pb.send('/api/cote/project/delete', {
                method: 'POST',
                body: { project_id: proj.id, keep_history: keepHistory },
              });
              showAlert(msgBox, 'success', `Deleted project "${proj.title || proj.key || proj.id}".`);
              await loadBoardData();
            } catch (err) {
              logDebug('board.deleteProject', errorMessage(err), 'error');
              showAlert(msgBox, 'error', `Delete project failed: ${errorMessage(err)}`);
              if (btn) btn.disabled = false;
            }
          },
        })
      )
    );
    idleProjectsEl.replaceChildren(header, grid);
  }

  function drawArchivedProjects() {
    const list = archivedProjects(allProjects, {
      workspace: activeFocus || undefined,
      query: searchQuery || undefined,
    });
    if (list.length === 0) {
      archivedProjectsEl.hidden = true;
      archivedProjectsEl.replaceChildren();
      return;
    }
    archivedProjectsEl.hidden = false;

    const toggleBtn = el('button', {
      type: 'button',
      className: 'btn btn--sm',
      text: showArchived ? `Hide archived (${list.length})` : `Show archived (${list.length})`,
      'aria-expanded': showArchived ? 'true' : 'false',
      onClick: () => {
        showArchived = !showArchived;
        drawArchivedProjects();
      },
    });

    const header = el('div', { className: 'idle-projects__header' }, [
      el('h2', {
        className: 'idle-projects__title',
        text: 'Archived projects',
      }),
      toggleBtn,
    ]);

    if (!showArchived) {
      archivedProjectsEl.replaceChildren(header);
      return;
    }

    const grid = el(
      'div',
      { className: 'idle-projects__grid' },
      list.map((p) => {
        const card = renderIdleProjectCard(document, p);
        card.classList.add('card--archived');
        const unarchiveBtn = el('button', {
          type: 'button',
          className: 'btn btn--sm',
          text: 'Unarchive',
          onClick: async () => {
            unarchiveBtn.disabled = true;
            try {
              await pb.send('/api/cote/project/archive', {
                method: 'POST',
                body: { project_id: p.id, archived: false },
              });
              showAlert(msgBox, 'success', `Unarchived ${p.title || 'project'}.`);
              await loadBoardData();
            } catch (err) {
              showAlert(msgBox, 'error', `Unarchive failed: ${errorMessage(err)}`);
              unarchiveBtn.disabled = false;
            }
          },
        });
        const cardActions = el('div', { className: 'actions card__archived-actions' }, [
          unarchiveBtn,
          el('a', {
            className: 'btn btn--sm',
            href: `#/p/${encodeURIComponent(String(p.id))}`,
            text: 'Settings & history',
          }),
        ]);
        card.appendChild(cardActions);
        return card;
      })
    );
    archivedProjectsEl.replaceChildren(header, grid);
  }

  function drawInstallBanner() {
    installBannerBox.replaceChildren();
    if (localStorage.getItem(PWA_DISMISS_KEY) === '1') return;
    const mode = currentInstallMode();
    if (mode === 'installed' || mode === 'none') return;

    const dismissBtn = el('button', {
      type: 'button',
      className: 'btn btn--sm',
      text: 'Dismiss',
      onClick: () => {
        localStorage.setItem(PWA_DISMISS_KEY, '1');
        installBannerBox.replaceChildren();
      },
    });

    if (mode === 'prompt') {
      const installBtn = el('button', {
        type: 'button',
        className: 'btn btn--primary btn--sm',
        text: 'Install app',
        onClick: async () => {
          if (!deferredInstallPrompt) return;
          installBtn.disabled = true;
          try {
            deferredInstallPrompt.prompt();
            await deferredInstallPrompt.userChoice.catch(() => null);
          } finally {
            deferredInstallPrompt = null;
            drawInstallBanner();
          }
        },
      });
      installBannerBox.appendChild(
        el('div', { className: 'install-banner' }, [
          el('span', {
            className: 'install-banner__text',
            text: 'Install AgentCote on your Home Screen for full-screen mobile access.',
          }),
          el('div', { className: 'actions' }, [installBtn, dismissBtn]),
        ])
      );
      return;
    }

    if (mode === 'ios') {
      installBannerBox.appendChild(
        el('div', { className: 'install-banner' }, [
          el('span', {
            className: 'install-banner__text',
            text: 'Add AgentCote to your Home Screen: tap Share, then "Add to Home Screen".',
          }),
          el('div', { className: 'actions' }, [dismissBtn]),
        ])
      );
    }
  }

  function drawSetupBanner(status) {
    bannerBox.replaceChildren();
    if (!status || status.ready) return;
    const remaining = countRemainingRequired(status.checks);
    const label =
      remaining === 1
        ? 'Setup incomplete — 1 required step remaining'
        : `Setup incomplete — ${remaining} required steps remaining`;
    const banner = el('div', { className: 'setup-banner' }, [
      el('span', { className: 'setup-banner__text', text: label }),
      el('div', { className: 'actions' }, [
        el('button', {
          type: 'button',
          className: 'btn',
          text: 'Quick tour',
          onClick: () => openTourModal(status),
        }),
        el('a', { className: 'btn', href: '#/doctor', text: 'Status checklist' }),
        el('a', { className: 'btn btn--primary', href: '#/enroll', text: 'Enroll machine' }),
      ]),
    ]);
    bannerBox.appendChild(banner);
  }

  async function loadBoardData() {
    if (disposed) return;
    try {
      const [wsList, sessList, openReqs, projList, msgPage, status] = await Promise.all([
        pb.collection('workspaces').getFullList({ sort: 'name' }),
        pb.collection('sessions').getFullList({
          expand: 'project,project.workspace,node',
          sort: '-last_event_at',
        }),
        // Oldest first, so the map below keeps the newest one per session.
        pb.collection('requests').getFullList({ filter: 'status = "open"', sort: '@rowid' }),
        pb.collection('projects').getFullList({
          expand: 'workspace',
          sort: 'title',
        }),
        pb
          .collection('messages')
          .getList(1, 200, { sort: '-seq' })
          .catch(() => ({ items: [] })),
        pb.send('/api/cote/status', { method: 'GET' }).catch(() => null),
        refreshSigningState(),
      ]);
      if (disposed) return;
      updateBoardStatusPills();

      workspaces = wsList;
      allProjects = projList;
      if (activeFocus && !workspaces.some((w) => w.id === activeFocus)) {
        activeFocus = '';
        localStorage.setItem(FOCUS_KEY, '');
      }

      const reqBySession = new Map();
      for (const req of openReqs) {
        reqBySession.set(req.session, req);
      }

      const msgsBySession = new Map();
      for (const m of (msgPage && msgPage.items) || []) {
        if (m.status !== 'queued' && m.status !== 'leased' && m.status !== 'ambiguous') {
          continue;
        }
        const arr = msgsBySession.get(m.session) || [];
        arr.push(m);
        msgsBySession.set(m.session, arr);
      }

      enrichedSessions = sessList.map((s) => {
        const req = reqBySession.get(s.id);
        return {
          ...s,
          requestId: req ? req.id : '',
          question: req ? req.summary : '',
          questionKind: req ? req.kind : '',
          options: req && Array.isArray(req.options) ? req.options : [],
          answerElsewhere: Boolean(req) && answerElsewhere(req),
          messages: msgsBySession.get(s.id) || [],
        };
      });

      // Update badge, title, and fire notifications for newly entered needs_you sessions
      const allGrouped = columns(enrichedSessions, {});
      const needsYouList = allGrouped.needs_you || [];
      updateAppBadge(needsYouList.length);

      const currentNeedsYouIds = new Set(needsYouList.map((s) => s.id).filter(Boolean));
      if (hasLoadedOnce && isNotifyEnabled()) {
        for (const s of needsYouList) {
          if (s.id && !knownNeedsYouIds.has(s.id)) {
            const proj = (s.expand && s.expand.project) || null;
            const title = (proj && proj.title) || s.title || 'AgentCote';
            const body = s.question || (proj && proj.status) || 'Session needs your attention.';
            try {
              new Notification(`Needs you: ${title}`, { body, tag: `cote-${s.id}` });
            } catch (_) {
              // ignore notification error
            }
          }
        }
      }
      knownNeedsYouIds.clear();
      for (const id of currentNeedsYouIds) knownNeedsYouIds.add(id);
      hasLoadedOnce = true;

      drawSetupBanner(status);
      showAlert(msgBox, '', '');
      drawTabs();
      drawColumns();
      drawIdleProjects();
      drawArchivedProjects();

      if (!tourAutoChecked) {
        tourAutoChecked = true;
        const routeNow = parseRoute();
        const wantTourParam = routeNow.query && routeNow.query.tour === '1';
        const prog = evaluateTourProgress(status, Boolean(hubSigningInfo && hubSigningInfo.enabled));
        let dismissed = false;
        try {
          dismissed = localStorage.getItem(TOUR_DISMISSED_KEY) === '1';
        } catch (_) {
          dismissed = false;
        }
        if (wantTourParam || (!dismissed && !prog.isReadyForBoard)) {
          openTourModal(status);
        }
      }
    } catch (err) {
      if (disposed) return;
      logDebug('board.load', errorMessage(err), 'error');
      if (err && err.status === 401) {
        pb.authStore.clear();
        window.location.hash = '#/login';
        return;
      }
      showAlert(msgBox, 'error', `Could not load board: ${errorMessage(err)}`);
    }
  }

  function scheduleRefresh(source = 'sse') {
    if (disposed) return;
    logDebug('sse.event', `Refresh triggered (${source})`, 'info');
    if (refreshTimer) clearTimeout(refreshTimer);
    refreshTimer = setTimeout(() => {
      refreshTimer = null;
      loadBoardData();
    }, 200);
  }

  const notifyBtn = el('button', {
    type: 'button',
    className: 'btn btn--sm',
    text: isNotifyEnabled() ? 'Alerts: On' : 'Alerts: Off',
    onClick: async () => {
      if (typeof Notification === 'undefined') {
        showAlert(msgBox, 'error', 'Browser notifications are not supported on this device.');
        return;
      }
      if (isNotifyEnabled()) {
        localStorage.setItem(NOTIFY_KEY, '0');
        notifyBtn.textContent = 'Alerts: Off';
        return;
      }
      let perm = Notification.permission;
      if (perm === 'default') {
        perm = await Notification.requestPermission().catch(() => 'denied');
      }
      if (perm === 'granted') {
        localStorage.setItem(NOTIFY_KEY, '1');
        notifyBtn.textContent = 'Alerts: On';
        showAlert(msgBox, 'success', 'Browser alerts enabled for sessions entering "Needs you".');
      } else {
        showAlert(msgBox, 'error', 'Notification permission was denied in browser settings.');
      }
    },
  });

  const refreshBtn = el('button', {
    type: 'button',
    className: 'btn btn--sm',
    text: 'Refresh',
    onClick: () => loadBoardData(),
  });

  // The way to the Portfolio on a phone, where the bottom bar has no room for it.
  const portfolioLink = el('a', { className: 'btn btn--sm', href: '#/portfolio', text: 'Portfolio' });
  pb.send('/api/cote/portfolio', { method: 'GET' })
    .then((p) => {
      const n = p.needs_answer.length;
      if (n) portfolioLink.textContent = `Portfolio (${n} ${n === 1 ? 'needs' : 'need'} an answer)`;
    })
    .catch(() => {}); // the plain link still works

  const header = el('div', { className: 'page-header' }, [
    el('h1', { className: 'page-title', text: 'Sessions' }),
    el('div', { className: 'actions' }, [portfolioLink, sseStatusEl, signingPillEl, sessionPillEl, notifyBtn, refreshBtn]),
  ]);

  try {
    if (sessionStorage.getItem(FRESH_LOGIN_KEY) === '1') {
      sessionStorage.removeItem(FRESH_LOGIN_KEY);
      const rem = formatSessionRemaining(pb.authStore.token);
      if (rem.valid) {
        const expText = rem.expMs ? ` (until ${new Date(rem.expMs).toLocaleString()})` : '';
        showAlert(msgBox, 'success', `Signed in — session valid for ${rem.label}${expText}.`);
      }
    }
  } catch (_) {
    // ignore storage errors
  }

  appEl.replaceChildren(
    header,
    bannerBox,
    signingBannerBox,
    installBannerBox,
    msgBox,
    tabsEl,
    toolbarEl,
    boardEl,
    idleProjectsEl,
    archivedProjectsEl
  );
  updateBoardStatusPills();
  drawHarnessFilters();
  drawInstallBanner();
  pwaListeners.add(drawInstallBanner);
  loadBoardData();

  const onOnline = () => {
    logDebug('sse', 'Browser online — reconnecting', 'info');
    setSseState('live');
    scheduleRefresh('online');
  };
  const onOffline = () => {
    logDebug('sse', 'Browser offline', 'warn');
    setSseState('reconnecting');
  };
  window.addEventListener('online', onOnline);
  window.addEventListener('offline', onOffline);

  Promise.all([
    pb.collection('sessions').subscribe('*', () => scheduleRefresh('sessions')),
    pb.collection('requests').subscribe('*', () => scheduleRefresh('requests')),
    pb.collection('projects').subscribe('*', () => scheduleRefresh('projects')),
    pb.collection('messages').subscribe('*', () => scheduleRefresh('messages')),
  ])
    .then(() => {
      if (!disposed) {
        setSseState('live');
        logDebug('sse', 'Subscribed to realtime collections', 'info');
      }
    })
    .catch((err) => {
      if (!disposed) {
        setSseState('reconnecting');
        logDebug('sse', `Subscribe error: ${errorMessage(err)}`, 'error');
      }
    });

  return () => {
    disposed = true;
    currentSseState = 'idle';
    window.removeEventListener('online', onOnline);
    window.removeEventListener('offline', onOffline);
    pwaListeners.delete(drawInstallBanner);
    if (refreshTimer) clearTimeout(refreshTimer);
    pb.collection('sessions').unsubscribe('*').catch(() => {});
    pb.collection('requests').unsubscribe('*').catch(() => {});
    pb.collection('projects').unsubscribe('*').catch(() => {});
    pb.collection('messages').unsubscribe('*').catch(() => {});
  };
}

async function renderConsole(query) {
  const hash = window.location.hash;
  const link = parseConsoleLink(query);
  const msgBox = el('div');
  const match = link ? await matchCode(link.challenge) : '';
  if (window.location.hash !== hash) return;
  const page = renderConsoleLogin(document, link, match, {
    onApprove: async (btn) => {
      try {
        const res = await pb.send('/api/cote/auth/console/approve', {
          method: 'POST',
          body: { challenge: link.challenge },
        });
        window.location.href = callbackURL(link, res.code);
      } catch (err) {
        showAlert(msgBox, 'error', `Sign-in failed: ${errorMessage(err)}`);
        btn.disabled = false;
      }
    },
  });
  page.append(msgBox);
  appEl.replaceChildren(page);
}

function renderEnroll(prefillCode = '', requestedWorkspacesParam = '') {
  const msgBox = el('div');
  const wsContainer = el('div', { className: 'checkbox-list' });
  const osTabsEl = el('div', {
    className: 'tabs',
    role: 'tablist',
    'aria-label': 'Select operating system',
  });
  const guideTabsEl = el('div', {
    className: 'tabs',
    role: 'tablist',
    'aria-label': 'Select coding harness',
  });
  const guideStepsEl = el('div', { className: 'guide-steps' });
  const projectStepsEl = el('div', { className: 'guide-steps' });

  let selectedOS = /Windows/i.test(navigator.userAgent || '') ? 'windows' : 'unix';
  let selectedHarness = 'claude-code';

  function drawGuide() {
    const osBtns = OS_TABS.map((item) => {
      const active = selectedOS === item.id;
      return el('button', {
        type: 'button',
        className: `tab ${active ? 'tab--active' : ''}`,
        'aria-pressed': active ? 'true' : 'false',
        text: item.label,
        onClick: () => {
          selectedOS = item.id;
          drawGuide();
        },
      });
    });
    osTabsEl.replaceChildren(...osBtns);

    const tabBtns = HARNESS_TABS.map((h) => {
      const active = selectedHarness === h.id;
      return el('button', {
        type: 'button',
        className: `tab ${active ? 'tab--active' : ''}`,
        'aria-pressed': active ? 'true' : 'false',
        text: h.label,
        onClick: () => {
          selectedHarness = h.id;
          drawGuide();
        },
      });
    });
    guideTabsEl.replaceChildren(...tabBtns);

    const cmds = enrollCommands(window.location.origin, selectedHarness, selectedOS);
    const claudeTip =
      selectedHarness === 'claude-code'
        ? el('div', {
            className: 'alert alert--warn',
            text: 'In any already-open Claude Code session, run /reload-plugins (or restart Claude Code) to activate the AgentCote hooks. To disable hooks globally run cote setup-harness --harness claude-code --disable, or add a .cote-disable file in any repo.',
          })
        : null;
    const codexTip =
      selectedHarness === 'codex'
        ? el('div', {
            className: 'alert alert--warn',
            text: 'Local Codex CLI only: Codex’s default sandbox blocks outbound network (DNS resolution failed) and macOS Keychain (Error 44). Approve or allow escalated (unsandboxed) execution for cote commands when prompted. Cloud sessions (Claude, Antigravity, Codex) and Cowork are untested / not yet supported.',
          })
        : null;
    const supportMatrix = el('div', { className: 'support-matrix' }, [
      el('p', { className: 'support-matrix__title', text: 'Supported harnesses & environments' }),
      el('ul', { className: 'support-matrix__list' }, [
        el('li', { className: 'support-matrix__item' }, [
          el('span', { className: 'badge badge--active', text: 'Supported' }),
          el('span', { text: 'Claude Code (local) — automatic hooks + opt-in P2 control' }),
        ]),
        el('li', { className: 'support-matrix__item' }, [
          el('span', { className: 'badge badge--active', text: 'Supported' }),
          el('span', { text: 'Antigravity (local & Remote Agents / Cloud) — native hooks.json + Network Secrets proxy auth' }),
        ]),
        el('li', { className: 'support-matrix__item' }, [
          el('span', { className: 'badge badge--warn', text: 'Local CLI' }),
          el('span', { text: 'Codex CLI (local) — requires escalated/unsandboxed cote commands; native hooks in P3' }),
        ]),
        el('li', { className: 'support-matrix__item' }, [
          el('span', { className: 'badge badge--active', text: 'Headless' }),
          el('span', { text: 'Cloud containers & Linux/GPU servers — create a revocable node token below (requires outbound HTTPS to this hub)' }),
        ]),
      ]),
    ]);
    guideStepsEl.replaceChildren(
      el('div', { className: 'guide-step' }, [
        el('div', {
          className: 'guide-step__title',
          text: '1. Install the CLI (skip if already installed)',
        }),
        createCommandBlock(cmds.install),
      ]),
      el('div', { className: 'guide-step' }, [
        el('div', {
          className: 'guide-step__title',
          text: '2. Run one-command setup on your machine, then approve the 8-character code below',
        }),
        createCommandBlock(cmds.init),
        claudeTip,
        codexTip,
        el('div', {
          className: 'alert',
          text: 'Machines enroll in read-only monitor mode by default. To enable replying and sending instructions from this dashboard, run cote mode set control on that machine.',
        }),
        supportMatrix,
      ])
    );

    projectStepsEl.replaceChildren(
      el('div', { className: 'guide-step' }, [
        el('div', {
          className: 'guide-step__title',
          text: 'Register a project folder',
        }),
        createCommandBlock(cmds.add),
      ]),
      el('div', { className: 'guide-step' }, [
        el('div', {
          className: 'guide-step__title',
          text: 'Verify with a self-cleaning live smoke test',
        }),
        createCommandBlock(cmds.smoke),
      ]),
      el('div', { className: 'guide-step' }, [
        el('div', {
          className: 'guide-step__title',
          text: 'Or bulk-discover and register git repositories',
        }),
        createCommandBlock(cmds.scan),
      ]),
      el('div', { className: 'guide-step' }, [
        el('div', {
          className: 'field__hint',
          text: 'Once `cote init` or `cote setup-harness` installs the `project-ops` skill, you can also paste this prompt into Antigravity, Claude Code, or Codex (or point your agent to `llms.txt`):',
        }),
        createCommandBlock(cmds.prompt),
      ])
    );
  }

  const guideHeader = el('div', { style: { marginBottom: '12px' } }, [
    el('h1', { className: 'page-title', text: 'Enroll a Machine & Harness' }),
    el('p', {
      className: 'page-subtitle',
      text: 'Approve an 8-character code once per machine and harness (Claude Code, Antigravity, or Codex). Once enrolled, you can register any number of projects from that machine without a new code.',
    }),
  ]);

  const codeInput = el('input', {
    className: 'input input--code',
    type: 'text',
    required: true,
    value: prefillCode ? String(prefillCode).trim() : '',
    placeholder: 'XXXX-XXXX',
    autocomplete: 'off',
  });
  const submitBtn = el('button', {
    type: 'submit',
    className: 'btn btn--primary',
    text: 'Approve enrollment',
  });

  const existingCheckboxes = [];
  const createCheckboxes = [];
  let initializedSelection = false;

  async function loadWorkspaces(autoCheckId = '') {
    const previouslyCheckedIds = new Set(
      existingCheckboxes.filter((cb) => cb.checked).map((cb) => cb.value)
    );
    const previouslyCheckedCreates = new Set(
      createCheckboxes.filter((cb) => cb.checked).map((cb) => cb.value)
    );
    if (autoCheckId) {
      previouslyCheckedIds.add(autoCheckId);
    }

    try {
      const list = await pb.collection('workspaces').getFullList({ sort: 'name' });
      const plan = planEnrollWorkspaces(list, requestedWorkspacesParam);
      populateCloudWorkspaces(list);
      const initialIdSet = new Set(plan.precheckedIds);

      existingCheckboxes.length = 0;
      createCheckboxes.length = 0;

      if (list.length === 0 && plan.toCreate.length === 0) {
        wsContainer.replaceChildren(
          el('p', {
            className: 'field__hint',
            text: 'No workspaces yet. Create one below to approve this machine.',
          })
        );
        return;
      }

      const rows = list.map((ws) => {
        const checked = initializedSelection
          ? previouslyCheckedIds.has(ws.id)
          : initialIdSet.has(ws.id);
        const cb = el('input', {
          type: 'checkbox',
          value: ws.id,
          checked,
        });
        existingCheckboxes.push(cb);
        return el('label', { className: 'checkbox-row' }, [
          cb,
          el('span', {
            className: 'ws-dot',
            style: ws.color ? { backgroundColor: ws.color } : undefined,
          }),
          el('span', { text: ws.name }),
        ]);
      });

      for (const name of plan.toCreate) {
        const checked = initializedSelection ? previouslyCheckedCreates.has(name) : true;
        const cb = el('input', {
          type: 'checkbox',
          value: name,
          checked,
        });
        createCheckboxes.push(cb);
        rows.push(
          el('label', { className: 'checkbox-row checkbox-row--create' }, [
            cb,
            el('span', { text: `Create & grant: ${name}` }),
          ])
        );
      }

      initializedSelection = true;
      wsContainer.replaceChildren(...rows);
    } catch (err) {
      showAlert(msgBox, 'error', `Failed to load workspaces: ${errorMessage(err)}`);
    }
  }

  const inlineWsInput = el('input', {
    className: 'input',
    type: 'text',
    placeholder: 'New workspace name (e.g. Acme)',
    'aria-label': 'New workspace name',
  });
  const inlineWsBtn = el('button', {
    type: 'button',
    className: 'btn',
    text: '+ Create workspace',
    onClick: async () => {
      const name = inlineWsInput.value.trim();
      if (!name) {
        showAlert(msgBox, 'error', 'Enter a workspace name to create.');
        return;
      }
      inlineWsBtn.disabled = true;
      try {
        const created = await pb.collection('workspaces').create({
          name,
          color: '#2563eb',
          status_interval_min: 5,
        });
        inlineWsInput.value = '';
        showAlert(msgBox, 'success', `Workspace "${name}" created and selected.`);
        await loadWorkspaces(created.id);
      } catch (err) {
        showAlert(msgBox, 'error', `Could not create workspace: ${errorMessage(err)}`);
      } finally {
        inlineWsBtn.disabled = false;
      }
    },
  });
  const inlineWsRow = el('div', { className: 'inline-ws-create' }, [inlineWsInput, inlineWsBtn]);

  const form = el(
    'form',
    {
      className: 'form',
      onSubmit: async (ev) => {
        ev.preventDefault();
        const code = codeInput.value.trim();
        const workspaceIds = existingCheckboxes.filter((cb) => cb.checked).map((cb) => cb.value);
        const createWorkspaces = createCheckboxes.filter((cb) => cb.checked).map((cb) => cb.value);
        if (!code) {
          showAlert(msgBox, 'error', 'Enter the 8-character code shown by the CLI.');
          return;
        }
        if (workspaceIds.length === 0 && createWorkspaces.length === 0) {
          showAlert(msgBox, 'error', 'Select at least one workspace.');
          return;
        }

        submitBtn.disabled = true;
        showAlert(msgBox, 'info', 'Approving enrollment…');
        try {
          const payload = { code, workspace_ids: workspaceIds };
          if (createWorkspaces.length > 0) {
            payload.create_workspaces = createWorkspaces;
          }
          const data = await pb.send('/api/cote/enroll/approve', {
            method: 'POST',
            body: payload,
          });
          showAlert(
            msgBox,
            'success',
            `Enrollment approved (${data.nodes_created || workspaceIds.length + createWorkspaces.length} node(s) created).`
          );
          codeInput.value = '';
          if (createWorkspaces.length > 0) {
            await loadWorkspaces();
          }
        } catch (err) {
          showAlert(msgBox, 'error', `Approval failed: ${errorMessage(err)}`);
        } finally {
          submitBtn.disabled = false;
        }
      },
    },
    [
      el('label', { className: 'field' }, [
        el('span', { className: 'field__label', text: 'Enrollment code' }),
        codeInput,
      ]),
      el('div', { className: 'field' }, [
        el('span', { className: 'field__label', text: 'Workspaces' }),
        wsContainer,
        inlineWsRow,
      ]),
      el('div', { className: 'actions' }, [submitBtn]),
    ]
  );

  const connectPanel = el('section', { className: 'panel panel--wide' }, [
    guideHeader,
    el('h2', {
      className: 'page-title',
      style: { fontSize: '17px', marginTop: '12px' },
      text: 'Connect & approve a machine + harness (8-character code)',
    }),
    osTabsEl,
    guideTabsEl,
    guideStepsEl,
    el('div', { style: { marginTop: '18px', paddingTop: '16px', borderTop: '1px solid var(--border)' } }, [
      el('h3', { className: 'page-title', style: { fontSize: '16px', marginBottom: '8px' }, text: 'Approve enrollment code' }),
      msgBox,
      form,
    ]),
  ]);

  const registerPanel = el('section', { className: 'panel panel--wide' }, [
    el('h2', {
      className: 'page-title',
      text: 'Register projects from an already-enrolled machine (no approval code needed)',
    }),
    el('p', {
      className: 'page-subtitle',
      text: 'Run these in any project folder on a machine you have already enrolled.',
    }),
    projectStepsEl,
  ]);

  // Section 3: Cloud & Headless Node Token (Antigravity Remote Agents, Cloud containers, Linux/GPU servers)
  const cloudMsgBox = el('div');
  const cloudResultHost = el('div');
  const cloudWsSelect = el('select', { className: 'select', 'aria-label': 'Workspace for cloud node token' });
  const cloudHarnessSelect = el('select', { className: 'select', 'aria-label': 'Harness for cloud node token' }, [
    el('option', { value: 'antigravity', text: 'antigravity (Remote Agents / Cloud)' }),
    el('option', { value: 'claude-code', text: 'claude-code' }),
    el('option', { value: 'codex', text: 'codex' }),
    el('option', { value: 'opencode', text: 'opencode' }),
  ]);
  const cloudMachineInput = el('input', {
    className: 'input',
    type: 'text',
    maxlength: '100',
    required: true,
    value: 'antigravity-cloud',
    placeholder: 'e.g. antigravity-cloud or gpu-box-1',
    'aria-label': 'Cloud or headless node label',
  });
  const cloudCreateBtn = el('button', {
    type: 'submit',
    className: 'btn btn--primary',
    text: 'Create node token',
  });

  function populateCloudWorkspaces(list) {
    const prev = cloudWsSelect.value;
    cloudWsSelect.replaceChildren(
      ...(list || []).map((ws) => el('option', { value: ws.id, text: ws.name }))
    );
    if (prev && (list || []).some((w) => w.id === prev)) {
      cloudWsSelect.value = prev;
    }
  }

  const cloudForm = el(
    'form',
    {
      className: 'form',
      onSubmit: async (ev) => {
        ev.preventDefault();
        const wsId = cloudWsSelect.value;
        const machine = cloudMachineInput.value.trim();
        const harness = cloudHarnessSelect.value;
        if (!wsId || !machine) {
          showAlert(cloudMsgBox, 'error', 'Choose a workspace and enter a node label.');
          return;
        }
        cloudCreateBtn.disabled = true;
        showAlert(cloudMsgBox, 'info', 'Creating revocable node token…');
        try {
          const data = await pb.send('/api/cote/node/token', {
            method: 'POST',
            body: { workspace_id: wsId, machine, harness },
          });
          showAlert(
            cloudMsgBox,
            'success',
            `Created node token for ${data.machine} (${data.workspace_name}). Copy it now — it will not be shown again. Revoke anytime on Nodes.`
          );
          const hubOrigin = window.location.origin;
          const hubHost = window.location.host;
          const agyEnvSnippet = [
            `# Antigravity Settings -> Environment -> Network secrets:`,
            `#   Host: ${hubHost}`,
            `#   Header: X-Cote-Node-Token`,
            `#   Value: ${data.token}`,
            ``,
            `# Antigravity Settings -> Environment -> Environment variables:`,
            `COTE_HUB_URL=${hubOrigin}`,
            `COTE_AUTH_MODE=proxy`,
            `COTE_WORKSPACE=${data.workspace_name}`,
          ].join('\n');
          const genericEnvSnippet = [
            `export COTE_HUB_URL=${hubOrigin}`,
            `export COTE_NODE_TOKEN=${data.token}`,
            `export COTE_WORKSPACE=${data.workspace_name}`,
          ].join('\n');

          cloudResultHost.replaceChildren(
            el('div', { className: 'guide-steps' }, [
              el('div', { className: 'guide-step' }, [
                el('div', { className: 'guide-step__title', text: 'One-time Node Token (store safely; never shown again)' }),
                createCommandBlock(data.token),
              ]),
              el('div', { className: 'guide-step' }, [
                el('div', { className: 'guide-step__title', text: 'Option A — Antigravity Remote Agents (Network Secrets proxy: zero secret exposure inside container)' }),
                createCommandBlock(agyEnvSnippet),
              ]),
              el('div', { className: 'guide-step' }, [
                el('div', { className: 'guide-step__title', text: 'Option B — Claude / Codex Cloud, CI, or headless Linux/GPU server' }),
                createCommandBlock(genericEnvSnippet),
              ]),
            ])
          );
        } catch (err) {
          showAlert(cloudMsgBox, 'error', `Token creation failed: ${errorMessage(err)}`);
        } finally {
          cloudCreateBtn.disabled = false;
        }
      },
    },
    [
      el('label', { className: 'field' }, [
        el('span', { className: 'field__label', text: 'Workspace' }),
        cloudWsSelect,
      ]),
      el('label', { className: 'field' }, [
        el('span', { className: 'field__label', text: 'Harness' }),
        cloudHarnessSelect,
      ]),
      el('label', { className: 'field' }, [
        el('span', { className: 'field__label', text: 'Node label' }),
        cloudMachineInput,
      ]),
      el('div', { className: 'actions' }, [cloudCreateBtn]),
    ]
  );

  const cloudPanel = el('section', { className: 'panel panel--wide' }, [
    el('h2', {
      className: 'page-title',
      text: 'Cloud & headless node token (Antigravity Cloud, Claude/Codex Cloud, Linux/GPU)',
    }),
    el('p', {
      className: 'page-subtitle',
      text: 'For ephemeral cloud sandboxes or headless servers where interactive enrollment and macOS Keychain are unavailable. Revoke anytime on the Nodes page.',
    }),
    cloudMsgBox,
    cloudForm,
    cloudResultHost,
  ]);

  drawGuide();
  appEl.replaceChildren(
    renderSectionSubnav('fleet', '/enroll'),
    connectPanel,
    registerPanel,
    cloudPanel
  );
  loadWorkspaces();
}

function renderDoctor() {
  const msgBox = el('div');
  const badgeHost = el('div');
  const statsHost = el('div');
  const checklistHost = el('div');

  const refreshBtn = el('button', {
    type: 'button',
    className: 'btn',
    text: 'Refresh',
    onClick: () => loadStatus(),
  });

  async function loadStatus() {
    refreshBtn.disabled = true;
    try {
      const status = await pb.send('/api/cote/status', { method: 'GET' });
      showAlert(msgBox, '', '');

      const remaining = countRemainingRequired(status.checks);
      const badge = el('span', {
        className: `badge ${status.ready ? 'badge--active' : 'badge--warn'}`,
        text: status.ready
          ? 'Setup complete'
          : remaining === 1
            ? '1 required step remaining'
            : `${remaining} required steps remaining`,
      });
      badgeHost.replaceChildren(badge);

      const counts = status.counts || {};
      const harnesses =
        Array.isArray(status.harnesses_enrolled) && status.harnesses_enrolled.length > 0
          ? status.harnesses_enrolled.join(', ')
          : 'None';

      const statGrid = el('div', { className: 'stat-grid' }, [
        el('div', { className: 'stat-card' }, [
          el('span', { className: 'stat-card__value', text: String(counts.workspaces ?? 0) }),
          el('span', { className: 'stat-card__label', text: 'Workspaces' }),
        ]),
        el('div', { className: 'stat-card' }, [
          el('span', { className: 'stat-card__value', text: String(counts.active_nodes ?? 0) }),
          el('span', { className: 'stat-card__label', text: 'Active Nodes' }),
        ]),
        el('div', { className: 'stat-card' }, [
          el('span', { className: 'stat-card__value', text: String(counts.projects ?? 0) }),
          el('span', { className: 'stat-card__label', text: 'Projects' }),
        ]),
        el('div', { className: 'stat-card' }, [
          el('span', { className: 'stat-card__value', text: String(counts.active_sessions ?? 0) }),
          el('span', { className: 'stat-card__label', text: 'Active Sessions' }),
        ]),
        el('div', { className: 'stat-card' }, [
          el('span', { className: 'stat-card__value stat-card__value--small', text: harnesses }),
          el('span', { className: 'stat-card__label', text: 'Enrolled Harnesses' }),
        ]),
      ]);
      statsHost.replaceChildren(statGrid);

      checklistHost.replaceChildren(renderChecklist(document, status.checks || []));
    } catch (err) {
      if (err && err.status === 401) {
        pb.authStore.clear();
        window.location.hash = '#/login';
        return;
      }
      showAlert(msgBox, 'error', `Failed to load AgentCote status: ${errorMessage(err)}`);
    } finally {
      refreshBtn.disabled = false;
    }
  }

  const debugHost = el('div');
  const debugMsgBox = el('div');
  let serverDebugData = null;

  function buildClientInfo() {
    return {
      standalone_pwa: isStandalonePWA(),
      install_mode: currentInstallMode(),
      service_worker_active: Boolean(
        'serviceWorker' in navigator && navigator.serviceWorker.controller
      ),
      online: navigator.onLine !== false,
      theme: getSavedTheme(),
      debug_enabled: isDebugEnabled(),
      notifications:
        typeof Notification !== 'undefined' ? Notification.permission : 'unsupported',
      sse_state: currentSseState,
      route: window.location.hash || '#/',
    };
  }

  function renderDebugPanel() {
    const enabled = isDebugEnabled();
    const toggleBtn = el('button', {
      type: 'button',
      className: `btn ${enabled ? 'btn--danger' : 'btn--primary'}`,
      text: enabled ? 'Turn Debugging Mode Off' : 'Turn Debugging Mode On',
      onClick: () => {
        const next = !isDebugEnabled();
        localStorage.setItem(DEBUG_KEY, next ? '1' : '0');
        syncDebugPill();
        logDebug('debug', `Debugging mode ${next ? 'enabled' : 'disabled'}`, 'info');
        if (next) {
          loadDebugData();
        } else {
          serverDebugData = null;
          renderDebugPanel();
        }
      },
    });

    const header = el('div', { className: 'page-header' }, [
      el('div', {}, [
        el('h2', { className: 'page-title', text: 'Debugging Mode' }),
        el('p', {
          className: 'page-subtitle',
          text: 'Inspect live server queue counts, recent sessions/messages, client SSE/error logs, and copy a redacted diagnostic report.',
        }),
      ]),
      el('div', { className: 'actions' }, [
        el('span', {
          className: `badge ${enabled ? 'badge--revoked' : ''}`,
          text: enabled ? 'DEBUG ON' : 'OFF',
        }),
        toggleBtn,
      ]),
    ]);

    const bodyChildren = [header, debugMsgBox];

    if (enabled) {
      const clientInfo = buildClientInfo();
      const refreshDebugBtn = el('button', {
        type: 'button',
        className: 'btn btn--sm',
        text: 'Refresh diagnostics',
        onClick: () => loadDebugData(),
      });
      const copyReportBtn = el('button', {
        type: 'button',
        className: 'btn btn--primary btn--sm',
        text: 'Copy redacted diagnostic report',
        onClick: async () => {
          const report = formatDebugReport({
            serverDebug: serverDebugData,
            clientInfo,
            logs: debugLogs,
          });
          try {
            await copyTextToClipboard(report);
            copyReportBtn.textContent = 'Copied report';
            setTimeout(() => {
              copyReportBtn.textContent = 'Copy redacted diagnostic report';
            }, 1500);
          } catch (_) {
            showAlert(debugMsgBox, 'error', 'Could not copy diagnostic report.');
          }
        },
      });
      const clearLogsBtn = el('button', {
        type: 'button',
        className: 'btn btn--sm',
        text: 'Clear client logs',
        onClick: () => {
          debugLogs.length = 0;
          renderDebugPanel();
        },
      });

      bodyChildren.push(
        el('div', { className: 'actions', style: { marginBottom: '14px' } }, [
          refreshDebugBtn,
          copyReportBtn,
          clearLogsBtn,
        ])
      );

      if (serverDebugData) {
        const qc = serverDebugData.queue_counts || {};
        bodyChildren.push(
          el('div', { className: 'stat-grid' }, [
            el('div', { className: 'stat-card' }, [
              el('span', {
                className: 'stat-card__value stat-card__value--small',
                text: String(serverDebugData.server_version || 'unknown'),
              }),
              el('span', { className: 'stat-card__label', text: 'Server Version' }),
            ]),
            el('div', { className: 'stat-card' }, [
              el('span', {
                className: 'stat-card__value stat-card__value--small',
                text: String(serverDebugData.mfa_mode || 'unknown'),
              }),
              el('span', { className: 'stat-card__label', text: 'MFA Mode' }),
            ]),
            el('div', { className: 'stat-card' }, [
              el('span', { className: 'stat-card__value', text: String(qc.queued ?? 0) }),
              el('span', { className: 'stat-card__label', text: 'Queued Messages' }),
            ]),
            el('div', { className: 'stat-card' }, [
              el('span', { className: 'stat-card__value', text: String(qc.leased ?? 0) }),
              el('span', { className: 'stat-card__label', text: 'Leased Messages' }),
            ]),
            el('div', { className: 'stat-card' }, [
              el('span', { className: 'stat-card__value', text: String(qc.ambiguous ?? 0) }),
              el('span', { className: 'stat-card__label', text: 'Ambiguous Messages' }),
            ]),
          ])
        );

        const serverSummary = {
          now: serverDebugData.now,
          stale_threshold_min: serverDebugData.stale_threshold_min,
          nodes: serverDebugData.nodes || [],
          recent_sessions: serverDebugData.recent_sessions || [],
          recent_messages: serverDebugData.recent_messages || [],
        };
        bodyChildren.push(
          el('div', { className: 'guide-step' }, [
            el('div', {
              className: 'guide-step__title',
              text: 'Server snapshot (nodes, recent sessions, recent messages)',
            }),
            el('pre', {
              className: 'debug-pre',
              text: redactDebugText(JSON.stringify(serverSummary, null, 2)),
            }),
          ])
        );
      } else {
        bodyChildren.push(
          el('p', { className: 'field__hint', text: 'Loading server debug snapshot…' })
        );
      }

      bodyChildren.push(
        el('div', { className: 'guide-step', style: { marginTop: '14px' } }, [
          el('div', { className: 'guide-step__title', text: 'Client & PWA status' }),
          el('pre', {
            className: 'debug-pre',
            text: JSON.stringify(clientInfo, null, 2),
          }),
        ])
      );

      const logItems =
        debugLogs.length === 0
          ? [el('li', { className: 'field__hint', text: 'No client log entries yet.' })]
          : debugLogs
              .slice()
              .reverse()
              .map((entry) =>
                el('li', {
                  className: `debug-log-item${entry.level === 'error' ? ' debug-log-item--error' : ''}`,
                  text: `[${entry.ts}] [${entry.level}] ${entry.source}: ${entry.message}`,
                })
              );

      bodyChildren.push(
        el('div', { className: 'guide-step', style: { marginTop: '14px' } }, [
          el('div', {
            className: 'guide-step__title',
            text: `Client ring buffer (${debugLogs.length} / ${DEBUG_LOG_MAX})`,
          }),
          el('ul', { className: 'debug-log-list' }, logItems),
        ])
      );

      bodyChildren.push(
        el('div', { className: 'guide-steps', style: { marginTop: '16px' } }, [
          el('div', { className: 'guide-step' }, [
            el('div', { className: 'guide-step__title', text: 'CLI debug commands' }),
            createCommandBlock('cote debug on'),
            createCommandBlock('cote debug tail'),
            createCommandBlock('cote hook-test'),
            createCommandBlock('cote doctor --smoke --json'),
          ]),
        ])
      );
    }

    debugHost.replaceChildren(el('section', { className: 'panel panel--wide' }, bodyChildren));
  }

  async function loadDebugData() {
    if (!isDebugEnabled()) {
      renderDebugPanel();
      return;
    }
    renderDebugPanel();
    try {
      serverDebugData = await pb.send('/api/cote/debug', { method: 'GET' });
      showAlert(debugMsgBox, '', '');
      renderDebugPanel();
    } catch (err) {
      logDebug('doctor.debug', errorMessage(err), 'error');
      showAlert(debugMsgBox, 'error', `Failed to load server debug data: ${errorMessage(err)}`);
    }
  }

  const panel = el('section', { className: 'panel panel--wide' }, [
    el('div', { className: 'page-header' }, [
      el('div', {}, [
        el('h1', { className: 'page-title', text: 'AgentCote Status & Setup Doctor' }),
        el('p', {
          className: 'page-subtitle',
          text: 'Verify AgentCote readiness, enrolled machines, and active projects.',
        }),
      ]),
      el('div', { className: 'actions' }, [badgeHost, refreshBtn]),
    ]),
    msgBox,
    statsHost,
    checklistHost,
    el('div', { className: 'guide-step' }, [
      el('div', {
        className: 'guide-step__title',
        text: 'Run local CLI diagnostics on your workstation',
      }),
      createCommandBlock('cote doctor'),
    ]),
  ]);

  appEl.replaceChildren(renderSectionSubnav('system', '/doctor'), panel, debugHost);
  loadStatus();
  if (isDebugEnabled()) {
    loadDebugData();
  } else {
    renderDebugPanel();
  }
}

async function renderSecurity() {
  const host = el('div');
  const msgBox = el('div');
  appEl.replaceChildren(
    renderSectionSubnav('system', '/security'),
    el('div', { className: 'page-header' }, [
      el('div', {}, [
        el('h1', { className: 'page-title', text: 'Security' }),
        el('p', { className: 'page-subtitle', text: 'What each switch exposes. Machine settings are read-only here and are changed on the machine.' }),
      ]),
    ]),
    msgBox,
    host
  );
  try {
    const data = await pb.send('/api/cote/security/overview', { method: 'GET' });
    host.replaceChildren(renderSecurityOverview(document, data));
  } catch (err) {
    showAlert(msgBox, 'error', `Failed to load security overview: ${errorMessage(err)}`);
  }
}

function renderHelp() {
  const listHost = el('div', { className: 'faq-list' });
  let query = '';

  const searchInput = el('input', {
    className: 'input',
    type: 'search',
    placeholder: 'Search FAQ (e.g. queued, QR, iPhone, hooks, cloud, debug)…',
    'aria-label': 'Search FAQ and help',
  });

  function drawFaq() {
    const matches = filterFaqItems(FAQ_ITEMS, query);
    if (matches.length === 0) {
      listHost.replaceChildren(
        el('p', { className: 'field__hint', text: 'No matching help articles found.' })
      );
      return;
    }

    const items = matches.map((item, idx) => {
      const bodyChildren = [
        el('p', { className: 'faq-item__answer', text: item.answer }),
      ];

      if (Array.isArray(item.commands) && item.commands.length > 0) {
        for (const cmd of item.commands) {
          bodyChildren.push(createCommandBlock(cmd));
        }
      }

      if (Array.isArray(item.links) && item.links.length > 0) {
        const linkEls = item.links
          .filter((l) => l && typeof l.route === 'string' && l.route.startsWith('#/'))
          .map((l) =>
            el('a', {
              className: 'btn btn--sm',
              href: l.route,
              text: l.label || l.route,
            })
          );
        if (linkEls.length > 0) {
          bodyChildren.push(el('div', { className: 'actions' }, linkEls));
        }
      }

      const details = el(
        'details',
        { className: 'faq-item', open: query.trim() !== '' || idx === 0 ? 'open' : undefined },
        [
          el('summary', { className: 'faq-item__summary' }, [
            el('span', { className: 'badge', text: item.category || 'Help' }),
            el('span', { text: item.question }),
          ]),
          el('div', { className: 'faq-item__body' }, bodyChildren),
        ]
      );
      return details;
    });

    listHost.replaceChildren(...items);
  }

  searchInput.addEventListener('input', () => {
    query = searchInput.value;
    drawFaq();
  });

  const panel = el('section', { className: 'panel panel--wide' }, [
    el('div', { className: 'page-header' }, [
      el('div', {}, [
        el('h1', { className: 'page-title', text: 'Help & FAQ' }),
        el('p', {
          className: 'page-subtitle',
          text: 'Quick answers for steering, mobile QR login, harness hooks, cloud nodes, and debugging.',
        }),
      ]),
      el('div', { className: 'actions' }, [
        el('button', {
          type: 'button',
          className: 'btn btn--primary btn--sm',
          text: 'Start interactive tour',
          onClick: () => openTourModal(null),
        }),
        el('button', {
          type: 'button',
          className: 'btn btn--sm',
          text: 'Shortcuts (?)',
          onClick: () => openShortcutsModal(),
        }),
        el('a', { className: 'btn btn--sm', href: '#/doctor', text: 'Status & Doctor' }),
      ]),
    ]),
    searchInput,
    listHost,
  ]);

  appEl.replaceChildren(renderSectionSubnav('system', '/help'), panel);
  drawFaq();
}

function renderProject(projectId, initialTab = '') {
  const msgBox = el('div');
  const overviewHost = el('div');
  const projectTabsEl = el('div', {
    className: 'tabs project-tabs',
    role: 'tablist',
    'aria-label': 'Project sections',
  });
  const overviewDetailHost = el('div');
  const host = el('div');
  const sessionsHost = el('div');
  const timelineHost = el('div');

  const safeFilterId = String(projectId).replace(/["\\]/g, '');
  const validTabs = ['overview', 'sessions', 'history', 'settings'];
  let activeTab = validTabs.includes(String(initialTab || '').toLowerCase())
    ? String(initialTab).toLowerCase()
    : 'overview';
  let timelineFilter = 'updates';
  let lastTimelineItems = [];
  let sessionCount = 0;

  function drawProjectTabs() {
    const defs = [
      { id: 'overview', label: 'Overview' },
      { id: 'sessions', label: `Sessions (${sessionCount})` },
      { id: 'history', label: `History (${lastTimelineItems.length})` },
      { id: 'settings', label: 'Settings' },
    ];
    const btns = defs.map((d) =>
      el('button', {
        type: 'button',
        role: 'tab',
        className: `tab ${activeTab === d.id ? 'tab--active' : ''}`,
        'aria-selected': activeTab === d.id ? 'true' : 'false',
        text: d.label,
        onClick: () => {
          activeTab = d.id;
          try {
            const nextHash =
              d.id === 'overview'
                ? `#/p/${encodeURIComponent(String(projectId))}`
                : `#/p/${encodeURIComponent(String(projectId))}?tab=${d.id}`;
            window.history.replaceState(null, '', nextHash);
          } catch (_) {
            // ignore
          }
          applyActiveProjectTab();
        },
      })
    );
    projectTabsEl.replaceChildren(...btns);
  }

  function applyActiveProjectTab() {
    drawProjectTabs();
    overviewDetailHost.hidden = activeTab !== 'overview';
    sessionsHost.hidden = activeTab !== 'sessions';
    timelineHost.hidden = activeTab !== 'history';
    settingsPanel.hidden = activeTab !== 'settings';
  }

  function renderOverview(proj, ws) {
    const wsName = (ws && ws.name) || '';
    const wsColor = (ws && ws.color) || '';
    const badges = [];
    if (wsName) {
      badges.push(
        el('span', { className: 'badge badge--ws' }, [
          el('span', {
            className: 'ws-dot',
            style: wsColor ? { backgroundColor: wsColor } : undefined,
          }),
          el('span', { text: wsName }),
        ])
      );
    }
    badges.push(
      el('span', {
        className: `badge ${proj.env === 'prod' ? 'badge--prod' : ''}`,
        text: proj.env === 'prod' ? 'prod' : 'dev',
      })
    );
    if (proj.archived) {
      badges.push(el('span', { className: 'badge badge--revoked', text: 'archived' }));
    }

    const projTags = sanitizeTags(proj.tags);
    const projLinks = sanitizeLinks(proj.links);
    const pinBtn = el('button', {
      type: 'button',
      className: `btn btn--sm${proj.pinned ? ' btn--primary' : ''}`,
      text: proj.pinned ? '★ Pinned' : '☆ Pin',
      onClick: async () => {
        pinBtn.disabled = true;
        try {
          const updated = await pb.collection('projects').update(proj.id, {
            pinned: !proj.pinned,
          });
          renderOverview({ ...proj, ...updated }, ws);
        } catch (err) {
          showAlert(msgBox, 'error', `Pin failed: ${errorMessage(err)}`);
          pinBtn.disabled = false;
        }
      },
    });

    const headerChildren = [
      el('div', { className: 'project-overview__top' }, [
        el('div', { className: 'project-overview__title-row' }, [
          el('h1', { className: 'page-title', text: proj.title || 'Untitled project' }),
          ...badges,
        ]),
        el('div', { className: 'actions' }, [
          pinBtn,
          el('a', { className: 'btn btn--sm', href: '#/', text: 'Back to board' }),
        ]),
      ]),
      proj.key ? el('div', { className: 'project-overview__key', text: proj.key }) : null,
    ];
    overviewHost.replaceChildren(
      el('section', { className: 'panel panel--wide project-header-card' }, headerChildren)
    );

    const detailChildren = [
      el('h2', { className: 'page-title', text: 'Overview' }),
      proj.goal
        ? el('p', { className: 'project-overview__goal', text: proj.goal })
        : el('p', { className: 'field__hint', text: 'No goal recorded yet.' }),
      proj.status
        ? el('p', { className: 'project-overview__status', text: proj.status })
        : null,
      projTags.length > 0
        ? el(
            'div',
            { className: 'card__tags', style: { marginTop: '10px' } },
            projTags.map((t) => el('span', { className: 'tag-chip', text: `#${t}` }))
          )
        : null,
      projLinks.length > 0
        ? el(
            'div',
            { className: 'card__links', style: { marginTop: '10px' } },
            projLinks.map((lnk) =>
              el('a', {
                className: 'link-chip',
                href: lnk.url,
                target: '_blank',
                rel: 'noopener noreferrer',
                text: `${lnk.label} ↗`,
              })
            )
          )
        : null,
      el('div', { className: 'actions', style: { marginTop: '14px' } }, [
        el('button', {
          type: 'button',
          className: 'btn btn--sm',
          text: 'View sessions & steer',
          onClick: () => {
            activeTab = 'sessions';
            applyActiveProjectTab();
          },
        }),
        el('button', {
          type: 'button',
          className: 'btn btn--sm',
          text: 'View history',
          onClick: () => {
            activeTab = 'history';
            applyActiveProjectTab();
          },
        }),
        el('button', {
          type: 'button',
          className: 'btn btn--sm',
          text: 'Edit settings',
          onClick: () => {
            activeTab = 'settings';
            applyActiveProjectTab();
          },
        }),
      ]),
    ];
    overviewDetailHost.replaceChildren(
      el('section', { className: 'panel panel--wide' }, detailChildren)
    );
  }

  function renderTimelineSection() {
    const allItems = lastTimelineItems;
    const updatesItems = filterTimeline(allItems, 'updates');
    const controlItems = filterTimeline(allItems, 'control');
    const effectiveFilter =
      timelineFilter === 'updates' && updatesItems.length === 0 && allItems.length > 0
        ? 'all'
        : timelineFilter;
    const visible =
      effectiveFilter === 'updates'
        ? updatesItems
        : effectiveFilter === 'control'
          ? controlItems
          : allItems;

    const toolbar = el('div', { className: 'timeline__toolbar' }, [
      el('h2', { className: 'page-title', text: 'Update & Event History' }),
      allItems.length > 0
        ? el('div', { className: 'actions' }, [
            el('button', {
              type: 'button',
              className: `btn btn--sm ${effectiveFilter === 'updates' ? 'btn--primary' : ''}`,
              text: `Updates & control (${updatesItems.length})`,
              onClick: () => {
                timelineFilter = 'updates';
                renderTimelineSection();
              },
            }),
            el('button', {
              type: 'button',
              className: `btn btn--sm ${effectiveFilter === 'control' ? 'btn--primary' : ''}`,
              text: `Control only (${controlItems.length})`,
              onClick: () => {
                timelineFilter = 'control';
                renderTimelineSection();
              },
            }),
            el('button', {
              type: 'button',
              className: `btn btn--sm ${effectiveFilter === 'all' ? 'btn--primary' : ''}`,
              text: `All events (${allItems.length})`,
              onClick: () => {
                timelineFilter = 'all';
                renderTimelineSection();
              },
            }),
          ])
        : null,
    ]);

    if (allItems.length === 0) {
      timelineHost.replaceChildren(
        el('section', { className: 'panel panel--wide' }, [
          toolbar,
          el('p', { className: 'field__hint', text: 'No events or owner messages recorded yet.' }),
        ])
      );
      return;
    }

    if (visible.length === 0) {
      timelineHost.replaceChildren(
        el('section', { className: 'panel panel--wide' }, [
          toolbar,
          el('p', {
            className: 'field__hint',
            text: 'No status updates or owner messages yet. Switch to "All events" to inspect lifecycle pings.',
          }),
        ])
      );
      return;
    }

    const timelineItems = visible.map((item) => {
      const badges = [el('span', { className: 'badge', text: item.badge })];
      if (item.deliveryStatus) {
        badges.push(
          el('span', {
            className: `badge ${
              item.deliveryStatus === 'acked'
                ? 'badge--active'
                : item.deliveryStatus === 'ambiguous'
                  ? 'badge--warn'
                  : 'badge--queued'
            }`,
            text: item.deliveryStatus,
          })
        );
      }
      if (item.source === 'message') {
        badges.push(
          el('span', {
            className: `badge ${item.signed ? 'badge--active' : hubSigningInfo && hubSigningInfo.enabled ? 'badge--warn' : ''}`,
            text: item.signed ? 'Signed' : 'Unsigned',
            title: item.signed && item.sigKeyId ? `Ed25519 key ${formatKeyId(item.sigKeyId)}` : undefined,
          })
        );
      }
      if (item.nodeLabel) {
        badges.push(el('span', { className: 'timeline__meta', text: item.nodeLabel }));
      }
      const timeText = item.at ? `${ageLabel(item.at)} ago · ${item.at}` : '—';

      const detailRows = [];
      const addDetail = (k, v) => {
        if (v === undefined || v === null || v === '') return;
        detailRows.push(el('span', { className: 'timeline__details-key', text: k }));
        detailRows.push(el('span', { className: 'timeline__details-val', text: String(v) }));
      };
      addDetail('Source', item.source);
      addDetail('Type', item.eventType);
      addDetail('Record ID', item.id);
      if (item.nodeLabel) addDetail('Node', item.nodeLabel);
      if (item.harnessSessionId) addDetail('Harness session', item.harnessSessionId);
      if (item.sessionId) addDetail('Session ID', item.sessionId);
      if (item.at) addDetail('Server time', item.at);
      if (item.source === 'message') {
        if (item.origin) addDetail('Origin', item.origin);
        if (item.seq !== null) addDetail('Sequence', `#${item.seq}`);
        if (item.deliveryStatus) addDetail('Delivery', item.deliveryStatus);
        addDetail('Signature', item.signed ? `Signed (Ed25519 ${formatKeyId(item.sigKeyId || '')})` : 'Unsigned');
        if (item.choice) addDetail('Choice', item.choice);
        if (item.expires) addDetail('Expires', item.expires);
      } else if (item.truncated) {
        addDetail('Truncated', 'true (clipped to 4 KB)');
      }

      const detailsBodyChildren = [
        el('div', { className: 'timeline__details-grid' }, detailRows),
      ];
      if (item.source === 'event') {
        let formattedPayload = '{}';
        try {
          formattedPayload = JSON.stringify(item.payload || {}, null, 2);
        } catch (_) {
          formattedPayload = String(item.payload || '');
        }
        detailsBodyChildren.push(
          el('pre', { className: 'timeline__payload', text: formattedPayload })
        );
      }

      const detailsEl = el('details', { className: 'timeline__details' }, [
        el('summary', { className: 'timeline__details-summary', text: 'Details' }),
        el('div', { className: 'timeline__details-body' }, detailsBodyChildren),
      ]);

      return el(
        'li',
        {
          className: `timeline__item ${item.source === 'message' ? 'timeline__item--message' : ''}`,
        },
        [
          el('div', { className: 'timeline__header' }, [
            el('div', { className: 'card__badges' }, badges),
            el('span', { className: 'card__age', text: timeText }),
          ]),
          item.text
            ? el('p', { className: 'timeline__text', text: item.text })
            : item.fallbackSummary
              ? el('p', { className: 'timeline__fallback', text: item.fallbackSummary })
              : null,
          detailsEl,
        ]
      );
    });

    timelineHost.replaceChildren(
      el('section', { className: 'panel panel--wide' }, [
        toolbar,
        el('ul', { className: 'timeline', style: { marginTop: '12px' } }, timelineItems),
      ])
    );
  }

  async function loadSessionsAndTimeline() {
    try {
      const [sessList, evPage, msgPage] = await Promise.all([
        pb.collection('sessions').getFullList({
          filter: `project = "${safeFilterId}"`,
          expand: 'node',
          sort: '-last_event_at',
        }),
        pb
          .collection('events')
          .getList(1, 50, {
            filter: `session.project = "${safeFilterId}"`,
            sort: '-at',
          })
          .catch(() => ({ items: [] })),
        pb
          .collection('messages')
          .getList(1, 50, {
            filter: `session.project = "${safeFilterId}"`,
            sort: '-seq',
          })
          .catch(() => ({ items: [] })),
      ]);

      const pendingBySession = new Map();
      for (const m of (msgPage && msgPage.items) || []) {
        if (m.status !== 'queued' && m.status !== 'leased' && m.status !== 'ambiguous') continue;
        const arr = pendingBySession.get(m.session) || [];
        arr.push(m);
        pendingBySession.set(m.session, arr);
      }

      // 1. Active & Recent Sessions
      const sessMsgBox = el('div');
      if (sessList.length === 0) {
        sessionsHost.replaceChildren(
          el('section', { className: 'panel panel--wide' }, [
            el('h2', { className: 'page-title', text: 'Active & Recent Sessions' }),
            el('p', { className: 'field__hint', text: 'No sessions recorded for this project yet.' }),
          ])
        );
      } else {
        const sessItems = sessList.map((s) => {
          const node = (s.expand && s.expand.node) || null;
          const label = [node && node.machine, node && node.harness].filter(Boolean).join(' · ') || 'Node';
          const age = s.last_event_at ? `${ageLabel(s.last_event_at)} ago` : 'Never';
          const isEnded = s.state === 'ended';

          const rowChildren = [
            el('div', { className: 'node-group__header' }, [
              el('div', { className: 'list-item__info' }, [
                el('div', { className: 'list-item__title', text: label }),
                el('div', {
                  className: 'list-item__meta',
                  text: [
                    `Last event ${age}`,
                    s.harness_session_id ? `session ${s.harness_session_id}` : '',
                  ]
                    .filter(Boolean)
                    .join(' · '),
                }),
              ]),
              el('div', { className: 'actions' }, [
                el('span', {
                  className: `badge ${isEnded ? 'badge--revoked' : 'badge--active'}`,
                  text: s.state,
                }),
                ...(!isEnded
                  ? (() => {
                      const endBtn = el('button', {
                        type: 'button',
                        className: 'btn btn--sm',
                        text: 'End session',
                      });
                      const confirmBtn = el('button', {
                        type: 'button',
                        className: 'btn btn--sm btn--danger',
                        text: 'Confirm end',
                      });
                      const cancelBtn = el('button', {
                        type: 'button',
                        className: 'btn btn--sm',
                        text: 'Cancel',
                      });
                      const confirmBox = el(
                        'span',
                        { className: 'end-confirm', hidden: true },
                        [
                          el('span', { className: 'end-confirm__label', text: 'End session?' }),
                          confirmBtn,
                          cancelBtn,
                        ]
                      );
                      endBtn.addEventListener('click', () => {
                        endBtn.hidden = true;
                        confirmBox.hidden = false;
                      });
                      cancelBtn.addEventListener('click', () => {
                        confirmBox.hidden = true;
                        endBtn.hidden = false;
                      });
                      confirmBtn.addEventListener('click', async () => {
                        confirmBtn.disabled = true;
                        cancelBtn.disabled = true;
                        try {
                          await pb.send('/api/cote/session/end', {
                            method: 'POST',
                            body: { session_id: s.id },
                          });
                          showAlert(sessMsgBox, 'success', 'Session ended.');
                          await loadSessionsAndTimeline();
                        } catch (err) {
                          showAlert(sessMsgBox, 'error', `End session failed: ${errorMessage(err)}`);
                          confirmBtn.disabled = false;
                          cancelBtn.disabled = false;
                        }
                      });
                      return [endBtn, confirmBox];
                    })()
                  : []),
              ]),
            ]),
          ];

          if (!isEnded) {
            const instrInput = el('input', {
              className: 'input input--sm',
              type: 'text',
              placeholder: 'Queue instruction for next turn…',
              'aria-label': 'Send instruction to session',
            });
            const sendBtn = el('button', {
              type: 'submit',
              className: 'btn btn--primary btn--sm',
              text: 'Send',
            });
            const instrForm = el(
              'form',
              {
                className: 'card__reply-form',
                onSubmit: async (ev) => {
                  ev.preventDefault();
                  const text = instrInput.value.trim();
                  if (!text) return;
                  sendBtn.disabled = true;
                  try {
                    const sigFields = await maybeSignControlPayload({
                      session_id: s.id,
                      kind: 'instruct',
                      body: text,
                    });
                    await pb.send('/api/cote/message', {
                      method: 'POST',
                      body: { session_id: s.id, kind: 'instruct', body: text, ...sigFields },
                    });
                    instrInput.value = '';
                    showAlert(
                      sessMsgBox,
                      'success',
                      sigFields.sig_version ? 'Signed instruction queued.' : 'Instruction queued.'
                    );
                    await loadSessionsAndTimeline();
                  } catch (err) {
                    showAlert(sessMsgBox, 'error', `Send failed: ${errorMessage(err)}`);
                  } finally {
                    sendBtn.disabled = false;
                  }
                },
              },
              [instrInput, sendBtn]
            );
            rowChildren.push(instrForm);

            const queueList = renderPendingQueue(document, pendingBySession.get(s.id) || [], {
              hubSigningEnabled: Boolean(hubSigningInfo && hubSigningInfo.enabled),
              onEditMessage: async (messageId, newBody, btn) => {
                try {
                  const match = (pendingBySession.get(s.id) || []).find((m) => m && m.id === messageId);
                  const sigFields = await maybeSignControlPayload({ session_id: s.id, ...editedMessage(match, newBody) });
                  await pb.send('/api/cote/message/update', {
                    method: 'POST',
                    body: { message_id: messageId, body: newBody, choice: '', ...sigFields },
                  });
                  showAlert(
                    sessMsgBox,
                    'success',
                    sigFields.sig_version ? 'Queued message updated & re-signed.' : 'Queued message updated.'
                  );
                  await loadSessionsAndTimeline();
                } catch (err) {
                  showAlert(sessMsgBox, 'error', `Edit failed: ${errorMessage(err)}`);
                  if (btn) btn.disabled = false;
                }
              },
              onCancelMessage: async (messageId, btn) => {
                try {
                  await pb.send('/api/cote/message/cancel', {
                    method: 'POST',
                    body: { message_id: messageId },
                  });
                  showAlert(sessMsgBox, 'success', 'Queued message cancelled.');
                  await loadSessionsAndTimeline();
                } catch (err) {
                  showAlert(sessMsgBox, 'error', `Cancel failed: ${errorMessage(err)}`);
                  if (btn) btn.disabled = false;
                }
              },
            });
            if (queueList) {
              rowChildren.push(queueList);
            }
          }

          return el('div', { className: 'node-group' }, rowChildren);
        });

        sessionsHost.replaceChildren(
          el('section', { className: 'panel panel--wide' }, [
            el('h2', { className: 'page-title', text: 'Active & Recent Sessions' }),
            sessMsgBox,
            el('div', { className: 'list', style: { marginTop: '12px' } }, sessItems),
          ])
        );
      }

      // 2. Update & Event History Timeline
      const sessionsById = {};
      for (const s of sessList || []) {
        if (s && s.id) sessionsById[s.id] = s;
      }
      sessionCount = sessList.length;
      lastTimelineItems = mergeTimeline(
        (evPage && evPage.items) || [],
        (msgPage && msgPage.items) || [],
        sessionsById
      );
      renderTimelineSection();
      drawProjectTabs();
    } catch (err) {
      showAlert(msgBox, 'error', `Failed to load project history: ${errorMessage(err)}`);
    }
  }

  let collabFlash = ''; // survives the re-render that follows a collaboration save
  async function loadProject() {
    try {
      const proj = await pb.collection('projects').getOne(projectId, { expand: 'workspace' });
      const ws = (proj.expand && proj.expand.workspace) || null;
      const wsName = (ws && ws.name) || '';
      renderOverview(proj, ws);

      const titleInput = el('input', {
        className: 'input',
        type: 'text',
        maxlength: '200',
        required: true,
        value: proj.title || '',
      });
      const goalInput = el('textarea', {
        className: 'textarea',
        rows: '3',
        maxlength: '1000',
        value: proj.goal || '',
      });
      const statusInput = el('textarea', {
        className: 'textarea',
        rows: '5',
        maxlength: '1000',
        value: proj.status || '',
      });
      const envSelect = el('select', { className: 'select' }, [
        el('option', { value: 'dev', text: 'dev' }),
        el('option', { value: 'prod', text: 'prod' }),
      ]);
      envSelect.value = proj.env === 'prod' ? 'prod' : 'dev';

      const intervalInput = el('input', {
        className: 'input',
        type: 'number',
        min: '1',
        max: '60',
        placeholder: 'Default (workspace or 5)',
        value: proj.status_interval_min ? String(proj.status_interval_min) : '',
      });

      const tagsInput = el('input', {
        className: 'input',
        type: 'text',
        placeholder: 'e.g. backend, urgent, ml',
        value: sanitizeTags(proj.tags).join(', '),
      });

      let linkRows = sanitizeLinks(proj.links).map((l) => ({ label: l.label, url: l.url }));
      const linksListHost = el('div', { className: 'form', style: { gap: '8px' } });

      function drawLinkEditor() {
        const rows = linkRows.map((item, idx) => {
          const lblInput = el('input', {
            className: 'input input--sm',
            type: 'text',
            placeholder: 'Label (e.g. GitHub, Staging)',
            value: item.label,
            'aria-label': 'Link label',
          });
          lblInput.addEventListener('input', () => {
            linkRows[idx].label = lblInput.value;
          });
          const urlInput = el('input', {
            className: 'input input--sm',
            type: 'url',
            placeholder: 'https://…',
            value: item.url,
            'aria-label': 'Link URL',
          });
          urlInput.addEventListener('input', () => {
            linkRows[idx].url = urlInput.value;
          });
          const removeBtn = el('button', {
            type: 'button',
            className: 'btn btn--sm btn--danger',
            text: 'Remove',
            onClick: () => {
              linkRows.splice(idx, 1);
              drawLinkEditor();
            },
          });
          return el('div', { className: 'link-editor-row' }, [lblInput, urlInput, removeBtn]);
        });
        linksListHost.replaceChildren(...rows);
      }
      drawLinkEditor();

      const addLinkBtn = el('button', {
        type: 'button',
        className: 'btn btn--sm',
        text: '+ Add link',
        onClick: () => {
          if (linkRows.length >= 12) return;
          linkRows.push({ label: '', url: '' });
          drawLinkEditor();
        },
      });

      const saveBtn = el('button', {
        type: 'submit',
        className: 'btn btn--primary',
        text: 'Save changes',
      });

      const archiveBtn = el('button', {
        type: 'button',
        className: 'btn',
        text: proj.archived ? 'Unarchive project' : 'Archive project',
        onClick: async () => {
          archiveBtn.disabled = true;
          try {
            const nextArchived = !proj.archived;
            await pb.send('/api/cote/project/archive', {
              method: 'POST',
              body: { project_id: proj.id, archived: nextArchived },
            });
            if (nextArchived) {
              window.location.hash = '#/';
            } else {
              loadProject();
            }
          } catch (err) {
            showAlert(msgBox, 'error', `Archive update failed: ${errorMessage(err)}`);
            archiveBtn.disabled = false;
          }
        },
      });

      const deleteConfirmBox = el('div', { className: 'danger-confirm', hidden: true });
      const keepHistory = keepHistoryField(document);
      const deleteBtn = el('button', {
        type: 'button',
        className: 'btn btn--danger',
        text: 'Delete permanently',
        onClick: () => {
          deleteConfirmBox.hidden = false;
          deleteBtn.hidden = true;
        },
      });
      const confirmDeleteBtn = el('button', {
        type: 'button',
        className: 'btn btn--danger',
        text: 'Confirm delete',
        onClick: async () => {
          confirmDeleteBtn.disabled = true;
          try {
            await pb.send('/api/cote/project/delete', {
              method: 'POST',
              body: { project_id: proj.id, keep_history: keepHistory.checked() },
            });
            window.location.hash = '#/';
          } catch (err) {
            showAlert(msgBox, 'error', `Delete failed: ${errorMessage(err)}`);
            confirmDeleteBtn.disabled = false;
          }
        },
      });
      const cancelDeleteBtn = el('button', {
        type: 'button',
        className: 'btn',
        text: 'Cancel',
        onClick: () => {
          deleteConfirmBox.hidden = true;
          deleteBtn.hidden = false;
        },
      });
      deleteConfirmBox.replaceChildren(
        el('span', {
          className: 'danger-confirm__text',
          text: 'Permanently delete this project and all its sessions, events, and messages?',
        }),
        keepHistory.node,
        confirmDeleteBtn,
        cancelDeleteBtn
      );

      const unregisterHint = el('p', { className: 'field__hint' }, [
        el('span', {
          text: 'Archive ends active sessions, ignores future hook events, and keeps history (re-open anytime from "Show archived" on the board). To also silence local hooks on your machine, run ',
        }),
        el('code', { text: 'cote remove' }),
        el('span', {
          text: ' in the repo. Delete permanently removes the project with all its sessions, events and messages; only the history entry on the Portfolio page can stay.',
        }),
      ]);

      const form = el(
        'form',
        {
          className: 'form',
          onSubmit: async (ev) => {
            ev.preventDefault();
            saveBtn.disabled = true;
            showAlert(msgBox, 'info', 'Saving…');
            const rawInterval = intervalInput.value.trim();
            const cleanedLinks = [];
            for (const row of linkRows) {
              const u = String(row.url || '').trim();
              const l = String(row.label || '').trim();
              if (!u && !l) continue;
              if (!isSafeHttpUrl(u)) {
                showAlert(
                  msgBox,
                  'error',
                  `Invalid link URL "${u}". Only http:// and https:// URLs are allowed.`
                );
                saveBtn.disabled = false;
                return;
              }
              cleanedLinks.push({ label: l || new URL(u).hostname, url: u });
            }
            const payload = {
              title: titleInput.value.trim(),
              goal: goalInput.value,
              status: statusInput.value,
              env: envSelect.value,
              status_interval_min: rawInterval === '' ? null : Number(rawInterval),
              tags: sanitizeTags(tagsInput.value),
              links: cleanedLinks,
            };
            try {
              const updated = await pb.collection('projects').update(proj.id, payload);
              renderOverview({ ...proj, ...updated }, ws);
              showAlert(msgBox, 'success', 'Project updated.');
            } catch (err) {
              showAlert(msgBox, 'error', `Save failed: ${errorMessage(err)}`);
            } finally {
              saveBtn.disabled = false;
            }
          },
        },
        [
          el('div', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Workspace & key' }),
            el('div', {
              className: 'field__hint',
              text: [wsName, proj.key].filter(Boolean).join(' · '),
            }),
          ]),
          el('label', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Title' }),
            titleInput,
          ]),
          el('label', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Goal' }),
            goalInput,
          ]),
          el('label', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Status' }),
            statusInput,
          ]),
          el('label', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Environment' }),
            envSelect,
          ]),
          el('label', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Status interval (minutes, 1–60)' }),
            intervalInput,
          ]),
          el('label', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Tags (comma-separated)' }),
            tagsInput,
          ]),
          el('div', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Project links (http:// or https://)' }),
            linksListHost,
            el('div', { className: 'actions' }, [addLinkBtn]),
          ]),
          el('div', { className: 'actions' }, [
            saveBtn,
            archiveBtn,
            deleteBtn,
            el('a', { className: 'btn', href: '#/', text: 'Back to board' }),
          ]),
          deleteConfirmBox,
          unregisterHint,
        ]
      );

      const collabMsg = el('div');
      if (collabFlash) {
        showAlert(collabMsg, 'success', collabFlash);
        collabFlash = '';
      }
      const currentSens = proj.sensitivity === 'standard' ? 'standard' : 'isolated';
      const sensSelect = el('select', { className: 'input' }, [
        el('option', {
          value: 'isolated',
          text: 'Isolated — hidden from #general & peer discovery (default)',
          selected: currentSens === 'isolated',
        }),
        el('option', {
          value: 'standard',
          text: 'Standard — eligible for workspace #general & peers',
          selected: currentSens === 'standard',
        }),
      ]);
      const redactCheckbox = el('input', { type: 'checkbox' });
      const redactRow = el(
        'label',
        { className: 'field field--inline', hidden: currentSens === 'standard' || true },
        [redactCheckbox, el('span', { text: 'Also redact past chat messages from this project' })]
      );
      sensSelect.addEventListener('change', () => {
        redactRow.hidden = !(currentSens === 'standard' && sensSelect.value === 'isolated');
      });
      const saveSensBtn = el('button', {
        type: 'button',
        className: 'btn btn--sm btn--primary',
        text: 'Save collaboration',
        onClick: async () => {
          saveSensBtn.disabled = true;
          try {
            const res = await pb.send('/api/cote/project/sensitivity', {
              method: 'POST',
              body: {
                project_id: proj.id,
                sensitivity: sensSelect.value,
                redact_history: !redactRow.hidden && redactCheckbox.checked,
              },
            });
            collabFlash =
              `Collaboration saved: ${res.sensitivity === 'standard' ? 'Standard' : 'Isolated'}.` +
              (res.redacted_messages ? ` Redacted ${res.redacted_messages} past message(s).` : '');
            await loadProject();
          } catch (err) {
            showAlert(collabMsg, 'error', `Failed to update collaboration: ${errorMessage(err)}`);
            saveSensBtn.disabled = false;
          }
        },
      });

      const collabCard = el('div', { className: 'card', style: 'margin-top: 16px;' }, [
        el('h3', { className: 'card__title', text: 'Collaboration (Beta)' }),
        el('p', {
          className: 'page-subtitle',
          text: 'Projects start isolated by default. Switch to Standard to allow this project to join workspace #general and peer discovery.',
        }),
        collabMsg,
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Project visibility to peers' }),
          sensSelect,
        ]),
        redactRow,
        el('div', { className: 'actions' }, [saveSensBtn]),
      ]);

      host.replaceChildren(form, collabCard);
    } catch (err) {
      showAlert(msgBox, 'error', `Failed to load project: ${errorMessage(err)}`);
    }
  }

  const settingsPanel = el('section', { className: 'panel panel--wide' }, [
    el('h2', { className: 'page-title', text: 'Project settings' }),
    msgBox,
    host,
  ]);
  appEl.replaceChildren(
    overviewHost,
    projectTabsEl,
    overviewDetailHost,
    sessionsHost,
    timelineHost,
    settingsPanel
  );
  applyActiveProjectTab();
  refreshSigningState().then(() => {
    loadProject();
    loadSessionsAndTimeline();
  });
}

function renderNodes() {
  const msgBox = el('div');
  const listEl = el('div', { className: 'list' });

  async function loadNodes() {
    try {
      const [nodes, workspaces] = await Promise.all([
        pb.collection('nodes').getFullList({
          expand: 'workspace',
          sort: '-last_seen',
        }),
        pb.collection('workspaces').getFullList({ sort: 'name' }),
      ]);
      if (nodes.length === 0) {
        listEl.replaceChildren(
          el('p', { className: 'field__hint', text: 'No nodes enrolled yet.' })
        );
        return;
      }

      const wsById = {};
      for (const ws of workspaces) {
        wsById[ws.id] = ws;
      }

      const groups = groupNodes(nodes, wsById);
      const items = groups.map((group) =>
        renderNodeGroup(document, group, {
          onRenameNode: async (n, newLabel, btn) => {
            try {
              await pb.send('/api/cote/node/update', {
                method: 'POST',
                body: { node_id: n.id, label: newLabel },
              });
              showAlert(msgBox, 'success', newLabel ? `Renamed node to "${newLabel}".` : 'Cleared node label.');
              loadNodes();
            } catch (err) {
              showAlert(msgBox, 'error', `Rename failed: ${errorMessage(err)}`);
              btn.disabled = false;
            }
          },
          onRevokeNode: async (n, g, btn) => {
            btn.disabled = true;
            try {
              await pb.send('/api/cote/node/revoke', {
                method: 'POST',
                body: { node_id: n.id },
              });
              showAlert(msgBox, 'success', `Revoked ${g.machine} (${n.workspaceName}).`);
              loadNodes();
            } catch (err) {
              showAlert(msgBox, 'error', `Revoke failed: ${errorMessage(err)}`);
              btn.disabled = false;
            }
          },
          onRevokeAll: async (g, btn) => {
            btn.disabled = true;
            const activeNodes = g.nodes.filter((n) => !n.revoked);
            try {
              for (const n of activeNodes) {
                await pb.send('/api/cote/node/revoke', {
                  method: 'POST',
                  body: { node_id: n.id },
                });
              }
              showAlert(
                msgBox,
                'success',
                `Revoked all ${activeNodes.length} active node(s) for ${g.machine} (${g.harness}).`
              );
              loadNodes();
            } catch (err) {
              showAlert(msgBox, 'error', `Revoke all failed: ${errorMessage(err)}`);
              btn.disabled = false;
            }
          },
        })
      );

      listEl.replaceChildren(...items);
    } catch (err) {
      showAlert(msgBox, 'error', `Failed to load nodes: ${errorMessage(err)}`);
    }
  }

  const pruneBtn = el('button', {
    type: 'button',
    className: 'btn',
    text: 'Prune revoked',
    onClick: async () => {
      pruneBtn.disabled = true;
      try {
        const res = await pb.send('/api/cote/nodes/prune-revoked', { method: 'POST', body: {} });
        const count = res && res.pruned !== undefined ? res.pruned : 0;
        showAlert(msgBox, 'success', `Pruned ${count} revoked node(s).`);
        loadNodes();
      } catch (err) {
        showAlert(msgBox, 'error', `Prune failed: ${errorMessage(err)}`);
      } finally {
        pruneBtn.disabled = false;
      }
    },
  });

  const panel = el('section', { className: 'panel panel--wide' }, [
    el('div', { className: 'page-header' }, [
      el('h1', { className: 'page-title', text: 'Enrolled nodes' }),
      el('div', { className: 'actions' }, [
        pruneBtn,
        el('a', { className: 'btn btn--primary', href: '#/enroll', text: 'Enroll node' }),
      ]),
    ]),
    msgBox,
    listEl,
  ]);
  appEl.replaceChildren(renderSectionSubnav('fleet', '/nodes'), panel);
  loadNodes();
}

function renderWorkspaces() {
  const msgBox = el('div');
  const listEl = el('div', { className: 'list' });

  const newName = el('input', {
    className: 'input input--name',
    type: 'text',
    required: true,
    placeholder: 'Workspace name (e.g. Acme)',
  });
  const newColor = el('input', {
    className: 'input input--color',
    type: 'color',
    value: '#2563eb',
    'aria-label': 'Workspace color',
  });
  const newInterval = el('input', {
    className: 'input input--interval',
    type: 'number',
    min: '1',
    max: '60',
    value: '5',
    'aria-label': 'Status interval in minutes',
  });
  const createBtn = el('button', {
    type: 'submit',
    className: 'btn btn--primary',
    text: 'Create',
  });

  const createForm = el(
    'form',
    {
      className: 'inline-form',
      onSubmit: async (ev) => {
        ev.preventDefault();
        createBtn.disabled = true;
        try {
          await pb.collection('workspaces').create({
            name: newName.value.trim(),
            color: newColor.value,
            status_interval_min: Number(newInterval.value || 5),
          });
          newName.value = '';
          showAlert(msgBox, 'success', 'Workspace created.');
          loadWorkspaces();
        } catch (err) {
          showAlert(msgBox, 'error', `Create failed: ${errorMessage(err)}`);
        } finally {
          createBtn.disabled = false;
        }
      },
    },
    [newName, newColor, newInterval, createBtn]
  );

  async function loadWorkspaces() {
    try {
      const list = await pb.collection('workspaces').getFullList({ sort: 'name' });
      if (list.length === 0) {
        listEl.replaceChildren(
          el('p', { className: 'field__hint', text: 'No workspaces yet.' })
        );
        return;
      }

      const items = list.map((ws) => {
        const nameInput = el('input', {
          className: 'input input--name',
          type: 'text',
          required: true,
          value: ws.name,
          'aria-label': 'Workspace name',
        });
        const colorInput = el('input', {
          className: 'input input--color',
          type: 'color',
          value: ws.color && /^#[0-9a-fA-F]{6}$/.test(ws.color) ? ws.color : '#2563eb',
          'aria-label': 'Workspace color',
        });
        const intervalInput = el('input', {
          className: 'input input--interval',
          type: 'number',
          min: '1',
          max: '60',
          value: String(ws.status_interval_min || 5),
          'aria-label': 'Status interval in minutes',
        });
        const saveBtn = el('button', {
          type: 'submit',
          className: 'btn',
          text: 'Save',
        });

        const deleteConfirmBox = el('div', {
          className: 'danger-confirm',
          hidden: true,
          style: { width: '100%' },
        });
        const deleteToggleBtn = el('button', {
          type: 'button',
          className: 'btn btn--danger',
          text: 'Delete',
          onClick: () => {
            deleteConfirmBox.hidden = !deleteConfirmBox.hidden;
          },
        });

        const keepHistory = keepHistoryField(document);
        const confirmNameInput = el('input', {
          className: 'input input--sm',
          type: 'text',
          placeholder: `Type "${ws.name}" to confirm`,
          'aria-label': `Confirm workspace name ${ws.name}`,
          style: { flex: '1 1 180px' },
        });
        const forceCheckbox = el('input', { type: 'checkbox' });
        const forceWrap = el(
          'label',
          { className: 'actions', style: { fontSize: '13px', gap: '6px' }, hidden: true },
          [forceCheckbox, el('span', { text: 'Force delete with active projects' })]
        );
        const confirmDeleteBtn = el('button', {
          type: 'button',
          className: 'btn btn--sm btn--danger',
          text: 'Confirm delete',
          onClick: async () => {
            const typed = confirmNameInput.value.trim();
            if (typed !== ws.name) {
              showAlert(msgBox, 'error', `Type "${ws.name}" exactly to confirm deletion.`);
              return;
            }
            confirmDeleteBtn.disabled = true;
            try {
              await pb.send('/api/cote/workspace/delete', {
                method: 'POST',
                body: {
                  workspace_id: ws.id,
                  confirm_name: typed,
                  force: Boolean(forceCheckbox.checked),
                  keep_history: keepHistory.checked(),
                },
              });
              showAlert(msgBox, 'success', `Deleted workspace "${ws.name}".`);
              loadWorkspaces();
            } catch (err) {
              const msg = errorMessage(err);
              if (
                (err && err.status === 409) ||
                msg.includes('workspace_has_active_projects')
              ) {
                forceWrap.hidden = false;
                showAlert(
                  msgBox,
                  'error',
                  `Workspace "${ws.name}" still has active projects. Check "Force delete with active projects" to confirm.`
                );
              } else {
                showAlert(msgBox, 'error', `Delete failed: ${msg}`);
              }
              confirmDeleteBtn.disabled = false;
            }
          },
        });
        const cancelDeleteBtn = el('button', {
          type: 'button',
          className: 'btn btn--sm',
          text: 'Cancel',
          onClick: () => {
            deleteConfirmBox.hidden = true;
            confirmNameInput.value = '';
            forceCheckbox.checked = false;
            forceWrap.hidden = true;
          },
        });

        deleteConfirmBox.replaceChildren(
          el('span', {
            className: 'danger-confirm__text',
            text: `Delete workspace "${ws.name}"?`,
          }),
          confirmNameInput,
          forceWrap,
          keepHistory.node,
          confirmDeleteBtn,
          cancelDeleteBtn
        );

        const form = el(
          'form',
          {
            className: 'inline-form',
            onSubmit: async (ev) => {
              ev.preventDefault();
              saveBtn.disabled = true;
              try {
                await pb.collection('workspaces').update(ws.id, {
                  name: nameInput.value.trim(),
                  color: colorInput.value,
                  status_interval_min: Number(intervalInput.value || 5),
                });
                showAlert(msgBox, 'success', `Updated "${nameInput.value.trim()}".`);
              } catch (err) {
                showAlert(msgBox, 'error', `Update failed: ${errorMessage(err)}`);
              } finally {
                saveBtn.disabled = false;
              }
            },
          },
          [nameInput, colorInput, intervalInput, saveBtn, deleteToggleBtn]
        );

        return el('div', { className: 'list-item' }, [form, deleteConfirmBox]);
      });

      listEl.replaceChildren(...items);
    } catch (err) {
      showAlert(msgBox, 'error', `Failed to load workspaces: ${errorMessage(err)}`);
    }
  }

  const panel = el('section', { className: 'panel panel--wide' }, [
    el('h1', { className: 'page-title', text: 'Workspaces' }),
    el('p', {
      className: 'page-subtitle',
      text: 'Create or rename workspaces and set their default status reminder interval (1–60 min; default 5 min).',
    }),
    msgBox,
    el('div', { className: 'list-item', style: { marginBottom: '16px' } }, [createForm]),
    listEl,
  ]);
  appEl.replaceChildren(renderSectionSubnav('fleet', '/workspaces'), panel);
  loadWorkspaces();
}

function renderAccount(initialTab = '') {
  const pageMsg = el('div');
  const summaryHost = el('div');
  const qrLoginHost = el('div');
  const signingHost = el('div');
  const prefsHost = el('div');
  const webhooksHost = el('div');
  const passwordHost = el('div');
  const totpHost = el('div');
  const recoveryHost = el('div');
  const opsHost = el('div');
  const pwaHost = el('div');

  let accountData = null;
  let disposed = false;
  let qrCountdownTimer = null;
  let qrPollTimer = null;

  function stopQrTimers() {
    if (qrCountdownTimer) {
      clearInterval(qrCountdownTimer);
      qrCountdownTimer = null;
    }
    if (qrPollTimer) {
      clearInterval(qrPollTimer);
      qrPollTimer = null;
    }
  }

  async function authedPost(url, body) {
    const res = await fetch(url, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${pb.authStore.token}`,
      },
      body: JSON.stringify(body),
    });
    const data = await res.json().catch(() => ({}));
    return { res, data };
  }

  function drawQrLoginCard() {
    const msgBox = el('div');
    const activeHost = el('div');

    const generateBtn = el('button', {
      type: 'button',
      className: 'btn btn--primary',
      text: 'Generate 90-second login QR',
      onClick: async () => {
        generateBtn.disabled = true;
        stopQrTimers();
        showAlert(msgBox, 'info', 'Generating one-time login QR…');
        try {
          const { res, data } = await authedPost('/api/cote/auth/qr/create', {});
          if (!res.ok) {
            showAlert(msgBox, 'error', `Could not generate QR: ${data.error || res.status}`);
            generateBtn.disabled = false;
            return;
          }
          if (disposed) return;
          showAlert(msgBox, '', '');
          renderActiveQr(data);
        } catch (err) {
          showAlert(msgBox, 'error', errorMessage(err, 'Could not generate QR'));
        } finally {
          generateBtn.disabled = false;
        }
      },
    });

    function clearActiveQr() {
      stopQrTimers();
      activeHost.replaceChildren();
    }

    function renderActiveQr(qrData) {
      stopQrTimers();
      const qrId = String(qrData.id || '');
      const codeText = String(qrData.code || '');
      const expiresMs = qrData.expires_at
        ? Date.parse(qrData.expires_at)
        : Date.now() + Number(qrData.ttl_sec || 90) * 1000;

      const countdownBadge = el('span', { className: 'badge badge--warn qr-countdown' });
      function updateCountdown() {
        const secs = Math.max(0, Math.ceil((expiresMs - Date.now()) / 1000));
        countdownBadge.textContent = secs > 0 ? `Expires in ${secs}s` : 'Expired';
        if (secs <= 0) {
          clearActiveQr();
          showAlert(msgBox, 'info', 'QR login code expired. Generate a new one to try again.');
        }
      }
      updateCountdown();
      qrCountdownTimer = setInterval(updateCountdown, 1000);

      const revokeBtn = el('button', {
        type: 'button',
        className: 'btn btn--danger btn--sm',
        text: 'Revoke QR',
        onClick: async () => {
          revokeBtn.disabled = true;
          try {
            await authedPost('/api/cote/auth/qr/revoke', { id: qrId });
            clearActiveQr();
            showAlert(msgBox, 'info', 'QR login code revoked.');
          } catch (err) {
            showAlert(msgBox, 'error', `Revoke failed: ${errorMessage(err)}`);
            revokeBtn.disabled = false;
          }
        },
      });

      const qrChildren = [countdownBadge];
      if (qrData.qr_svg_data_url) {
        qrChildren.push(
          el('img', {
            className: 'qr-img',
            src: qrData.qr_svg_data_url,
            alt: 'Mobile login QR code',
            width: '220',
            height: '220',
          })
        );
      }
      qrChildren.push(revokeBtn);

      activeHost.replaceChildren(
        el('div', { className: 'form', style: { marginTop: '14px' } }, [
          el('div', { className: 'qr-box' }, qrChildren),
          codeText
            ? el('div', { className: 'field' }, [
                el('span', {
                  className: 'field__label',
                  text: '8-character code (for installed iPhone/iPad Home Screen PWA)',
                }),
                createCommandBlock(codeText),
                el('span', {
                  className: 'field__hint',
                  text: 'Tip: Scanning with the iOS Camera opens Safari. If you already installed AgentCote to your iPhone/iPad Home Screen, open the installed app, tap "Sign in from PC (QR / code)", and enter this 8-character code instead.',
                }),
              ])
            : null,
        ])
      );

      if (qrId) {
        qrPollTimer = setInterval(async () => {
          if (disposed) {
            stopQrTimers();
            return;
          }
          try {
            const res = await fetch(
              `/api/cote/auth/qr/status?id=${encodeURIComponent(qrId)}`,
              {
                method: 'GET',
                headers: { Authorization: `Bearer ${pb.authStore.token}` },
              }
            );
            if (!res.ok) return;
            const st = await res.json().catch(() => ({}));
            if (st.status === 'used') {
              clearActiveQr();
              showAlert(msgBox, 'success', 'Mobile device signed in.');
            } else if (st.status === 'expired') {
              clearActiveQr();
              showAlert(msgBox, 'info', 'QR login code expired.');
            } else if (st.status === 'revoked') {
              clearActiveQr();
              showAlert(msgBox, 'info', 'QR login code revoked.');
            }
          } catch (_) {
            // transient poll error; keep trying until expiry
          }
        }, 2000);
      }
    }

    qrLoginHost.replaceChildren(
      el('section', { className: 'panel panel--wide' }, [
        el('h2', { className: 'page-title', text: 'Sign in on mobile (QR code)' }),
        el('p', {
          className: 'page-subtitle',
          text: 'Generate a single-use 90-second QR code or 8-character code to sign in on your phone or tablet without typing your password or MFA.',
        }),
        msgBox,
        el('div', { className: 'actions' }, [generateBtn]),
        activeHost,
      ])
    );
  }

  function drawPreferencesCard() {
    const msgBox = el('div');
    const curTheme = getSavedTheme();
    const themeBtns = [
      { id: 'system', label: 'System' },
      { id: 'light', label: 'Light' },
      { id: 'dark', label: 'Dark' },
    ].map((t) =>
      el('button', {
        type: 'button',
        className: `tab ${curTheme === t.id ? 'tab--active' : ''}`,
        'aria-pressed': curTheme === t.id ? 'true' : 'false',
        text: t.label,
        onClick: () => {
          applyTheme(t.id);
          drawPreferencesCard();
        },
      })
    );

    const notifyEnabled = isNotifyEnabled();
    const notifyBtn = el('button', {
      type: 'button',
      className: `btn ${notifyEnabled ? 'btn--primary' : ''}`,
      text: notifyEnabled ? 'Browser notifications: On' : 'Enable browser notifications',
      onClick: async () => {
        if (typeof Notification === 'undefined') {
          showAlert(msgBox, 'error', 'Browser notifications are not supported on this device.');
          return;
        }
        if (isNotifyEnabled()) {
          localStorage.setItem(NOTIFY_KEY, '0');
          drawPreferencesCard();
          return;
        }
        let perm = Notification.permission;
        if (perm === 'default') {
          perm = await Notification.requestPermission().catch(() => 'denied');
        }
        if (perm === 'granted') {
          localStorage.setItem(NOTIFY_KEY, '1');
          showAlert(msgBox, 'success', 'Browser notifications enabled for "Needs you" sessions.');
          drawPreferencesCard();
        } else {
          showAlert(msgBox, 'error', 'Notification permission was denied in browser settings.');
        }
      },
    });

    const promptsInput = el('textarea', {
      className: 'textarea',
      rows: '3',
      value: getQuickPrompts().join('\n'),
      placeholder: DEFAULT_QUICK_PROMPTS.join('\n'),
      'aria-label': 'Quick-steer prompts (one per line)',
    });
    const savePromptsBtn = el('button', {
      type: 'button',
      className: 'btn btn--sm btn--primary',
      text: 'Save quick-steer chips',
      onClick: () => {
        const list = promptsInput.value
          .split(/\r?\n/)
          .map((s) => s.trim())
          .filter(Boolean);
        const saved = saveQuickPrompts(list);
        promptsInput.value = saved.join('\n');
        showAlert(msgBox, 'success', 'Quick-steer chips saved.');
      },
    });
    const resetPromptsBtn = el('button', {
      type: 'button',
      className: 'btn btn--sm',
      text: 'Reset defaults',
      onClick: () => {
        localStorage.removeItem(QUICK_PROMPTS_KEY);
        promptsInput.value = DEFAULT_QUICK_PROMPTS.join('\n');
        showAlert(msgBox, 'info', 'Quick-steer chips reset to defaults.');
      },
    });

    prefsHost.replaceChildren(
      el('section', { className: 'panel panel--wide' }, [
        el('h2', { className: 'page-title', text: 'Appearance, Notifications & Quick-Steer' }),
        msgBox,
        el('div', { className: 'form' }, [
          el('div', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Color theme' }),
            el('div', { className: 'actions' }, themeBtns),
          ]),
          el('div', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Browser notifications' }),
            el('span', {
              className: 'field__hint',
              text: 'Receive a desktop/browser alert when a session newly enters "Needs you".',
            }),
            el('div', { className: 'actions' }, [notifyBtn]),
          ]),
          el('label', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Quick-steer chips (one per line)' }),
            promptsInput,
            el('div', { className: 'actions' }, [savePromptsBtn, resetPromptsBtn]),
          ]),
        ]),
      ])
    );
  }

  function drawWebhooksCard() {
    const msgBox = el('div');
    const listHost = el('div', { className: 'list' });
    let workspacesList = [];

    const nameInput = el('input', {
      className: 'input',
      type: 'text',
      required: true,
      placeholder: 'e.g. Personal ntfy or Team Slack',
    });
    const kindSelect = el('select', { className: 'select' }, [
      el('option', { value: 'generic', text: 'Generic JSON webhook' }),
      el('option', { value: 'slack', text: 'Slack incoming webhook' }),
      el('option', { value: 'discord', text: 'Discord webhook' }),
      el('option', { value: 'ntfy', text: 'ntfy.sh topic URL' }),
    ]);
    const wsSelect = el('select', { className: 'select' }, [
      el('option', { value: '', text: 'All workspaces' }),
    ]);
    const urlInput = el('input', {
      className: 'input',
      type: 'url',
      required: true,
      placeholder: 'https://hooks.slack.com/services/…',
    });
    const evNeedsYou = el('input', { type: 'checkbox', checked: true });
    const evStale = el('input', { type: 'checkbox', checked: false });
    const evError = el('input', { type: 'checkbox', checked: true });
    const addBtn = el('button', {
      type: 'submit',
      className: 'btn btn--primary',
      text: 'Add webhook',
    });

    async function loadWebhooks() {
      try {
        const [hooks, wsList] = await Promise.all([
          pb.collection('alert_webhooks').getFullList({ sort: 'name' }),
          pb.collection('workspaces').getFullList({ sort: 'name' }).catch(() => []),
        ]);
        if (disposed) return;
        workspacesList = wsList;
        const prevWs = wsSelect.value;
        wsSelect.replaceChildren(
          el('option', { value: '', text: 'All workspaces' }),
          ...wsList.map((w) => el('option', { value: w.id, text: w.name }))
        );
        if (prevWs && wsList.some((w) => w.id === prevWs)) {
          wsSelect.value = prevWs;
        }

        const wsNameById = new Map(wsList.map((w) => [w.id, w.name]));
        if (hooks.length === 0) {
          listHost.replaceChildren(
            el('p', { className: 'field__hint', text: 'No alert webhooks configured yet.' })
          );
          return;
        }

        const rows = hooks.map((wh) => {
          const toggleBtn = el('button', {
            type: 'button',
            className: 'btn btn--sm',
            text: wh.enabled ? 'Disable' : 'Enable',
            onClick: async () => {
              toggleBtn.disabled = true;
              try {
                await pb.collection('alert_webhooks').update(wh.id, { enabled: !wh.enabled });
                loadWebhooks();
              } catch (err) {
                showAlert(msgBox, 'error', `Toggle failed: ${errorMessage(err)}`);
                toggleBtn.disabled = false;
              }
            },
          });
          const testBtn = el('button', {
            type: 'button',
            className: 'btn btn--sm',
            text: 'Test',
            onClick: async () => {
              testBtn.disabled = true;
              showAlert(msgBox, 'info', `Testing webhook "${wh.name}"…`);
              try {
                const { res, data } = await authedPost('/api/cote/webhooks/test', {
                  webhook_id: wh.id,
                });
                if (!res.ok || !data.ok) {
                  showAlert(
                    msgBox,
                    'error',
                    `Webhook test failed (${data.status_code || res.status}): ${data.detail || data.error || 'error'}`
                  );
                } else {
                  showAlert(
                    msgBox,
                    'success',
                    `Webhook test delivered (HTTP ${data.status_code || 200}).`
                  );
                }
                loadWebhooks();
              } catch (err) {
                showAlert(msgBox, 'error', `Webhook test failed: ${errorMessage(err)}`);
              } finally {
                testBtn.disabled = false;
              }
            },
          });
          const delBtn = el('button', {
            type: 'button',
            className: 'btn btn--sm btn--danger',
            text: 'Delete',
            onClick: async () => {
              delBtn.disabled = true;
              try {
                await pb.collection('alert_webhooks').delete(wh.id);
                showAlert(msgBox, 'success', `Deleted webhook "${wh.name}".`);
                loadWebhooks();
              } catch (err) {
                showAlert(msgBox, 'error', `Delete failed: ${errorMessage(err)}`);
                delBtn.disabled = false;
              }
            },
          });

          const evList = Array.isArray(wh.events) ? wh.events.join(', ') : '';
          const scopeLabel = wh.workspace
            ? wsNameById.get(wh.workspace) || wh.workspace
            : 'All workspaces';
          const statusParts = [
            wh.kind || 'generic',
            scopeLabel,
            evList ? `events: ${evList}` : '',
            wh.last_status ? `last: ${wh.last_status}` : '',
            wh.last_sent_at ? `sent ${ageLabel(wh.last_sent_at)} ago` : '',
          ].filter(Boolean);

          return el('div', { className: 'webhook-item' }, [
            el('div', { className: 'webhook-item__header' }, [
              el('div', { className: 'card__badges' }, [
                el('span', { className: 'list-item__title', text: wh.name || 'Webhook' }),
                el('span', {
                  className: `badge ${wh.enabled ? 'badge--active' : 'badge--revoked'}`,
                  text: wh.enabled ? 'Enabled' : 'Disabled',
                }),
              ]),
              el('div', { className: 'actions' }, [testBtn, toggleBtn, delBtn]),
            ]),
            el('div', { className: 'list-item__meta', text: statusParts.join(' · ') }),
          ]);
        });
        listHost.replaceChildren(...rows);
      } catch (err) {
        if (!disposed) {
          listHost.replaceChildren(
            el('p', {
              className: 'field__hint',
              text: `Alert webhooks unavailable: ${errorMessage(err)}`,
            })
          );
        }
      }
    }

    const addForm = el(
      'form',
      {
        className: 'form',
        style: { marginTop: '14px' },
        onSubmit: async (ev) => {
          ev.preventDefault();
          const url = urlInput.value.trim();
          if (!isSafeHttpUrl(url)) {
            showAlert(msgBox, 'error', 'Webhook URL must start with http:// or https://.');
            return;
          }
          const events = [];
          if (evNeedsYou.checked) events.push('needs_you');
          if (evStale.checked) events.push('stale');
          if (evError.checked) events.push('error');
          if (events.length === 0) {
            showAlert(msgBox, 'error', 'Select at least one trigger event.');
            return;
          }
          addBtn.disabled = true;
          try {
            await pb.collection('alert_webhooks').create({
              name: nameInput.value.trim(),
              kind: kindSelect.value,
              workspace: wsSelect.value || '',
              url,
              events,
              enabled: true,
            });
            nameInput.value = '';
            urlInput.value = '';
            showAlert(msgBox, 'success', 'Alert webhook added.');
            loadWebhooks();
          } catch (err) {
            showAlert(msgBox, 'error', `Add webhook failed: ${errorMessage(err)}`);
          } finally {
            addBtn.disabled = false;
          }
        },
      },
      [
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Webhook name' }),
          nameInput,
        ]),
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Target type' }),
          kindSelect,
        ]),
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Workspace scope' }),
          wsSelect,
        ]),
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Webhook URL' }),
          urlInput,
        ]),
        el('div', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Trigger events' }),
          el('div', { className: 'actions' }, [
            el('label', { className: 'checkbox-row' }, [evNeedsYou, el('span', { text: 'needs_you' })]),
            el('label', { className: 'checkbox-row' }, [evStale, el('span', { text: 'stale' })]),
            el('label', { className: 'checkbox-row' }, [evError, el('span', { text: 'error' })]),
          ]),
        ]),
        el('div', { className: 'actions' }, [addBtn]),
      ]
    );

    webhooksHost.replaceChildren(
      el('section', { className: 'panel panel--wide' }, [
        el('h2', { className: 'page-title', text: 'Alert Webhooks' }),
        el('p', {
          className: 'page-subtitle',
          text: 'Send push alerts to Slack, Discord, ntfy, or a generic webhook when sessions need you, go stale, or error.',
        }),
        msgBox,
        listHost,
        addForm,
      ])
    );
    loadWebhooks();
  }

  function drawOpsCard() {
    const msgBox = el('div');
    const auditHost = el('div');

    const revokeOthersBtn = el('button', {
      type: 'button',
      className: 'btn btn--danger',
      text: 'Sign out all other devices',
      onClick: async () => {
        revokeOthersBtn.disabled = true;
        showAlert(msgBox, 'info', 'Revoking other browser sessions…');
        try {
          const { res, data } = await authedPost('/api/cote/account/sessions/revoke-others', {});
          if (!res.ok) {
            showAlert(msgBox, 'error', `Revoke failed: ${data.error || res.status}`);
            return;
          }
          if (data.token && data.record) {
            pb.authStore.save(data.token, data.record);
          }
          showAlert(
            msgBox,
            'success',
            data.message || 'All other devices have been signed out.'
          );
        } catch (err) {
          showAlert(msgBox, 'error', errorMessage(err, 'Revoke failed'));
        } finally {
          revokeOthersBtn.disabled = false;
        }
      },
    });

    const exportBtn = el('button', {
      type: 'button',
      className: 'btn',
      text: 'Export Data (JSON)',
      onClick: async () => {
        exportBtn.disabled = true;
        try {
          const res = await fetch('/api/cote/export', {
            method: 'GET',
            headers: { Authorization: `Bearer ${pb.authStore.token}` },
          });
          if (!res.ok) {
            const errData = await res.json().catch(() => ({}));
            showAlert(msgBox, 'error', `Export failed: ${errData.error || res.status}`);
            return;
          }
          const data = await res.json();
          const blob = new Blob([JSON.stringify(data, null, 2)], {
            type: 'application/json;charset=utf-8',
          });
          const url = URL.createObjectURL(blob);
          const a = el('a', { href: url, download: 'agentcote-export.json' });
          document.body.appendChild(a);
          a.click();
          document.body.removeChild(a);
          setTimeout(() => URL.revokeObjectURL(url), 1000);
          showAlert(msgBox, 'success', 'Redacted JSON export downloaded.');
        } catch (err) {
          showAlert(msgBox, 'error', `Export failed: ${errorMessage(err)}`);
        } finally {
          exportBtn.disabled = false;
        }
      },
    });

    let auditLoaded = false;
    async function loadAuditLogs() {
      if (auditLoaded) return;
      auditLoaded = true;
      auditHost.replaceChildren(el('p', { className: 'field__hint', text: 'Loading audit log…' }));
      try {
        const page = await pb.collection('audit_logs').getList(1, 50, { sort: '-at' });
        const items = (page && page.items) || [];
        if (items.length === 0) {
          auditHost.replaceChildren(
            el('p', { className: 'field__hint', text: 'No audit log entries yet.' })
          );
          return;
        }
        const rows = items.map((entry) =>
          el('li', { className: 'timeline__item' }, [
            el('div', { className: 'timeline__header' }, [
              el('div', { className: 'card__badges' }, [
                el('span', { className: 'badge', text: String(entry.action || 'event') }),
                entry.actor
                  ? el('span', { className: 'timeline__meta', text: String(entry.actor) })
                  : null,
                entry.target
                  ? el('span', { className: 'timeline__meta', text: String(entry.target) })
                  : null,
              ]),
              el('span', {
                className: 'card__age',
                text: entry.at ? `${ageLabel(entry.at)} ago · ${entry.at}` : '—',
              }),
            ]),
            entry.detail
              ? el('p', { className: 'timeline__text', text: String(entry.detail) })
              : null,
          ])
        );
        auditHost.replaceChildren(el('ul', { className: 'timeline', style: { marginTop: '8px' } }, rows));
      } catch (err) {
        auditLoaded = false;
        auditHost.replaceChildren(
          el('p', { className: 'field__hint', text: `Could not load audit log: ${errorMessage(err)}` })
        );
      }
    }

    const auditDetails = el('details', { className: 'audit-details' }, [
      el('summary', { text: 'Recent Audit Log' }),
      auditHost,
    ]);
    auditDetails.addEventListener('toggle', () => {
      if (auditDetails.open) {
        loadAuditLogs();
      }
    });

    opsHost.replaceChildren(
      el('section', { className: 'panel panel--wide' }, [
        el('h2', { className: 'page-title', text: 'Sessions, Data Export & Audit Log' }),
        el('p', {
          className: 'page-subtitle',
          text: 'Sign out other browsers, download a redacted JSON snapshot of your hub data, or inspect recent security events.',
        }),
        msgBox,
        el('div', { className: 'actions', style: { marginBottom: '12px' } }, [
          revokeOthersBtn,
          exportBtn,
        ]),
        auditDetails,
      ])
    );
  }

  function createRecoveryDisplay(codes, alertContainer) {
    const codeItems = codes.map((c) => el('li', { className: 'recovery-code', text: String(c) }));
    const grid = el('ul', { className: 'recovery-grid' }, codeItems);

    const copyBtn = el('button', {
      type: 'button',
      className: 'btn',
      text: 'Copy all codes',
      onClick: async () => {
        try {
          await copyTextToClipboard(formatRecoveryCodesText(codes, window.location.origin));
          copyBtn.textContent = 'Copied';
          setTimeout(() => {
            copyBtn.textContent = 'Copy all codes';
          }, 1500);
        } catch (_) {
          showAlert(alertContainer, 'error', 'Could not copy recovery codes.');
        }
      },
    });

    const downloadBtn = el('button', {
      type: 'button',
      className: 'btn',
      text: 'Download agentcote-recovery-codes.txt',
      onClick: () => {
        const text = formatRecoveryCodesText(codes, window.location.origin);
        const blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
        const url = URL.createObjectURL(blob);
        const a = el('a', {
          href: url,
          download: 'agentcote-recovery-codes.txt',
        });
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      },
    });

    return el('div', { className: 'form' }, [
      el('div', {
        className: 'alert alert--warn',
        text: 'Save these 8 one-time recovery codes now. They will NOT be shown again and any previous codes are invalidated.',
      }),
      grid,
      el('div', { className: 'actions' }, [copyBtn, downloadBtn]),
    ]);
  }

  function drawSummary() {
    if (!accountData) {
      summaryHost.replaceChildren();
      return;
    }
    let mfaDesc = 'Email OTP (SMTP)';
    if (accountData.totp_enabled) {
      mfaDesc = `Authenticator App (TOTP) · ${accountData.recovery_codes_remaining ?? 0} / 8 recovery codes remaining`;
    } else if (accountData.local_no_mfa) {
      mfaDesc = 'Local loopback password-only mode';
    }

    const rem = formatSessionRemaining(pb.authStore.token);
    const sessionRowChildren = [
      el('div', { className: 'list-item__info' }, [
        el('div', { className: 'list-item__title', text: 'Current browser session' }),
        el('div', {
          className: 'list-item__meta',
          text: rem.valid
            ? `Next sign-in required in ${rem.label}${rem.expMs ? ` (${new Date(rem.expMs).toLocaleString()})` : ''}`
            : 'Session expiration unavailable',
        }),
      ]),
    ];
    const extendBtn = el('button', {
      type: 'button',
      className: 'btn btn--sm',
      text: 'Extend session',
      onClick: async () => {
        extendBtn.disabled = true;
        try {
          await pb.collection('users').authRefresh();
          showAlert(pageMsg, 'success', 'Session extended.');
          drawSummary();
        } catch (err) {
          showAlert(pageMsg, 'error', `Could not extend session: ${errorMessage(err)}`);
          extendBtn.disabled = false;
        }
      },
    });
    sessionRowChildren.push(
      el('div', { className: 'actions' }, [
        el('span', {
          className: `badge ${rem.valid && !rem.expiringSoon ? 'badge--active' : 'badge--warn'}`,
          text: rem.label,
        }),
        extendBtn,
      ])
    );

    const card = el('section', { className: 'panel panel--wide' }, [
      el('h1', { className: 'page-title', text: 'Account & Security' }),
      el('div', { className: 'list', style: { marginTop: '12px' } }, [
        el('div', { className: 'list-item' }, [
          el('div', { className: 'list-item__info' }, [
            el('div', { className: 'list-item__title', text: accountData.name || 'Owner' }),
            el('div', { className: 'list-item__meta', text: accountData.email || '' }),
          ]),
          el('span', {
            className: `badge ${accountData.totp_enabled ? 'badge--active' : 'badge--warn'}`,
            text: mfaDesc,
          }),
        ]),
        el('div', { className: 'list-item' }, sessionRowChildren),
      ]),
    ]);
    summaryHost.replaceChildren(card);
  }

  async function drawSigningCard() {
    const msgBox = el('div');
    const bodyHost = el('div');

    const supported = await isEd25519Supported();
    if (disposed) return;

    const enabled = Boolean(hubSigningInfo && hubSigningInfo.enabled);
    const unlocked = canSignControlNow();
    const formattedId = formatKeyId(hubSigningInfo && hubSigningInfo.key_id ? hubSigningInfo.key_id : '');

    let statusBadge;
    if (enabled && unlocked) {
      statusBadge = el('span', { className: 'badge badge--active', text: `Signed & active (${formattedId})` });
    } else if (enabled) {
      statusBadge = el('span', { className: 'badge badge--warn', text: `Locked on this device (${formattedId})` });
    } else {
      statusBadge = el('span', { className: 'badge', text: 'Unsigned (not enabled)' });
    }

    if (!supported) {
      bodyHost.replaceChildren(
        el('p', {
          className: 'field__hint',
          text: 'Your current browser does not support WebCrypto Ed25519. Upgrade to Safari 17+, Chrome 137+, or Firefox 129+ to sign control messages.',
        })
      );
    } else if (!enabled) {
      const passInput = el('input', {
        className: 'input',
        type: 'password',
        minlength: '8',
        required: true,
        autocomplete: 'new-password',
        placeholder: 'Backup passphrase (min 8 chars, to unlock on phone)',
      });
      const confirmInput = el('input', {
        className: 'input',
        type: 'password',
        minlength: '8',
        required: true,
        autocomplete: 'new-password',
        placeholder: 'Confirm backup passphrase',
      });
      const enableBtn = el('button', {
        type: 'submit',
        className: 'btn btn--primary',
        text: 'Enable Ed25519 Control Signing',
      });

      const form = el(
        'form',
        {
          className: 'form',
          onSubmit: async (ev) => {
            ev.preventDefault();
            if (passInput.value.length < 8) {
              showAlert(msgBox, 'error', 'Passphrase must be at least 8 characters.');
              return;
            }
            if (passInput.value !== confirmInput.value) {
              showAlert(msgBox, 'error', 'Passphrases do not match.');
              return;
            }
            enableBtn.disabled = true;
            showAlert(msgBox, 'info', 'Generating Ed25519 keypair and encrypting backup locally…');
            try {
              const kp = await generateSigningKeyPair();
              const backupJson = await encryptSigningBackup(kp.seed, passInput.value);
              const { res, data } = await authedPost('/api/cote/account/signing-key', {
                public_key: kp.publicKeyB64,
                encrypted_backup: backupJson,
              });
              if (!res.ok) {
                showAlert(msgBox, 'error', `Enable failed: ${data.error || res.status}`);
                enableBtn.disabled = false;
                return;
              }
              await saveLocalSigningKey({
                seedB64: kp.seedB64,
                publicKeyB64: kp.publicKeyB64,
                keyId: kp.keyId,
              });
              await refreshSigningState();
              showAlert(
                msgBox,
                'success',
                `Ed25519 control signing enabled (${kp.formattedKeyId}). Run \`cote trust --require-signed\` on your workstations.`
              );
              drawSigningCard();
            } catch (err) {
              showAlert(msgBox, 'error', errorMessage(err, 'Enable signing failed'));
              enableBtn.disabled = false;
            }
          },
        },
        [
          el('label', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Signing backup passphrase (zero-knowledge)' }),
            passInput,
          ]),
          el('label', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Confirm backup passphrase' }),
            confirmInput,
          ]),
          el('div', { className: 'actions' }, [enableBtn]),
        ]
      );
      bodyHost.replaceChildren(form);
    } else if (!unlocked) {
      const unlockPassInput = el('input', {
        className: 'input',
        type: 'password',
        required: true,
        autocomplete: 'current-password',
        placeholder: 'Enter your signing backup passphrase',
      });
      const unlockBtn = el('button', {
        type: 'submit',
        className: 'btn btn--primary',
        text: 'Unlock signing on this device',
      });
      const unlockForm = el(
        'form',
        {
          className: 'form',
          onSubmit: async (ev) => {
            ev.preventDefault();
            if (!hubSigningInfo.encrypted_backup) {
              showAlert(msgBox, 'error', 'No encrypted backup is stored on the hub. Rotate key on your primary device.');
              return;
            }
            unlockBtn.disabled = true;
            showAlert(msgBox, 'info', 'Decrypting backup locally…');
            try {
              const kp = await decryptSigningBackup(hubSigningInfo.encrypted_backup, unlockPassInput.value);
              if (kp.keyId.toUpperCase() !== hubSigningInfo.key_id.toUpperCase()) {
                showAlert(msgBox, 'error', 'Decrypted key does not match the active hub key.');
                unlockBtn.disabled = false;
                return;
              }
              await saveLocalSigningKey({
                seedB64: kp.seedB64,
                publicKeyB64: kp.publicKeyB64,
                keyId: kp.keyId,
              });
              await refreshSigningState();
              showAlert(msgBox, 'success', `Control signing unlocked on this device (${kp.formattedKeyId}).`);
              drawSigningCard();
            } catch (err) {
              showAlert(msgBox, 'error', errorMessage(err, 'Incorrect passphrase'));
              unlockBtn.disabled = false;
            }
          },
        },
        [
          el('p', {
            className: 'field__hint',
            text: 'Enter your backup passphrase once to decrypt your Ed25519 key locally in this browser. The passphrase never leaves your device.',
          }),
          el('label', { className: 'field' }, [
            el('span', { className: 'field__label', text: 'Backup passphrase' }),
            unlockPassInput,
          ]),
          el('div', { className: 'actions' }, [unlockBtn]),
        ]
      );
      bodyHost.replaceChildren(unlockForm);
    } else {
      const rotatePassInput = el('input', {
        className: 'input',
        type: 'password',
        minlength: '8',
        required: true,
        autocomplete: 'new-password',
        placeholder: 'New backup passphrase (min 8 chars)',
      });
      const rotateBtn = el('button', {
        type: 'submit',
        className: 'btn btn--sm',
        text: 'Rotate signing key',
      });
      const rotateForm = el(
        'form',
        {
          className: 'inline-form',
          onSubmit: async (ev) => {
            ev.preventDefault();
            if (rotatePassInput.value.length < 8) {
              showAlert(msgBox, 'error', 'Passphrase must be at least 8 characters.');
              return;
            }
            rotateBtn.disabled = true;
            try {
              const kp = await generateSigningKeyPair();
              const backupJson = await encryptSigningBackup(kp.seed, rotatePassInput.value);
              const { res, data } = await authedPost('/api/cote/account/signing-key', {
                public_key: kp.publicKeyB64,
                encrypted_backup: backupJson,
              });
              if (!res.ok) {
                showAlert(msgBox, 'error', `Rotate failed: ${data.error || res.status}`);
                rotateBtn.disabled = false;
                return;
              }
              await saveLocalSigningKey({
                seedB64: kp.seedB64,
                publicKeyB64: kp.publicKeyB64,
                keyId: kp.keyId,
              });
              await refreshSigningState();
              showAlert(
                msgBox,
                'success',
                `Rotated signing key to ${kp.formattedKeyId}. Re-run \`cote trust\` on your workstations.`
              );
              drawSigningCard();
            } catch (err) {
              showAlert(msgBox, 'error', errorMessage(err, 'Rotate failed'));
              rotateBtn.disabled = false;
            }
          },
        },
        [rotatePassInput, rotateBtn]
      );

      const disablePwInput = el('input', {
        className: 'input',
        type: 'password',
        required: true,
        autocomplete: 'current-password',
        placeholder: 'Account password to disable signing',
      });
      const disableBtn = el('button', {
        type: 'submit',
        className: 'btn btn--danger btn--sm',
        text: 'Disable signing',
      });
      const disableForm = el(
        'form',
        {
          className: 'inline-form',
          onSubmit: async (ev) => {
            ev.preventDefault();
            disableBtn.disabled = true;
            try {
              const { res, data } = await authedPost('/api/cote/account/signing-key/disable', {
                current_password: disablePwInput.value,
              });
              if (!res.ok) {
                showAlert(msgBox, 'error', `Disable failed: ${data.error || res.status}`);
                disableBtn.disabled = false;
                return;
              }
              await clearLocalSigningKey();
              await refreshSigningState();
              showAlert(msgBox, 'info', 'Control signing disabled.');
              drawSigningCard();
            } catch (err) {
              showAlert(msgBox, 'error', errorMessage(err, 'Disable failed'));
              disableBtn.disabled = false;
            }
          },
        },
        [disablePwInput, disableBtn]
      );

      bodyHost.replaceChildren(
        el('div', { className: 'form' }, [
          el('div', { className: 'field' }, [
            el('span', {
              className: 'field__label',
              text: 'Pin and enforce on your workstation (1 command)',
            }),
            createCommandBlock('cote trust --require-signed'),
          ]),
          el('details', { className: 'audit-details' }, [
            el('summary', { text: 'Rotate or disable signing key' }),
            el('div', { className: 'form', style: { marginTop: '10px' } }, [
              rotateForm,
              disableForm,
            ]),
          ]),
        ])
      );
    }

    signingHost.replaceChildren(
      el('section', { className: 'panel panel--wide' }, [
        el('div', { className: 'page-header' }, [
          el('div', {}, [
            el('h2', { className: 'page-title', text: 'Signed Control Messages (Ed25519)' }),
            el('p', {
              className: 'page-subtitle',
              text: 'End-to-end sign steering instructions & replies in your browser so your CLI verifies them locally against your pinned public key — even if the hub server were compromised.',
            }),
          ]),
          statusBadge,
        ]),
        msgBox,
        bodyHost,
      ])
    );
  }

  function drawPasswordCard() {
    const msgBox = el('div');
    const curInput = el('input', {
      className: 'input',
      type: 'password',
      required: true,
      autocomplete: 'current-password',
    });
    const newInput = el('input', {
      className: 'input',
      type: 'password',
      required: true,
      minlength: '8',
      autocomplete: 'new-password',
    });
    const confirmInput = el('input', {
      className: 'input',
      type: 'password',
      required: true,
      minlength: '8',
      autocomplete: 'new-password',
    });
    const submitBtn = el('button', {
      type: 'submit',
      className: 'btn btn--primary',
      text: 'Update password',
    });

    const form = el(
      'form',
      {
        className: 'form',
        onSubmit: async (ev) => {
          ev.preventDefault();
          if (newInput.value !== confirmInput.value) {
            showAlert(msgBox, 'error', 'New password and confirmation do not match.');
            return;
          }
          submitBtn.disabled = true;
          showAlert(msgBox, 'info', 'Updating password…');
          try {
            const { res, data } = await authedPost('/api/cote/account/password', {
              current_password: curInput.value,
              new_password: newInput.value,
              new_password_confirm: confirmInput.value,
            });
            if (!res.ok) {
              showAlert(msgBox, 'error', `Password update failed: ${data.error || res.status}`);
              return;
            }
            if (data.token && data.record) {
              pb.authStore.save(data.token, data.record);
            }
            curInput.value = '';
            newInput.value = '';
            confirmInput.value = '';
            showAlert(
              msgBox,
              'success',
              data.message || 'Password updated. Other sessions have been signed out.'
            );
          } catch (err) {
            showAlert(msgBox, 'error', errorMessage(err, 'Password update failed'));
          } finally {
            submitBtn.disabled = false;
          }
        },
      },
      [
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Current password' }),
          curInput,
        ]),
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'New password (min 8 characters)' }),
          newInput,
        ]),
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Confirm new password' }),
          confirmInput,
        ]),
        el('div', { className: 'actions' }, [submitBtn]),
      ]
    );

    passwordHost.replaceChildren(
      el('section', { className: 'panel panel--wide' }, [
        el('h2', { className: 'page-title', text: 'Change Password' }),
        el('p', {
          className: 'page-subtitle',
          text: 'Updating your password keeps this browser signed in and signs out all other sessions.',
        }),
        msgBox,
        form,
      ])
    );
  }

  function drawTotpCard() {
    const msgBox = el('div');
    const stepHost = el('div');
    const resultHost = el('div');

    const curPwInput = el('input', {
      className: 'input',
      type: 'password',
      required: true,
      autocomplete: 'current-password',
    });

    const isEnabled = Boolean(accountData && accountData.totp_enabled);
    const initBtn = el('button', {
      type: 'submit',
      className: 'btn btn--primary',
      text: isEnabled ? 'Generate new QR code' : 'Enable Authenticator App',
    });

    const initForm = el(
      'form',
      {
        className: 'form',
        onSubmit: async (ev) => {
          ev.preventDefault();
          initBtn.disabled = true;
          showAlert(msgBox, 'info', 'Generating new QR code…');
          const curPw = curPwInput.value;
          try {
            const { res, data } = await authedPost('/api/cote/account/totp/init', {
              current_password: curPw,
            });
            if (!res.ok) {
              showAlert(msgBox, 'error', `Could not generate QR code: ${data.error || res.status}`);
              return;
            }
            showAlert(msgBox, '', '');
            resultHost.replaceChildren();

            const codeInput = el('input', {
              className: 'input input--code',
              type: 'text',
              inputmode: 'numeric',
              autocomplete: 'one-time-code',
              required: true,
              placeholder: '123456',
            });
            const confirmBtn = el('button', {
              type: 'submit',
              className: 'btn btn--primary',
              text: 'Confirm & replace authenticator',
            });

            const confirmForm = el(
              'form',
              {
                className: 'form',
                style: { marginTop: '16px' },
                onSubmit: async (cev) => {
                  cev.preventDefault();
                  confirmBtn.disabled = true;
                  showAlert(msgBox, 'info', 'Confirming authenticator…');
                  try {
                    const confirmRes = await authedPost('/api/cote/account/totp/confirm', {
                      current_password: curPw,
                      totp_secret: data.secret,
                      totp_code: codeInput.value.trim(),
                    });
                    if (!confirmRes.res.ok) {
                      showAlert(
                        msgBox,
                        'error',
                        `Confirmation failed: ${confirmRes.data.error || confirmRes.res.status}`
                      );
                      confirmBtn.disabled = false;
                      return;
                    }
                    showAlert(
                      msgBox,
                      'success',
                      confirmRes.data.message || 'Authenticator updated.'
                    );
                    curPwInput.value = '';
                    stepHost.replaceChildren();
                    if (Array.isArray(confirmRes.data.recovery_codes)) {
                      resultHost.replaceChildren(
                        createRecoveryDisplay(confirmRes.data.recovery_codes, msgBox)
                      );
                    }
                    await refreshAccountSummary();
                  } catch (err) {
                    showAlert(msgBox, 'error', errorMessage(err, 'Confirmation failed'));
                    confirmBtn.disabled = false;
                  }
                },
              },
              [
                el('div', { className: 'qr-box' }, [
                  el('img', {
                    className: 'qr-img',
                    src: data.qr_svg_data_url,
                    alt: 'New authenticator QR code',
                    width: '220',
                    height: '220',
                  }),
                ]),
                el('div', { className: 'field' }, [
                  el('span', { className: 'field__label', text: 'Manual Base32 setup key' }),
                  createCommandBlock(data.secret),
                ]),
                el('p', {
                  className: 'field__hint',
                  text: 'Your existing authenticator stays active until you confirm below.',
                }),
                el('label', { className: 'field' }, [
                  el('span', { className: 'field__label', text: '6-digit verification code' }),
                  codeInput,
                ]),
                el('div', { className: 'actions' }, [confirmBtn]),
              ]
            );

            stepHost.replaceChildren(confirmForm);
            codeInput.focus();
          } catch (err) {
            showAlert(msgBox, 'error', errorMessage(err, 'Could not generate QR code'));
          } finally {
            initBtn.disabled = false;
          }
        },
      },
      [
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Current password' }),
          curPwInput,
        ]),
        el('div', { className: 'actions' }, [initBtn]),
      ]
    );

    totpHost.replaceChildren(
      el('section', { className: 'panel panel--wide' }, [
        el('h2', { className: 'page-title', text: 'Authenticator App / Migrate QR Code' }),
        el('p', {
          className: 'page-subtitle',
          text: isEnabled
            ? 'Move to a new phone or authenticator app without losing access.'
            : 'Enable an authenticator app for zero-SMTP MFA.',
        }),
        msgBox,
        initForm,
        stepHost,
        resultHost,
      ])
    );
  }

  function drawRecoveryCard() {
    if (!accountData || !accountData.totp_enabled) {
      recoveryHost.replaceChildren();
      return;
    }
    const msgBox = el('div');
    const resultHost = el('div');
    const curPwInput = el('input', {
      className: 'input',
      type: 'password',
      required: true,
      autocomplete: 'current-password',
    });
    const regenBtn = el('button', {
      type: 'submit',
      className: 'btn',
      text: 'Regenerate 8 recovery codes',
    });

    const form = el(
      'form',
      {
        className: 'form',
        onSubmit: async (ev) => {
          ev.preventDefault();
          regenBtn.disabled = true;
          showAlert(msgBox, 'info', 'Generating new recovery codes…');
          try {
            const { res, data } = await authedPost('/api/cote/account/totp/recovery-codes', {
              current_password: curPwInput.value,
            });
            if (!res.ok) {
              showAlert(msgBox, 'error', `Regeneration failed: ${data.error || res.status}`);
              return;
            }
            curPwInput.value = '';
            showAlert(msgBox, 'success', data.message || 'New recovery codes generated.');
            if (Array.isArray(data.recovery_codes)) {
              resultHost.replaceChildren(createRecoveryDisplay(data.recovery_codes, msgBox));
            }
            await refreshAccountSummary();
          } catch (err) {
            showAlert(msgBox, 'error', errorMessage(err, 'Regeneration failed'));
          } finally {
            regenBtn.disabled = false;
          }
        },
      },
      [
        el('label', { className: 'field' }, [
          el('span', { className: 'field__label', text: 'Current password' }),
          curPwInput,
        ]),
        el('div', { className: 'actions' }, [regenBtn]),
      ]
    );

    recoveryHost.replaceChildren(
      el('section', { className: 'panel panel--wide' }, [
        el('h2', { className: 'page-title', text: 'Regenerate Recovery Codes' }),
        el('p', {
          className: 'page-subtitle',
          text: 'Generate 8 fresh one-time recovery codes. Any unused previous codes will be invalidated immediately.',
        }),
        msgBox,
        form,
        resultHost,
      ])
    );
  }

  async function refreshAccountSummary() {
    try {
      const res = await fetch('/api/cote/account', {
        method: 'GET',
        headers: { Authorization: `Bearer ${pb.authStore.token}` },
      });
      if (res.status === 401) {
        pb.authStore.clear();
        window.location.hash = '#/login';
        return;
      }
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        showAlert(pageMsg, 'error', `Failed to load account: ${data.error || res.status}`);
        return;
      }
      const wasEnabled = Boolean(accountData && accountData.totp_enabled);
      accountData = data;
      drawSummary();
      if (!wasEnabled && accountData.totp_enabled) {
        drawRecoveryCard();
      }
    } catch (err) {
      showAlert(pageMsg, 'error', errorMessage(err, 'Failed to load account'));
    }
  }

  function drawPwaCard() {
    const mode = currentInstallMode();
    const children = [
      el('h2', { className: 'page-title', text: 'Mobile App (Add to Home Screen)' }),
    ];
    if (mode === 'installed') {
      children.push(
        el('p', {
          className: 'page-subtitle',
          text: 'AgentCote is running as an installed Home Screen app on this device.',
        })
      );
    } else if (mode === 'prompt') {
      const installBtn = el('button', {
        type: 'button',
        className: 'btn btn--primary',
        text: 'Install AgentCote app',
        onClick: async () => {
          if (!deferredInstallPrompt) return;
          installBtn.disabled = true;
          try {
            deferredInstallPrompt.prompt();
            await deferredInstallPrompt.userChoice.catch(() => null);
          } finally {
            deferredInstallPrompt = null;
            drawPwaCard();
          }
        },
      });
      children.push(
        el('p', {
          className: 'page-subtitle',
          text: 'Install AgentCote directly to your Home Screen or desktop for quick full-screen access.',
        }),
        el('div', { className: 'actions', style: { marginTop: '12px' } }, [installBtn])
      );
    } else {
      children.push(
        el('p', {
          className: 'page-subtitle',
          text: 'iPhone / iPad (Safari): tap the Share button, then "Add to Home Screen". Android (Chrome): open the browser menu (⋮) and tap "Install app" or "Add to Home screen".',
        })
      );
    }
    const updateStatusHost = el('div', { style: { marginTop: '10px' } });
    const checkUpdateBtn = el('button', {
      type: 'button',
      className: 'btn',
      text: swUpdateReady ? 'Reload to update' : 'Check for app update',
      onClick: async () => {
        if (swUpdateReady) {
          applySwUpdate();
          return;
        }
        checkUpdateBtn.disabled = true;
        showAlert(updateStatusHost, 'info', 'Checking for app updates…');
        try {
          const [swState, verRes] = await Promise.all([
            checkForAppUpdate(true),
            fetch('/api/cote/version').then((r) => (r.ok ? r.json() : null)).catch(() => null),
          ]);
          const srvVer = verRes && verRes.server_version ? ` (server v${verRes.server_version})` : '';
          if (swState === 'update_ready' || swState === 'installing') {
            showAlert(
              updateStatusHost,
              'success',
              `New app version downloaded${srvVer}. Tap "Reload to update" to apply it.`
            );
            checkUpdateBtn.textContent = 'Reload to update';
            swUpdateReady = true;
          } else if (swState === 'unsupported') {
            showAlert(
              updateStatusHost,
              'info',
              `Service worker updates are not active in this browser${srvVer}. Reload the page to fetch the latest version.`
            );
          } else if (swState === 'error') {
            showAlert(updateStatusHost, 'error', 'Could not check for app updates right now.');
          } else {
            showAlert(updateStatusHost, 'success', `App is up to date${srvVer}.`);
          }
        } finally {
          checkUpdateBtn.disabled = false;
        }
      },
    });

    children.push(
      el('div', { className: 'actions', style: { marginTop: '12px' } }, [checkUpdateBtn]),
      updateStatusHost
    );

    pwaHost.replaceChildren(el('section', { className: 'panel panel--wide' }, children));
  }

  async function initAccountPage() {
    drawQrLoginCard();
    drawPreferencesCard();
    drawWebhooksCard();
    drawOpsCard();
    drawPwaCard();
    await Promise.all([refreshAccountSummary(), refreshSigningState()]);
    if (!accountData || disposed) return;
    drawSigningCard();
    drawPasswordCard();
    drawTotpCard();
    drawRecoveryCard();
  }

  const accountTabs = [
    { id: 'session', label: 'Session & Mobile' },
    { id: 'security', label: 'Security' },
    { id: 'alerts', label: 'Alerts & Data' },
    { id: 'app', label: 'App & PWA' },
  ];
  let activeAccountTab = resolveAccountTab(initialTab);
  const paneSession = el('div', { className: 'account-pane' }, [summaryHost, qrLoginHost]);
  const paneSecurity = el('div', { className: 'account-pane' }, [
    signingHost,
    passwordHost,
    totpHost,
    recoveryHost,
  ]);
  const paneAlerts = el('div', { className: 'account-pane' }, [prefsHost, webhooksHost, opsHost]);
  const paneApp = el('div', { className: 'account-pane' }, [pwaHost]);
  const tabPanes = {
    session: paneSession,
    security: paneSecurity,
    alerts: paneAlerts,
    app: paneApp,
  };
  const tabBtns = new Map();

  function selectAccountTab(tabId, updateUrl = true) {
    activeAccountTab = resolveAccountTab(tabId);
    for (const [id, pane] of Object.entries(tabPanes)) {
      pane.hidden = id !== activeAccountTab;
    }
    for (const [id, btn] of tabBtns.entries()) {
      const isSelected = id === activeAccountTab;
      btn.className = isSelected ? 'tab tab--active' : 'tab';
      btn.setAttribute('aria-selected', isSelected ? 'true' : 'false');
    }
    if (updateUrl && window.history && window.history.replaceState) {
      const nextHash = activeAccountTab === 'session' ? '#/account' : `#/account?tab=${activeAccountTab}`;
      window.history.replaceState(null, '', nextHash);
    }
  }

  const accountTabBar = el(
    'div',
    { className: 'tabs project-tabs', role: 'tablist', 'aria-label': 'Account sections' },
    accountTabs.map((t) => {
      const btn = el('button', {
        type: 'button',
        role: 'tab',
        className: 'tab',
        text: t.label,
        onClick: () => selectAccountTab(t.id, true),
      });
      tabBtns.set(t.id, btn);
      return btn;
    })
  );

  selectAccountTab(activeAccountTab, false);

  appEl.replaceChildren(
    el('div', { className: 'page-header' }, [
      el('div', {}, [
        el('h1', { className: 'page-title', text: 'Account' }),
        el('p', {
          className: 'page-subtitle',
          text: 'Manage your session, mobile QR login, control signing, alerts, and app updates.',
        }),
      ]),
    ]),
    accountTabBar,
    pageMsg,
    paneSession,
    paneSecurity,
    paneAlerts,
    paneApp
  );
  initAccountPage();

  return () => {
    disposed = true;
    stopQrTimers();
  };
}

function renderChat(initialRoomId = '') {
  let disposed = false;
  let activeRoomId = initialRoomId || '';
  let activeSubTab = 'rooms'; // 'rooms' | 'memory' | 'claims'
  let lastStandardProjects = [];
  let lastRooms = [];
  const msgBox = el('div');
  const roomsHost = el('div', { className: 'chat-rooms' });
  const threadPanel = el('section', { className: 'panel' });
  const memoryPanel = el('section', { className: 'panel panel--wide', hidden: true });
  const claimsPanel = el('section', { className: 'panel panel--wide', hidden: true });
  const chatLayoutEl = el('div', { className: 'chat-layout' }, [
    el('section', { className: 'panel' }, [
      el('div', { className: 'page-header', style: 'margin-bottom: 10px;' }, [
        el('h2', { className: 'panel__title', text: 'Rooms' }),
        el('button', {
          type: 'button',
          className: 'btn btn--sm btn--primary',
          text: '+ New room',
          onClick: () => openNewRoomModal(),
        }),
      ]),
      roomsHost,
    ]),
    threadPanel,
  ]);

  const tabBar = el('nav', { className: 'tabs', 'aria-label': 'Collaboration tabs' });
  function drawSubTabs() {
    const defs = [
      { id: 'rooms', label: 'Rooms' },
      { id: 'memory', label: 'Shared Memory' },
      { id: 'claims', label: 'Active Claims' },
    ];
    tabBar.replaceChildren(
      ...defs.map((d) =>
        el('button', {
          type: 'button',
          className: activeSubTab === d.id ? 'tab tab--active' : 'tab',
          text: d.label,
          onClick: () => {
            activeSubTab = d.id;
            drawSubTabs();
            chatLayoutEl.hidden = activeSubTab !== 'rooms';
            memoryPanel.hidden = activeSubTab !== 'memory';
            claimsPanel.hidden = activeSubTab !== 'claims';
            if (activeSubTab === 'memory') loadMemory();
            if (activeSubTab === 'claims') loadClaims();
          },
        })
      )
    );
  }
  drawSubTabs();

  function openNewRoomModal() {
    const wsSeen = new Map();
    for (const r of lastRooms) {
      if (r.workspace_id && !wsSeen.has(r.workspace_id)) {
        wsSeen.set(r.workspace_id, r.workspace_name || r.workspace_id);
      }
    }
    const wsEntries = Array.from(wsSeen.entries());
    const modalMsg = el('div');
    const wsSelect = el(
      'select',
      { className: 'input' },
      wsEntries.map(([id, name]) => el('option', { value: id, text: name }))
    );
    const kindSelect = el('select', { className: 'input' }, [
      el('option', { value: 'dm', text: '1-to-1 DM (2 members)' }),
      el('option', { value: 'group', text: 'N-to-N Group (2+ members)' }),
    ]);
    const nameInput = el('input', {
      className: 'input',
      type: 'text',
      placeholder: 'Room name (e.g. release-v1; optional for DM)',
    });
    const policySelect = el('select', { className: 'input' }, [
      el('option', { value: 'moderated', text: 'Moderated (approve agent posts)' }),
      el('option', { value: 'open', text: 'Open (auto-publish info posts)' }),
    ]);
    const membersHost = el('div', { className: 'chat-rooms' });
    const selectedMembers = [];

    function renderMemberPicker() {
      const wsId = wsSelect.value;
      const projs = lastStandardProjects.filter((p) => p.workspace_id === wsId);
      if (projs.length === 0) {
        membersHost.replaceChildren(
          el('p', {
            className: 'page-subtitle',
            text: 'No Standard projects in this workspace yet. Opt projects into Standard under Project -> Settings first.',
          })
        );
        return;
      }
      membersHost.replaceChildren(
        ...projs.map((p) => {
          const cb = el('input', { type: 'checkbox' });
          const harnessSel = el('select', { className: 'input', style: 'width:auto;' }, [
            el('option', { value: 'any', text: 'any harness' }),
            el('option', { value: 'claude-code', text: 'claude-code' }),
            el('option', { value: 'antigravity', text: 'antigravity' }),
            el('option', { value: 'codex', text: 'codex' }),
          ]);
          const entry = { project_id: p.id, cb, harnessSel };
          selectedMembers.push(entry);
          return el('div', { className: 'chat-controls' }, [
            el('label', { className: 'field field--inline' }, [cb, el('span', { text: p.title })]),
            harnessSel,
          ]);
        })
      );
    }
    wsSelect.addEventListener('change', () => {
      selectedMembers.length = 0;
      renderMemberPicker();
    });
    renderMemberPicker();

    const createBtn = el('button', {
      type: 'button',
      className: 'btn btn--primary',
      text: 'Create room',
      onClick: async () => {
        const picked = selectedMembers
          .filter((m) => m.cb.checked)
          .map((m) => ({ project_id: m.project_id, harness: m.harnessSel.value }));
        if (picked.length < 2) {
          showAlert(modalMsg, 'error', 'Pick at least 2 Standard projects.');
          return;
        }
        createBtn.disabled = true;
        try {
          const res = await pb.send('/api/cote/chat/room/create', {
            method: 'POST',
            body: {
              workspace_id: wsSelect.value,
              kind: kindSelect.value,
              name: nameInput.value.trim(),
              policy: policySelect.value,
              members: picked,
            },
          });
          closeActiveModal();
          await loadChat(res && res.room ? res.room.id : undefined);
        } catch (err) {
          showAlert(modalMsg, 'error', `Create room failed: ${errorMessage(err)}`);
          createBtn.disabled = false;
        }
      },
    });

    openModal(
      'New Collaboration Room',
      'Create a 1-to-1 DM or N-to-N group room from opted-in Standard projects.',
      el('div', {}, [
        modalMsg,
        el('label', { className: 'field' }, [el('span', { className: 'field__label', text: 'Workspace' }), wsSelect]),
        el('label', { className: 'field' }, [el('span', { className: 'field__label', text: 'Room type' }), kindSelect]),
        el('label', { className: 'field' }, [el('span', { className: 'field__label', text: 'Room name' }), nameInput]),
        el('label', { className: 'field' }, [el('span', { className: 'field__label', text: 'Policy' }), policySelect]),
        el('div', { className: 'field' }, [el('span', { className: 'field__label', text: 'Members (Standard projects only)' }), membersHost]),
      ]),
      [el('button', { type: 'button', className: 'btn', text: 'Cancel', onClick: closeActiveModal }), createBtn]
    );
  }

  async function loadMemory() {
    if (disposed) return;
    try {
      const data = await pb.send('/api/cote/memory/all', { method: 'GET' });
      if (disposed) return;
      const entries = Array.isArray(data && data.entries) ? data.entries : [];
      const wsOptions = [];
      const seenWs = new Set();
      for (const r of lastRooms) {
        if (r.workspace_id && !seenWs.has(r.workspace_id)) {
          seenWs.add(r.workspace_id);
          wsOptions.push(el('option', { value: r.workspace_id, text: r.workspace_name || r.workspace_id }));
        }
      }
      const wsSel = el('select', { className: 'input' }, wsOptions);
      const keyIn = el('input', { className: 'input', type: 'text', placeholder: 'key-slug (e.g. git-signoff-rule)' });
      const catSel = el('select', { className: 'input' }, [
        el('option', { value: 'decision', text: 'Decision' }),
        el('option', { value: 'rule', text: 'Rule' }),
        el('option', { value: 'contract', text: 'Contract' }),
        el('option', { value: 'gotcha', text: 'Gotcha' }),
      ]);
      const bodyIn = el('textarea', { className: 'input', rows: 2, maxLength: 2000, placeholder: 'Shared workspace fact or decision (never secrets)…' });
      const verifyCheck = el('input', { type: 'checkbox', checked: true });
      const saveMemBtn = el('button', {
        type: 'button',
        className: 'btn btn--sm btn--primary',
        text: 'Save memory',
        onClick: async () => {
          if (!wsSel.value || !keyIn.value.trim() || !bodyIn.value.trim()) return;
          saveMemBtn.disabled = true;
          try {
            await pb.send('/api/cote/memory/save', {
              method: 'POST',
              body: {
                workspace_id: wsSel.value,
                key: keyIn.value.trim(),
                category: catSel.value,
                body: bodyIn.value.trim(),
                verify: verifyCheck.checked,
              },
            });
            keyIn.value = '';
            bodyIn.value = '';
            await loadMemory();
          } catch (err) {
            showAlert(msgBox, 'error', `Save memory failed: ${errorMessage(err)}`);
            saveMemBtn.disabled = false;
          }
        },
      });

      const listNodes =
        entries.length === 0
          ? [el('p', { className: 'page-subtitle', text: 'No workspace memory entries yet.' })]
          : entries.map((e) => {
              const acts = [];
              if (!e.owner_verified) {
                acts.push(
                  el('button', {
                    type: 'button',
                    className: 'btn btn--sm btn--primary',
                    text: 'Verify & pin',
                    onClick: async () => {
                      try {
                        // expected_body: the hub refuses if a node changed the entry after it was shown here.
                        await pb.send('/api/cote/memory/verify', { method: 'POST', body: { id: e.id, decision: 'verify', expected_body: e.body, expected_category: e.category } });
                      } catch (err) {
                        showAlert(msgBox, 'error', err?.status === 409 ? 'This entry changed since you loaded it. Read it again before verifying.' : `Verify failed: ${errorMessage(err)}`);
                      }
                      await loadMemory();
                    },
                  })
                );
              } else {
                acts.push(
                  el('button', {
                    type: 'button',
                    className: 'btn btn--sm',
                    text: 'Unverify',
                    onClick: async () => {
                      await pb.send('/api/cote/memory/verify', { method: 'POST', body: { id: e.id, decision: 'unverify' } });
                      await loadMemory();
                    },
                  })
                );
              }
              acts.push(
                el('button', {
                  type: 'button',
                  className: 'btn btn--sm btn--danger',
                  text: 'Archive',
                  onClick: async () => {
                    await pb.send('/api/cote/memory/verify', { method: 'POST', body: { id: e.id, decision: 'archive' } });
                    await loadMemory();
                  },
                })
              );
              return el('article', { className: `chat-msg${e.owner_verified ? ' chat-msg--owner' : ''}` }, [
                el('div', { className: 'chat-msg__head' }, [
                  el('span', { className: 'chat-msg__sender', text: `${e.workspace_name || ''} · ${e.key}` }),
                  el('span', {
                    text: `${e.category} · ${e.owner_verified ? 'Owner-verified' : e.status}`,
                  }),
                ]),
                el('p', { className: 'chat-msg__body', text: e.body }),
                el('div', { className: 'actions' }, acts),
              ]);
            });

      memoryPanel.replaceChildren(
        el('h2', { className: 'panel__title', text: 'Curated Shared Workspace Memory (Beta)' }),
        el('p', { className: 'page-subtitle', text: 'Owner-verified entries are surfaced in `cote context` and `cote memory list` for opted-in Standard projects.' }),
        el('div', { className: 'card', style: 'margin-bottom: 14px;' }, [
          el('div', { className: 'chat-controls' }, [wsSel, keyIn, catSel]),
          bodyIn,
          el('label', { className: 'field field--inline' }, [verifyCheck, el('span', { text: 'Pin as Owner-verified' })]),
          el('div', { className: 'actions' }, [saveMemBtn]),
        ]),
        el('div', { className: 'chat-rooms' }, listNodes)
      );
    } catch (err) {
      showAlert(msgBox, 'error', `Failed to load memory: ${errorMessage(err)}`);
    }
  }

  async function loadClaims() {
    if (disposed) return;
    try {
      const data = await pb.send('/api/cote/claims/all', { method: 'GET' });
      if (disposed) return;
      const claims = Array.isArray(data && data.claims) ? data.claims : [];
      const rows =
        claims.length === 0
          ? [el('p', { className: 'page-subtitle', text: 'No active advisory claims. Sessions can coordinate edits with `cote claim branch:main`.' })]
          : claims.map((c) =>
              el('article', { className: 'chat-msg' }, [
                el('div', { className: 'chat-msg__head' }, [
                  el('span', { className: 'chat-msg__sender', text: `${c.workspace_name || ''} · ${c.project_title || ''} · ${c.resource}` }),
                  el('span', { text: `${c.holder_label} · expires ${formatQuotaReset(c.expires_at) || c.expires_at}` }),
                ]),
                c.note ? el('p', { className: 'chat-msg__body', text: c.note }) : null,
              ])
            );
      claimsPanel.replaceChildren(
        el('h2', { className: 'panel__title', text: 'Active Advisory Claims (Beta)' }),
        el('div', { className: 'chat-rooms' }, rows)
      );
    } catch (err) {
      showAlert(msgBox, 'error', `Failed to load claims: ${errorMessage(err)}`);
    }
  }

  async function loadChat(roomIdOverride) {
    if (disposed) return;
    if (roomIdOverride !== undefined) activeRoomId = roomIdOverride;
    try {
      const q = activeRoomId ? `?room=${encodeURIComponent(activeRoomId)}` : '';
      const data = await pb.send(`/api/cote/chat/overview${q}`, { method: 'GET' });
      if (disposed) return;
      const rooms = Array.isArray(data && data.rooms) ? data.rooms : [];
      lastRooms = rooms;
      lastStandardProjects = Array.isArray(data && data.standard_projects) ? data.standard_projects : [];
      const members = Array.isArray(data && data.members) ? data.members : [];
      const memberLabels = {};
      for (const m of members) memberLabels[m.id] = m.label || m.project_title || m.id;
      activeRoomId = (data && data.active_room_id) || activeRoomId;
      const messages = Array.isArray(data && data.messages) ? data.messages : [];

      if (rooms.length === 0) {
        roomsHost.replaceChildren(
          el('p', {
            className: 'page-subtitle',
            text: 'No workspaces yet. Create a workspace first to open #general.',
          })
        );
        threadPanel.replaceChildren(
          el('p', { className: 'page-subtitle', text: 'Select a room to view messages.' })
        );
        return;
      }

      roomsHost.replaceChildren(
        ...rooms.map((r) => {
          const isActive = r.id === activeRoomId;
          const prefix = r.kind === 'dm' ? 'DM ' : '#';
          const topChildren = [el('span', { text: `${r.workspace_name || 'Workspace'} · ${prefix}${r.name}` })];
          if (r.pending_count > 0) {
            topChildren.push(
              el('span', { className: 'badge badge--warn', text: `${r.pending_count} pending` })
            );
          }
          return el(
            'button',
            {
              type: 'button',
              className: `chat-room-btn${isActive ? ' chat-room-btn--active' : ''}`,
              onClick: () => loadChat(r.id),
            },
            [
              el('div', { className: 'chat-room-btn__top' }, topChildren),
              el('div', { className: 'chat-room-btn__meta' }, [
                el('span', { text: r.kind }),
                el('span', { text: r.policy }),
                el('span', { text: `turns ${r.turns_used}/${r.turn_budget}` }),
              ]),
            ]
          );
        })
      );

      const activeRoom = rooms.find((r) => r.id === activeRoomId) || rooms[0];
      if (!activeRoom) return;

      const policySelect = el('select', { className: 'input', 'aria-label': 'Room policy' }, [
        el('option', { value: 'moderated', text: 'Moderated (approve posts)', selected: activeRoom.policy === 'moderated' }),
        el('option', { value: 'open', text: 'Open (auto-publish info)', selected: activeRoom.policy === 'open' }),
        el('option', { value: 'paused', text: 'Paused (read-only)', selected: activeRoom.policy === 'paused' }),
      ]);
      policySelect.addEventListener('change', async () => {
        try {
          await pb.send('/api/cote/chat/room', {
            method: 'POST',
            body: { room_id: activeRoom.id, policy: policySelect.value },
          });
          showAlert(msgBox, 'success', `Room policy updated to "${policySelect.value}".`);
          await loadChat(activeRoom.id);
        } catch (err) {
          showAlert(msgBox, 'error', `Policy update failed: ${errorMessage(err)}`);
        }
      });

      const pauseBtn = el('button', {
        type: 'button',
        className: activeRoom.policy === 'paused' ? 'btn btn--sm btn--primary' : 'btn btn--sm btn--danger',
        text: activeRoom.policy === 'paused' ? 'Resume room' : 'Pause room',
        onClick: async () => {
          pauseBtn.disabled = true;
          try {
            const nextPolicy = activeRoom.policy === 'paused' ? 'moderated' : 'paused';
            await pb.send('/api/cote/chat/room', {
              method: 'POST',
              body: {
                room_id: activeRoom.id,
                policy: nextPolicy,
                reset_turns: activeRoom.policy === 'paused',
              },
            });
            await loadChat(activeRoom.id);
          } catch (err) {
            showAlert(msgBox, 'error', `Room update failed: ${errorMessage(err)}`);
            pauseBtn.disabled = false;
          }
        },
      });

      const membersBar =
        members.length > 0
          ? el(
              'div',
              { className: 'res-chips', style: 'margin-bottom: 10px;' },
              members.map((m) => el('span', { className: 'tag-chip', text: m.label }))
            )
          : null;

      const threadHost = el('div', { className: 'chat-thread' });
      if (messages.length === 0) {
        threadHost.replaceChildren(
          el('p', {
            className: 'page-subtitle',
            text: 'No messages yet. Opt a project into Standard (Project -> Settings) and run `cote collab set info` locally to let agents participate.',
          })
        );
      } else {
        threadHost.replaceChildren(
          ...messages.map((m) =>
            renderChatMessageRow(document, m, {
              memberLabels,
              onModerate: async (messageId, decision) => {
                try {
                  if (decision === 'approve' && ['handoff', 'review', 'action'].includes(m.kind)) {
                    await refreshSigningState();
                  }
                  const modPayload = await buildModerationPayload({
                    messageId,
                    decision,
                    msg: m,
                    room: activeRoom,
                    signing: { enabled: hubSigningInfo.enabled, hubKeyId: hubSigningInfo.key_id, localKey: localSigningKey },
                    sign: signRoomApproval,
                  });
                  await pb.send('/api/cote/chat/moderate', {
                    method: 'POST',
                    body: modPayload,
                  });
                  await loadChat(activeRoom.id);
                } catch (err) {
                  if (err && (err.message === 'signing_required' || (err.response && err.response.error === 'signature_required'))) {
                    showAlert(msgBox, 'error', 'Unlock your signing key in Account to approve action cards. Nothing was sent.');
                    return;
                  }
                  if (err && err.response && err.response.error === 'seq_changed') {
                    await loadChat(activeRoom.id);
                    showAlert(msgBox, 'error', 'The room moved on while you were approving. Review and approve again.');
                    return;
                  }
                  showAlert(msgBox, 'error', `Moderation failed: ${errorMessage(err)}`);
                }
              },
            })
          )
        );
      }

      const composerInput = el('textarea', {
        className: 'input',
        rows: 2,
        maxLength: 4000,
        placeholder: `Post as Owner in #${activeRoom.name} (resets agent turn counter)…`,
      });
      const unpauseCheck = el('input', { type: 'checkbox', checked: activeRoom.policy === 'paused' });
      const sendBtn = el('button', {
        type: 'button',
        className: 'btn btn--primary',
        text: 'Send as Owner',
        onClick: async () => {
          const text = composerInput.value.trim();
          if (!text) return;
          sendBtn.disabled = true;
          try {
            await pb.send('/api/cote/chat/owner-send', {
              method: 'POST',
              body: {
                room_id: activeRoom.id,
                body: text,
                kind: 'note',
                unpause: activeRoom.policy === 'paused' && unpauseCheck.checked,
              },
            });
            composerInput.value = '';
            await loadChat(activeRoom.id);
          } catch (err) {
            showAlert(msgBox, 'error', `Send failed: ${errorMessage(err)}`);
            sendBtn.disabled = false;
          }
        },
      });

      const composerChildren = [composerInput];
      if (activeRoom.policy === 'paused') {
        composerChildren.push(
          el('label', { className: 'field field--inline' }, [
            unpauseCheck,
            el('span', { text: 'Also unpause room when sending' }),
          ])
        );
      }
      composerChildren.push(el('div', { className: 'actions' }, [sendBtn]));

      threadPanel.replaceChildren(
        el('div', { className: 'page-header' }, [
          el('div', {}, [
            el('h2', {
              className: 'page-title',
              text: `${activeRoom.workspace_name || ''} · ${activeRoom.kind === 'dm' ? 'DM ' : '#'}${activeRoom.name}`,
            }),
            el('p', {
              className: 'page-subtitle',
              text: `Policy: ${activeRoom.policy} · Agent turns: ${activeRoom.turns_used} / ${activeRoom.turn_budget}`,
            }),
          ]),
          el('div', { className: 'chat-controls' }, [policySelect, pauseBtn]),
        ]),
        ...(membersBar ? [membersBar] : []), // replaceChildren would print a null as text
        threadHost,
        el('div', { className: 'chat-composer' }, composerChildren)
      );
    } catch (err) {
      showAlert(msgBox, 'error', `Failed to load chat: ${errorMessage(err)}`);
    }
  }

  appEl.replaceChildren(
    el('div', { className: 'page-header' }, [
      el('div', {}, [
        el('h1', { className: 'page-title', text: 'Workspace Collaboration (Beta)' }),
        el('p', {
          className: 'page-subtitle',
          text: 'Opt-in 1-to-1 & N-to-N chatrooms, shared workspace memory, and advisory claims. Never share keys or secrets.',
        }),
      ]),
    ]),
    tabBar,
    msgBox,
    chatLayoutEl,
    memoryPanel,
    claimsPanel
  );

  loadChat();

  let refreshTimer = null;
  const scheduleChatRefresh = () => {
    if (disposed || refreshTimer) return;
    refreshTimer = setTimeout(() => {
      refreshTimer = null;
      if (activeSubTab === 'rooms') loadChat();
      else if (activeSubTab === 'memory') loadMemory();
      else if (activeSubTab === 'claims') loadClaims();
    }, 250);
  };

  pb.collection('room_messages').subscribe('*', scheduleChatRefresh).catch(() => {});
  pb.collection('rooms').subscribe('*', scheduleChatRefresh).catch(() => {});

  return () => {
    disposed = true;
    if (refreshTimer) clearTimeout(refreshTimer);
    pb.collection('room_messages').unsubscribe('*').catch(() => {});
    pb.collection('rooms').unsubscribe('*').catch(() => {});
  };
}

function renderPortfolio(query) {
  let disposed = false;
  let seq = 0; // newest request wins; older responses are dropped
  let data = null;
  let showAllAsks = false;
  let joining = null; // picked projects while joining, in tick order
  const thisYear = String(new Date().getUTCFullYear());
  const filters = { year: query && query.year !== undefined ? String(query.year) : thisYear, q: '', state: '', workspace: '' };
  const msgBox = el('div', { 'aria-live': 'polite' });
  const yearSel = el('select', { className: 'select input--sm pf-year', 'aria-label': 'Year' });
  const countsHost = el('div');
  const asksHost = el('div');
  const stoppedHost = el('div');
  const filterHost = el('div');
  const listHost = el('div');
  const errorCode = (err) => (err && err.response && err.response.error) || '';
  const errorText = (err) => (errorCode(err) ? portfolioError(errorCode(err)) : errorMessage(err));

  async function load() {
    const my = ++seq;
    try {
      const next = await pb.send(`/api/cote/portfolio${filters.year && filters.year !== 'all' ? `?year=${encodeURIComponent(filters.year)}` : ''}`, { method: 'GET' });
      if (disposed || my !== seq) return;
      data = next;
      draw();
    } catch (err) {
      if (!disposed && my === seq) showAlert(msgBox, 'error', `Failed to load the portfolio: ${errorText(err)}`);
    }
  }

  // Sends a change and reloads. Returns an error text, or '' when it worked.
  async function send(route, body, okText) {
    try {
      await pb.send(`/api/cote/portfolio/${route}`, { method: 'POST', body });
      showAlert(msgBox, 'success', okText);
      msgBox.scrollIntoView({ block: 'nearest' });
      await load();
      return '';
    } catch (err) {
      const text = errorText(err);
      showAlert(msgBox, 'error', text);
      if (['proposal_changed', 'not_found'].includes(errorCode(err))) await load();
      return text;
    }
  }

  // A form in a dialog. onSave returns an error text to show, or '' to close.
  function formDialog(title, subtitle, fields, saveText, onSave, danger = false) {
    const err = el('div');
    const save = el('button', { type: 'submit', className: danger ? 'btn btn--danger' : 'btn btn--primary', text: saveText });
    openModal(title, subtitle, el('form', {
      className: 'form',
      onSubmit: async (ev) => {
        ev.preventDefault();
        save.disabled = true;
        const text = await onSave();
        if (text) {
          showAlert(err, 'error', text);
          save.disabled = false;
        } else {
          closeActiveModal();
        }
      },
    }, [err, ...fields, el('div', { className: 'actions' }, [save, el('button', { type: 'button', className: 'btn', text: 'Cancel', onClick: closeActiveModal })])]));
  }
  const field = (label, input) => el('label', { className: 'field' }, [el('span', { className: 'field__label', text: label }), input]);

  function stopDialog(item, state, preset, submit) {
    const reason = el('select', { className: 'select', required: 'required' }, [['', 'Choose a reason'], ...REASONS].map(([v, t]) => el('option', { value: v, text: t })));
    reason.value = preset.reason || '';
    const note = el('textarea', { className: 'input', rows: '3', maxlength: '500', value: preset.note || '' });
    formDialog(`${state === 'paused' ? 'Pause' : 'Drop'} ${item.title}`, 'The reason helps you decide later whether to pick it up again.',
      [field('Why?', reason), field('Note (optional)', note)], state === 'paused' ? 'Pause' : 'Drop',
      () => submit({ reason: reason.value, note: note.value }));
  }

  const set = (item, state, extra = {}, okText) => send('state', { id: item.id, action: 'set', state, ...extra }, okText || `${item.title}: ${state}.`);
  const on = {
    keep: (i) => send('state', { id: i.id, action: 'continue' }, `${i.title} stays active. You will be asked again after 30 more quiet days.`),
    pause: (i) => stopDialog(i, 'paused', { note: i.note }, (v) => set(i, 'paused', v)),
    drop: (i) => stopDialog(i, 'dropped', { note: i.note }, (v) => set(i, 'dropped', v)),
    done: (i) => set(i, 'done', { note: i.note }),
    hide: (i) => set(i, 'hidden', { note: i.note }, `${i.title} is hidden and no longer counted. Find it with the Hidden filter.`),
    revive: (i) => set(i, 'active', {}, `${i.title} is active again. If you ran cote remove for this repo, delete its ignore rule on that machine.`),
    dismiss: (i) => send('state', { id: i.id, action: 'dismiss', proposal_at: i.proposal ? i.proposal.at : undefined }, 'Dismissed.'),
    confirm: (i) => {
      const p = i.proposal;
      const confirm = (v = {}) => send('state', { id: i.id, action: 'confirm', proposal_at: p.at, ...v }, `${i.title}: ${p.state}.`);
      if (p.state !== 'done' && !p.reason) stopDialog(i, p.state, p, confirm);
      else confirm();
    },
    edit: (i) => {
      const title = el('input', { className: 'input', maxlength: '200', value: i.title });
      const start = el('input', { className: 'input', type: 'date', value: i.started_on });
      const note = el('textarea', { className: 'input', rows: '3', maxlength: '500', value: i.note });
      formDialog(`Edit ${i.title}`, 'Clear the title or start date to go back to the automatic one.',
        [field('Title', title), field('Started on', start), field('Note', note)], 'Save', () => {
          const body = { id: i.id };
          if (title.value !== i.title) body.title = title.value;
          if (start.value !== i.started_on) body.started_on = start.value;
          if (note.value !== i.note) body.note = note.value;
          return send('edit', body, 'Saved.');
        });
    },
    erase: (i) => formDialog(`Erase ${i.title}?`, 'Its title, dates, notes and work days are deleted for good.', [], 'Erase',
      () => send('erase', { id: i.id }, 'Erased.'), true),
    split: (i, key) => send('split', { id: i.id, key }, 'Split off. It is a project of its own again.'),
  };

  function pick(item, checked, box) {
    joining = joining.filter((p) => p.item.id !== item.id);
    if (checked) joining.push({ item, box });
    if (joining.length < 2) return;
    const [into, from] = joining.map((p) => p.item);
    box.checked = false; // the dialog decides; cancelling leaves the first one ticked
    joining.pop();
    formDialog(`Join ${from.title} into ${into.title}?`, `They count as one project that keeps the title "${into.title}" and its state (${into.state}). You can split them again.`, [
      el('p', { className: 'field__hint', text: 'Only the history is joined. Sessions, chat, claims and permissions stay separate for each repo.' }),
    ], 'Join', async () => {
      const text = await send('join', { into: into.id, from: from.id }, `${from.title} is now part of ${into.title}.`);
      if (!text) { joining = null; draw(); }
      return text;
    });
  }

  function panel(title, rows, extra) {
    return el('section', { className: 'panel panel--wide' }, [el('h2', { className: 'panel__title', text: title }), ...rows, extra]);
  }

  function drawList() {
    const list = filterProjects(data.projects, filters);
    const joinBtn = el('button', {
      type: 'button', className: 'btn btn--sm', text: joining ? 'Cancel joining' : 'Join two…',
      onClick: () => { joining = joining ? null : []; drawList(); },
    });
    listHost.replaceChildren(panel('All projects', [
      el('div', { className: 'res-merge' }, [joinBtn, joining ? el('span', { className: 'field__hint', text: 'Tick two projects. The first one you tick keeps its title and state.' }) : null]),
      ...(list.length
        ? list.map((i) => renderPortfolioProject(document, i, joining ? { ...on, pick } : on))
        : [el('p', { className: 'field__hint', text: data.projects.length ? 'No projects match these filters.' : 'No projects started in this year.' })]),
    ]));
  }

  function drawFilters() {
    const select = (key, label, options) => {
      const s = el('select', { className: 'select input--sm', 'aria-label': label }, [['', label], ...options].map(([v, t]) => el('option', { value: v, text: t })));
      s.value = filters[key];
      s.addEventListener('change', () => { filters[key] = s.value; drawList(); });
      return s;
    };
    const search = el('input', { type: 'search', className: 'input input--sm', 'aria-label': 'Search projects', placeholder: 'Search', value: filters.q });
    search.addEventListener('input', () => { filters.q = search.value; drawList(); });
    const names = [...new Set(data.projects.map((i) => i.workspace).filter(Boolean))].sort();
    if (filters.workspace && !names.includes(filters.workspace)) names.push(filters.workspace);
    filterHost.replaceChildren(el('div', { className: 'res-filters' }, [search, select('state', 'State', STATES), select('workspace', 'Workspace', names.map((n) => [n, n]))]));
  }

  function draw() {
    const years = data.years.includes(filters.year) || filters.year === 'all' ? data.years : [filters.year, ...data.years];
    yearSel.replaceChildren(...years.map((y) => el('option', { value: y, text: y })), el('option', { value: 'all', text: 'All years' }));
    yearSel.value = filters.year;
    countsHost.replaceChildren(renderCounts(document, data));

    const asks = showAllAsks ? data.needs_answer : data.needs_answer.slice(0, 5);
    asksHost.replaceChildren(data.needs_answer.length
      ? panel(`Needs an answer (${data.needs_answer.length})`, asks.map((i) => renderAsk(document, i, on)),
        asks.length < data.needs_answer.length
          ? el('button', { type: 'button', className: 'btn btn--sm', text: `Show all ${data.needs_answer.length}`, onClick: () => { showAllAsks = true; draw(); } })
          : null)
      : '');
    stoppedHost.replaceChildren(data.stopped.length ? panel('Stopped projects', data.stopped.map((i) => renderStopped(document, i, on))) : '');
    drawFilters();
    drawList();
  }

  yearSel.addEventListener('change', () => {
    filters.year = yearSel.value;
    window.history.replaceState(null, '', `#/portfolio?year=${filters.year}`);
    load();
  });

  appEl.replaceChildren(
    el('div', { className: 'page-header' }, [
      el('div', {}, [
        el('h1', { className: 'page-title', text: 'Portfolio' }),
        el('p', { className: 'page-subtitle', text: 'What happened to every project you started. This history stays when old events, sessions and machines are removed.' }),
      ]),
      el('div', { className: 'actions' }, [yearSel, el('button', { type: 'button', className: 'btn btn--sm', text: 'Refresh', onClick: () => load() })]),
    ]),
    msgBox, countsHost, el('div', { className: 'pf-panels' }, [asksHost, stoppedHost, filterHost, listHost])
  );
  load();
  return () => {
    disposed = true;
  };
}

const RESOURCE_KINDS = [['hardware', 'Hardware'], ['local_model', 'Local model'], ['hosted_model', 'Hosted model'], ['cloud_cli', 'Cloud CLI'], ['api', 'API'], ['plan', 'Plan'], ['credit', 'Credit']];
const RESOURCE_STATUSES = [['available', 'Available'], ['in_use', 'In use'], ['exhausted', 'Exhausted'], ['unknown', 'Unknown']];

function toLocalInput(iso) {
  const d = iso ? new Date(iso) : null;
  if (!d || Number.isNaN(d.getTime())) return '';
  const p = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
}

function renderResources(query) {
  let disposed = false;
  let seq = 0; // newest request wins; older responses are dropped
  let filters = parseResourceFilters(query || {});
  const seen = { machine: new Set(), workspace: new Set(), harness: new Set() };
  const picked = []; // account ids ticked for merge, in tick order
  const msgBox = el('div');
  const filterHost = el('div');
  const summaryHost = el('div');
  const listHost = el('div');
  const subnav = renderSectionSubnav('fleet', '/resources');

  function setFilters(next, redraw = true) {
    filters = next;
    picked.length = 0; // ticked rows may be about to disappear
    const qs = resourceFiltersToQuery(filters);
    window.history.replaceState(null, '', `#/resources${qs ? `?${qs}` : ''}`);
    if (redraw) drawFilters();
    loadResources();
  }

  function drawFilters() {
    const select = (key, label, options) => {
      const opts = [['', label], ...options];
      if (filters[key] && !opts.some(([v]) => v === filters[key])) opts.push([filters[key], filters[key]]);
      const s = el('select', { className: 'select input--sm', 'aria-label': label }, opts.map(([v, t]) => el('option', { value: v, text: t })));
      s.value = filters[key];
      s.addEventListener('change', () => setFilters({ ...filters, [key]: s.value }));
      return s;
    };
    const names = (set) => [...set].sort().map((v) => [v, v]);
    const search = el('input', { type: 'search', className: 'input input--sm', 'aria-label': 'Search resources', placeholder: 'Search', value: filters.q });
    let t = null;
    search.addEventListener('input', () => {
      clearTimeout(t);
      t = setTimeout(() => { if (!disposed) setFilters({ ...filters, q: search.value.trim() }, false); }, 300);
    });
    const gone = el('input', { type: 'checkbox', checked: filters.gone === '1' });
    gone.addEventListener('change', () => setFilters({ ...filters, gone: gone.checked ? '1' : '' }));
    filterHost.replaceChildren(
      el('div', { className: 'res-filters' }, [
        select('kind', 'Type', RESOURCE_KINDS),
        select('machine', 'Machine', names(seen.machine)),
        select('workspace', 'Workspace', names(seen.workspace)),
        select('harness', 'Harness', names(seen.harness)),
        select('status', 'Status', RESOURCE_STATUSES),
        search,
        el('label', { className: 'res-filters__gone' }, [gone, ' Show gone']),
      ])
    );
  }

  function openEditDialog(r) {
    const err = el('div');
    const field = (label, input) => el('label', { className: 'field' }, [el('span', { className: 'field__label', text: label }), input]);
    const label = el('input', { className: 'input', value: r.label || '' });
    const limit = el('input', { className: 'input', value: r.limit_text || '' });
    const pct = el('input', { className: 'input', type: 'number', min: '0', max: '100', step: 'any', value: r.remaining_known ? r.remaining_pct : '' });
    const credits = el('input', { className: 'input', value: r.credits || '' });
    const reset = el('input', { className: 'input', type: 'datetime-local', value: toLocalInput(r.reset_at) });
    const body = el('form', { className: 'form' }, [
      err,
      field('Label', label),
      field('Limit', limit),
      field('Remaining % (leave blank if unknown)', pct),
      field('Credits', credits),
      field('Resets at', reset),
      el('p', { className: 'field__hint', text: 'A newer report from a machine replaces values you enter here.' }),
    ]);
    const save = async () => {
      const resetIso = reset.value ? new Date(reset.value).toISOString() : '';
      // An untouched datetime keeps the original string so it is not re-sent as a change.
      const resetVal = reset.value === toLocalInput(r.reset_at) ? (r.reset_at || '') : resetIso;
      try {
        await pb.send('/api/cote/resources/edit', {
          method: 'POST',
          body: resourceEditBody(r, { label: label.value, limit_text: limit.value, remaining_pct: pct.value, credits: credits.value, reset_at: resetVal }),
        });
        closeActiveModal();
        loadResources();
      } catch (e) {
        showAlert(err, 'error', errorMessage(e));
      }
    };
    body.addEventListener('submit', (ev) => { ev.preventDefault(); save(); });
    openModal(`Edit ${r.label || r.name || 'resource'}`, '', body, [
      el('button', { type: 'button', className: 'btn btn--sm', text: 'Cancel', onClick: closeActiveModal }),
      el('button', { type: 'button', className: 'btn btn--primary btn--sm', text: 'Save', onClick: save }),
    ]);
  }

  async function doMerge(from, into) {
    try {
      await pb.send('/api/cote/resources/merge', { method: 'POST', body: { from, into } });
      picked.length = 0;
      showAlert(msgBox, '', '');
      loadResources();
    } catch (e) {
      showAlert(msgBox, 'error', errorMessage(e));
    }
  }

  function accountRow(r, mergeBtn) {
    const row = renderResourceRow(document, r, { onEdit: openEditDialog });
    const tick = el('input', { type: 'checkbox', 'aria-label': `Select ${r.label || r.name} for merge`, checked: picked.includes(r.id) });
    tick.addEventListener('change', () => {
      const i = picked.indexOf(r.id);
      if (tick.checked && i < 0) picked.push(r.id);
      if (!tick.checked && i >= 0) picked.splice(i, 1);
      mergeBtn.disabled = picked.length !== 2;
    });
    row.prepend(tick);
    const from = Array.isArray(r.merged_from) ? r.merged_from : [];
    if (from.length) {
      row.appendChild(el('button', {
        type: 'button', className: 'btn btn--sm', text: `Undo merge (${from.length})`,
        onClick: async () => { for (const id of from) await doMerge(id, ''); },
      }));
    }
    return row;
  }

  function stat(value, label) {
    return el('div', { className: 'res-stat' }, [el('div', { className: 'res-stat__value', text: String(value || 0) }), el('div', { className: 'res-stat__label', text: label })]);
  }

  async function loadResources() {
    if (disposed) return;
    const my = ++seq;
    try {
      const qs = resourceFiltersToQuery(filters);
      const data = await pb.send(`/api/cote/resources${qs ? `?${qs}` : ''}`, { method: 'GET' });
      if (disposed || my !== seq) return;
      const accounts = Array.isArray(data && data.accounts) ? data.accounts : [];
      const machines = Array.isArray(data && data.machines) ? data.machines : [];
      const sum = (data && data.summary) || {};
      const shown = new Set(accounts.map((a) => a.id));
      for (let i = picked.length - 1; i >= 0; i--) if (!shown.has(picked[i])) picked.splice(i, 1);
      let grew = false;
      const note = (set, v) => { if (v && !set.has(v)) { set.add(v); grew = true; } };
      for (const m of machines) {
        note(seen.machine, m.label);
        (m.workspaces || []).forEach((w) => note(seen.workspace, w));
        (m.harnesses || []).forEach((h) => note(seen.harness, h));
      }
      if (grew) drawFilters();

      summaryHost.replaceChildren(
        el('div', { className: 'res-summary-grid' }, [
          stat(sum.machines_reporting, 'Machines reporting'),
          stat(sum.gpus, 'GPUs'),
          stat(sum.local_models, 'Local models'),
          stat(sum.hosted_models, 'Hosted models'),
          stat(sum.in_use, 'In use'),
          stat(sum.exhausted, 'Exhausted'),
          stat(sum.plans, 'Plans'),
        ])
      );

      if (!accounts.length && !machines.length) {
        const filtered = Object.values(filters).some((v) => v);
        listHost.replaceChildren(resourcesEmptyState(document, () => setFilters(parseResourceFilters({})), filtered));
        return;
      }
      const sections = [];
      if (accounts.length) {
        const mergeBtn = el('button', { type: 'button', className: 'btn btn--sm', text: 'These are the same plan', disabled: picked.length !== 2 });
        mergeBtn.addEventListener('click', () => { if (picked.length === 2) doMerge(picked[1], picked[0]); });
        sections.push(
          el('section', { className: 'panel panel--wide' }, [
            el('h2', { className: 'panel__title', text: 'Plans & credits' }),
            el('div', { className: 'res-merge' }, [mergeBtn, el('span', { className: 'field__hint', text: 'Tick two rows. The first one you tick is kept.' })]),
            ...accounts.map((r) => accountRow(r, mergeBtn)),
          ])
        );
      }
      for (const m of machines) {
        const meta = [(m.workspaces || []).join(', '), (m.harnesses || []).join(', ')].filter(Boolean).join(' · ');
        sections.push(
          el('section', { className: 'panel panel--wide' }, [
            el('h2', { className: 'panel__title', text: meta ? `${m.label} (${meta})` : String(m.label || '') }),
            ...(m.items || []).map((r) => renderResourceRow(document, r, { onEdit: openEditDialog })),
          ])
        );
      }
      listHost.replaceChildren(...sections);
    } catch (err) {
      if (disposed || my !== seq) return;
      showAlert(msgBox, 'error', `Failed to load resources: ${errorMessage(err)}`);
    }
  }

  appEl.replaceChildren(
    subnav,
    el('div', { className: 'page-header' }, [
      el('div', {}, [
        el('h1', { className: 'page-title', text: 'Resources' }),
        el('p', { className: 'page-subtitle', text: 'Hardware, local models, cloud CLIs, plans and credits across your machines. API keys and secrets stay on your machines.' }),
      ]),
      el('button', { type: 'button', className: 'btn btn--sm', text: 'Refresh', onClick: () => loadResources() }),
    ]),
    msgBox,
    filterHost,
    summaryHost,
    listHost
  );

  drawFilters();
  loadResources();
  return () => {
    disposed = true;
  };
}

function renderRoute() {
  if (typeof activeCleanup === 'function') {
    activeCleanup();
    activeCleanup = null;
  }

  const route = parseRoute();
  logDebug('route', `Navigate -> ${route.path}`, 'info');
  syncDebugPill();
  const isPublic = route.name === 'setup' || route.name === 'login';

  if (!isPublic && !pb.authStore.isValid) {
    if (route.name === 'console') keepReturn(sessionStorage, window.location.hash);
    setNavState('/login');
    if (window.location.hash !== '#/login') {
      window.location.hash = '#/login';
      return;
    }
    renderLogin();
    return;
  }

  const returnTo = isPublic ? '' : takeReturn(sessionStorage);
  if (returnTo && returnTo !== window.location.hash) {
    window.location.hash = returnTo;
    return;
  }

  setNavState(route.path);

  if (route.name === 'setup') {
    renderSetup(route.token);
  } else if (route.name === 'login') {
    renderLogin(route.query && route.query.qr ? route.query.qr : '');
  } else if (route.name === 'enroll') {
    renderEnroll(
      route.query && route.query.code ? route.query.code : '',
      route.query && route.query.workspaces ? route.query.workspaces : ''
    );
  } else if (route.name === 'project') {
    renderProject(route.id, route.query && route.query.tab ? route.query.tab : '');
  } else if (route.name === 'console') {
    renderConsole(route.query);
  } else if (route.name === 'nodes') {
    renderNodes();
  } else if (route.name === 'chat') {
    activeCleanup = renderChat(route.query && route.query.room ? route.query.room : '');
  } else if (route.name === 'portfolio') {
    activeCleanup = renderPortfolio(route.query);
  } else if (route.name === 'resources') {
    activeCleanup = renderResources(route.query);
  } else if (route.name === 'security') {
    renderSecurity();
  } else if (route.name === 'workspaces') {
    renderWorkspaces();
  } else if (route.name === 'doctor') {
    renderDoctor();
  } else if (route.name === 'help') {
    renderHelp();
  } else if (route.name === 'account') {
    activeCleanup = renderAccount(route.query && route.query.tab ? route.query.tab : '');
  } else {
    activeCleanup = renderBoard();
  }
}

for (const btn of signoutBtns) {
  btn.addEventListener('click', () => {
    pb.authStore.clear();
    window.location.hash = '#/login';
  });
}

let activeModalEl = null;

function closeActiveModal() {
  if (activeModalEl && activeModalEl.parentNode) {
    activeModalEl.parentNode.removeChild(activeModalEl);
  }
  activeModalEl = null;
}

function openModal(titleText, subtitleText, bodyNode, footerNodes = []) {
  closeActiveModal();
  const closeBtn = el('button', {
    type: 'button',
    className: 'btn btn--sm',
    'aria-label': 'Close dialog',
    text: '×',
    onClick: closeActiveModal,
  });
  const dialog = el(
    'div',
    {
      className: 'modal-dialog',
      role: 'dialog',
      'aria-modal': 'true',
      'aria-label': titleText,
      onClick: (ev) => ev.stopPropagation(),
    },
    [
      el('div', { className: 'modal-dialog__header' }, [
        el('div', {}, [
          el('h2', { className: 'modal-dialog__title', text: titleText }),
          subtitleText ? el('p', { className: 'page-subtitle', text: subtitleText }) : null,
        ]),
        closeBtn,
      ]),
      el('div', { className: 'modal-dialog__body' }, [bodyNode]),
      footerNodes.length > 0 ? el('div', { className: 'modal-dialog__footer' }, footerNodes) : null,
    ]
  );
  const backdrop = el(
    'div',
    {
      className: 'modal-backdrop',
      onClick: closeActiveModal,
    },
    [dialog]
  );
  document.body.appendChild(backdrop);
  activeModalEl = backdrop;
  closeBtn.focus();
}

function openShortcutsModal() {
  const rows = [
    { keys: ['/'], desc: 'Focus Board search bar' },
    { keys: ['g', 'b'], desc: 'Go to Board' },
    { keys: ['g', 'p'], desc: 'Go to Portfolio' },
    { keys: ['g', 'f'], desc: 'Go to Fleet (Nodes)' },
    { keys: ['g', 's'], desc: 'Go to System (Status & Debug)' },
    { keys: ['g', 'h'], desc: 'Go to Help & FAQ' },
    { keys: ['g', 'a'], desc: 'Go to Account' },
    { keys: ['?'], desc: 'Toggle this shortcuts dialog' },
    { keys: ['Esc'], desc: 'Close open dialog' },
  ];
  const list = el(
    'ul',
    { className: 'shortcuts-list' },
    rows.map((r) =>
      el('li', { className: 'shortcuts-list__row' }, [
        el('span', { text: r.desc }),
        el(
          'span',
          { className: 'shortcuts-list__keys' },
          r.keys.map((k) => el('kbd', { className: 'kbd', text: k }))
        ),
      ])
    )
  );
  openModal('Keyboard shortcuts', 'Quick navigation on desktop.', list, [
    el('button', {
      type: 'button',
      className: 'btn btn--sm',
      text: 'Start interactive tour',
      onClick: () => openTourModal(null),
    }),
    el('button', {
      type: 'button',
      className: 'btn btn--primary btn--sm',
      text: 'Done',
      onClick: closeActiveModal,
    }),
  ]);
}

async function openTourModal(initialStatus = null) {
  let status = initialStatus;
  if (!status && pb.authStore.isValid) {
    status = await pb.send('/api/cote/status', { method: 'GET' }).catch(() => null);
  }
  const prog = evaluateTourProgress(status, Boolean(hubSigningInfo && hubSigningInfo.enabled));
  let stepIdx = 0;
  let scenario = 'single';
  const hubOrigin = window.location.origin;

  const pillsHost = el('div', { className: 'tour-steps' });
  const contentHost = el('div', { className: 'tour-content' });
  const stepCounterEl = el('span', { className: 'field__hint' });
  const backBtn = el('button', { type: 'button', className: 'btn btn--sm', text: 'Back' });
  const skipBtn = el('button', {
    type: 'button',
    className: 'btn btn--sm',
    text: 'Dismiss tour',
    onClick: () => {
      try {
        localStorage.setItem(TOUR_DISMISSED_KEY, '1');
      } catch (_) {
        // ignore
      }
      closeActiveModal();
    },
  });
  const nextBtn = el('button', { type: 'button', className: 'btn btn--primary btn--sm', text: 'Next' });

  function stepDone(id) {
    if (id === 'connect') return prog.hasNodes;
    if (id === 'register') return prog.hasProjects;
    if (id === 'control') return prog.hasSigning;
    return false;
  }

  function renderStep() {
    const step = TOUR_STEPS[stepIdx];
    stepCounterEl.textContent = `Step ${stepIdx + 1} of ${TOUR_STEPS.length}`;
    backBtn.disabled = stepIdx === 0;
    nextBtn.textContent = stepIdx === TOUR_STEPS.length - 1 ? 'Finish' : 'Next';

    pillsHost.replaceChildren(
      ...TOUR_STEPS.map((s, idx) => {
        const done = stepDone(s.id);
        const cls = [
          'tour-step-pill',
          idx === stepIdx ? 'tour-step-pill--active' : '',
          done ? 'tour-step-pill--done' : '',
        ]
          .filter(Boolean)
          .join(' ');
        return el('button', {
          type: 'button',
          className: cls,
          text: done ? `✓ ${s.label}` : s.label,
          onClick: () => {
            stepIdx = idx;
            renderStep();
          },
        });
      })
    );

    if (step.id === 'welcome') {
      contentHost.replaceChildren(
        el('h3', { className: 'panel__title', text: 'Welcome to AgentCote' }),
        el('p', {
          className: 'faq-item__answer',
          text: 'AgentCote gives you one live board for Claude Code, Antigravity, and Codex across your laptop, desktop, GPU servers, and cloud sandboxes — including local models (Ollama, vLLM, LM Studio) where vendor remote-control apps do not work.',
        }),
        el('ul', { className: 'tour-bullets' }, [
          el('li', { text: 'Board: live SSE updates (~1s) for Working, Needs you, Idle, and Stale sessions.' }),
          el('li', { text: 'Fleet: enroll machines, manage harnesses, configure workspaces (1–60 min status interval; default 5 min), and see resources and plan limits.' }),
          el('li', { text: 'Portfolio: what happened to every project you started.' }),
          el('li', { text: 'Chat (beta): opt-in rooms, notes and claims shared between sessions.' }),
          el('li', { text: 'System: hub readiness, Security overview, Debugging Mode, and searchable Help & FAQ.' }),
          el('li', { text: 'Account: 7-day sessions, 1-scan Mobile QR login, Ed25519 control signing, webhooks, and PWA updates.' }),
        ])
      );
    } else if (step.id === 'connect') {
      const scenarios = [
        {
          id: 'single',
          label: 'Single Host',
          note: 'Install via Homebrew (macOS/Linux) or build from source, then enroll your harness once:',
          cmds: [
            'brew install fivationhq/tap/cote',
            `cote init --url ${hubOrigin} --harness claude-code`,
          ],
        },
        {
          id: 'multi',
          label: 'Multiple Harnesses',
          note: 'Run cote init once per harness on the same machine — they share rules.yaml and report to the same board:',
          cmds: [
            `cote init --url ${hubOrigin} --harness claude-code`,
            `cote init --url ${hubOrigin} --harness antigravity`,
            `cote init --url ${hubOrigin} --harness codex`,
          ],
        },
        {
          id: 'local',
          label: 'Local Models',
          note: 'Works identically with Claude Code or Codex backed by Ollama, vLLM, LM Studio, or custom proxies — zero vendor account required:',
          cmds: [
            `cote init --url ${hubOrigin} --harness claude-code`,
            'cote doctor --smoke',
          ],
        },
        {
          id: 'vps',
          label: 'VPS / Cloud Token',
          note: 'For headless Linux/GPU servers or ephemeral cloud containers without Keychain, mint a revocable node token on Fleet → Enroll:',
          cmds: [
            `export COTE_HUB_URL=${hubOrigin}`,
            'export COTE_NODE_TOKEN=<paste-token-from-enroll>',
          ],
        },
      ];
      const activeScen = scenarios.find((s) => s.id === scenario) || scenarios[0];
      contentHost.replaceChildren(
        el('h3', {
          className: 'panel__title',
          text: prog.hasNodes
            ? 'Machine connected ✓ (add more anytime)'
            : 'Connect your first machine & harness',
        }),
        el(
          'div',
          { className: 'tabs tour-scenario-tabs' },
          scenarios.map((sc) =>
            el('button', {
              type: 'button',
              className: sc.id === activeScen.id ? 'tab tab--active' : 'tab',
              text: sc.label,
              onClick: () => {
                scenario = sc.id;
                renderStep();
              },
            })
          )
        ),
        el('p', { className: 'faq-item__answer', text: activeScen.note }),
        ...activeScen.cmds.map((c) => createCommandBlock(c)),
        el('div', { className: 'actions', style: { marginTop: '10px' } }, [
          el('a', {
            className: 'btn btn--primary btn--sm',
            href: '#/enroll',
            text: 'Open Fleet → Enroll',
            onClick: closeActiveModal,
          }),
        ])
      );
    } else if (step.id === 'register') {
      contentHost.replaceChildren(
        el('h3', {
          className: 'panel__title',
          text: prog.hasProjects
            ? 'Projects registered ✓'
            : 'Register your first project',
        }),
        el('p', {
          className: 'faq-item__answer',
          text: 'Inside any repository, register it once with cote add (or scan a folder of repos in bulk). In Claude Code, run /reload-plugins in already-open sessions so hooks activate.',
        }),
        createCommandBlock('cote add --title "Demo API" --goal "Ship v1 endpoints" --status "Starting"'),
        createCommandBlock('cote scan --register ~/code'),
        createCommandBlock('cote rules add --match "github.com/acme/*" --workspace Acme')
      );
    } else if (step.id === 'mobile') {
      contentHost.replaceChildren(
        el('h3', { className: 'panel__title', text: 'Pair your phone (1-scan QR + PWA)' }),
        el('p', {
          className: 'faq-item__answer',
          text: 'Open Account → Session & Mobile to generate a 90-second QR code (or 8-character code for iPhone/iPad Home Screen PWAs). No password or MFA typing on mobile, and owner sessions stay signed in for 7 days.',
        }),
        el('div', { className: 'actions', style: { marginTop: '10px' } }, [
          el('a', {
            className: 'btn btn--primary btn--sm',
            href: '#/account?tab=session',
            text: 'Open Mobile QR Login',
            onClick: closeActiveModal,
          }),
          el('a', {
            className: 'btn btn--sm',
            href: '#/account?tab=app',
            text: 'Install & App Updates',
            onClick: closeActiveModal,
          }),
        ])
      );
    } else if (step.id === 'explore') {
      contentHost.replaceChildren(
        el('h3', { className: 'panel__title', text: 'More to explore' }),
        el('p', { className: 'faq-item__answer', text: 'Once sessions are reporting, these pages help you plan and look back:' }),
        el(
          'ul',
          { className: 'tour-bullets' },
          TOUR_EXPLORE.map((e) =>
            el('li', {}, [
              el('a', { href: e.route, text: e.label, onClick: closeActiveModal }),
              el('span', { text: `: ${e.text}` }),
            ])
          )
        )
      );
    } else {
      contentHost.replaceChildren(
        el('h3', {
          className: 'panel__title',
          text: prog.hasSigning
            ? 'Opt-in control & Ed25519 signing enabled ✓'
            : 'Opt-in control & Ed25519 signed steering',
        }),
        el('p', {
          className: 'faq-item__answer',
          text: 'Machines enroll in read-only monitor mode by default. To send answers and instructions from the dashboard or a terminal (waking idle Claude Code sessions in ~1 second), enable control mode locally and optionally require client-side Ed25519 signatures. With cote console open, a Claude Code session that waits at a question gets your answer at once:',
        }),
        createCommandBlock('cote mode set control'),
        createCommandBlock('cote trust --require-signed'),
        el('div', { className: 'actions', style: { marginTop: '10px' } }, [
          el('a', {
            className: 'btn btn--primary btn--sm',
            href: '#/account?tab=security',
            text: 'Configure Ed25519 Signing',
            onClick: closeActiveModal,
          }),
        ])
      );
    }
  }

  backBtn.addEventListener('click', () => {
    if (stepIdx > 0) {
      stepIdx -= 1;
      renderStep();
    }
  });
  nextBtn.addEventListener('click', () => {
    if (stepIdx < TOUR_STEPS.length - 1) {
      stepIdx += 1;
      renderStep();
    } else {
      try {
        localStorage.setItem(TOUR_DISMISSED_KEY, '1');
      } catch (_) {
        // ignore
      }
      closeActiveModal();
    }
  });

  renderStep();
  const body = el('div', { className: 'tour-body' }, [pillsHost, contentHost]);
  openModal('Quick Tour & Setup Guide', 'Re-open anytime from System → Help & FAQ.', body, [
    stepCounterEl,
    el('div', { className: 'actions' }, [skipBtn, backBtn, nextBtn]),
  ]);
}

let pendingGoPrefixAt = 0;

document.addEventListener('keydown', (ev) => {
  if (ev.key === 'Escape' && activeModalEl) {
    ev.preventDefault();
    closeActiveModal();
    return;
  }
  if (!pb.authStore.isValid) return;
  if (ev.metaKey || ev.ctrlKey || ev.altKey) return;
  const target = ev.target;
  const tag = target && target.tagName ? target.tagName.toLowerCase() : '';
  if (
    tag === 'input' ||
    tag === 'textarea' ||
    tag === 'select' ||
    (target && target.isContentEditable)
  ) {
    return;
  }

  const now = Date.now();
  if (pendingGoPrefixAt && now - pendingGoPrefixAt <= 800) {
    pendingGoPrefixAt = 0;
    const key = String(ev.key || '').toLowerCase();
    const map = {
      b: '#/',
      p: '#/portfolio',
      c: '#/chat',
      f: '#/nodes',
      r: '#/resources',
      s: '#/doctor',
      h: '#/help',
      a: '#/account',
    };
    if (map[key]) {
      ev.preventDefault();
      closeActiveModal();
      window.location.hash = map[key];
      return;
    }
  }

  if (ev.key === '/') {
    const searchEl = document.querySelector('.board-filters input[type="search"]');
    if (searchEl) {
      ev.preventDefault();
      searchEl.focus();
    }
  } else if (ev.key === '?') {
    ev.preventDefault();
    if (activeModalEl) {
      closeActiveModal();
    } else {
      openShortcutsModal();
    }
  } else if (ev.key === 'g' || ev.key === 'G') {
    pendingGoPrefixAt = now;
  }
});

window.addEventListener('hashchange', renderRoute);
renderRoute();
