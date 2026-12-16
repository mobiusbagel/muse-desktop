// The Settings window: a separate BrowserWindow loading a LOCAL
// bundled page; its preload exposes only the settings IPC bridge.
// Opened on demand from the tray (or by a second launch) — the
// daemon has no main window.
'use strict';

const { BrowserWindow } = require('electron');
const path = require('path');

function createSettingsWindow() {
  const win = new BrowserWindow({
    width: 620,
    height: 760,
    minWidth: 520,
    minHeight: 560,
    title: 'Muse Bridge — Settings',
    icon: path.join(__dirname, '..', 'assets', 'icon.png'),
    autoHideMenuBar: true,
    webPreferences: {
      preload: path.join(__dirname, 'settings', 'preload.js'),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
    },
  });
  win.loadFile(path.join(__dirname, 'settings', 'index.html'));
  return win;
}

module.exports = { createSettingsWindow };
