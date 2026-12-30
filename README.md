# Muse Bridge for Windows

A headless tray daemon that serves a **local bridge**: permission-gated
tools on this PC — shell commands, screenshots, scoped file access, and
a dedicated Chrome window — that Muse can call over loopback, or over
your Tailscale network when remote access is on. Every action is gated
by a permission policy you control, with prompts on this PC and an
audit log of everything that ran.

It is deliberately *not* a chat app. The official Muse app covers
chat, general file access, GUI control, and your real browser; this
daemon keeps only what that app cannot do. (Before 0.8.0 it was
"Muse Desktop", a standalone shell for muse.ai; 0.8.0 removed the
shell and renamed the app. Settings, permissions, the bridge token,
the audit log, and the Chrome profile migrate automatically from the
old `%APPDATA%\Muse` folder to `%APPDATA%\Muse Bridge` on first run —
copied, never moved, so the old folder stays as a fallback.)

- **appId:** `ai.muse.desktop` · **Version:** 0.8.0 · **Author:** Kris

## Getting it onto your PC

**1.0 (the Go rebuild — see REDESIGN.md):** one artifact,
`Muse-Bridge-Setup-<version>.exe`, built by
`scripts/build-release.sh` (see BUILD_NOTES.md). Run it elevated
once. It removes the old Electron Bridge (its data folder —
token, audit log, Chrome profile — is preserved in place),
installs two executables to `C:\Program Files\Muse Bridge`
(the `MuseBridge` Windows service and the per-user session
companion), pins the shared data directory
(`%APPDATA%\Muse Bridge`) in `HKLM\Software\Muse Bridge` so
the service and the companion read the same files, registers the
companion's logon Run entry, and starts the service. It is
idempotent — re-running it is also how a manual update installs
— and it logs every step to `%APPDATA%\Muse Bridge\install.log`.
There is no portable build and no folder wizard in 1.0: the
assistant folder carries over from the old app's settings (and is
a `config.toml` value from then on).

_(0.8.x, for reference: two artifacts — the NSIS
`Muse-Setup-<version>.exe` per-user installer and the single-file
`Muse-Portable.exe`.)_

**SmartScreen:** the build is signed with the project's own
self-signed certificate (see **Code signing** below), but until that
certificate is trusted on your PC, Windows still shows “This app is
unrecognized” the first time. Click **More info → Run anyway**. After
the one-time certificate install described below, the prompt goes
away and the publisher reads **Muse Desktop**.

## Code signing

The shipped executables are Authenticode-signed with the project's
own self-signed code-signing certificate:

- **Certificate:** CN **Muse Desktop** (a deliberately neutral name,
  kept across the 0.8.0 rename — the updater pins its fingerprint),
  RSA 3072, code-signing EKU only, valid Oct 2026 – Oct 2036.
  SHA-256 fingerprint:
  `0E:C7:DE:56:5D:F4:D6:70:32:07:47:5F:84:09:26:12:3D:03:BE:1B:8F:3D:38:C5:88:5F:22:D6:22:14:3B:DF`
- **Signatures** carry an RFC 3161 timestamp from DigiCert, so they
  remain valid after the certificate itself expires.
- **What is signed:** in 1.0, the service exe, the companion exe,
  and the installer exe (which embeds the first two, signed before
  staging) — signed from the build machine with `osslsigncode`
  (see `scripts/build-release.sh`), each verified against the
  pinned fingerprint above by `tools/fpcheck` before the build
  completes. In 0.8.x it was the app exe, the portable, and the
  Setup exe, signed as a pipeline stage (`scripts/sign-exe.js`).

**A self-signed signature is only meaningful once the PC trusts it.**
Out of the box, Windows shows the same “unrecognized app” prompt as
for an unsigned file — the signature just names a publisher
(**Muse Desktop**) instead of “Unknown publisher”. To make it
trusted, install the public certificate **once** on the PC:

- The public cert is `signing/muse-signing-cert.cer` in this project
  (check its fingerprint against the one above after copying it).
- Install it into **Trusted Root Certification Authorities** and
  **Trusted Publishers** (double-click the `.cer` → Install
  Certificate, or `certmgr.msc`).

From then on, builds signed with this certificate open without the
SmartScreen prompt. The private side of the certificate — the `.pfx`
and its password, also in `signing/` — never leaves the build
machine: `signing/` is not part of any public copy of this project,
and if it ever were compromised, the fix is to generate a new
certificate and trust that one instead.

## The assistant folder

The **assistant folder** is the Bridge's home turf on your PC — the
pre-approved scope for its file tools, and the working directory for
`shell.run`:

- Default location: `%USERPROFILE%\Muse` (e.g. `C:\Users\you\Muse`)
- It contains exactly two subfolders:
  - `Workspace` — Muse's working files and builds
  - `Shared` — files you drop in for Muse

**You never pick the assistant folder itself — you pick where it should
live.** Every folder picker (installer, first run, move) asks for a
*location*, and the app creates a folder named `Muse` there, with
`Workspace` and `Shared` inside. The folder keeps the name `Muse`
across the 0.8.0 rename; only the app and its data folder changed.

How the location gets chosen, in order:

1. **Installer:** the setup wizard has a page for it (Browse button,
   pre-filled with your home folder). The choice is handed to the app via
   `%APPDATA%\Muse Bridge\assistant-folder.txt`, which the app folds into
   its settings on first run and then deletes. Update installs never
   re-ask: if settings exist in either the new or the pre-rename data
   folder, the page is skipped.
2. **Portable:** on first run the app asks with a small dialog —
   **Choose location…** or **Use default**. It only asks once.
3. **Any time later:** tray icon → **Settings…** → **Move folder…**.

The current choice lives in **`%APPDATA%\Muse Bridge\settings.json`**:

```json
{ "assistantFolder": "C:\\Users\\you\\Muse", "bridgeRemoteAccess": false, "autoCheckUpdates": true, "startAtLogon": true }
```

Moving is built to be boring and safe: you pick a parent location,
confirm the full destination path, and the move is rename-or-copy with
verification, progress, cancel, and rollback — the setting flips only
after a verified copy, and the old folder is deleted last. While a
move runs, the bridge reports `storage: "moving"` and the file/shell/
screen tools refuse. Every attempt is logged to
`%APPDATA%\Muse Bridge\moves.log`.

## Everyday behavior

- **Tray-resident, no main window.** The tray menu is the cockpit:
  two disabled status lines (**Muse Bridge \<version\>** and the
  bridge status), a **Remote Access** checkbox, **Bridge
  Activity…**, **Settings…**, the updates item (**Check for
  Updates…** / **Checking…** / **Restart to Update to
  \<version\>…**), **Restart Muse Bridge**, and **Quit**. The menu
  is rebuilt from live state on every change, so its labels are
  always true. Left-clicking the icon opens Settings; launching
  the app a second time does the same (single instance).
- **Start at logon** is on by default (Settings toggle), so the
  bridge is up when you need it. Portable runs register the
  portable exe itself, not its temp extraction.
- **Settings window** (tray → **Settings…**): assistant folder +
  Move, Remote access with its one-line bridge status, Start at
  logon, a **Permissions** section (every capability's
  Ask / Always allow / Deny, plus approved folders), and Updates.
  Controls and one-line state only — no explanatory prose.
- **Bridge Activity window** (tray → **Bridge Activity…**): the
  audit log as plain-language lines, newest first (last 200),
  including tailnet bind/unbind events. A viewer only — it cannot
  edit or delete the log.

## Updates

**1.0:** the **service** updates itself from **GitHub Releases**
of the public repo (`mobiusbagel/muse-desktop`) — there are no
prompts anywhere in 1.0, updates included:

- **Check:** once a minute after the service starts, then daily.
  An update exists only for a non-draft, non-prerelease release
  tagged `v<semver>` strictly newer than the running version and
  carrying both assets below.
- **Download:** the release's `Muse-Bridge-Setup-<version>.exe`
  (the same installer as a first install — a different asset name
  from 0.8.x's `Muse-Setup-*.exe`, so the two generations can
  never cross-pick) and `SHA256SUMS.txt`, fetched into
  `%APPDATA%\Muse Bridge\updates\`.
- **Verify (fail-closed, both required):** the installer's
  SHA-256 must match its line in `SHA256SUMS.txt`, **and** its
  Authenticode signer fingerprint must equal the pinned
  certificate above. Any failure deletes the download, writes an
  audit-log line, and applies nothing.
- **Apply:** the service launches the verified installer through
  WMI (parented outside its own process tree), then stops
  itself; the installer swaps the exes and starts the service
  again. Every step is audit-logged (`update-available`,
  `update-verified`, `update-launched`, …) and the installer
  appends its own record to `install.log`.

_(0.8.x updated the Electron app the same fail-closed way, with a
tray/Settings prompt before applying and a one-generation
rollback for portable runs.)_

## Permissions policy

On first run the app writes **`%APPDATA%\Muse Bridge\permissions.json`**:
every capability defaults to `"ask"`, and `approvedFolders` starts
empty. The file is re-read on every bridge call, so edits (by hand or
in Settings → Permissions) take effect immediately. Two capabilities
can never be set to `"allow"`: `shell.run` and `chrome.eval` — see
below. Capability keys for methods removed in 0.8.0 (`fs.delete`,
`fs.move`, `app.launch`, `process.list`, `process.kill`) are ignored
if an older file still carries them.

## Local Bridge

The app runs an HTTP server on **127.0.0.1:47631**. By default that is
the only listener — nothing is exposed to the network. Turning on
**Remote access** adds a second listener on this machine's Tailscale
address; both listeners serve the same handler, with the same auth
and permission gates.

### Authentication

On first run the app generates a random per-install token in
**`%APPDATA%\Muse Bridge\bridge-token.txt`**. `POST /rpc` and
`GET /storage` require it as the `X-Bridge-Token` header; without it
they return 401. `GET /health` stays open so liveness checks need no
secret.

### Endpoints

- `GET /health` → `{ "app": "Muse Bridge", "version": "0.8.0", "bridge": "live", "storage": "ok" }`
  (`storage` becomes `"moving"` during a folder move)
- `GET /storage` *(token required)* → `{ folder, usedBytes }`
- `POST /rpc` *(token required)* — JSON body `{ "method": "...", "params": { ... } }`,
  response `{ "ok": true, "result": ... }` or `{ "ok": false, "error": { "code", "message" } }`.
  Request bodies are capped at 10 MB.

### Tools (16)

| Method | Params | Capability | Notes |
|---|---|---|---|
| `fs.list` | `path` | `fs.list` | Entries with name / type / size / createdAt / modifiedAt. `path` may be omitted (= assistant folder). |
| `fs.read` | `path` | `fs.read` | Text content. Files over **1 MB** are refused (`too_large`). |
| `fs.write` | `path`, `content` | `fs.write` | Creates parent folders (inside scope only). |
| `shell.run` | `command`, `timeoutMs` (optional) | `shell.run` | Runs a command in PowerShell (`-NoProfile -NonInteractive`), working directory = the assistant folder. Returns `stdout`, `stderr`, `exitCode`, `timedOut`, `truncated`. Timeout defaults to 30 s, hard-capped at 120 s (the process tree is killed on timeout); each stream is capped at 64 KB. **Always prompts — see below.** |
| `screen.capture` | `displayIndex` (optional), `maxWidth` (optional) | `screen.capture` | Screenshot of one display as PNG: `{ format, width, height, displayIndex, dataBase64 }`. `displayIndex` defaults to 0; `maxWidth` defaults to 2560 (downscale only, never upscale). A standard capability: a stored `"allow"` is honored. |
| `screen.list` | — | `screen.capture` | The connected displays: `{ displays: [{ index, width, height, scaleFactor, isPrimary }], count }`. `index` is the `displayIndex` `screen.capture` takes. |
| `chrome.launch` / `chrome.status` / `chrome.close` | `url` (launch, optional) | `chrome.launch` | Drive a **dedicated** Chrome profile (`%APPDATA%\Muse Bridge\chrome-profile`) over the DevTools Protocol. Debug port is loopback-only, OS-assigned; the window is always visible, never headless; your real Chrome is never touched. |
| `chrome.tabs` | `action`, `url`, `targetId` | `chrome.tabs` | List / open / activate / close tabs. |
| `chrome.navigate` | `url` or `action` | `chrome.navigate` | Go to a URL, or back / forward / reload. |
| `chrome.snapshot` | `screenshot` (optional) | `chrome.snapshot` | The page as structured text — interactive elements with ids, page text capped at 20k chars. Password fields report type only, never values. |
| `chrome.click` / `chrome.press` | `id` or `selector` / `key` | `chrome.act` | Real input events on real elements. |
| `chrome.type` | `id` or `selector`, `text`, `clear` | `chrome.type` | The prompt shows exactly what will be typed; the audit log records only the target and character count. |
| `chrome.eval` | `expression` | `chrome.eval` | Run a script in the page. **Gated exactly like `shell.run`.** |

Relative paths are resolved against the assistant folder.

### How a call is gated

1. **Scope (fs tools):** the path is resolved (symlinks and `..`
   included) and must land inside the assistant folder or an
   `approvedFolders` entry, or the call is refused with
   `scope_refused` — policy never gets a say. (`shell.run` is
   deliberately **not** path-scoped: a command has no single path.
   Its controls are the prompt and the audit log.)
2. **Moving:** while an assistant-folder move is in progress, fs
   tools, `shell.run`, `screen.capture` and `screen.list` refuse
   with `storage_moving`.
3. **Policy:** the capability's entry in `permissions.json`
   decides — `"allow"` runs it, `"deny"` refuses it
   (`permission_denied`), `"ask"` opens the permission prompt.

### The permission prompt

On `"ask"`, a small always-on-top window appears **on this PC**
naming the capability and the exact path / command / script
requested, with **Allow once** and **Deny** buttons and a
**remember** checkbox. No answer within **60 seconds** counts as a
denial, as does closing the window.

**`shell.run` and `chrome.eval` are stricter, by design.** The prompt
shows the **exact command/script string** in a scrollable monospace
block (fully viewable, never truncated), and the capability can
never run on a stored `"allow"` — the dispatcher coerces it to
`"ask"` at decision time. The one exception is per-string: checking
**remember** stores that one exact string (`shellAllowlist` /
`chromeEvalAllowlist` in `permissions.json`), and a byte-identical
repeat runs silently. Change one character and it asks again. A
stored `"deny"` still beats the list.

### Audit log

Every `/rpc` call appends one JSON line to
**`%APPDATA%\Muse Bridge\bridge-audit.log`**: timestamp, method, a
summary of the params (paths and write sizes — **never file
contents**), the decision (`allow`, `allowlist`, `ask-granted`,
`ask-denied`, `ask-timeout`, `deny`, `scope-refused`,
`storage-moving`, `unknown-method`) and the outcome. Rejected-token
calls are logged too, with method `null`. The deliberate exceptions
to "never contents": for `shell.run` / `chrome.eval` the summary
**is** the command/expression (capped at 500 characters) — it is the
action itself. Tailnet bind/unbind events are logged as app events.
The tray's **Bridge Activity…** window renders this log in plain
language.

## Remote access (Tailscale)

Settings → **Remote access (Tailscale)** (or the tray checkbox).
Default **off**.

- **Off:** the bridge listens on `127.0.0.1:47631` only — this PC.
- **On:** the bridge *additionally* listens on this machine's
  Tailscale IPv4 address (same port) — the `100.64.x.x`–`100.127.x.x`
  address Tailscale assigns. It never binds a LAN or public address,
  and never a wildcard.
- **Auto-rebind (0.8.0):** while remote access is on, the app
  re-probes every 15 seconds. If Tailscale comes up after the app,
  the tailnet listener binds itself — no restart, no toggle. If the
  address changes, the listener moves; if it disappears, the
  listener drops cleanly. Bind/unbind events land in the audit log
  and Bridge Activity.
- The status line always shows the current state:
  `Bridge: this PC only` · `Bridge: Tailscale — 100.x.y.z:47631` ·
  and, when no Tailscale address can be bound, the reason:
  `Bridge: Tailscale not connected` / `not running` /
  `not installed`.
- Toggling applies immediately — the listeners rebind, no relaunch.
- Nothing about the gates changes: `/rpc` and `/storage` still
  require the `X-Bridge-Token` on **every** listener.

**Windows Firewall:** the first time the app listens beyond loopback,
Windows may ask whether to allow it. Allow it — the listener is bound
only to the Tailscale address, so the opening reaches your Tailscale
network and nothing else.

## Development

```bash
npm install     # Electron 45 + electron-builder 26 (pinned)
npm start       # run the app from source
npm test        # gate/scope/auth + daemon test suite (plain Node, tests/run-tests.js)
npm run dist    # NSIS installer (needs Windows or Wine — see BUILD_NOTES.md)
npm run pack    # stage 1: unpacked app dir (dist/win-unpacked)
npm run stamp   # stage 1.5: stamp dist/win-unpacked/Muse Bridge.exe (name/version/icon resources, scripts/stamp-exe.js)
npm run dist:portable   # stage 2: portable single-file exe, built from the stamped prepackaged folder
npm run dist:setup      # NSIS installer from the stamped prepackaged folder
npm run verify:portable   # stage 3 (fail-safe): extract the final portable and assert its inner exe carries the stamp (icon bytes, FileDescription, FileVersion)
npm run sign:inner    # stage 1.75: Authenticode-sign dist/win-unpacked/Muse Bridge.exe (scripts/sign-exe.js, needs osslsigncode + signing/)
npm run sign:outer    # stage 3.5: Authenticode-sign the finished portable exe
npm run sign:setup    # Authenticode-sign the Setup exe
npm run release   # pack → stamp → sign:inner → dist:portable → verify:portable → sign:outer
npm run icons   # rebuild the icon set from assets/muse-logo-source.ico (scripts/make-icons.py, needs Python 3 + Pillow)
```

Project layout: `src/main.js` (daemon lifecycle, tray, single
instance, bridge listeners + tailnet auto-rebind, start-at-logon),
`src/tray.js` (pure menu template + tray), `src/bridge.js` (HTTP
server + token auth), `src/bridgeNetwork.js` (Tailscale address
selection, bridge status strings, rebind decision),
`src/tailscaleProbe.js` (Windows Tailscale client probes for the
status line), `src/rpc.js` (permission gate + tool implementations),
`src/permissions.js` (policy file + capability list),
`src/promptService.js` + `src/prompt/` (permission-prompt window),
`src/bridgeAuth.js` (per-install token), `src/bridgeAudit.js`
(audit log), `src/bridgeActivity.js` (audit-log parser/formatter) +
`src/activityWindow.js` + `src/activity/` (Bridge Activity page),
`src/settings.js`, `src/assistantFolder.js`, `src/moveFolder.js`
(relocation engine), `src/settingsWindow.js` + `src/settings/`
(settings page), `src/settingsHandlers.js`, `src/screenCapture.js`,
`src/chromeControl.js` (dedicated-Chrome DevTools control),
`src/userDataMigration.js` (0.8.0 rename migration),
`src/updater.js` (GitHub-Releases updater: check / download / dual
verification / WMI-launched self-swap + apply log),
`src/restartApp.js`, `src/formatBytes.js`, `tests/run-tests.js`,
`scripts/stamp-exe.js`, `scripts/sign-exe.js`,
`scripts/verify-portable.js`, `signing/` (the code-signing
certificate's private half + public cert — never published),
`public-tree/` (the staged public repo content),
`build/installer.nsh` (NSIS folder-picker page).

Release history lives in BUILD_NOTES.md.
