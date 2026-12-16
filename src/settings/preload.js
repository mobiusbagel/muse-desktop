// Preload for the LOCAL settings page only. Exposes a minimal, purpose-built
// API over IPC.
'use strict';

const { contextBridge, ipcRenderer } = require('electron');

contextBridge.exposeInMainWorld('museSettings', {
  getState: () => ipcRenderer.invoke('settings:get-state'),
  setRemoteAccess: (enabled) => ipcRenderer.invoke('settings:set-remote-access', enabled),
  setStartAtLogon: (enabled) => ipcRenderer.invoke('settings:set-start-at-logon', enabled),
  setCapability: (capability, mode) =>
    ipcRenderer.invoke('settings:set-capability', capability, mode),
  checkUpdates: () => ipcRenderer.invoke('settings:check-updates'),
  restorePrevious: () => ipcRenderer.invoke('settings:restore-previous'),
  setAutoCheck: (enabled) => ipcRenderer.invoke('settings:set-auto-check', enabled),
  pickFolder: () => ipcRenderer.invoke('settings:pick-folder'),
  precheckMove: (dest) => ipcRenderer.invoke('settings:precheck-move', dest),
  startMove: (dest) => ipcRenderer.invoke('settings:start-move', dest),
  cancelMove: () => ipcRenderer.send('settings:cancel-move'),
  onProgress: (cb) => ipcRenderer.on('settings:move-progress', (_event, progress) => cb(progress)),
});
