// System tray icon and its context menu.
//
// 0.8.0: the app is a headless Bridge daemon — there is no main
// window. The tray menu is the whole cockpit: two status lines
// (version; bridge state in the settings window's own wording), the
// Remote Access toggle, the two on-demand windows (Bridge Activity,
// Settings), the state-driven updates item, Restart, and Quit.
// A left-click on the icon opens Settings, the same surface a
// second launch opens.
//
// The menu is built by a PURE template function from an app-state
// snapshot, and createTray rebuilds it whenever main reports a
// state change (remote-access toggle, bridge rebind, updater
// state) — so what the menu says is always true: the Remote Access
// checkbox mirrors the setting, and the updates item turns into
// the pending restart when one is verified.
'use strict';

const { Tray, Menu, nativeImage } = require('electron');
const fs = require('fs');
const path = require('path');

// The updates item is the state-driven one:
//   checking        → disabled "Checking…"
//   ready           → "Restart to Update to <version>…" — its click
//                     runs the existing ready-prompt flow (main
//                     owns it); it never applies directly.
//   anything else   → "Check for Updates…" (idle, up-to-date, and
//     (idle family)     error/failed all land back here)
function updatesMenuItem(state, actions) {
  if (state.updateState === 'checking') {
    return { label: 'Checking…', enabled: false };
  }
  if (state.updateState === 'ready' && state.pendingVersion) {
    return { label: `Restart to Update to ${state.pendingVersion}…`, click: actions.onRestartUpdate };
  }
  return { label: 'Check for Updates…', click: actions.onCheckForUpdates };
}

// buildTrayMenuTemplate(state, actions) — the whole context menu
// as data, in display order. Pure: no Electron, no globals.
//
// state = {
//   version,           // app version, for the status line
//   bridgeStatusLabel, // the settings window's bridge status line
//                      // (bridgeNetwork's getBridgeStatus label)
//   remoteAccess,      // the bridgeRemoteAccess setting
//   updateState,       // updater state ('idle' | 'checking' |
//                      // 'up-to-date' | 'ready' | 'error')
//   pendingVersion,    // verified update's version when ready
// }
// actions = the click callbacks: onOpenActivity, onOpenSettings,
// onToggleRemoteAccess, onCheckForUpdates, onRestartUpdate,
// onRestart, onQuit.
function buildTrayMenuTemplate(state, actions) {
  return [
    // Status first: two disabled lines, version and bridge state,
    // in the same wording the settings window uses.
    { label: `Muse Bridge ${state.version}`, enabled: false },
    { label: state.bridgeStatusLabel, enabled: false },
    { type: 'separator' },
    {
      // Electron flips a checkbox item's checked before click
      // fires; the handler passes the item's new state through to
      // the one settings path (no parallel state here).
      label: 'Remote Access',
      type: 'checkbox',
      checked: !!state.remoteAccess,
      click: (menuItem) => actions.onToggleRemoteAccess(!!(menuItem && menuItem.checked)),
    },
    { type: 'separator' },
    { label: 'Bridge Activity…', click: actions.onOpenActivity },
    { label: 'Settings…', click: actions.onOpenSettings },
    { type: 'separator' },
    updatesMenuItem(state, actions),
    { label: 'Restart Muse Bridge', click: actions.onRestart },
    { label: 'Quit', click: actions.onQuit },
  ];
}

function createTray(deps) {
  const {
    onOpenActivity,
    onOpenSettings,
    onToggleRemoteAccess,
    onCheckForUpdates,
    onRestartUpdate,
    onRestart,
    onQuit,
    getMenuState,
  } = deps;
  // Muse logo at 16 px with a 32 px @2x representation for high-DPI trays.
  const assetsDir = path.join(__dirname, '..', 'assets');
  const icon = nativeImage.createFromPath(path.join(assetsDir, 'tray-16.png'));
  icon.addRepresentation({
    scaleFactor: 2,
    buffer: fs.readFileSync(path.join(assetsDir, 'tray-32.png')),
  });
  const tray = new Tray(icon);
  tray.setToolTip('Muse Bridge');

  const actions = {
    onOpenActivity,
    onOpenSettings,
    onToggleRemoteAccess,
    onCheckForUpdates,
    onRestartUpdate,
    onRestart,
    onQuit,
  };

  // Rebuild the menu from a fresh state snapshot. Called once at
  // creation and again by main whenever anything the menu renders
  // changes.
  function refreshMenu() {
    tray.setContextMenu(Menu.buildFromTemplate(buildTrayMenuTemplate(getMenuState(), actions)));
  }
  refreshMenu();

  // Left-click opens Settings — the daemon's one configuration
  // surface, and the same thing a second launch does.
  tray.on('click', onOpenSettings);
  return { tray, refreshMenu };
}

module.exports = { createTray, buildTrayMenuTemplate };
