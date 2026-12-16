// Muse Bridge — main process.
// A headless tray daemon: no main window, no chat shell (0.8.0).
// It exists to serve the Local Bridge — permission-gated shell,
// screen, file-scope, and dedicated-Chrome tools that the official
// Muse app cannot run — reachable on loopback, and over Tailscale
// when remote access is on. Settings and Bridge Activity windows
// open on demand from the tray; a second launch opens Settings.
'use strict';

const { app, ipcMain, dialog, desktopCapturer, screen } = require('electron');
const os = require('os');
const fs = require('fs');
const http = require('http');
const path = require('path');
const { spawn } = require('child_process');
const { createTray } = require('./tray');
const { restartApp, defaultLaunchExeViaWmi } = require('./restartApp');
const { startBridgeSet, BRIDGE_PORT } = require('./bridge');
const { getBridgeStatus, findTailscaleAddress, tailnetRebindAction } = require('./bridgeNetwork');
const { probeTailscaleClient } = require('./tailscaleProbe');
const { ensurePermissionsPolicy } = require('./permissions');
const { ensureSettings, saveSettings } = require('./settings');
const { ensureAssistantFolder, getStorageInfo, createAssistantFolderAt } = require('./assistantFolder');
const { createSettingsWindow } = require('./settingsWindow');
const { createActivityWindow, registerActivityHandlers } = require('./activityWindow');
const { registerSettingsHandlers, setRemoteAccess } = require('./settingsHandlers');
const { ensureBridgeToken } = require('./bridgeAuth');
const { createRpcHandler } = require('./rpc');
const { createScreenCapture, createScreenList } = require('./screenCapture');
const { createChromeControl } = require('./chromeControl');
const { createUpdater } = require('./updater');
const { createPermissionPromptService } = require('./promptService');
const { appendAuditLog } = require('./bridgeAudit');
const { migrateUserData } = require('./userDataMigration');
const { formatBytes } = require('./formatBytes');

// Pin userData to %APPDATA%/Muse Bridge no matter how the package
// is named. (Pre-0.8.0 builds pinned %APPDATA%/Muse; the first
// 0.8.0 run migrates that folder's contents across — see
// userDataMigration.js, invoked before anything reads userData.)
app.setName('Muse Bridge');
app.setPath('userData', path.join(app.getPath('appData'), 'Muse Bridge'));

// Windows taskbar identity: grouping and notifications key off the
// AppUserModelID. Pin it to the packaged appId (ai.muse.desktop,
// unchanged by the rename) before any window is created.
if (process.platform === 'win32') {
  app.setAppUserModelId('ai.muse.desktop');
}

// How often the tailnet listener is re-probed while remote access
// is on (0.8.0 auto-rebind). 15 s keeps a Tailscale that comes up
// after the app usable within seconds, at the cost of one
// networkInterfaces() enumeration — no tasklist probe on this path.
const TAILNET_REBIND_POLL_MS = 15_000;

let settingsWindow = null;
let activityWindow = null;
let trayHandle = null;
let bridgeSet = null;
let bridgeDeps = null;
let updater = null;
let isQuitting = false;
// The tailnet IPv4 the bridge listener is actually bound to right
// now (null = loopback only). Set by onBridgeListen when the bind
// succeeds, cleared whenever listeners restart — the auto-rebind
// poll compares it against the address Tailscale currently offers.
let boundTailnetAddress = null;
let tailnetPollTimer = null;

// Chrome control transport (0.7.0). chromeControl.js holds the
// logic; these are the real OS pieces it injects. The DevTools
// endpoint is loopback-only — every URL chromeControl.js builds
// points at 127.0.0.1, and nothing here talks anywhere else.
function findChromeExecutable() {
  const candidates = [
    path.join(process.env.ProgramFiles || 'C:\\Program Files', 'Google', 'Chrome', 'Application', 'chrome.exe'),
    path.join(process.env['ProgramFiles(x86)'] || 'C:\\Program Files (x86)', 'Google', 'Chrome', 'Application', 'chrome.exe'),
  ];
  if (process.env.LOCALAPPDATA) {
    candidates.push(path.join(process.env.LOCALAPPDATA, 'Google', 'Chrome', 'Application', 'chrome.exe'));
  }
  for (const candidate of candidates) {
    try {
      if (fs.existsSync(candidate)) return candidate;
    } catch {
      // Keep looking.
    }
  }
  return null;
}

function httpJsonRequest(url) {
  return new Promise((resolve, reject) => {
    const req = http.get(url, (res) => {
      const chunks = [];
      res.on('data', (chunk) => chunks.push(chunk));
      res.on('end', () => {
        try {
          resolve(JSON.parse(Buffer.concat(chunks).toString('utf8')));
        } catch (err) {
          reject(err);
        }
      });
    });
    req.on('error', reject);
    req.setTimeout(10_000, () => req.destroy(new Error('DevTools HTTP request timed out.')));
  });
}

function connectDevToolsWebSocket(url) {
  return new Promise((resolve, reject) => {
    if (typeof WebSocket !== 'function') {
      reject(new Error('This runtime has no WebSocket client for the DevTools connection.'));
      return;
    }
    const ws = new WebSocket(url);
    const adapter = {
      send: (str) => ws.send(str),
      onMessage: (fn) => ws.addEventListener('message', (event) => fn(String(event.data))),
      onClose: (fn) => ws.addEventListener('close', () => fn()),
      close: () => {
        try {
          ws.close();
        } catch {
          // Already closed.
        }
      },
    };
    ws.addEventListener('open', () => resolve(adapter), { once: true });
    ws.addEventListener('error', () => reject(new Error('Could not open the DevTools websocket.')), { once: true });
  });
}

// The bridge status for the settings window and tray, computed
// fresh from the live setting + current interfaces (pure logic in
// bridgeNetwork.js). When remote access is on, the Tailscale
// client probes are gathered too, so an unbound status can say why
// (not connected / not running / not installed); probing costs a
// tasklist call, so it only happens in that one case. Probes never
// affect which hosts get bound.
function currentBridgeStatus() {
  const enabled = !!(context.settings && context.settings.bridgeRemoteAccess);
  return getBridgeStatus(
    enabled,
    os.networkInterfaces(),
    BRIDGE_PORT,
    enabled ? probeTailscaleClient() : null,
  );
}

function onBridgeListen({ host, address, port }) {
  if (host === '127.0.0.1') return; // loopback bind is logged by bridge.js
  // A non-loopback bind is by construction the Tailscale address — the
  // only other host the bind set ever produces. Never log the token.
  boundTailnetAddress = address;
  console.log(`[bridge] remote access: Tailscale listener bound at http://${address}:${port} (X-Bridge-Token required)`);
  appendAuditLog(context.userDataPath, {
    ts: new Date().toISOString(),
    event: 'tailnet_listener_bound',
    address: `${address}:${port}`,
  });
  refreshTrayMenu();
}

// (Re)bind the bridge listeners to match the remote-access setting
// and the tailnet address Tailscale currently offers: loopback
// always; the Tailscale IPv4 too when the setting is on and an
// address exists. Called on toggle and by the auto-rebind poll —
// applies live, no relaunch needed. Dropping a previously bound
// tailnet listener is audited as tailnet_listener_unbound, the
// pair to onBridgeListen's bound note.
async function restartBridgeListeners() {
  const previouslyBound = boundTailnetAddress;
  if (bridgeSet) {
    const previous = bridgeSet;
    bridgeSet = null;
    boundTailnetAddress = null;
    await previous.closeAll();
  }
  if (!bridgeDeps) return;
  const enabled = !!(context.settings && context.settings.bridgeRemoteAccess);
  const tailnetAddress = enabled ? findTailscaleAddress(os.networkInterfaces()) : null;
  const hosts = ['127.0.0.1'];
  if (tailnetAddress) hosts.push(tailnetAddress);
  if (enabled && !tailnetAddress) {
    console.log('[bridge] remote access is on, but no Tailscale address was detected — loopback only');
  }
  if (previouslyBound && previouslyBound !== tailnetAddress) {
    console.log(`[bridge] remote access: Tailscale listener unbound (${previouslyBound}:${BRIDGE_PORT})`);
    appendAuditLog(context.userDataPath, {
      ts: new Date().toISOString(),
      event: 'tailnet_listener_unbound',
      address: `${previouslyBound}:${BRIDGE_PORT}`,
    });
  }
  bridgeSet = startBridgeSet({ ...bridgeDeps, hosts, port: BRIDGE_PORT, onListen: onBridgeListen });
  refreshTrayMenu();
}

// Tailscale auto-rebind (0.8.0): while remote access is on, poll
// for the tailnet address appearing, changing, or disappearing,
// and rebind without an app restart. This fixes the standing
// failure where the app started before Tailscale and stayed
// loopback-only until restarted — with the status line claiming
// the tailnet address the whole time. The decision is pure
// (bridgeNetwork.tailnetRebindAction); this is just the timer and
// the apply. A bind that fails (address vanished mid-race) leaves
// boundTailnetAddress unset, so the next poll retries.
function pollTailnetRebind() {
  if (!bridgeDeps || isQuitting) return;
  const enabled = !!(context.settings && context.settings.bridgeRemoteAccess);
  const { action } = tailnetRebindAction(enabled, boundTailnetAddress, os.networkInterfaces());
  if (action === 'none') return;
  console.log(`[bridge] tailnet ${action}: rebinding listeners`);
  restartBridgeListeners().catch((err) => {
    console.error('[bridge] tailnet rebind failed:', err.message);
  });
}

function startTailnetPoll() {
  if (tailnetPollTimer) return;
  tailnetPollTimer = setInterval(pollTailnetRebind, TAILNET_REBIND_POLL_MS);
  if (tailnetPollTimer.unref) tailnetPollTimer.unref();
}

// Start at logon (0.8.0): the setting is the source of truth,
// applied to the OS login item at startup and on toggle. Portable
// runs must register the portable exe itself — process.execPath
// inside a portable run is the temp extraction, which is gone by
// next logon. Windows only; the daemon ships for Windows.
function applyStartAtLogon(enabled) {
  if (process.platform !== 'win32') return;
  const exePath = process.env.PORTABLE_EXECUTABLE_FILE || process.execPath;
  try {
    if (enabled) {
      // Electron does not reliably repoint an existing login item at
      // a new path (observed 2026-12-15: portable registration
      // survived the installed daemon's first launch). If the item
      // is not registered for THIS exe, clear it first, then set.
      if (!app.getLoginItemSettings({ path: exePath }).openAtLogin) {
        app.setLoginItemSettings({ openAtLogin: false, path: exePath });
        app.setLoginItemSettings({ openAtLogin: true, path: exePath });
      }
    } else {
      app.setLoginItemSettings({ openAtLogin: false, path: exePath });
    }
    console.log(`[startup] start at logon ${enabled ? 'enabled' : 'disabled'}`);
  } catch (err) {
    console.error('[startup] could not set login item:', err.message);
  }
}

// Shared state for the settings window / move engine / bridge. `settings`
// is the live object: a successful folder move mutates it in place, so
// permission scoping follows immediately.
const context = {
  userDataPath: null,
  settings: null,
  moving: false,
  abortController: null,
  getSettingsWindow: () => settingsWindow,
  getBridgeStatus: () => currentBridgeStatus(),
  applyBridgeAccess: () => restartBridgeListeners(),
  applyStartAtLogon: (enabled) => applyStartAtLogon(enabled),
  getUpdateState: () => (updater ? updater.getState() : null),
  checkForUpdates: () =>
    updater
      ? updater.check().then((s) => {
          refreshTrayMenu();
          return s;
        })
      : Promise.resolve(null),
  // Restore previous version (0.5.8): the settings window's one
  // rollback control runs the updater's reverse swap; a successful
  // start quits the app through the updater's onApplyStarted, like
  // a forward apply.
  restorePreviousUpdate: () => (updater ? updater.restorePrevious() : { ok: false, reason: 'no-updater' }),
  // The shared remote-access path (settingsHandlers) calls this
  // after a toggle so the tray menu's checkbox + status line stay
  // true no matter which surface flipped the setting.
  refreshTrayMenu: () => refreshTrayMenu(),
};

function openSettingsWindow() {
  if (settingsWindow && !settingsWindow.isDestroyed()) {
    settingsWindow.show();
    settingsWindow.focus();
    return;
  }
  settingsWindow = createSettingsWindow();
  settingsWindow.on('closed', () => {
    settingsWindow = null;
  });
}

function openActivityWindow() {
  if (activityWindow && !activityWindow.isDestroyed()) {
    activityWindow.show();
    activityWindow.focus();
    return;
  }
  activityWindow = createActivityWindow();
  activityWindow.on('closed', () => {
    activityWindow = null;
  });
}

// --- Tray menu state ---------------------------------------------------------
// The tray menu is rebuilt from a fresh snapshot whenever anything
// it renders changes: the remote-access setting (either surface —
// the shared settings path calls context.refreshTrayMenu), bridge
// rebinds, and updater state transitions.
function trayMenuState() {
  const s = updater ? updater.getState() : null;
  return {
    version: app.getVersion(),
    bridgeStatusLabel: currentBridgeStatus().label,
    remoteAccess: !!(context.settings && context.settings.bridgeRemoteAccess),
    updateState: s ? s.state : 'idle',
    pendingVersion: s ? s.pendingVersion : null,
  };
}

function refreshTrayMenu() {
  if (trayHandle) trayHandle.refreshMenu();
}

// The tray's updates item, idle family: run a check and keep the
// menu honest while it runs (state reads 'checking' synchronously;
// refresh again when it settles into ready/up-to-date/error).
function trayCheckForUpdates() {
  if (!updater) return;
  const pending = updater.check();
  refreshTrayMenu();
  pending.then(
    () => refreshTrayMenu(),
    () => refreshTrayMenu(),
  );
}

// The tray's updates item, ready state: the EXISTING ready prompt
// (same dialog, same confirm semantics as the onReady flow) — the
// menu item never applies an update by itself.
function trayRestartToUpdate() {
  if (!updater) return;
  const s = updater.getState();
  if (s.state === 'ready' && s.pendingVersion) {
    showUpdatePrompt({ version: s.pendingVersion, canApply: s.canApply, canInstall: s.canInstall });
  }
}

// The tray's Remote Access checkbox runs the one settings path
// (settingsHandlers.setRemoteAccess — the settings window's toggle
// is the same code, including persistence, live rebind, and the
// tray-menu refresh at the end).
function trayToggleRemoteAccess(enabled) {
  setRemoteAccess(context, enabled).catch((err) => {
    console.error('[settings] remote access toggle failed:', err.message);
  });
}

// "Restart Muse Bridge": portable runs relaunch the portable exe
// via WMI (outside the stub's process tree — see restartApp.js),
// other runs via app.relaunch(); a WMI failure falls back to
// relaunch. Either way this instance then quits through the
// normal path.
function restartBridge() {
  const { via } = restartApp({
    portableExePath: process.env.PORTABLE_EXECUTABLE_FILE || null,
    launchViaWmi: defaultLaunchExeViaWmi,
    relaunch: () => app.relaunch(),
    quit: quitApp,
  });
  console.log(`[restart] next instance launched via ${via}`);
}

function quitApp() {
  isQuitting = true;
  app.quit();
}

// The updater's only prompt (0.5.0): a verified download is ready.
// Portable runs apply it by self-swap ("Restart to update");
// installed runs apply it by launching the verified installer
// (0.6.2, "Install update" — the app closes and the Setup swaps
// the build in place). A run with neither path gets the one-line
// reason instead of an action. "Later" keeps the verified file
// and the offer comes back on the next launch's check.
let updatePromptOpen = false;
function showUpdatePrompt(info) {
  if (updatePromptOpen) return;
  updatePromptOpen = true;
  const options = {
    type: 'info',
    title: 'Muse Bridge',
    message: `Muse Bridge ${info.version} is ready`,
  };
  const actionable = Boolean(info.canApply || info.canInstall);
  if (info.canApply) {
    options.buttons = ['Restart to update', 'Later'];
    options.defaultId = 0;
    options.cancelId = 1;
  } else if (info.canInstall) {
    options.buttons = ['Install update', 'Later'];
    options.defaultId = 0;
    options.cancelId = 1;
    options.detail = 'Muse Bridge will close and the verified installer will update it in place.';
  } else {
    options.buttons = ['OK'];
    options.detail = 'Updates can only be applied from the portable build.';
  }
  dialog
    .showMessageBox(options)
    .then(({ response }) => {
      if (actionable && response === 0 && updater) updater.apply();
    })
    .catch(() => {})
    .finally(() => {
      updatePromptOpen = false;
    });
}

// First-run assistant-folder picker. This is the fallback for installs
// that didn't come through the NSIS installer (which asks during setup
// and hands the choice over via assistant-folder.txt): on a true first
// run with no installer choice and nothing migrated, ask once here.
// Later changes go through the settings window (tray -> Settings).
async function maybePromptForAssistantFolder(userDataPath, settings) {
  const { response } = await dialog.showMessageBox({
    type: 'question',
    buttons: ['Choose location…', 'Use default'],
    defaultId: 1,
    cancelId: 1,
    title: 'Muse Bridge — Assistant Folder',
    message: 'Where should the Muse folder live?',
    detail:
      'The assistant folder is the Bridge\'s home turf on this PC: its Workspace ' +
      'and the files you share with it (in Shared) live there. Pick a location ' +
      'and a folder named "Muse" will be created there for you.' +
      `\n\nDefault: ${settings.assistantFolder}` +
      '\n\nYou can move it later from the tray menu (Settings).',
  });
  if (response !== 0) return;
  const picked = await dialog.showOpenDialog({
    title: 'Choose where the Muse folder should live',
    properties: ['openDirectory', 'createDirectory'],
  });
  if (!picked.canceled && picked.filePaths.length > 0) {
    // The picker chose a parent location; the app creates the Muse
    // folder (with Workspace + Shared) inside it.
    settings.assistantFolder = createAssistantFolderAt(picked.filePaths[0]);
    saveSettings(userDataPath, settings);
    console.log('[settings] assistant folder chosen on first run:', settings.assistantFolder);
  }
}

// --- Single instance ---------------------------------------------------------
const gotSingleInstanceLock = app.requestSingleInstanceLock();
if (!gotSingleInstanceLock) {
  app.quit();
} else {
  // A second launch opens Settings — the daemon's one configuration
  // surface (0.8.0; there is no main window to focus).
  app.on('second-instance', () => {
    openSettingsWindow();
  });

  app.whenReady().then(async () => {
    const userDataPath = app.getPath('userData');
    context.userDataPath = userDataPath;

    // 0.8.0 rename migration, before anything reads userData:
    // copy settings / permissions / token / audit log / chrome
    // profile across from the pre-rename %APPDATA%\Muse folder.
    // Copy-only and missing-only — see userDataMigration.js.
    const migration = migrateUserData(path.join(app.getPath('appData'), 'Muse'), userDataPath);
    if (migration.copied.length > 0) {
      console.log(`[migration] copied from previous userData: ${migration.copied.join(', ')}`);
    }
    for (const failure of migration.failed) {
      console.error(`[migration] could not copy ${failure.name}: ${failure.error}`);
    }

    ensurePermissionsPolicy(userDataPath);

    const ensured = ensureSettings(userDataPath);
    const settings = ensured.values;
    context.settings = settings;
    if (ensured.created && !ensured.fromInstaller) {
      await maybePromptForAssistantFolder(userDataPath, settings);
    }
    try {
      ensureAssistantFolder(settings);
      const info = getStorageInfo(settings);
      console.log(`[assistant-folder] ${info.folder} — ${formatBytes(info.usedBytes)} used`);
    } catch (err) {
      console.error('[assistant-folder] setup failed:', err.message);
    }

    // Start at logon: apply the setting (default on) so the login
    // item always matches it, including the first 0.8.0 run.
    applyStartAtLogon(settings.startAtLogon !== false);

    registerSettingsHandlers(ipcMain, context);
    registerActivityHandlers(() => context.userDataPath);

    // Bridge token, PC-side permission prompts, and the tool
    // dispatcher that gates every /rpc call through permissions.json.
    const bridgeToken = ensureBridgeToken(userDataPath);
    const promptService = createPermissionPromptService();
    const handleRpc = createRpcHandler({
      userDataPath,
      getSettings: () => context.settings,
      isMoving: () => context.moving,
      prompt: (request) => promptService.ask(request),
      // 0.5.1: screen.capture runs on Electron's desktopCapturer;
      // screenCapture.js holds the (unit-tested) validation/scaling.
      captureScreen: createScreenCapture({
        getSources: (options) => desktopCapturer.getSources(options),
      }),
      // 0.5.3: screen.list reads Electron's screen module. INDEX
      // ALIGNMENT is the contract (see screenCapture.js): the list
      // must be ordered the way desktopCapturer orders its screen
      // sources, so an entry's index is capture's displayIndex for
      // the same display. Both enumerations come from Electron, but
      // the provider does not trust them to agree implicitly — it
      // re-orders getAllDisplays() by matching each capturer
      // source's display_id to the Display.id it belongs to, in
      // source order. Displays the capturer did not enumerate keep
      // their relative order at the end; if the capturer call fails
      // outright, getAllDisplays() order is used as-is. width/height
      // are DIP sizes (Display.size), scaleFactor and the primary
      // flag ride along for the module to normalize.
      listScreens: createScreenList({
        getDisplays: async () => {
          const displays = screen.getAllDisplays();
          const primaryId = screen.getPrimaryDisplay().id;
          let ordered = displays;
          try {
            const sources = await desktopCapturer.getSources({
              types: ['screen'],
              thumbnailSize: { width: 1, height: 1 },
            });
            const byId = new Map(displays.map((d) => [String(d.id), d]));
            const aligned = [];
            for (const source of sources) {
              const match = byId.get(String(source.display_id));
              if (match) {
                aligned.push(match);
                byId.delete(String(source.display_id));
              }
            }
            ordered = [...aligned, ...byId.values()];
          } catch {
            // Capturer unavailable: fall back to screen-module order.
          }
          return ordered.map((d) => ({
            width: d.size.width,
            height: d.size.height,
            scaleFactor: d.scaleFactor,
            isPrimary: d.id === primaryId,
          }));
        },
      }),
      // 0.7.0: chrome.* — drive the dedicated Chrome profile
      // (userData/chrome-profile) over DevTools. The transport is
      // wired here; validation, gating and the CDP client live in
      // chromeControl.js + rpc.js.
      chromeControl: createChromeControl({
        profileDir: path.join(userDataPath, 'chrome-profile'),
        findChrome: findChromeExecutable,
        spawn: (exe, args) => spawn(exe, args, { stdio: 'ignore' }),
        httpRequest: httpJsonRequest,
        connectWebSocket: connectDevToolsWebSocket,
      }),
    });

    bridgeDeps = {
      version: app.getVersion(),
      getStorageInfo: () => getStorageInfo(context.settings),
      isMoving: () => context.moving,
      getBridgeToken: () => bridgeToken,
      handleRpc,
      onAuthFailure: () =>
        appendAuditLog(userDataPath, {
          ts: new Date().toISOString(),
          method: null,
          params: {},
          decision: 'auth-rejected',
          outcome: 'refused',
          error: 'unauthorized',
        }),
    };
    await restartBridgeListeners();
    startTailnetPoll();

    // 0.5.0: the in-app updater (GitHub Releases; downloads verified
    // against SHA256SUMS.txt AND the pinned Muse Desktop signing
    // cert before anything is offered — see updater.js). Applying
    // replaces this exe, which only portable runs can do.
    updater = createUpdater({
      currentVersion: app.getVersion(),
      userDataPath,
      canApply: !!process.env.PORTABLE_EXECUTABLE_FILE,
      // 0.6.2: anything that is not the portable build is an
      // installed run, whose update path is the verified installer.
      canInstall: !process.env.PORTABLE_EXECUTABLE_FILE,
      getCurrentExePath: () => process.env.PORTABLE_EXECUTABLE_FILE,
      audit: (entry) => appendAuditLog(userDataPath, entry),
      onReady: (info) => {
        refreshTrayMenu();
        showUpdatePrompt(info);
      },
      onApplyStarted: () => quitApp(),
    });
    // 0.5.8: judge the pending record a previous apply left behind
    // against the apply log (see updater.js) — a successful swap
    // into THIS version becomes the confirmed last-update marker
    // the settings Restore control reads; anything else is
    // consumed without one.
    updater.reconcileUpdateMarker();
    updater.cleanupStaleArtifacts();
    if (settings.autoCheckUpdates) {
      const launchCheckTimer = setTimeout(() => {
        updater
          .check()
          .catch(() => {})
          .finally(() => refreshTrayMenu());
      }, 15_000);
      if (launchCheckTimer.unref) launchCheckTimer.unref();
    }

    // Tray-resident from cold start: no window opens. Settings and
    // Bridge Activity are on demand from the tray menu.
    trayHandle = createTray({
      onOpenActivity: openActivityWindow,
      onOpenSettings: openSettingsWindow,
      onToggleRemoteAccess: trayToggleRemoteAccess,
      onCheckForUpdates: trayCheckForUpdates,
      onRestartUpdate: trayRestartToUpdate,
      onRestart: restartBridge,
      onQuit: quitApp,
      getMenuState: trayMenuState,
    });
    refreshTrayMenu();

    app.on('activate', openSettingsWindow); // macOS nicety; harmless on Windows
  });
}

app.on('before-quit', () => {
  isQuitting = true;
});

app.on('will-quit', () => {
  if (tailnetPollTimer) clearInterval(tailnetPollTimer);
  if (bridgeSet) bridgeSet.closeAll();
});

// The daemon is tray-resident: an empty window list is the normal
// state, and closing Settings/Activity never quits it.
app.on('window-all-closed', () => {});
