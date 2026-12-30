# Muse Bridge 1.0.0

**The Go rebuild: a slim native daemon replaces the Electron app.**

Same bridge, same 16 tools, same token, same port (47631) — new
body. Two small Go executables instead of an Electron app:

- **A Windows service** (`muse-bridge-service.exe`) owns the
  listener, file tools, and shell. It starts at boot, binds
  loopback plus the Tailscale address when remote access is on,
  and rebinds by itself when Tailscale moves.
- **A session companion** (`muse-bridge-companion.exe`) owns
  screen capture and the dedicated Chrome window, and carries
  the tray icon: live status, a **last request received at**
  line (so a dead tunnel and a dead daemon are distinguishable
  at a glance), and menu items that open the config and the
  audit log.

- **Permissions are config-only now — no prompts.** Each
  capability is allow or deny in a commented `config.toml`;
  `chrome.eval` stays gated by an exact-script allowlist, now
  in that config. The audit log still records every call. (The
  old blanket always-allow for shell simply becomes "allow" in
  the config.)
- **One installer.** `Muse-Bridge-Setup-1.0.0.exe` removes the
  Electron Bridge, installs both executables to
  `C:\Program Files\Muse Bridge`, and pins the shared data
  folder in the registry so service and companion read the same
  files. Your token, audit log, settings, and Chrome profile
  carry over in place — settings seed the new `config.toml` on
  first start, and the profile's sign-ins are untouched.
- **Self-update, same contract.** Signed releases only:
  SHA-256 against `SHA256SUMS.txt`, then the signer fingerprint
  must equal the pinned project certificate; the verified
  installer launches through WMI, outside the service's process
  tree. The update asset is `Muse-Bridge-Setup-<version>.exe`
  — a new name, so 0.8.x and 1.0 updaters can never cross-pick
  each other's releases.

# Muse Bridge 0.8.3

- **Installed-update installer launch fixed.** Updating an installed
  copy closed the app but the Setup wizard never appeared (first seen
  on the 0.8.1 → 0.8.2 update): the installer was spawned as a child
  of the app and died with it. It now launches through WMI, parented
  outside the app's process tree, with the old spawn as fallback.

# Muse Bridge 0.8.2

- **Blanket always-allow for shell commands.** Settings → Permissions
  now offers "allow" for shell commands, like every other capability.
  Flip it and shell commands run without prompts (still audit-logged).
  The prompt's remember checkbox is unchanged: it still remembers
  only the exact command shown. chrome.eval keeps its stricter rule.
- **Logon entry repoints itself.** If the start-at-logon entry points
  at a different copy of the app (e.g. the portable after installing),
  startup now re-registers it for the copy actually running.

# Muse Bridge 0.8.1

- **Permission prompt button renamed.** "Allow once" is now just
  "Allow" — the remember checkbox already decides whether the
  choice is kept, so the button no longer implies otherwise.

# Muse Bridge 0.8.0

**Muse Desktop becomes Muse Bridge: a headless daemon.**

The official Muse app now covers chat, general file access, GUI
control, and your real browser — so this app stops duplicating it
and keeps only what the official app cannot do: permission-gated
shell commands, whole-screen screenshots, scoped file access, and
the dedicated Chrome window, reachable over Tailscale with the same
prompts and audit log as before.

- **No more chat window.** The muse.ai shell, Jump List, and
  global hotkey are gone. The app lives in the tray: status lines,
  Remote Access, Bridge Activity, Settings, updates, Restart,
  Quit. Left-clicking the tray icon — or launching the app again —
  opens Settings.
- **Renamed, data migrated.** The app is **Muse Bridge** now
  (shortcuts, tray, window titles). Its data folder moves from
  `%APPDATA%\Muse` to `%APPDATA%\Muse Bridge`; on first run your
  settings, permissions (including remembered commands), bridge
  token, audit log, and Chrome profile are copied across
  automatically. The old folder is left untouched as a fallback,
  and the assistant folder itself keeps its name and location.
  Artifact names are unchanged (`Muse-Portable.exe`,
  `Muse-Setup-<version>.exe`), so updating from 0.7.0 just works.
- **Starts at logon** by default, so the bridge is up when you
  need it. Toggle in Settings.
- **Tailscale auto-rebind.** If Tailscale comes up after the app,
  the bridge now binds its tailnet listener by itself within
  seconds — no more restarting the app to make remote access work.
  Address changes and disconnects are handled the same way, and
  bind/unbind events show in Bridge Activity.
- **Six tools removed:** `fs.mkdir`, `fs.delete`, `fs.move`,
  `app.launch`, `process.list`, `process.kill` — the official app
  covers that ground. The bridge is 16 tools now. Old permission
  keys for them are ignored.
- **Storage cap removed.** The assistant folder has no size cap
  and no usage meter; `fs.write` no longer refuses on size.
- **Permissions in Settings.** Every capability's
  Ask / Always allow / Deny is editable in the Settings window
  (`shell.run` and `chrome.eval` still cannot be set to always
  allow — remembered exact strings remain the only silent path).

Everything else is unchanged: the same token, prompts, audit log,
dedicated Chrome profile, signed updates, and folder move flow.

# Muse Desktop 0.7.0

**Muse can drive a dedicated Chrome window on this PC now.**

A new Bridge tool family, `chrome.*`, lets Muse operate a Google
Chrome window through the Chrome DevTools Protocol — behind the
same token, permission prompts, and audit log as every other
Bridge tool.

- **A dedicated profile, not your browser.** The controlled Chrome
  uses its own profile (`%APPDATA%\Muse\chrome-profile`), kept
  across updates and completely separate from your everyday Chrome.
  You sign into sites there deliberately, once each. Your real
  Chrome — its tabs, its sessions — is never touched.
- **Loopback only, always.** Chrome is launched with its debugging
  port bound to `127.0.0.1` on an OS-assigned port. The port is
  never exposed to the LAN or the tailnet; the Bridge is the only
  door in.
- **Visible, always.** The controlled window is a normal window on
  your desktop — never headless, never hidden. You can watch
  everything it does and take over with your own mouse or keyboard
  at any time. Sign-in codes and 2FA remain yours to type.
- **The tools:** `chrome.launch` / `chrome.status` / `chrome.close`
  (one shared capability), `chrome.tabs` (list, open, switch,
  close), `chrome.navigate` (a URL, or back / forward / reload),
  `chrome.snapshot` (the page as structured text — links, buttons,
  and fields, each with an id — plus an optional screenshot),
  `chrome.click` and `chrome.press` (real input events on real
  elements, addressed by snapshot id or CSS selector),
  `chrome.type` (its prompt shows exactly what will be typed; the
  audit log records only the target and the character count), and
  `chrome.eval` (run a script in the page).
- **`chrome.eval` is gated exactly like `shell.run`.** The
  capability can never be set to always-allow — a hand-edited
  `permissions.json` cannot silence it. Its prompt shows the exact
  script, and "remember" stores that one exact script
  (`chromeEvalAllowlist` in `permissions.json`): change one
  character and it asks again. A stored "deny" still beats the
  list.
- **Passwords stay out of snapshots.** A snapshot reports a
  password field's type, never its value.

Everything else is unchanged. Updating works as before — portable
builds self-swap, installed builds offer **Install update** — and
skipping versions is fine: the updater always offers the latest
release.
