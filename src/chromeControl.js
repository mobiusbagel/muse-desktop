// Chrome control for the Local Bridge (`chrome.*`, 0.7.0).
//
// Muse can drive a DEDICATED Google Chrome profile on this PC via
// the Chrome DevTools Protocol (CDP). Ruled 2026-11-03: a
// dedicated profile (chosen over an extension inside the user's
// real Chrome and over general mouse/keyboard input control). The
// two standing rules: the controlled window stays VISIBLE on the
// desktop (never headless, never hidden — the user can watch and
// take over at any time), and sign-in codes / 2FA stay the user's
// to type.
//
// The profile lives at <userData>/chrome-profile — persistent
// across app updates, completely separate from the user's everyday
// Chrome. Sites are signed into there deliberately, once each.
//
// The control channel: Chrome is launched with
// --remote-debugging-address=127.0.0.1 and --remote-debugging-port=0
// (OS-assigned). The debug port is LOOPBACK ONLY, always — it is
// never bound to the tailnet or LAN. The Bridge (token +
// permissions.json + audit log) is the only door in; this module
// speaks CDP to Chrome on the app's side of that door.
//
// Electron-free by design (same injection pattern as rpc.js /
// screenCapture.js): process spawn, HTTP, and the WebSocket are
// injected, so the module — validation, launch arguments, the CDP
// client, the snapshot contract — is unit-testable in plain Node
// with fakes. main.js wires the real ones (child_process.spawn,
// http, the global WebSocket).
//
// Method contract (params -> result):
//   chrome.launch   { url? }            -> status object
//   chrome.status   {}                  -> status object
//   chrome.close    {}                  -> { closed: true }
//   chrome.tabs     { action: 'list' | 'open' | 'activate' | 'close',
//                     url?, targetId? } -> { tabs, activeTargetId }
//   chrome.navigate { url } |
//                   { action: 'back' | 'forward' | 'reload' }
//                                       -> { url, title, loaded }
//   chrome.snapshot { screenshot? }     -> { url, title, text,
//                     elements, truncated, screenshot? }
//   chrome.click    { id } | { selector } -> { clicked, url }
//   chrome.type     { id | selector, text, clear? } -> { typed, chars }
//   chrome.press    { key, modifiers? } -> { pressed }
//   chrome.eval     { expression }      -> { result } (serialized)
//
// Element references come from chrome.snapshot: every interactive
// element gets a stable-for-this-page id ("e3") recorded in a
// data-muse-id attribute. Actions resolve the id (or a raw CSS
// selector) fresh at call time; a stale id fails cleanly with
// element_not_found — take a new snapshot.
//
// Errors are ChromeControlError with a stable `.code`; rpc.js maps
// them onto RpcError so the client sees the usual error shape.
'use strict';

const fs = require('fs');
const path = require('path');

const ELEMENT_ID_ATTR = 'data-muse-id';
const MAX_SNAPSHOT_ELEMENTS = 300;
const MAX_PAGE_TEXT_CHARS = 20_000;
const MAX_EVAL_RESULT_CHARS = 64 * 1024;
const DEFAULT_LAUNCH_WAIT_MS = 20_000;
const DEFAULT_NAVIGATE_WAIT_MS = 20_000;
const DEFAULT_COMMAND_TIMEOUT_MS = 30_000;
const PORT_POLL_INTERVAL_MS = 200;
// chrome.type's prompt detail shows the text (the user approves what
// will be typed); the audit summary never carries it — chars only.
const AUDIT_EXPRESSION_CAP_CHARS = 500;

class ChromeControlError extends Error {
  constructor(code, message) {
    super(message);
    this.name = 'ChromeControlError';
    this.code = code;
  }
}

function invalidParams(message) {
  return new ChromeControlError('invalid_params', message);
}

function notRunning() {
  return new ChromeControlError(
    'not_running',
    'The controlled Chrome is not running. Call chrome.launch first.',
  );
}

// ---------------------------------------------------------------------------
// Parameter validation (called by rpc.js BEFORE the permission gate,
// like screen.capture: the prompt displays the validated values)
// ---------------------------------------------------------------------------

function assertHttpUrl(value, what) {
  if (typeof value !== 'string' || value.trim() === '') {
    throw invalidParams(`${what} requires a non-empty string URL.`);
  }
  let parsed;
  try {
    parsed = new URL(value);
  } catch {
    throw invalidParams(`${what} URL does not parse: ${value}`);
  }
  if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:' && value !== 'about:blank') {
    throw invalidParams(`${what} only allows http(s) URLs, got: ${value}`);
  }
  return value;
}

function validateLaunchParams(params = {}) {
  const out = {};
  if (params.url !== undefined) out.url = assertHttpUrl(params.url, 'chrome.launch');
  return out;
}

const TAB_ACTIONS = new Set(['list', 'open', 'activate', 'close']);
function validateTabsParams(params = {}) {
  const action = params.action === undefined ? 'list' : params.action;
  if (!TAB_ACTIONS.has(action)) {
    throw invalidParams(`chrome.tabs "action" must be one of: list, open, activate, close.`);
  }
  const out = { action };
  if (action === 'open') out.url = assertHttpUrl(params.url, 'chrome.tabs open');
  if (action === 'activate' || action === 'close') {
    if (typeof params.targetId !== 'string' || params.targetId === '') {
      throw invalidParams(`chrome.tabs ${action} requires a "targetId" from a tab list.`);
    }
    out.targetId = params.targetId;
  }
  return out;
}

const NAVIGATE_ACTIONS = new Set(['back', 'forward', 'reload']);
function validateNavigateParams(params = {}) {
  if (params.url !== undefined) {
    return { url: assertHttpUrl(params.url, 'chrome.navigate') };
  }
  if (params.action !== undefined && NAVIGATE_ACTIONS.has(params.action)) {
    return { action: params.action };
  }
  throw invalidParams('chrome.navigate requires a "url", or "action": back | forward | reload.');
}

function validateSnapshotParams(params = {}) {
  return { screenshot: params.screenshot === true };
}

// An element reference: a snapshot id ("e3") or a raw CSS selector.
function normalizeRef(params, method) {
  if (typeof params.id === 'string' && params.id !== '') return { id: params.id };
  if (typeof params.selector === 'string' && params.selector !== '') return { selector: params.selector };
  throw invalidParams(`${method} requires an element "id" from chrome.snapshot, or a CSS "selector".`);
}

function validateClickParams(params = {}) {
  return { ref: normalizeRef(params, 'chrome.click') };
}

function validateTypeParams(params = {}) {
  const ref = normalizeRef(params, 'chrome.type');
  if (typeof params.text !== 'string' || params.text === '') {
    throw invalidParams('chrome.type requires a non-empty string "text".');
  }
  return { ref, text: params.text, clear: params.clear === true };
}

const MODIFIER_BITS = { Alt: 1, Control: 2, Meta: 4, Shift: 8 };
function validatePressParams(params = {}) {
  if (typeof params.key !== 'string' || params.key === '') {
    throw invalidParams('chrome.press requires a non-empty string "key" (e.g. "Enter", "Tab", "a").');
  }
  let modifiers = 0;
  if (params.modifiers !== undefined) {
    if (!Array.isArray(params.modifiers)) {
      throw invalidParams('chrome.press "modifiers" must be an array of: Alt, Control, Meta, Shift.');
    }
    for (const name of params.modifiers) {
      if (!(name in MODIFIER_BITS)) {
        throw invalidParams(`chrome.press: unknown modifier "${name}" (Alt, Control, Meta, Shift).`);
      }
      modifiers |= MODIFIER_BITS[name];
    }
  }
  return { key: params.key, modifiers };
}

function validateEvalParams(params = {}) {
  if (typeof params.expression !== 'string' || params.expression.trim() === '') {
    throw invalidParams('chrome.eval requires a non-empty string "expression".');
  }
  return { expression: params.expression };
}

// ---------------------------------------------------------------------------
// Prompt descriptions (rpc.js shows these on the permission prompt)
// ---------------------------------------------------------------------------

function refLabel(ref) {
  return ref && ref.id ? `element ${ref.id}` : `selector "${ref && ref.selector}"`;
}

function describeLaunchRequest(params = {}) {
  return params.url
    ? `Launch the controlled Chrome (dedicated profile) at ${params.url}`
    : 'Launch the controlled Chrome (dedicated profile)';
}
function describeStatusRequest() {
  return 'Check the controlled Chrome';
}
function describeCloseRequest() {
  return 'Close the controlled Chrome';
}
function describeTabsRequest(params = {}) {
  switch (params.action) {
    case 'open':
      return `Open tab in the controlled Chrome: ${params.url}`;
    case 'activate':
      return `Switch to tab ${params.targetId} in the controlled Chrome`;
    case 'close':
      return `Close tab ${params.targetId} in the controlled Chrome`;
    default:
      return 'List tabs in the controlled Chrome';
  }
}
function describeNavigateRequest(params = {}) {
  if (params.url) return `Navigate the controlled Chrome to: ${params.url}`;
  return `Navigate the controlled Chrome: ${params.action}`;
}
function describeSnapshotRequest() {
  return 'Read the current page in the controlled Chrome';
}
function describeClickRequest(params = {}) {
  return `Click ${refLabel(params.ref)} in the controlled Chrome`;
}
function describeTypeRequest(params = {}) {
  return `Type into ${refLabel(params.ref)} in the controlled Chrome: ${params.text}`;
}
function describePressRequest(params = {}) {
  return `Press ${params.key} in the controlled Chrome`;
}
function describeEvalRequest(params = {}) {
  // The prompt shows the EXACT expression, untruncated — the user
  // approves precisely what will run (the shell.run pattern).
  return params.expression;
}

// ---------------------------------------------------------------------------
// Launch arguments + DevToolsActivePort parsing (pure; unit-tested)
// ---------------------------------------------------------------------------

// The argument set is the security posture, so it is built in one
// place and never assembled ad hoc:
//   --user-data-dir        the dedicated profile, nothing else
//   --remote-debugging-address=127.0.0.1   loopback only, always
//   --remote-debugging-port=0              OS-assigned; the real port
//                                          is read from the profile's
//                                          DevToolsActivePort file
// No --headless, ever: the window stays visible (standing rule).
function buildLaunchArgs(profileDir, url) {
  const args = [
    `--user-data-dir=${profileDir}`,
    '--remote-debugging-address=127.0.0.1',
    '--remote-debugging-port=0',
    '--no-first-run',
    '--no-default-browser-check',
  ];
  if (url) args.push(url);
  return args;
}

// DevToolsActivePort: line 1 = port, line 2 = browser WS path.
function parseDevToolsActivePort(text) {
  if (typeof text !== 'string') return null;
  const lines = text.split(/\r?\n/);
  const port = Number.parseInt(lines[0], 10);
  if (!Number.isInteger(port) || port <= 0 || port > 65535) return null;
  return { port, browserPath: lines[1] || '' };
}

// ---------------------------------------------------------------------------
// In-page scripts (strings evaluated via Runtime.evaluate)
// ---------------------------------------------------------------------------

// The snapshot walk: clears stale ids, tags every visible interactive
// element with data-muse-id in DOM order, and returns the page as
// structured data. Password inputs report their TYPE only — never a
// value (the snapshot crosses the Bridge into an audit-adjacent
// channel; credentials in it would be a leak by design).
const SNAPSHOT_SCRIPT = `(() => {
  const ATTR = '${ELEMENT_ID_ATTR}';
  document.querySelectorAll('[' + ATTR + ']').forEach((el) => el.removeAttribute(ATTR));
  const SELECTOR = [
    'a[href]', 'button', 'input', 'select', 'textarea', 'summary',
    '[role="button"]', '[role="link"]', '[role="textbox"]',
    '[role="checkbox"]', '[role="radio"]', '[role="tab"]',
    '[contenteditable=""]', '[contenteditable="true"]',
  ].join(',');
  const out = [];
  let n = 0;
  let truncated = false;
  for (const el of document.querySelectorAll(SELECTOR)) {
    const rect = el.getBoundingClientRect();
    const style = window.getComputedStyle(el);
    if (style.display === 'none' || style.visibility === 'hidden') continue;
    if (rect.width === 0 && rect.height === 0) continue;
    n += 1;
    if (n > ${MAX_SNAPSHOT_ELEMENTS}) { truncated = true; break; }
    const id = 'e' + n;
    el.setAttribute(ATTR, id);
    const item = {
      id,
      kind: el.tagName.toLowerCase(),
      x: Math.round(rect.x + rect.width / 2),
      y: Math.round(rect.y + rect.height / 2),
    };
    const type = el.getAttribute('type');
    if (type) item.type = type;
    const text = (el.innerText || el.textContent || '').trim().replace(/\\s+/g, ' ').slice(0, 120);
    if (text) item.text = text;
    const label = el.getAttribute('aria-label');
    if (label) item.label = label.slice(0, 120);
    const placeholder = el.getAttribute('placeholder');
    if (placeholder) item.placeholder = placeholder.slice(0, 120);
    if (el.tagName === 'A' && el.href) item.href = el.href.slice(0, 300);
    if ((el.tagName === 'INPUT' || el.tagName === 'TEXTAREA') && type !== 'password') {
      if (el.value) item.value = String(el.value).slice(0, 200);
    }
    if (el.tagName === 'SELECT' && el.value) item.value = String(el.value).slice(0, 200);
    if ('checked' in el && (type === 'checkbox' || type === 'radio')) item.checked = Boolean(el.checked);
    if (el.disabled) item.disabled = true;
    out.push(item);
  }
  const text = (document.body ? document.body.innerText : '').slice(0, ${MAX_PAGE_TEXT_CHARS});
  return { url: location.href, title: document.title, text, elements: out, truncated };
})()`;

// Resolve an element reference to its center point, scrolling it
// into view first. Returns null when the element is gone.
function buildRectScript(ref) {
  const lookup = ref.id
    ? `document.querySelector('[${ELEMENT_ID_ATTR}="' + ${JSON.stringify(ref.id)} + '"]')`
    : `document.querySelector(${JSON.stringify(ref.selector)})`;
  return `(() => {
    const el = ${lookup};
    if (!el) return null;
    el.scrollIntoViewIfNeeded ? el.scrollIntoViewIfNeeded() : el.scrollIntoView({ block: 'center' });
    const rect = el.getBoundingClientRect();
    return { x: Math.round(rect.x + rect.width / 2), y: Math.round(rect.y + rect.height / 2) };
  })()`;
}

function buildFocusScript(ref) {
  const lookup = ref.id
    ? `document.querySelector('[${ELEMENT_ID_ATTR}="' + ${JSON.stringify(ref.id)} + '"]')`
    : `document.querySelector(${JSON.stringify(ref.selector)})`;
  return `(() => { const el = ${lookup}; if (!el) return false; el.focus(); return true; })()`;
}

// ---------------------------------------------------------------------------
// Key definitions for chrome.press (CDP Input.dispatchKeyEvent)
// ---------------------------------------------------------------------------

const SPECIAL_KEYS = {
  Enter: { key: 'Enter', code: 'Enter', vk: 13, text: '\r' },
  Tab: { key: 'Tab', code: 'Tab', vk: 9 },
  Escape: { key: 'Escape', code: 'Escape', vk: 27 },
  Backspace: { key: 'Backspace', code: 'Backspace', vk: 8 },
  Delete: { key: 'Delete', code: 'Delete', vk: 46 },
  ArrowLeft: { key: 'ArrowLeft', code: 'ArrowLeft', vk: 37 },
  ArrowUp: { key: 'ArrowUp', code: 'ArrowUp', vk: 38 },
  ArrowRight: { key: 'ArrowRight', code: 'ArrowRight', vk: 39 },
  ArrowDown: { key: 'ArrowDown', code: 'ArrowDown', vk: 40 },
  Home: { key: 'Home', code: 'Home', vk: 36 },
  End: { key: 'End', code: 'End', vk: 35 },
  PageUp: { key: 'PageUp', code: 'PageUp', vk: 33 },
  PageDown: { key: 'PageDown', code: 'PageDown', vk: 34 },
  ' ': { key: ' ', code: 'Space', vk: 32, text: ' ' },
  Space: { key: ' ', code: 'Space', vk: 32, text: ' ' },
};

function keyDefinition(name) {
  if (SPECIAL_KEYS[name]) return SPECIAL_KEYS[name];
  const fMatch = /^F([1-9]|1[0-2])$/.test(name);
  if (fMatch) {
    const n = Number(name.slice(1));
    return { key: name, code: name, vk: 111 + n };
  }
  if (name.length === 1) {
    const upper = name.toUpperCase();
    const isLetter = upper >= 'A' && upper <= 'Z';
    const isDigit = name >= '0' && name <= '9';
    return {
      key: name,
      code: isLetter ? `Key${upper}` : isDigit ? `Digit${name}` : '',
      vk: upper.charCodeAt(0),
      text: name,
    };
  }
  throw invalidParams(
    `chrome.press: unsupported key "${name}". Use a special key (Enter, Tab, Escape, ` +
      'Backspace, Delete, arrows, Home, End, PageUp, PageDown, Space, F1-F12) or a single character.',
  );
}

// ---------------------------------------------------------------------------
// The CDP client + controller
// ---------------------------------------------------------------------------
//
// Injected transport contract (main.js wires the real ones):
//   findChrome()          -> chrome.exe path, or null when not found
//   spawn(exe, args)      -> child-like { pid, on('exit', fn), kill() }
//   httpRequest(url)      -> Promise<parsed JSON>   (loopback /json/*)
//   connectWebSocket(url) -> Promise<{ send(str), onMessage(fn),
//                              onClose(fn), close() }> (resolves open)

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function serializeEvalValue(value) {
  if (value === undefined) return null;
  if (typeof value === 'string') {
    return value.length > MAX_EVAL_RESULT_CHARS
      ? value.slice(0, MAX_EVAL_RESULT_CHARS) + '…'
      : value;
  }
  let text;
  try {
    text = JSON.stringify(value);
  } catch {
    return String(value);
  }
  if (text === undefined) return null;
  return text.length > MAX_EVAL_RESULT_CHARS ? text.slice(0, MAX_EVAL_RESULT_CHARS) + '…' : text;
}

function createChromeControl(deps = {}) {
  const {
    profileDir,
    findChrome,
    spawn,
    httpRequest,
    connectWebSocket,
    launchWaitMs = DEFAULT_LAUNCH_WAIT_MS,
    navigateWaitMs = DEFAULT_NAVIGATE_WAIT_MS,
    commandTimeoutMs = DEFAULT_COMMAND_TIMEOUT_MS,
    portPollIntervalMs = PORT_POLL_INTERVAL_MS,
  } = deps;
  if (typeof profileDir !== 'string' || profileDir === '') {
    throw new TypeError('createChromeControl requires a profileDir.');
  }
  for (const [name, fn] of Object.entries({ findChrome, spawn, httpRequest, connectWebSocket })) {
    if (typeof fn !== 'function') throw new TypeError(`createChromeControl requires a ${name} function.`);
  }

  const state = {
    child: null,
    childExited: false,
    port: null,
    chromeVersion: null,
    ws: null,
    nextId: 1,
    pending: new Map(),
    sessions: new Map(), // targetId -> sessionId
    loadWaiters: new Map(), // sessionId -> Set<resolve>
    activeTargetId: null,
  };

  function portFilePath() {
    return path.join(profileDir, 'DevToolsActivePort');
  }

  function readPortFileRaw() {
    try {
      return fs.readFileSync(portFilePath(), 'utf8');
    } catch {
      return null;
    }
  }

  function clearConnection() {
    for (const pending of state.pending.values()) {
      clearTimeout(pending.timer);
      pending.reject(new ChromeControlError('tool_failed', 'The connection to Chrome closed.'));
    }
    state.pending.clear();
    state.sessions.clear();
    state.loadWaiters.clear();
    state.ws = null;
    state.port = null;
    state.activeTargetId = null;
  }

  function routeMessage(raw) {
    let msg;
    try {
      msg = JSON.parse(raw);
    } catch {
      return;
    }
    if (msg.id !== undefined && state.pending.has(msg.id)) {
      const pending = state.pending.get(msg.id);
      state.pending.delete(msg.id);
      clearTimeout(pending.timer);
      if (msg.error) {
        pending.reject(
          new ChromeControlError('tool_failed', `Chrome DevTools error on ${pending.method}: ${msg.error.message || 'unknown'}`),
        );
      } else {
        pending.resolve(msg.result);
      }
      return;
    }
    if (msg.method === 'Page.loadEventFired' && msg.sessionId) {
      const waiters = state.loadWaiters.get(msg.sessionId);
      if (waiters) {
        state.loadWaiters.delete(msg.sessionId);
        for (const resolve of waiters) resolve();
      }
      return;
    }
    if (msg.method === 'Target.targetDestroyed') {
      const targetId = msg.params && msg.params.targetId;
      if (targetId) {
        state.sessions.delete(targetId);
        if (state.activeTargetId === targetId) state.activeTargetId = null;
      }
    }
  }

  function send(method, params = {}, sessionId = undefined, timeoutMs = commandTimeoutMs) {
    if (!state.ws) return Promise.reject(notRunning());
    const id = state.nextId++;
    const payload = { id, method, params };
    if (sessionId) payload.sessionId = sessionId;
    return new Promise((resolve, reject) => {
      const timer = setTimeout(() => {
        state.pending.delete(id);
        reject(new ChromeControlError('tool_failed', `Chrome DevTools did not answer ${method} in time.`));
      }, timeoutMs);
      state.pending.set(id, { resolve, reject, timer, method });
      try {
        state.ws.send(JSON.stringify(payload));
      } catch (err) {
        clearTimeout(timer);
        state.pending.delete(id);
        reject(new ChromeControlError('tool_failed', `Could not send ${method} to Chrome: ${err.message}`));
      }
    });
  }

  async function connect(port) {
    const version = await httpRequest(`http://127.0.0.1:${port}/json/version`);
    const wsUrl = version && version.webSocketDebuggerUrl;
    if (!wsUrl) {
      throw new ChromeControlError('tool_failed', 'Chrome did not offer a DevTools websocket.');
    }
    const ws = await connectWebSocket(wsUrl);
    state.ws = ws;
    state.port = port;
    state.chromeVersion = version.Browser || null;
    ws.onMessage((raw) => routeMessage(raw));
    ws.onClose(() => {
      if (state.ws === ws) clearConnection();
    });
    return version;
  }

  // Connect to an already-running controlled Chrome (its port file
  // is in the profile). Returns false when there is nothing to adopt.
  async function tryAdopt() {
    const parsed = parseDevToolsActivePort(readPortFileRaw());
    if (!parsed) return false;
    try {
      await connect(parsed.port);
      return true;
    } catch {
      return false;
    }
  }

  async function ensureConnected() {
    if (state.ws) return;
    if (await tryAdopt()) return;
    throw notRunning();
  }

  async function listPageTargets() {
    const result = await send('Target.getTargets');
    const infos = (result && result.targetInfos) || [];
    return infos.filter((t) => t.type === 'page');
  }

  function publicTab(t) {
    return { targetId: t.targetId, url: t.url, title: t.title, active: t.targetId === state.activeTargetId };
  }

  async function attach(targetId) {
    if (state.sessions.has(targetId)) return state.sessions.get(targetId);
    const result = await send('Target.attachToTarget', { targetId, flatten: true });
    const sessionId = result && result.sessionId;
    if (!sessionId) throw new ChromeControlError('tool_failed', 'Chrome refused the tab attach.');
    state.sessions.set(targetId, sessionId);
    await send('Page.enable', {}, sessionId);
    await send('Runtime.enable', {}, sessionId);
    return sessionId;
  }

  async function activeSession() {
    await ensureConnected();
    let targets = await listPageTargets();
    if (targets.length === 0) {
      const created = await send('Target.createTarget', { url: 'about:blank' });
      state.activeTargetId = created.targetId;
      targets = await listPageTargets();
    }
    if (!targets.some((t) => t.targetId === state.activeTargetId)) {
      state.activeTargetId = targets[0].targetId;
    }
    const sessionId = await attach(state.activeTargetId);
    return { targetId: state.activeTargetId, sessionId };
  }

  async function status() {
    if (!state.ws) await tryAdopt();
    if (!state.ws) return { running: false, profileDir };
    let tabs = [];
    try {
      tabs = (await listPageTargets()).map(publicTab);
    } catch {
      // Version info without a tab list is still a useful status.
    }
    return {
      running: true,
      profileDir,
      port: state.port,
      chromeVersion: state.chromeVersion,
      tabs,
      activeTargetId: state.activeTargetId,
    };
  }

  async function launch(params = {}) {
    if (state.ws) {
      // Already connected: launching again just navigates (when a
      // URL was given) and reports status — never a second spawn.
      if (params.url) await navigate({ url: params.url });
      return status();
    }
    if (await tryAdopt()) {
      // Already running (e.g. Muse restarted while Chrome stayed
      // open): adopt it rather than spawning a second instance.
      if (params.url) await navigate({ url: params.url });
      return status();
    }
    const exe = findChrome();
    if (!exe) {
      throw new ChromeControlError(
        'tool_failed',
        'Google Chrome was not found in its standard install locations on this PC.',
      );
    }
    const before = readPortFileRaw();
    const spawnStartedAt = Date.now();
    const child = spawn(exe, buildLaunchArgs(profileDir, params.url));
    state.child = child;
    state.childExited = false;
    if (child && typeof child.on === 'function') {
      child.on('exit', () => {
        if (state.child === child) {
          state.childExited = true;
          if (state.ws) {
            try {
              state.ws.close();
            } catch {
              // Already gone.
            }
          }
          clearConnection();
          state.child = null;
        }
      });
    }
    const deadline = Date.now() + launchWaitMs;
    let connected = false;
    while (Date.now() < deadline) {
      const raw = readPortFileRaw();
      // Fresh = content changed, or the file was (re)written after
      // the spawn began (a same-port relaunch can produce identical
      // content; the write time is the tell).
      let fresh = raw !== null && raw !== before;
      if (raw && !fresh) {
        try {
          fresh = fs.statSync(portFilePath()).mtimeMs >= spawnStartedAt - 1000;
        } catch {
          fresh = false;
        }
      }
      if (raw && fresh) {
        const parsed = parseDevToolsActivePort(raw);
        if (parsed) {
          try {
            await connect(parsed.port);
            connected = true;
            break;
          } catch {
            // Port file landed before the server was ready; keep polling.
          }
        }
      }
      await sleep(portPollIntervalMs);
    }
    if (!connected) {
      throw new ChromeControlError(
        'tool_failed',
        'Chrome did not report a DevTools port in time. If a Chrome window for the dedicated ' +
          'profile is already open without debugging, close it and retry.',
      );
    }
    // Settle on a tab session so the first action is prompt.
    await activeSession();
    return status();
  }

  async function close() {
    const child = state.child;
    if (state.ws) {
      try {
        await Promise.race([send('Browser.close'), sleep(2_000)]);
      } catch {
        // Closing anyway.
      }
      try {
        state.ws.close();
      } catch {
        // Already gone.
      }
      clearConnection();
    }
    if (child && !state.childExited) {
      await sleep(300);
      if (!state.childExited) {
        try {
          child.kill();
        } catch {
          // Already gone.
        }
      }
    }
    state.child = null;
    return { closed: true };
  }

  async function tabs(params = {}) {
    await ensureConnected();
    const action = params.action || 'list';
    if (action === 'open') {
      const created = await send('Target.createTarget', { url: params.url });
      state.activeTargetId = created.targetId;
      await attach(created.targetId);
    } else if (action === 'activate') {
      await send('Target.activateTarget', { targetId: params.targetId });
      state.activeTargetId = params.targetId;
      await attach(params.targetId);
    } else if (action === 'close') {
      await send('Target.closeTarget', { targetId: params.targetId });
      state.sessions.delete(params.targetId);
      if (state.activeTargetId === params.targetId) state.activeTargetId = null;
    }
    const list = (await listPageTargets()).map(publicTab);
    if (!list.some((t) => t.targetId === state.activeTargetId)) {
      state.activeTargetId = list.length ? list[0].targetId : null;
      for (const t of list) t.active = t.targetId === state.activeTargetId;
    }
    return { tabs: list, activeTargetId: state.activeTargetId };
  }

  function waitForLoad(sessionId) {
    return new Promise((resolve) => {
      const timer = setTimeout(() => resolve(false), navigateWaitMs);
      const waiters = state.loadWaiters.get(sessionId) || new Set();
      waiters.add(() => {
        clearTimeout(timer);
        resolve(true);
      });
      state.loadWaiters.set(sessionId, waiters);
    });
  }

  async function navigate(params = {}) {
    const { sessionId } = await activeSession();
    const loaded = waitForLoad(sessionId);
    if (params.url) {
      await send('Page.navigate', { url: params.url }, sessionId);
    } else if (params.action === 'reload') {
      await send('Page.reload', {}, sessionId);
    } else if (params.action === 'back' || params.action === 'forward') {
      const history = await send('Page.getNavigationHistory', {}, sessionId);
      const entries = (history && history.entries) || [];
      const index = (history && history.currentIndex) || 0;
      const target = params.action === 'back' ? entries[index - 1] : entries[index + 1];
      if (!target) {
        throw new ChromeControlError('tool_failed', `No page to go ${params.action} to.`);
      }
      await send('Page.navigateToHistoryEntry', { entryId: target.id }, sessionId);
    }
    const didLoad = await loaded;
    const targets = await listPageTargets();
    const current = targets.find((t) => t.targetId === state.activeTargetId) || {};
    return { url: current.url || '', title: current.title || '', loaded: didLoad };
  }

  async function evaluate(sessionId, expression) {
    const result = await send(
      'Runtime.evaluate',
      { expression, returnByValue: true, awaitPromise: true },
      sessionId,
    );
    if (result && result.exceptionDetails) {
      const detail =
        (result.exceptionDetails.exception && result.exceptionDetails.exception.description) ||
        result.exceptionDetails.text ||
        'unknown page error';
      throw new ChromeControlError('tool_failed', `Page script failed: ${String(detail).slice(0, 500)}`);
    }
    return result && result.result ? result.result.value : undefined;
  }

  async function snapshot(params = {}) {
    const { sessionId } = await activeSession();
    const value = await evaluate(sessionId, SNAPSHOT_SCRIPT);
    if (!value || !Array.isArray(value.elements)) {
      throw new ChromeControlError('tool_failed', 'The page did not return a snapshot.');
    }
    const out = {
      url: value.url || '',
      title: value.title || '',
      text: value.text || '',
      elements: value.elements,
      truncated: Boolean(value.truncated),
    };
    if (params.screenshot) {
      const shot = await send('Page.captureScreenshot', { format: 'png' }, sessionId);
      out.screenshot = { format: 'png', dataBase64: shot && shot.data ? shot.data : '' };
    }
    return out;
  }

  async function resolveRect(sessionId, ref) {
    const rect = await evaluate(sessionId, buildRectScript(ref));
    if (!rect || typeof rect.x !== 'number' || typeof rect.y !== 'number') {
      throw new ChromeControlError(
        'element_not_found',
        `${refLabel(ref)} is not on the page anymore — take a fresh chrome.snapshot.`,
      );
    }
    return rect;
  }

  async function click(params = {}) {
    const { sessionId } = await activeSession();
    const rect = await resolveRect(sessionId, params.ref);
    await send('Input.dispatchMouseEvent', { type: 'mousePressed', x: rect.x, y: rect.y, button: 'left', clickCount: 1 }, sessionId);
    await send('Input.dispatchMouseEvent', { type: 'mouseReleased', x: rect.x, y: rect.y, button: 'left', clickCount: 1 }, sessionId);
    const targets = await listPageTargets();
    const current = targets.find((t) => t.targetId === state.activeTargetId) || {};
    return { clicked: params.ref.id || params.ref.selector, url: current.url || '' };
  }

  async function dispatchKey(sessionId, def, modifiers, type) {
    const event = {
      type,
      key: def.key,
      code: def.code,
      windowsVirtualKeyCode: def.vk,
      nativeVirtualKeyCode: def.vk,
      modifiers,
    };
    if (type === 'keyDown' && def.text && !(modifiers & (MODIFIER_BITS.Control | MODIFIER_BITS.Meta))) {
      event.text = def.text;
    }
    await send('Input.dispatchKeyEvent', event, sessionId);
  }

  async function type(params = {}) {
    const { sessionId } = await activeSession();
    const focused = await evaluate(sessionId, buildFocusScript(params.ref));
    if (!focused) {
      throw new ChromeControlError(
        'element_not_found',
        `${refLabel(params.ref)} is not on the page anymore — take a fresh chrome.snapshot.`,
      );
    }
    if (params.clear) {
      await dispatchKey(sessionId, { key: 'a', code: 'KeyA', vk: 65 }, MODIFIER_BITS.Control, 'keyDown');
      await dispatchKey(sessionId, { key: 'a', code: 'KeyA', vk: 65 }, MODIFIER_BITS.Control, 'keyUp');
      await dispatchKey(sessionId, SPECIAL_KEYS.Backspace, 0, 'keyDown');
      await dispatchKey(sessionId, SPECIAL_KEYS.Backspace, 0, 'keyUp');
    }
    await send('Input.insertText', { text: params.text }, sessionId);
    return { typed: params.ref.id || params.ref.selector, chars: params.text.length };
  }

  async function press(params = {}) {
    const { sessionId } = await activeSession();
    const def = keyDefinition(params.key);
    await dispatchKey(sessionId, def, params.modifiers || 0, 'keyDown');
    await dispatchKey(sessionId, def, params.modifiers || 0, 'keyUp');
    return { pressed: params.key };
  }

  async function evalExpression(params = {}) {
    const { sessionId } = await activeSession();
    const value = await evaluate(sessionId, params.expression);
    return { result: serializeEvalValue(value) };
  }

  return {
    launch,
    status,
    close,
    tabs,
    navigate,
    snapshot,
    click,
    type,
    press,
    eval: evalExpression,
  };
}

module.exports = {
  createChromeControl,
  ChromeControlError,
  buildLaunchArgs,
  parseDevToolsActivePort,
  keyDefinition,
  serializeEvalValue,
  validateLaunchParams,
  validateTabsParams,
  validateNavigateParams,
  validateSnapshotParams,
  validateClickParams,
  validateTypeParams,
  validatePressParams,
  validateEvalParams,
  describeLaunchRequest,
  describeStatusRequest,
  describeCloseRequest,
  describeTabsRequest,
  describeNavigateRequest,
  describeSnapshotRequest,
  describeClickRequest,
  describeTypeRequest,
  describePressRequest,
  describeEvalRequest,
  ELEMENT_ID_ATTR,
  AUDIT_EXPRESSION_CAP_CHARS,
  _internals: { SNAPSHOT_SCRIPT, buildRectScript, buildFocusScript },
};
