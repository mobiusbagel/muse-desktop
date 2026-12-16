// Permission policy for the Local Bridge.
// On first run, writes permissions.json into userData with every capability
// defaulted to "ask" and no approved folders. The dispatcher reads this
// file before serving any tool call and prompts on "ask".
'use strict';

const fs = require('fs');
const path = require('path');

const DEFAULT_POLICY = {
  version: 1,
  _note:
    'The assistant folder (see settings.json: assistantFolder, default ' +
    '%USERPROFILE%\\Muse) is the pre-approved scope for the fs tools. ' +
    'Anything outside it needs an approvedFolders entry. Capability keys ' +
    'for methods removed in 0.8.0 (fs.delete, fs.move, app.launch, ' +
    'process.list, process.kill) are ignored if present.',
  capabilities: {
    'fs.read': 'ask',
    'fs.write': 'ask',
    'fs.list': 'ask',
    'shell.run': 'ask',
    'screen.capture': 'ask',
    // Chrome control family (0.7.0). chrome.eval sits in
    // NEVER_ALLOW_CAPABILITIES below.
    'chrome.launch': 'ask',
    'chrome.tabs': 'ask',
    'chrome.navigate': 'ask',
    'chrome.snapshot': 'ask',
    'chrome.act': 'ask',
    'chrome.type': 'ask',
    'chrome.eval': 'ask',
  },
  approvedFolders: [],
  // Exact shell command strings the user chose to remember (0.6.1).
  // A command on this list runs without a prompt when the incoming
  // command is byte-identical to an entry. Since 0.8.2 the shell.run
  // capability itself can also be set to "allow" in Settings (the
  // blanket toggle) — the prompt's remember checkbox still only ever
  // adds exact commands here.
  shellAllowlist: [],
  // Same idea for chrome.eval (0.7.0): exact page-script expressions
  // the user chose to remember. chrome.eval has NO capability-level
  // "allow" either — this list is the only silent path, byte-exact.
  chromeEvalAllowlist: [],
};

// Capabilities that can NEVER run on a stored capability-level "allow"
// (0.4.0). The dispatcher coerces a stored "allow" for these to "ask"
// at decision time (effectivePolicyMode), and prompt answers for them
// are stripped of any capability-level "always allow"
// (sanitizePromptAnswer) — so even a hand-edited permissions.json or a
// prompt bug cannot make the capability silent. The one exception is
// per-command: an exact string the user explicitly remembered
// (chromeEvalAllowlist) runs without a prompt. That is a list of
// individual scripts, not a capability grant.
//
// shell.run was in this set from 0.4.0 until 0.8.2, when the user
// explicitly chose a blanket always-allow toggle for shell in
// Settings (prompt fatigue during maintenance outweighed the guard).
// chrome.eval stays: no such ruling was made for it.
const NEVER_ALLOW_CAPABILITIES = new Set(['chrome.eval']);

// Capabilities whose prompt "remember" checkbox buys an exact-string
// allowlist entry instead of a capability-level "allow" (0.6.1/0.7.0).
// shell.run stays here even after 0.8.2: the blanket grant is a
// deliberate Settings flip, never a side effect of ticking a box on
// one command's prompt.
const COMMAND_REMEMBER_CAPABILITIES = new Set(['shell.run', 'chrome.eval']);

// Every capability this build knows, in display order (the settings
// window's Permissions section renders exactly this list). Stale keys
// in an older permissions.json — e.g. fs.delete from before 0.8.0 —
// are not in it and are ignored everywhere: no method maps to them,
// and the settings UI never renders or edits them.
const CAPABILITIES = Object.keys(DEFAULT_POLICY.capabilities);

const POLICY_MODES = ['ask', 'allow', 'deny'];

// Validate a capability/mode pair from the settings UI before it is
// persisted. Returns an error sentence, or null when the pair is
// acceptable. A never-allow capability may not be set to "allow"
// here either — the same rule the dispatcher enforces at decision
// time, applied at the write surface so the file never claims a
// silence the gate would not honor.
function validateCapabilitySetting(capability, mode) {
  if (!CAPABILITIES.includes(capability)) return `Unknown capability: ${capability}`;
  if (!POLICY_MODES.includes(mode)) return `Unknown permission mode: ${mode}`;
  if (mode === 'allow' && NEVER_ALLOW_CAPABILITIES.has(capability)) {
    return `"${capability}" cannot be set to always allow.`;
  }
  return null;
}

// The mode a call actually runs under: a stored "allow" for a
// never-allow capability is treated as "ask". Anything else passes
// through untouched.
function effectivePolicyMode(capability, mode) {
  if (mode === 'allow' && NEVER_ALLOW_CAPABILITIES.has(capability)) return 'ask';
  return mode;
}

// Normalize a permission-prompt answer (0.6.1 "remember my choice").
// The prompt's single checkbox arrives as `remember` (older answers may
// carry it as `alwaysAllow`; both mean the same intent). What it buys
// differs by capability:
//   - normal capability: remember -> capability-level "allow"
//     (alwaysAllow=true, persisted via setCapability);
//   - command-remember capability (shell.run, chrome.eval): the
//     capability-level half is forced OFF, always — remember survives
//     only as a per-command intent, which the dispatcher turns into
//     an allowlist entry for the exact string just approved. (For
//     shell.run the blanket "allow" exists since 0.8.2, but only via
//     Settings, never via this checkbox.)
function sanitizePromptAnswer(capability, answer) {
  // (Either flag counts: the prompt layer materializes both fields, so
  // a legacy alwaysAllow-only answer must not be shadowed by a
  // present-but-false remember.)
  const remember = Boolean(answer && (answer.remember || answer.alwaysAllow));
  return {
    allowed: Boolean(answer && answer.allowed),
    alwaysAllow: remember && !COMMAND_REMEMBER_CAPABILITIES.has(capability),
    remember,
    ...(answer && answer.timedOut ? { timedOut: true } : {}),
  };
}

// Is this exact command string on the remembered list? Byte-identical
// comparison — any difference at all (whitespace, quoting, one char)
// is a different command and prompts again.
function isShellCommandAllowed(policy, command) {
  return (
    typeof command === 'string' &&
    Array.isArray(policy && policy.shellAllowlist) &&
    policy.shellAllowlist.includes(command)
  );
}

// Is this exact page-script expression on the remembered list?
// Byte-identical, same rule as shell commands.
function isChromeEvalAllowed(policy, expression) {
  return (
    typeof expression === 'string' &&
    Array.isArray(policy && policy.chromeEvalAllowlist) &&
    policy.chromeEvalAllowlist.includes(expression)
  );
}

function policyFilePath(userDataPath) {
  return path.join(userDataPath, 'permissions.json');
}

function ensurePermissionsPolicy(userDataPath) {
  const file = policyFilePath(userDataPath);
  if (fs.existsSync(file)) {
    console.log('[permissions] policy file exists:', file);
    return file;
  }
  fs.mkdirSync(userDataPath, { recursive: true });
  fs.writeFileSync(file, JSON.stringify(DEFAULT_POLICY, null, 2) + '\n');
  console.log('[permissions] wrote default policy:', file);
  return file;
}

// Read the current policy from disk. Read fresh on every call so edits the
// user makes by hand — and "always allow" flips from the prompt flow —
// take effect without an app restart. A missing or corrupt file falls back
// to the defaults in memory (the file itself is left untouched).
function loadPolicy(userDataPath) {
  const file = policyFilePath(userDataPath);
  try {
    const parsed = JSON.parse(fs.readFileSync(file, 'utf8'));
    return {
      ...parsed,
      capabilities: { ...DEFAULT_POLICY.capabilities, ...(parsed.capabilities || {}) },
      approvedFolders: Array.isArray(parsed.approvedFolders) ? parsed.approvedFolders : [],
      shellAllowlist: Array.isArray(parsed.shellAllowlist)
        ? parsed.shellAllowlist.filter((entry) => typeof entry === 'string')
        : [],
      chromeEvalAllowlist: Array.isArray(parsed.chromeEvalAllowlist)
        ? parsed.chromeEvalAllowlist.filter((entry) => typeof entry === 'string')
        : [],
    };
  } catch {
    return JSON.parse(JSON.stringify(DEFAULT_POLICY));
  }
}

// Persist one capability change (used when the user checks "always allow"
// on a permission prompt). Other fields of the file are preserved.
function setCapability(userDataPath, capability, value) {
  const file = policyFilePath(userDataPath);
  let parsed = {};
  try {
    parsed = JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch {
    parsed = JSON.parse(JSON.stringify(DEFAULT_POLICY));
  }
  parsed.capabilities = { ...DEFAULT_POLICY.capabilities, ...(parsed.capabilities || {}) };
  parsed.capabilities[capability] = value;
  if (!Array.isArray(parsed.approvedFolders)) parsed.approvedFolders = [];
  if (!Array.isArray(parsed.shellAllowlist)) parsed.shellAllowlist = [];
  if (!Array.isArray(parsed.chromeEvalAllowlist)) parsed.chromeEvalAllowlist = [];
  fs.mkdirSync(userDataPath, { recursive: true });
  fs.writeFileSync(file, JSON.stringify(parsed, null, 2) + '\n');
  console.log(`[permissions] capability ${capability} set to "${value}"`);
}

// Persist one remembered shell command (used when the user checks
// "remember" on a shell.run prompt and allows). The exact string is
// stored as-is; duplicates are not added twice. Other fields of the
// file are preserved.
function addShellCommand(userDataPath, command) {
  if (typeof command !== 'string' || command === '') return;
  const file = policyFilePath(userDataPath);
  let parsed = {};
  try {
    parsed = JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch {
    parsed = JSON.parse(JSON.stringify(DEFAULT_POLICY));
  }
  parsed.capabilities = { ...DEFAULT_POLICY.capabilities, ...(parsed.capabilities || {}) };
  if (!Array.isArray(parsed.approvedFolders)) parsed.approvedFolders = [];
  if (!Array.isArray(parsed.shellAllowlist)) parsed.shellAllowlist = [];
  if (!Array.isArray(parsed.chromeEvalAllowlist)) parsed.chromeEvalAllowlist = [];
  if (parsed.shellAllowlist.includes(command)) return;
  parsed.shellAllowlist.push(command);
  fs.mkdirSync(userDataPath, { recursive: true });
  fs.writeFileSync(file, JSON.stringify(parsed, null, 2) + '\n');
  console.log('[permissions] shell command added to allowlist');
}

// Persist one remembered chrome.eval expression (used when the user
// checks "remember" on a chrome.eval prompt and allows). Mirrors
// addShellCommand: exact string, no duplicates, other fields kept.
function addChromeEvalCommand(userDataPath, expression) {
  if (typeof expression !== 'string' || expression === '') return;
  const file = policyFilePath(userDataPath);
  let parsed = {};
  try {
    parsed = JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch {
    parsed = JSON.parse(JSON.stringify(DEFAULT_POLICY));
  }
  parsed.capabilities = { ...DEFAULT_POLICY.capabilities, ...(parsed.capabilities || {}) };
  if (!Array.isArray(parsed.approvedFolders)) parsed.approvedFolders = [];
  if (!Array.isArray(parsed.shellAllowlist)) parsed.shellAllowlist = [];
  if (!Array.isArray(parsed.chromeEvalAllowlist)) parsed.chromeEvalAllowlist = [];
  if (parsed.chromeEvalAllowlist.includes(expression)) return;
  parsed.chromeEvalAllowlist.push(expression);
  fs.mkdirSync(userDataPath, { recursive: true });
  fs.writeFileSync(file, JSON.stringify(parsed, null, 2) + '\n');
  console.log('[permissions] chrome.eval expression added to allowlist');
}

module.exports = {
  CAPABILITIES,
  POLICY_MODES,
  validateCapabilitySetting,
  ensurePermissionsPolicy,
  loadPolicy,
  setCapability,
  addShellCommand,
  isShellCommandAllowed,
  addChromeEvalCommand,
  isChromeEvalAllowed,
  policyFilePath,
  DEFAULT_POLICY,
  NEVER_ALLOW_CAPABILITIES,
  COMMAND_REMEMBER_CAPABILITIES,
  effectivePolicyMode,
  sanitizePromptAnswer,
};
