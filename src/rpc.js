// Local Bridge tool dispatcher (Phase 2).
// Every POST /rpc call flows through here:
//
//   method -> capability -> scope check (fs tools) -> permission gate
//   ("allow" runs, "deny" refuses, "ask" prompts on the PC) -> tool
//
// shell.run (0.4.0) is the deliberate exception to path scoping: a shell
// command has no single path to scope. Its controls are the permission
// prompt (always shown — the capability can never run on a stored
// "allow") displaying the exact command, plus the audit log.
//
// screen.capture (0.5.1) is the opposite case: a standard-family
// capability (a stored "allow" is honored, "always allow" can be
// granted on the prompt), no path to scope, gated + audited like the
// rest. Its audit summary carries the captured dimensions — never
// image data. screen.list (0.5.3) is capture's read-only companion:
// it shares the screen.capture capability and its audit summary
// carries the display count only.
//
// 0.8.0 (the Bridge-daemon subtraction): fs.mkdir / fs.delete /
// fs.move / app.launch / process.list / process.kill were removed —
// the official Muse app covers general file and app operations, and
// this app keeps only what it cannot do. The method set is exactly
// fs.list / fs.read / fs.write, shell.run, screen.capture /
// screen.list, and the chrome.* family (16 methods). Stale
// capability keys for the removed methods in an older
// permissions.json are ignored: no method maps to them.
//
// chrome.* (0.7.0) drives a dedicated Chrome profile over the
// DevTools Protocol (see chromeControl.js). The family follows the
// screen pattern: validation + descriptions live in the feature
// module, the OS/CDP machinery is an injected dependency, and each
// method maps to its own capability (chrome.status / chrome.close
// share chrome.launch, the way screen.list shares screen.capture).
// chrome.eval is the family's shell.run: arbitrary code in the page,
// so its capability can never run on a stored "allow" — the single
// exception is an exact expression the user remembered
// (chromeEvalAllowlist in permissions.json), byte for byte, with a
// stored "deny" still winning. chrome.type's audit summary carries
// the target and character count only, never the typed text.
//
// One audit line is appended per call (see bridgeAudit.js).
//
// This module is deliberately Electron-free: the permission prompt and
// the OS-level operations are injected dependencies, so the whole gate
// can be unit-tested in plain Node with stubs.
'use strict';

const { execFile, spawn } = require('child_process'); // execFile: taskkill tree-kill
const fs = require('fs');
const path = require('path');
const {
  loadPolicy,
  setCapability,
  addShellCommand,
  isShellCommandAllowed,
  addChromeEvalCommand,
  isChromeEvalAllowed,
  COMMAND_REMEMBER_CAPABILITIES,
  effectivePolicyMode,
  sanitizePromptAnswer,
} = require('./permissions');
const { appendAuditLog } = require('./bridgeAudit');
const {
  ScreenCaptureError,
  validateCaptureParams,
  describeCaptureRequest,
  describeListRequest,
} = require('./screenCapture');
const {
  ChromeControlError,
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
} = require('./chromeControl');

const MAX_READ_BYTES = 1024 * 1024; // fs.read hard cap: 1 MB
const DEFAULT_PROMPT_TIMEOUT_MS = 60_000;
// shell.run limits (0.4.0): a command gets 30 s by default and never
// more than 120 s; each output stream is captured up to 64 KB.
const DEFAULT_SHELL_TIMEOUT_MS = 30_000;
const MAX_SHELL_TIMEOUT_MS = 120_000;
const SHELL_OUTPUT_CAP_BYTES = 64 * 1024;
// shell.run's audit summary is the command itself, capped for the log.
const AUDIT_COMMAND_CAP_CHARS = 500;

class RpcError extends Error {
  constructor(code, message) {
    super(message);
    this.code = code;
  }
}

// Exactly 16 methods (0.8.0). Anything else is unknown_method.
const METHOD_CAPABILITY = {
  'fs.list': 'fs.list',
  'fs.read': 'fs.read',
  'fs.write': 'fs.write',
  'shell.run': 'shell.run',
  'screen.capture': 'screen.capture',
  // screen.list shares the capture capability by design (0.5.3): one
  // permissions.json key governs the whole screen family.
  'screen.list': 'screen.capture',
  'chrome.launch': 'chrome.launch',
  // status + close share the launch capability: one permissions.json
  // key governs the controlled Chrome's lifecycle (the screen.list
  // precedent).
  'chrome.status': 'chrome.launch',
  'chrome.close': 'chrome.launch',
  'chrome.tabs': 'chrome.tabs',
  'chrome.navigate': 'chrome.navigate',
  'chrome.snapshot': 'chrome.snapshot',
  'chrome.click': 'chrome.act',
  'chrome.press': 'chrome.act',
  'chrome.type': 'chrome.type',
  'chrome.eval': 'chrome.eval',
};

const FS_METHODS = new Set(['fs.list', 'fs.read', 'fs.write']);
// Methods refused with storage_moving while an assistant-folder move
// runs: the fs tools (their scope is in flux), shell.run (its
// working directory is the assistant folder being moved), and the
// screen family — the read-side methods all pause during a move,
// and screen.capture / screen.list follow their nearest siblings.
const MOVING_REFUSED_METHODS = new Set([...FS_METHODS, 'shell.run', 'screen.capture', 'screen.list']);
const REFUSAL_CODES = new Set(['permission_denied', 'permission_timeout', 'scope_refused', 'storage_moving']);

// ---------------------------------------------------------------------------
// Path scope
// ---------------------------------------------------------------------------

// True when `child` is `dir` itself or lives underneath it.
function isInsideDir(child, dir) {
  const rel = path.relative(dir, child);
  return rel === '' || (rel !== '..' && !rel.startsWith('..' + path.sep) && !path.isAbsolute(rel));
}

// Canonical form for comparison: absolute, with symlinks resolved for the
// deepest existing ancestor (a not-yet-created file's parent still counts).
// Case-folded on Windows, where the filesystem is case-insensitive.
function canonicalPath(p) {
  let candidate = path.resolve(p);
  const suffix = [];
  while (!fs.existsSync(candidate)) {
    const parent = path.dirname(candidate);
    if (parent === candidate) break;
    suffix.unshift(path.basename(candidate));
    candidate = parent;
  }
  let real = candidate;
  try {
    real = fs.realpathSync(candidate);
  } catch {
    // Keep the resolved form if realpath fails.
  }
  const joined = suffix.length > 0 ? path.join(real, ...suffix) : real;
  return process.platform === 'win32' ? joined.toLowerCase() : joined;
}

// Resolve an RPC path parameter. Relative paths are taken relative to the
// assistant folder (the bridge has no meaningful working directory).
function resolveRequestedPath(requested, settings) {
  if (typeof requested !== 'string' || requested.trim() === '') {
    throw new RpcError('invalid_params', 'A non-empty "path" parameter is required.');
  }
  const absolute = path.isAbsolute(requested)
    ? path.resolve(requested)
    : path.resolve(settings.assistantFolder, requested);
  return canonicalPath(absolute);
}

function assertInScope(canonicalTarget, settings, policy) {
  const roots = [settings.assistantFolder, ...(policy.approvedFolders || [])].map(canonicalPath);
  if (roots.some((root) => isInsideDir(canonicalTarget, root))) return;
  throw new RpcError(
    'scope_refused',
    `Path is outside the assistant folder and approved folders: ${canonicalTarget}`,
  );
}

// ---------------------------------------------------------------------------
// Default OS operations (overridable in tests)
// ---------------------------------------------------------------------------

// Kill a spawned command and everything it spawned. Windows: taskkill's
// /t takes the whole tree. POSIX: the child was spawned detached (its
// own process group), so a group SIGKILL reaches the tree.
function killProcessTree(child) {
  if (!child || child.pid === undefined) return;
  if (process.platform === 'win32') {
    try {
      execFile('taskkill', ['/pid', String(child.pid), '/t', '/f'], () => {});
    } catch {
      // Best effort — the close event still resolves the call.
    }
    return;
  }
  try {
    process.kill(-child.pid, 'SIGKILL');
  } catch {
    try {
      child.kill('SIGKILL');
    } catch {
      // Already gone.
    }
  }
}

// Default shell.run implementation. The command travels as ONE argv
// element to the platform shell — powershell.exe on Windows (the app's
// target platform), /bin/sh elsewhere for development — never
// concatenated into another command string. stdout/stderr are captured
// separately, each capped at SHELL_OUTPUT_CAP_BYTES; past the timeout
// the process tree is killed and the result reports timedOut.
function defaultRunShell(command, { timeoutMs = DEFAULT_SHELL_TIMEOUT_MS, cwd } = {}) {
  return new Promise((resolve, reject) => {
    const isWin = process.platform === 'win32';
    let child;
    try {
      child = isWin
        ? spawn('powershell.exe', ['-NoProfile', '-NonInteractive', '-Command', command], {
            cwd,
            windowsHide: true,
          })
        : spawn('/bin/sh', ['-c', command], { cwd, detached: true });
    } catch (err) {
      reject(new RpcError('tool_failed', `Could not start the shell: ${err.message}`));
      return;
    }

    const streams = {
      stdout: { chunks: [], bytes: 0 },
      stderr: { chunks: [], bytes: 0 },
    };
    let truncated = false;
    const collect = (stream) => (chunk) => {
      const s = streams[stream];
      if (s.bytes >= SHELL_OUTPUT_CAP_BYTES) {
        truncated = true;
        return;
      }
      const room = SHELL_OUTPUT_CAP_BYTES - s.bytes;
      if (chunk.length > room) {
        s.chunks.push(chunk.subarray(0, room));
        s.bytes += room;
        truncated = true;
      } else {
        s.chunks.push(chunk);
        s.bytes += chunk.length;
      }
    };
    if (child.stdout) child.stdout.on('data', collect('stdout'));
    if (child.stderr) child.stderr.on('data', collect('stderr'));

    let timedOut = false;
    let settled = false;
    const timer = setTimeout(() => {
      timedOut = true;
      killProcessTree(child);
    }, timeoutMs);

    child.on('error', (err) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      reject(new RpcError('tool_failed', `Could not run the command: ${err.message}`));
    });
    child.on('close', (code) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve({
        stdout: Buffer.concat(streams.stdout.chunks).toString('utf8'),
        stderr: Buffer.concat(streams.stderr.chunks).toString('utf8'),
        exitCode: code,
        timedOut,
        truncated,
      });
    });
  });
}

// ---------------------------------------------------------------------------
// Tools
// ---------------------------------------------------------------------------

// shell.run's audit summary is the command itself (the user reviewing
// the log should see what ran), capped so a pasted script can't bloat
// the log: first 500 chars + an ellipsis marker when clipped.
function capCommandForAudit(command) {
  if (typeof command !== 'string') return '';
  if (command.length <= AUDIT_COMMAND_CAP_CHARS) return command;
  return command.slice(0, AUDIT_COMMAND_CAP_CHARS) + '…';
}

function paramsSummary(method, params, result) {
  // Paths / targets / pids only — never file contents. shell.run is the
  // one deliberate exception: its "content" IS the action, so the
  // (capped) command is the summary. screen.capture's summary is the
  // request plus, on success, the captured dimensions from the result
  // — never the image data itself.
  switch (method) {
    case 'fs.list':
    case 'fs.read':
      return { path: params && params.path };
    case 'fs.write':
      return {
        path: params && params.path,
        bytes: params && typeof params.content === 'string' ? Buffer.byteLength(params.content, 'utf8') : 0,
      };
    case 'shell.run':
      return { summary: capCommandForAudit(params && params.command) };
    case 'screen.capture':
      return {
        displayIndex: params && params.displayIndex,
        ...(result && Number.isInteger(result.width) && Number.isInteger(result.height)
          ? { width: result.width, height: result.height }
          : {}),
      };
    case 'screen.list':
      // The count from the result, on success only — the Activity
      // window renders "List displays: <count>" from it.
      return result && Number.isInteger(result.count) ? { count: result.count } : {};
    case 'chrome.launch':
      return { url: params && params.url };
    case 'chrome.tabs':
      return {
        action: params && params.action,
        ...(params && params.url ? { url: params.url } : {}),
        ...(params && params.targetId ? { targetId: params.targetId } : {}),
      };
    case 'chrome.navigate':
      return {
        ...(params && params.url ? { url: params.url } : {}),
        ...(params && params.action ? { action: params.action } : {}),
      };
    case 'chrome.click':
      return { ref: params && (params.id || params.selector) };
    case 'chrome.type':
      // Target + character count — never the typed text itself.
      return {
        ref: params && (params.id || params.selector),
        chars: params && typeof params.text === 'string' ? params.text.length : 0,
      };
    case 'chrome.press':
      return { key: params && params.key };
    case 'chrome.eval':
      // The expression IS the action (the shell.run exception): the
      // capped expression is the summary.
      return { summary: capCommandForAudit(params && params.expression) };
    default:
      return {};
  }
}

function promptDetail(method, params, resolvedPath) {
  switch (method) {
    case 'shell.run':
      // The prompt shows the EXACT command string, untruncated — the
      // user approves precisely what will run.
      return params.command;
    case 'screen.capture':
      // One-line summary: which display, how wide at most. Params were
      // validated before the gate, so the numbers shown are the
      // numbers that will run.
      return describeCaptureRequest(params);
    case 'screen.list':
      return describeListRequest();
    case 'chrome.launch':
      return describeLaunchRequest(params);
    case 'chrome.status':
      return describeStatusRequest();
    case 'chrome.close':
      return describeCloseRequest();
    case 'chrome.tabs':
      return describeTabsRequest(params);
    case 'chrome.navigate':
      return describeNavigateRequest(params);
    case 'chrome.snapshot':
      return describeSnapshotRequest();
    case 'chrome.click':
      return describeClickRequest({ ref: { id: params && params.id, selector: params && params.selector } });
    case 'chrome.type':
      return describeTypeRequest({
        ref: { id: params && params.id, selector: params && params.selector },
        text: params && params.text,
      });
    case 'chrome.press':
      return describePressRequest(params);
    case 'chrome.eval':
      // The prompt shows the EXACT expression, untruncated (the
      // shell.run pattern).
      return describeEvalRequest(params);
    default:
      return resolvedPath || String(params && params.path);
  }
}

// Default screen.capture implementation: none. Capture needs an OS
// capturer, which only main.js can provide (Electron's
// desktopCapturer via screenCapture.js); a handler built without one
// fails cleanly instead of pretending.
function defaultCaptureScreen() {
  return Promise.reject(
    new RpcError('tool_failed', 'Screen capture is not available in this run.'),
  );
}

// Same for screen.list: the display provider lives in main.js
// (Electron's screen module via screenCapture.js).
function defaultListScreens() {
  return Promise.reject(
    new RpcError('tool_failed', 'Display listing is not available in this run.'),
  );
}

// Default chrome control: none. Driving Chrome needs main.js's
// transport wiring (spawn / http / WebSocket); a handler built
// without one fails cleanly instead of pretending.
const CHROME_METHOD_OPS = {
  'chrome.launch': 'launch',
  'chrome.status': 'status',
  'chrome.close': 'close',
  'chrome.tabs': 'tabs',
  'chrome.navigate': 'navigate',
  'chrome.snapshot': 'snapshot',
  'chrome.click': 'click',
  'chrome.type': 'type',
  'chrome.press': 'press',
  'chrome.eval': 'eval',
};
// Pre-gate validators per chrome method (status/close take no
// meaningful params and have none). Validation runs BEFORE the
// permission gate: the prompt displays the validated values, so an
// invalid call must never reach it.
const CHROME_VALIDATORS = {
  'chrome.launch': validateLaunchParams,
  'chrome.tabs': validateTabsParams,
  'chrome.navigate': validateNavigateParams,
  'chrome.snapshot': validateSnapshotParams,
  'chrome.click': validateClickParams,
  'chrome.type': validateTypeParams,
  'chrome.press': validatePressParams,
  'chrome.eval': validateEvalParams,
};

const defaultChromeControl = Object.fromEntries(
  Object.values(CHROME_METHOD_OPS).map((op) => [
    op,
    () => Promise.reject(new RpcError('tool_failed', 'Chrome control is not available in this run.')),
  ]),
);

function createRpcHandler(deps) {
  const {
    userDataPath,
    getSettings,
    isMoving,
    prompt,
    promptTimeoutMs = DEFAULT_PROMPT_TIMEOUT_MS,
    runShell = defaultRunShell,
    captureScreen = defaultCaptureScreen,
    listScreens = defaultListScreens,
    chromeControl = defaultChromeControl,
  } = deps;

  function audit(method, params, decision, outcome, errorCode, result) {
    appendAuditLog(userDataPath, {
      ts: new Date().toISOString(),
      method,
      params: paramsSummary(method, params, result),
      decision,
      outcome,
      ...(errorCode ? { error: errorCode } : {}),
    });
  }

  // Race the injected prompt against the timeout. A missing prompt
  // implementation (headless run) counts as a denial — never a grant.
  function askPermission(request) {
    if (typeof prompt !== 'function') return Promise.resolve({ allowed: false, noPrompt: true });
    return new Promise((resolve) => {
      let settled = false;
      const timer = setTimeout(() => {
        if (!settled) {
          settled = true;
          resolve({ allowed: false, timedOut: true });
        }
      }, promptTimeoutMs);
      Promise.resolve()
        .then(() => prompt(request))
        .then(
          (answer) => {
            if (!settled) {
              settled = true;
              clearTimeout(timer);
              resolve({
                allowed: Boolean(answer && answer.allowed),
                alwaysAllow: Boolean(answer && answer.alwaysAllow),
                remember: Boolean(answer && answer.remember),
              });
            }
          },
          () => {
            if (!settled) {
              settled = true;
              clearTimeout(timer);
              resolve({ allowed: false });
            }
          },
        );
    });
  }

  async function execute(method, params, canonicalTarget, settings) {
    switch (method) {
      case 'fs.list': {
        const entries = fs.readdirSync(canonicalTarget, { withFileTypes: true });
        const list = entries.map((entry) => {
          const item = {
            name: entry.name,
            type: entry.isDirectory() ? 'directory' : entry.isFile() ? 'file' : 'other',
            size: null,
            createdAt: null,
            modifiedAt: null,
          };
          try {
            const stat = fs.statSync(path.join(canonicalTarget, entry.name));
            // Size stays files-only; timestamps are stat'd for every
            // entry (0.5.9), directories included.
            if (entry.isFile()) item.size = stat.size;
            item.createdAt = stat.birthtime.toISOString();
            item.modifiedAt = stat.mtime.toISOString();
          } catch {
            // Vanished mid-listing; size and timestamps stay null.
          }
          return item;
        });
        list.sort((a, b) => a.name.localeCompare(b.name));
        return { path: canonicalTarget, entries: list };
      }
      case 'fs.read': {
        const stat = fs.statSync(canonicalTarget);
        if (!stat.isFile()) throw new RpcError('invalid_params', `Not a file: ${canonicalTarget}`);
        if (stat.size > MAX_READ_BYTES) {
          throw new RpcError(
            'too_large',
            `File is ${stat.size} bytes; fs.read is capped at ${MAX_READ_BYTES} bytes (1 MB).`,
          );
        }
        return { path: canonicalTarget, size: stat.size, content: fs.readFileSync(canonicalTarget, 'utf8') };
      }
      case 'fs.write': {
        if (typeof params.content !== 'string') {
          throw new RpcError('invalid_params', 'fs.write requires a string "content" parameter.');
        }
        fs.mkdirSync(path.dirname(canonicalTarget), { recursive: true });
        fs.writeFileSync(canonicalTarget, params.content, 'utf8');
        return { path: canonicalTarget, bytes: Buffer.byteLength(params.content, 'utf8') };
      }
      case 'shell.run': {
        // The command itself was validated before the permission gate
        // (the prompt must show exactly what will run); re-check here so
        // execute() is safe on its own.
        if (typeof params.command !== 'string' || params.command.trim() === '') {
          throw new RpcError('invalid_params', 'shell.run requires a non-empty string "command" parameter.');
        }
        const requested = Number(params.timeoutMs);
        const timeoutMs =
          Number.isFinite(requested) && requested > 0
            ? Math.min(Math.floor(requested), MAX_SHELL_TIMEOUT_MS)
            : DEFAULT_SHELL_TIMEOUT_MS;
        return runShell(params.command, { timeoutMs, cwd: settings.assistantFolder });
      }
      case 'screen.capture': {
        // Param validation + capture live in screenCapture.js; its
        // ScreenCaptureError codes map straight onto RpcError so the
        // client sees the usual shape (invalid_params included).
        try {
          return await captureScreen(params);
        } catch (err) {
          if (err instanceof ScreenCaptureError) throw new RpcError(err.code, err.message);
          throw err;
        }
      }
      case 'screen.list': {
        // Enumeration + normalization live in screenCapture.js, with
        // the same error mapping as the capture.
        try {
          return await listScreens(params);
        } catch (err) {
          if (err instanceof ScreenCaptureError) throw new RpcError(err.code, err.message);
          throw err;
        }
      }
      case 'chrome.launch':
      case 'chrome.status':
      case 'chrome.close':
      case 'chrome.tabs':
      case 'chrome.navigate':
      case 'chrome.snapshot':
      case 'chrome.click':
      case 'chrome.type':
      case 'chrome.press':
      case 'chrome.eval': {
        // Validation + the CDP machinery live in chromeControl.js;
        // its ChromeControlError codes map straight onto RpcError
        // (the screen.capture pattern). Params are re-validated here
        // so execute() is safe on its own.
        try {
          const validate = CHROME_VALIDATORS[method];
          const cleanParams = validate ? validate(params) : {};
          return await chromeControl[CHROME_METHOD_OPS[method]](cleanParams);
        } catch (err) {
          if (err instanceof ChromeControlError) throw new RpcError(err.code, err.message);
          throw err;
        }
      }
      default:
        throw new RpcError('unknown_method', `Unknown method: ${method}`);
    }
  }

  async function handleRpc(method, params = {}) {
    const capability = METHOD_CAPABILITY[method];
    let decision = 'none';
    try {
      if (!capability) {
        decision = 'unknown-method';
        throw new RpcError('unknown_method', `Unknown method: ${method}`);
      }

      const settings = getSettings();
      const policy = loadPolicy(userDataPath);

      if (MOVING_REFUSED_METHODS.has(method) && typeof isMoving === 'function' && isMoving()) {
        decision = 'storage-moving';
        throw new RpcError('storage_moving', 'The assistant folder is being moved; retry shortly.');
      }

      // shell.run validates its command BEFORE the gate: the prompt
      // displays the exact command, so a missing/empty one must never
      // reach it.
      if (method === 'shell.run' && (typeof params.command !== 'string' || params.command.trim() === '')) {
        throw new RpcError('invalid_params', 'shell.run requires a non-empty string "command" parameter.');
      }

      // screen.capture validates BEFORE the gate for the same reason:
      // the prompt displays the effective display + max width, so an
      // invalid pair must never reach it. (An out-of-range display
      // INDEX can only be discovered by enumerating screens, which
      // happens after the gate, inside the capture itself.)
      if (method === 'screen.capture') {
        try {
          validateCaptureParams(params);
        } catch (err) {
          if (err instanceof ScreenCaptureError) throw new RpcError(err.code, err.message);
          throw err;
        }
      }

      // chrome.* validates BEFORE the gate for the same reason: the
      // prompt displays the exact URL / element / text / expression,
      // so an invalid call must never reach it.
      if (CHROME_VALIDATORS[method]) {
        try {
          CHROME_VALIDATORS[method](params);
        } catch (err) {
          if (err instanceof ChromeControlError) throw new RpcError(err.code, err.message);
          throw err;
        }
      }

      // Scope first: never prompt for a path that will be refused anyway.
      let canonicalTarget = null;
      if (FS_METHODS.has(method)) {
        const rawPath = method === 'fs.list' && (params.path === undefined || params.path === '') ? '.' : params.path;
        canonicalTarget = resolveRequestedPath(rawPath, settings);
        try {
          assertInScope(canonicalTarget, settings, policy);
        } catch (err) {
          decision = 'scope-refused';
          throw err;
        }
      }

      // Effective mode: a stored "allow" for a never-allow capability
      // (chrome.eval) is coerced to "ask" HERE, at decision time.
      // shell.run left that set in 0.8.2 (user-chosen blanket toggle),
      // so a stored shell "allow" is honored as-is.
      let mode = effectivePolicyMode(capability, policy.capabilities[capability] || 'ask');
      // 0.6.1: the single exception to "shell.run always asks" is a
      // command the user explicitly remembered. The match is against
      // the exact command string, byte for byte; a stored "deny" for
      // the capability still wins over the list.
      if (
        mode === 'ask' &&
        capability === 'shell.run' &&
        isShellCommandAllowed(policy, params.command)
      ) {
        mode = 'allow';
        decision = 'allowlist';
      }
      // chrome.eval (0.7.0): the same exception, against its own
      // list — an exact remembered expression runs silently; a
      // stored "deny" for the capability still wins (checked next).
      if (
        mode === 'ask' &&
        capability === 'chrome.eval' &&
        isChromeEvalAllowed(policy, params.expression)
      ) {
        mode = 'allow';
        decision = 'allowlist';
      }
      if (mode === 'deny') {
        decision = 'deny';
        throw new RpcError('permission_denied', `Capability "${capability}" is set to "deny" in permissions.json.`);
      }
      if (mode === 'ask') {
        const answer = sanitizePromptAnswer(
          capability,
          await askPermission({
            capability,
            method,
            detail: promptDetail(method, params, canonicalTarget),
            // What the prompt's "remember my choice" checkbox buys:
            // 'capability' = a stored policy "allow"; 'command' =
            // this exact string goes on the allowlist (shell.run and
            // chrome.eval — the blanket shell grant is Settings-only).
            rememberScope: COMMAND_REMEMBER_CAPABILITIES.has(capability) ? 'command' : 'capability',
          }),
        );
        if (!answer.allowed) {
          decision = answer.timedOut ? 'ask-timeout' : 'ask-denied';
          throw new RpcError(
            answer.timedOut ? 'permission_timeout' : 'permission_denied',
            answer.timedOut
              ? `No response to the permission prompt for "${capability}" within ${Math.round(promptTimeoutMs / 1000)}s; denied.`
              : `Permission for "${capability}" was denied on this PC.`,
          );
        }
        decision = 'ask-granted';
        if (answer.alwaysAllow) {
          try {
            setCapability(userDataPath, capability, 'allow');
          } catch (err) {
            console.error('[rpc] could not persist "always allow":', err.message);
          }
        }
        if (capability === 'shell.run' && answer.remember) {
          try {
            addShellCommand(userDataPath, params.command);
          } catch (err) {
            console.error('[rpc] could not persist remembered shell command:', err.message);
          }
        }
        if (capability === 'chrome.eval' && answer.remember) {
          try {
            addChromeEvalCommand(userDataPath, params.expression);
          } catch (err) {
            console.error('[rpc] could not persist remembered chrome.eval expression:', err.message);
          }
        }
      } else if (decision === 'none') {
        decision = 'allow';
      }

      const result = await execute(method, params, canonicalTarget, settings);
      audit(method, params, decision, 'ok', undefined, result);
      return result;
    } catch (err) {
      const rpcErr =
        err instanceof RpcError ? err : new RpcError('tool_failed', err && err.message ? err.message : String(err));
      audit(method, params, decision, REFUSAL_CODES.has(rpcErr.code) ? 'refused' : 'error', rpcErr.code);
      throw rpcErr;
    }
  }

  return handleRpc;
}

module.exports = {
  createRpcHandler,
  RpcError,
  METHOD_CAPABILITY,
  MAX_READ_BYTES,
  DEFAULT_SHELL_TIMEOUT_MS,
  MAX_SHELL_TIMEOUT_MS,
  SHELL_OUTPUT_CAP_BYTES,
  _internals: {
    isInsideDir,
    canonicalPath,
    defaultRunShell,
    capCommandForAudit,
    promptDetail,
    paramsSummary,
  },
};
