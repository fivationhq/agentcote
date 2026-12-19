// Sign-in page for `cote console`: approve in the browser, then send a
// single-use code back to the console, which listens on this computer only.

const RETURN_KEY = 'cote_return_to';
const RETURN_MAX_AGE_MS = 10 * 60 * 1000;
const TOKEN = /^[A-Za-z0-9_-]{16,64}$/;

export function parseConsoleLink(query) {
  const { port, state, challenge } = query || {};
  if (!/^[0-9]{4,5}$/.test(String(port || ''))) return null;
  const n = Number(port);
  if (n < 1024 || n > 65535) return null;
  if (!TOKEN.test(String(state || '')) || !TOKEN.test(String(challenge || ''))) return null;
  return { port: n, state: String(state), challenge: String(challenge) };
}

// The host is fixed here and never read from the link.
export function callbackURL(link, code) {
  return `http://127.0.0.1:${link.port}/callback?${new URLSearchParams({ code: String(code), state: link.state })}`;
}

// The same code the terminal shows.
export async function matchCode(challenge) {
  const sum = new Uint8Array(await globalThis.crypto.subtle.digest('SHA-256', new TextEncoder().encode(challenge)));
  const hex = [...sum.slice(0, 3)].map((b) => b.toString(16).padStart(2, '0')).join('').toUpperCase();
  return `${hex.slice(0, 3)}-${hex.slice(3)}`;
}

// Signing in must not lose the link. It is kept once, for ten minutes, for this page only.
export function keepReturn(storage, hash, now = Date.now()) {
  try {
    storage.setItem(RETURN_KEY, JSON.stringify({ hash, at: now }));
  } catch (_) {
    // storage is off: the owner starts cote console again
  }
}

export function takeReturn(storage, now = Date.now()) {
  try {
    const saved = JSON.parse(storage.getItem(RETURN_KEY) || 'null');
    storage.removeItem(RETURN_KEY);
    if (saved && String(saved.hash).startsWith('#/console?') && now - saved.at <= RETURN_MAX_AGE_MS) return String(saved.hash);
  } catch (_) {
    // nothing usable was saved
  }
  return '';
}

export function renderConsoleLogin(doc, link, match, { onApprove } = {}) {
  const make = (tag, className, text) => {
    const node = doc.createElement(tag);
    if (className) node.className = className;
    if (text) node.textContent = text;
    return node;
  };
  const card = make('section', 'panel');
  if (!link) {
    card.append(
      make('h1', 'page-title', 'Sign in the console'),
      make('p', '', 'This sign-in link is not valid. Start cote console again.')
    );
    return card;
  }
  const approve = make('button', 'btn btn--primary', 'Approve');
  approve.type = 'button';
  approve.addEventListener('click', () => {
    approve.disabled = true;
    onApprove(approve);
  });
  const cancel = make('a', 'btn', 'Cancel');
  cancel.setAttribute('href', '#/');
  const code = make('p', 'console-code', match);
  const actions = make('div', 'actions');
  actions.append(approve, cancel);
  card.append(
    make('h1', 'page-title', 'Sign in the console on this computer?'),
    make(
      'p',
      '',
      'Approve only if you just started cote console yourself. It can do what you can do here. Check that your terminal shows the same code:'
    ),
    code,
    actions
  );
  return card;
}
