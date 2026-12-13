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
} from './board.js';

const pb = new PocketBase(window.location.origin);
const FOCUS_KEY = 'cote.focus';
const PWA_DISMISS_KEY = 'cote.pwa.dismissed';
let deferredInstallPrompt = null;
const pwaListeners = new Set();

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

if ('serviceWorker' in navigator) {
  window.addEventListener('load', () => {
    navigator.serviceWorker.register('./sw.js').catch(() => {});
  });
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

const appEl = document.getElementById('app');
const topbarEl = document.getElementById('topbar');
const signoutBtn = document.getElementById('signout-btn');

let activeCleanup = null;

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

function setNavState(routePath) {
  const isPublic = routePath === '/login' || routePath.startsWith('/setup/');
  topbarEl.hidden = isPublic || !pb.authStore.isValid;
  const links = topbarEl.querySelectorAll('.nav-link[data-route]');
  for (const link of links) {
    const target = link.getAttribute('data-route');
    if (target === routePath) {
      link.classList.add('nav-link--active');
    } else {
      link.classList.remove('nav-link--active');
    }
  }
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
  if (path === '/nodes') {
    return { name: 'nodes', path, query };
  }
  if (path === '/workspaces') {
    return { name: 'workspaces', path, query };
  }
  if (path === '/doctor') {
    return { name: 'doctor', path, query };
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

function renderLogin() {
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
        el('div', { className: 'actions' }, [submitBtn]),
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
      text: 'Sign in with your owner password (plus authenticator or email code when MFA is enabled).',
    }),
    msgBox,
    formHost,
  ]);
  appEl.replaceChildren(panel);
}

function renderBoard() {
  const bannerBox = el('div');
  const installBannerBox = el('div');
  const msgBox = el('div');
  const tabsEl = el('div', { className: 'tabs', role: 'tablist', 'aria-label': 'Workspace focus' });
  const boardEl = el('div', { className: 'board' });
  const idleProjectsEl = el('section', { className: 'idle-projects', hidden: true });
  const archivedProjectsEl = el('section', { className: 'archived-projects', hidden: true });

  let workspaces = [];
  let enrichedSessions = [];
  let allProjects = [];
  let activeFocus = localStorage.getItem(FOCUS_KEY) || '';
  let showArchived = false;
  let refreshTimer = null;
  let disposed = false;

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

  function drawColumns() {
    const grouped = columns(enrichedSessions, { workspace: activeFocus || undefined });
    const colEls = [];

    const cardActions = {
      onAnswer: async (payload, btn, inputEl) => {
        try {
          await pb.send('/api/cote/message', { method: 'POST', body: payload });
          if (inputEl) inputEl.value = '';
          showAlert(msgBox, 'success', 'Reply queued for the agent.');
          await loadBoardData();
        } catch (err) {
          showAlert(msgBox, 'error', `Reply failed: ${errorMessage(err)}`);
          if (btn) btn.disabled = false;
        }
      },
      onSend: async (payload, btn, inputEl) => {
        try {
          await pb.send('/api/cote/message', { method: 'POST', body: payload });
          if (inputEl) inputEl.value = '';
          showAlert(
            msgBox,
            'success',
            payload.kind === 'stop'
              ? 'Wrap-up request queued for the agent.'
              : 'Instruction queued for the agent.'
          );
          await loadBoardData();
        } catch (err) {
          showAlert(msgBox, 'error', `Send failed: ${errorMessage(err)}`);
          if (btn) btn.disabled = false;
        }
      },
      onEditMessage: async (messageId, newBody, btn) => {
        try {
          await pb.send('/api/cote/message/update', {
            method: 'POST',
            body: { message_id: messageId, body: newBody },
          });
          showAlert(msgBox, 'success', 'Queued message updated.');
          await loadBoardData();
        } catch (err) {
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
          showAlert(msgBox, 'error', `Cancel failed: ${errorMessage(err)}`);
          if (btn) btn.disabled = false;
        }
      },
    };

    for (const def of COLUMN_DEFS) {
      const list = grouped[def.key] || [];
      const header = el('div', { className: 'column__header' }, [
        el('h2', { className: 'column__title' }, [
          el('span', { className: `column__dot column__dot--${def.key}` }),
          el('span', { text: def.label }),
        ]),
        el('span', { className: 'column__count', text: String(list.length) }),
      ]);

      const children = [header];
      if (list.length === 0) {
        children.push(el('p', { className: 'column__empty', text: 'None' }));
      } else {
        for (const s of list) {
          children.push(renderCard(document, s, cardActions));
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
      list.map((p) => renderIdleProjectCard(document, p))
    );
    idleProjectsEl.replaceChildren(header, grid);
  }

  function drawArchivedProjects() {
    const list = archivedProjects(allProjects, {
      workspace: activeFocus || undefined,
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
        pb.collection('requests').getFullList({ filter: 'status = "open"' }),
        pb.collection('projects').getFullList({
          expand: 'workspace',
          sort: 'title',
        }),
        pb
          .collection('messages')
          .getList(1, 200, { sort: '-seq' })
          .catch(() => ({ items: [] })),
        pb.send('/api/cote/status', { method: 'GET' }).catch(() => null),
      ]);
      if (disposed) return;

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
          messages: msgsBySession.get(s.id) || [],
        };
      });

      drawSetupBanner(status);
      showAlert(msgBox, '', '');
      drawTabs();
      drawColumns();
      drawIdleProjects();
      drawArchivedProjects();
    } catch (err) {
      if (disposed) return;
      if (err && err.status === 401) {
        pb.authStore.clear();
        window.location.hash = '#/login';
        return;
      }
      showAlert(msgBox, 'error', `Could not load board: ${errorMessage(err)}`);
    }
  }

  function scheduleRefresh() {
    if (disposed) return;
    if (refreshTimer) clearTimeout(refreshTimer);
    refreshTimer = setTimeout(() => {
      refreshTimer = null;
      loadBoardData();
    }, 200);
  }

  const refreshBtn = el('button', {
    type: 'button',
    className: 'btn',
    text: 'Refresh',
    onClick: () => loadBoardData(),
  });

  const header = el('div', { className: 'page-header' }, [
    el('h1', { className: 'page-title', text: 'Sessions' }),
    refreshBtn,
  ]);

  appEl.replaceChildren(
    header,
    bannerBox,
    installBannerBox,
    msgBox,
    tabsEl,
    boardEl,
    idleProjectsEl,
    archivedProjectsEl
  );
  drawInstallBanner();
  pwaListeners.add(drawInstallBanner);
  loadBoardData();

  pb.collection('sessions').subscribe('*', scheduleRefresh).catch(() => {});
  pb.collection('requests').subscribe('*', scheduleRefresh).catch(() => {});
  pb.collection('projects').subscribe('*', scheduleRefresh).catch(() => {});
  pb.collection('messages').subscribe('*', scheduleRefresh).catch(() => {});

  return () => {
    disposed = true;
    pwaListeners.delete(drawInstallBanner);
    if (refreshTimer) clearTimeout(refreshTimer);
    pb.collection('sessions').unsubscribe('*').catch(() => {});
    pb.collection('requests').unsubscribe('*').catch(() => {});
    pb.collection('projects').unsubscribe('*').catch(() => {});
    pb.collection('messages').unsubscribe('*').catch(() => {});
  };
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
  appEl.replaceChildren(connectPanel, registerPanel, cloudPanel);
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

  appEl.replaceChildren(panel);
  loadStatus();
}

function renderProject(projectId) {
  const msgBox = el('div');
  const overviewHost = el('div');
  const host = el('div');
  const sessionsHost = el('div');
  const timelineHost = el('div');

  const safeFilterId = String(projectId).replace(/["\\]/g, '');
  let timelineFilter = 'updates';
  let lastTimelineItems = [];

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

    const overviewChildren = [
      el('div', { className: 'project-overview__top' }, [
        el('div', { className: 'project-overview__title-row' }, [
          el('h1', { className: 'page-title', text: proj.title || 'Untitled project' }),
          ...badges,
        ]),
        el('a', { className: 'btn btn--sm', href: '#/', text: 'Back to board' }),
      ]),
      proj.key ? el('div', { className: 'project-overview__key', text: proj.key }) : null,
      proj.goal ? el('p', { className: 'project-overview__goal', text: proj.goal }) : null,
      proj.status ? el('p', { className: 'project-overview__status', text: proj.status }) : null,
    ];

    overviewHost.replaceChildren(
      el('section', { className: 'panel panel--wide' }, overviewChildren)
    );
  }

  function renderTimelineSection() {
    const allItems = lastTimelineItems;
    const updatesItems = filterTimeline(allItems, 'updates');
    const effectiveFilter =
      timelineFilter === 'updates' && updatesItems.length === 0 && allItems.length > 0
        ? 'all'
        : timelineFilter;
    const visible = effectiveFilter === 'updates' ? updatesItems : allItems;

    const toolbar = el('div', { className: 'timeline__toolbar' }, [
      el('h2', { className: 'page-title', text: 'Update & Event History' }),
      allItems.length > 0
        ? el('div', { className: 'actions' }, [
            el('button', {
              type: 'button',
              className: `btn btn--sm ${effectiveFilter === 'updates' ? 'btn--primary' : ''}`,
              text: `Updates & messages (${updatesItems.length})`,
              onClick: () => {
                timelineFilter = 'updates';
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
                !isEnded
                  ? el('button', {
                      type: 'button',
                      className: 'btn btn--sm btn--danger',
                      text: 'End session',
                      onClick: async (ev) => {
                        ev.currentTarget.disabled = true;
                        try {
                          await pb.send('/api/cote/session/end', {
                            method: 'POST',
                            body: { session_id: s.id },
                          });
                          showAlert(sessMsgBox, 'success', 'Session ended.');
                          await loadSessionsAndTimeline();
                        } catch (err) {
                          showAlert(sessMsgBox, 'error', `End session failed: ${errorMessage(err)}`);
                          ev.currentTarget.disabled = false;
                        }
                      },
                    })
                  : null,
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
                    await pb.send('/api/cote/message', {
                      method: 'POST',
                      body: { session_id: s.id, kind: 'instruct', body: text },
                    });
                    instrInput.value = '';
                    showAlert(sessMsgBox, 'success', 'Instruction queued.');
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
              onEditMessage: async (messageId, newBody, btn) => {
                try {
                  await pb.send('/api/cote/message/update', {
                    method: 'POST',
                    body: { message_id: messageId, body: newBody },
                  });
                  showAlert(sessMsgBox, 'success', 'Queued message updated.');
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
      lastTimelineItems = mergeTimeline(
        (evPage && evPage.items) || [],
        (msgPage && msgPage.items) || [],
        sessionsById
      );
      renderTimelineSection();
    } catch (err) {
      showAlert(msgBox, 'error', `Failed to load project history: ${errorMessage(err)}`);
    }
  }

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
        min: '5',
        max: '60',
        placeholder: 'Default (workspace or 5)',
        value: proj.status_interval_min ? String(proj.status_interval_min) : '',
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
        text: 'Confirm delete & wipe history',
        onClick: async () => {
          confirmDeleteBtn.disabled = true;
          try {
            await pb.send('/api/cote/project/delete', {
              method: 'POST',
              body: { project_id: proj.id },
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
        confirmDeleteBtn,
        cancelDeleteBtn
      );

      const unregisterHint = el('p', { className: 'field__hint' }, [
        el('span', {
          text: 'Archive ends active sessions, ignores future hook events, and keeps history (re-open anytime from "Show archived" on the board). To also silence local hooks on your machine, run ',
        }),
        el('code', { text: 'cote remove' }),
        el('span', {
          text: ' in the repo. Delete permanently wipes the project and its entire history.',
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
            const payload = {
              title: titleInput.value.trim(),
              goal: goalInput.value,
              status: statusInput.value,
              env: envSelect.value,
              status_interval_min: rawInterval === '' ? null : Number(rawInterval),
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
            el('span', { className: 'field__label', text: 'Status interval (minutes, 5–60)' }),
            intervalInput,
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

      host.replaceChildren(form);
    } catch (err) {
      showAlert(msgBox, 'error', `Failed to load project: ${errorMessage(err)}`);
    }
  }

  const settingsPanel = el('section', { className: 'panel panel--wide' }, [
    el('h2', { className: 'page-title', text: 'Project settings' }),
    msgBox,
    host,
  ]);
  appEl.replaceChildren(overviewHost, sessionsHost, timelineHost, settingsPanel);
  loadProject();
  loadSessionsAndTimeline();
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

  const panel = el('section', { className: 'panel panel--wide' }, [
    el('div', { className: 'page-header' }, [
      el('h1', { className: 'page-title', text: 'Enrolled nodes' }),
      el('a', { className: 'btn btn--primary', href: '#/enroll', text: 'Enroll node' }),
    ]),
    msgBox,
    listEl,
  ]);
  appEl.replaceChildren(panel);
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
    min: '5',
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
          min: '5',
          max: '60',
          value: String(ws.status_interval_min || 5),
          'aria-label': 'Status interval in minutes',
        });
        const saveBtn = el('button', {
          type: 'submit',
          className: 'btn',
          text: 'Save',
        });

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
          [nameInput, colorInput, intervalInput, saveBtn]
        );

        return el('div', { className: 'list-item' }, [form]);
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
      text: 'Create or rename workspaces and set their default status reminder interval (5–60 min).',
    }),
    msgBox,
    el('div', { className: 'list-item', style: { marginBottom: '16px' } }, [createForm]),
    listEl,
  ]);
  appEl.replaceChildren(panel);
  loadWorkspaces();
}

function renderAccount() {
  const pageMsg = el('div');
  const summaryHost = el('div');
  const passwordHost = el('div');
  const totpHost = el('div');
  const recoveryHost = el('div');

  let accountData = null;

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
      ]),
    ]);
    summaryHost.replaceChildren(card);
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

  const pwaHost = el('div');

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
    pwaHost.replaceChildren(el('section', { className: 'panel panel--wide' }, children));
  }

  async function initAccountPage() {
    drawPwaCard();
    await refreshAccountSummary();
    if (!accountData) return;
    drawPasswordCard();
    drawTotpCard();
    drawRecoveryCard();
  }

  appEl.replaceChildren(pageMsg, summaryHost, passwordHost, totpHost, recoveryHost, pwaHost);
  initAccountPage();
}

function renderRoute() {
  if (typeof activeCleanup === 'function') {
    activeCleanup();
    activeCleanup = null;
  }

  const route = parseRoute();
  const isPublic = route.name === 'setup' || route.name === 'login';

  if (!isPublic && !pb.authStore.isValid) {
    setNavState('/login');
    if (window.location.hash !== '#/login') {
      window.location.hash = '#/login';
      return;
    }
    renderLogin();
    return;
  }

  setNavState(route.path);

  if (route.name === 'setup') {
    renderSetup(route.token);
  } else if (route.name === 'login') {
    renderLogin();
  } else if (route.name === 'enroll') {
    renderEnroll(
      route.query && route.query.code ? route.query.code : '',
      route.query && route.query.workspaces ? route.query.workspaces : ''
    );
  } else if (route.name === 'project') {
    renderProject(route.id);
  } else if (route.name === 'nodes') {
    renderNodes();
  } else if (route.name === 'workspaces') {
    renderWorkspaces();
  } else if (route.name === 'doctor') {
    renderDoctor();
  } else if (route.name === 'account') {
    renderAccount();
  } else {
    activeCleanup = renderBoard();
  }
}

signoutBtn.addEventListener('click', () => {
  pb.authStore.clear();
  window.location.hash = '#/login';
});

window.addEventListener('hashchange', renderRoute);
renderRoute();
