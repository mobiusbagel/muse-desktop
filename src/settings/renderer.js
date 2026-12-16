// Renderer for the local settings page. Talks to the main process only via
// the window.museSettings bridge from preload.js. Controls and one-line
// state only — no explanatory prose (the standing UI rule).
'use strict';

const $ = (id) => document.getElementById(id);
const cleanErr = (err) =>
  String((err && err.message) || err).replace(/^Error invoking remote method '[^']+':\s*/, '');

// Capability labels mirror the permission prompt's (prompt/renderer.js).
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

const MODE_LABELS = { ask: 'Ask', allow: 'Always allow', deny: 'Deny' };

// Move-flow errors render as single plain sentences (0.2.4 design rule:
// the move UI carries no explanatory prose — controls and one-line state
// only). The engine's messages are mapped here, in the presentation
// layer; the engine itself is unchanged.
function shortMoveError(text) {
  const msg = String(text || '').split('\n')[0];
  if (/not enough free space/i.test(msg)) return 'Not enough free space there.';
  if (/could not check free space/i.test(msg)) return "Couldn't check free space there.";
  if (/destination is the current/i.test(msg)) return "That's already the current location.";
  if (/inside the (current|destination)/i.test(msg)) {
    return "The Muse folder can't be moved inside itself.";
  }
  if (/already in progress/i.test(msg)) return 'A move is already in progress.';
  if (/exists and is not a folder/i.test(msg)) return "That location isn't a folder.";
  return msg;
}

let state = null;
let pendingDest = null;

function setStatus(msg, isError = false) {
  const el = $('status');
  el.textContent = msg;
  el.className = isError ? 'status error' : 'status';
}

// One row per capability: label + mode select. A never-allow
// capability (shell.run, chrome.eval) gets no "Always allow"
// option — the gate would coerce it to Ask anyway, and the control
// must not claim otherwise. All text via textContent.
function renderPermissions() {
  const box = $('permissionRows');
  box.textContent = '';
  for (const row of state.permissions || []) {
    const div = document.createElement('div');
    div.className = 'perm-row';
    const label = document.createElement('span');
    label.textContent = CAPABILITY_LABELS[row.capability] || row.capability;
    const select = document.createElement('select');
    for (const mode of ['ask', 'allow', 'deny']) {
      if (mode === 'allow' && row.neverAllow) continue;
      const option = document.createElement('option');
      option.value = mode;
      option.textContent = MODE_LABELS[mode];
      select.appendChild(option);
    }
    // A stored "allow" on a never-allow capability (hand-edited
    // file) renders as Ask — the mode the gate actually applies.
    select.value = row.neverAllow && row.mode === 'allow' ? 'ask' : row.mode;
    select.addEventListener('change', async () => {
      try {
        state = await window.museSettings.setCapability(row.capability, select.value);
        render();
      } catch (err) {
        setStatus(cleanErr(err), true);
        await refresh();
      }
    });
    div.appendChild(label);
    div.appendChild(select);
    box.appendChild(div);
  }
  const approved = state.approvedFolders || [];
  $('approvedFoldersBox').classList.toggle('hidden', approved.length === 0);
  const approvedBox = $('approvedFolders');
  approvedBox.textContent = '';
  for (const folder of approved) {
    const div = document.createElement('div');
    div.className = 'path';
    div.style.marginTop = '6px';
    div.textContent = folder;
    approvedBox.appendChild(div);
  }
}

function render() {
  if (!state) return;
  $('folderPath').textContent = state.folder;
  $('moveBtn').disabled = state.moving;
  $('remoteAccessToggle').checked = !!state.bridgeRemoteAccess;
  $('bridgeStatus').textContent = state.bridgeStatus || '';
  $('startAtLogonToggle').checked = !!state.startAtLogon;
  renderPermissions();
  $('appVersionText').textContent = state.appVersion ? `Version ${state.appVersion}` : '';
  $('updateStatusText').textContent = state.updateStatus || '';
  // The rollback control exists only while a confirmed backup does
  // (0.5.8) — no version, no row.
  $('restoreRow').classList.toggle('hidden', !state.backupVersion);
  $('autoCheckToggle').checked = !!state.autoCheckUpdates;
  $('checkUpdatesBtn').disabled = state.updateStatus === 'Checking…';
}

async function refresh() {
  state = await window.museSettings.getState();
  render();
}

$('remoteAccessToggle').addEventListener('change', async (event) => {
  try {
    state = await window.museSettings.setRemoteAccess(event.target.checked);
    render();
  } catch (err) {
    setStatus(cleanErr(err), true);
    await refresh();
  }
});

$('startAtLogonToggle').addEventListener('change', async (event) => {
  try {
    state = await window.museSettings.setStartAtLogon(event.target.checked);
    render();
  } catch (err) {
    setStatus(cleanErr(err), true);
    await refresh();
  }
});

$('checkUpdatesBtn').addEventListener('click', async () => {
  try {
    $('updateStatusText').textContent = 'Checking…';
    $('checkUpdatesBtn').disabled = true;
    state = await window.museSettings.checkUpdates();
    render();
  } catch (err) {
    setStatus(cleanErr(err), true);
    await refresh();
  }
});

$('restorePrevBtn').addEventListener('click', async () => {
  try {
    $('restorePrevBtn').disabled = true;
    await window.museSettings.restorePrevious();
    // On success the app quits to perform the swap; nothing further
    // renders here.
  } catch (err) {
    setStatus(cleanErr(err), true);
    $('restorePrevBtn').disabled = false;
    await refresh();
  }
});

$('autoCheckToggle').addEventListener('change', async (event) => {
  try {
    state = await window.museSettings.setAutoCheck(event.target.checked);
    render();
  } catch (err) {
    setStatus(cleanErr(err), true);
    await refresh();
  }
});

$('moveBtn').addEventListener('click', async () => {
  setStatus('');
  let parent;
  try {
    parent = await window.museSettings.pickFolder();
  } catch (err) {
    setStatus(cleanErr(err), true);
    return;
  }
  if (!parent) return; // picker canceled: nothing happens
  // The picker chooses a parent location; the assistant folder is the
  // "Muse" folder inside it. precheckMove resolves and reports it.
  const pre = await window.museSettings.precheckMove(parent);
  if (!pre.ok) {
    setStatus(pre.errors.map(shortMoveError).join('\n'), true);
    return;
  }
  pendingDest = parent;
  // Confirm step: the new location, nothing else. A non-empty Muse
  // folder already there gets one extra line and a Merge button.
  if (pre.needsMergeConfirm) {
    $('confirmText').textContent =
      `That folder already has files.\nNew location:\n${pre.destination}`;
    $('confirmBtn').textContent = 'Merge';
  } else {
    $('confirmText').textContent = `New location:\n${pre.destination}`;
    $('confirmBtn').textContent = 'Move';
  }
  $('confirmBox').classList.remove('hidden');
});

$('confirmBtn').addEventListener('click', () => {
  $('confirmBox').classList.add('hidden');
  startMove();
});

$('confirmCancelBtn').addEventListener('click', () => {
  $('confirmBox').classList.add('hidden');
  pendingDest = null;
  setStatus('Move canceled.');
});

$('cancelMoveBtn').addEventListener('click', () => {
  window.museSettings.cancelMove();
  setStatus('Canceling…');
});

window.museSettings.onProgress((p) => {
  const pct = p.bytesTotal > 0 ? Math.floor((p.bytesDone / p.bytesTotal) * 100) : 100;
  $('progressBar').style.width = `${pct}%`;
  $('progressText').textContent = `${pct}%`;
});

async function startMove() {
  const dest = pendingDest;
  pendingDest = null;
  if (!dest) return;
  $('progressBox').classList.remove('hidden');
  $('progressBar').style.width = '0%';
  $('progressText').textContent = '0%';
  $('moveBtn').disabled = true;
  setStatus('Moving…');
  try {
    const res = await window.museSettings.startMove(dest);
    let msg = `Moved to ${res.to}`;
    if (res.remainsAtOld && res.remainsAtOld.length > 0) {
      msg += `\nCouldn't delete from the old folder:\n${res.remainsAtOld.join('\n')}`;
    }
    setStatus(msg);
  } catch (err) {
    setStatus(shortMoveError(cleanErr(err)), true);
  } finally {
    $('progressBox').classList.add('hidden');
    await refresh();
  }
}

refresh();
