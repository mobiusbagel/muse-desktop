// Renderer for the permission prompt. All request data is inserted via
// textContent — never innerHTML — so a crafted path or target string
// cannot inject markup into this page.
'use strict';

const CAPABILITY_LABELS = {
  'fs.list': 'List folder contents',
  'fs.read': 'Read a file',
  'fs.write': 'Write a file',
  'shell.run': 'Run a command',
  'screen.capture': 'Take a screenshot',
  'chrome.launch': 'Control Chrome (dedicated profile)',
  'chrome.tabs': 'Manage Chrome tabs',
  'chrome.navigate': 'Navigate Chrome',
  'chrome.snapshot': 'Read a page in Chrome',
  'chrome.act': 'Click / press keys in Chrome',
  'chrome.type': 'Type into Chrome',
  'chrome.eval': 'Run a script in the page (Chrome)',
};

async function init() {
  const request = await window.musePrompt.getRequest();
  const capEl = document.getElementById('capability');
  const detailEl = document.getElementById('detail');
  if (!request) {
    capEl.textContent = 'Unknown request';
    detailEl.textContent = '';
    return;
  }
  capEl.textContent = CAPABILITY_LABELS[request.capability] || request.capability;
  detailEl.textContent = request.detail || '';

  const rememberBox = document.getElementById('remember');
  const rememberLabel = document.getElementById('rememberLabel');
  if (request.capability === 'shell.run') {
    // The detail IS the exact command: render it as a scrollable
    // monospace block, fully viewable, never truncated.
    detailEl.classList.add('command');
    // 0.6.1: the checkbox remembers THIS EXACT COMMAND ONLY (a
    // shellAllowlist entry). Any different command prompts again.
    // (The blanket shell "allow" added in 0.8.2 lives in Settings,
    // never on this checkbox.)
    rememberLabel.textContent =
      'Remember this exact command — allow it without asking from now on (any different command still asks)';
  }
  if (request.capability === 'chrome.eval') {
    // 0.7.0: chrome.eval is shell.run's twin — the detail IS the
    // exact page script, and the checkbox remembers THIS EXACT
    // SCRIPT ONLY (a chromeEvalAllowlist entry).
    detailEl.classList.add('command');
    rememberLabel.textContent =
      'Remember this exact script — allow it without asking from now on (any different script still asks)';
  }
  document.getElementById('allow').addEventListener('click', () => {
    window.musePrompt.respond({ allowed: true, remember: rememberBox.checked });
  });
  document.getElementById('deny').addEventListener('click', () => {
    window.musePrompt.respond({ allowed: false, remember: false });
  });
}

init();
