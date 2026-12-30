# BUILD_NOTES — Muse Desktop Phase 1

## Artifacts produced (in `dist/`)

| Artifact | Size | Notes |
|---|---|---|
| `Muse-Portable-0.1.0.exe` | 109,282,377 bytes (~104 MB) | Single-file portable build; the recommended way to run Phase 1. |
| `Muse-win-unpacked-0.1.0.zip` | 158,378,488 bytes (~151 MB) | Zipped `win-unpacked/` folder (357 MB unpacked); run `Muse.exe` inside. |
| `win-unpacked/` | 357 MB | The unpacked app, also runnable as-is. |

**There is no `Muse-Setup-0.1.0.exe` NSIS installer from this build
machine** — see “Why the NSIS installer is not in dist/” below. This is
the fallback the Phase 1 brief specified (portable target + zipped
win-unpacked), not a silent substitution.

## Environment & exact versions

- Build host: this Linux VM (Ubuntu 24.04, root), Node **v24.22.1**, npm **10.9.4**
- **electron 45.0.0** and **electron-builder 26.18.0** (latest stable per npm
  at build time; pinned exactly in `package.json`)
- App version **0.1.0**, appId `ai.muse.desktop`, productName `Muse`, author Kris

## Build commands run

```bash
npm install --no-audit --no-fund          # 283 packages, ~46s
node scripts/make-icons.js                # generates assets/*.png + build/icon.png
npx electron-builder --win nsis           # attempts 1–4, see history below
npx electron-builder --win portable       # final shipped artifact (exit 0)
zip -rq Muse-win-unpacked-0.1.0.zip win-unpacked
```

## Build history & fallbacks (honest log)

1. **NSIS attempt 1 (default executable editing):** failed with
   `wine process failed ENOENT` while electron-builder edited the
   `elevate.exe` resources. Per the brief's anticipated fallback,
   `win.signAndEditExecutable` was set to **false** and kept. Consequence:
   no icon/metadata stamping of executables — the unpacked `Muse.exe`
   keeps the default Electron *file* icon (window and tray icons are the
   custom ones at runtime; the portable exe's icon is compiled in by
   makensis). The app is unsigned either way.
2. **NSIS attempt 2 (custom page added):** makensis failed with
   `warning 6010: install function "MuseAssistantFolderPageCreate" not
   referenced` treated as error. Root cause: electron-builder compiles the
   script twice; the `BUILD_UNINSTALLER` pass never inserts install pages,
   so top-level page functions are unreferenced there. Fix: wrap the page
   functions in `!ifndef BUILD_UNINSTALLER`.
3. **NSIS attempt 3:** same class of failure, `warning 6001` for the
   script variables (`customInstall` is likewise not expanded in the
   uninstaller pass). Fix: the variables and both macros also moved inside
   the `!ifndef BUILD_UNINSTALLER` guard. **After this, the custom NSIS
   script — including the nsDialogs folder-picker page
   (`customPageAfterChangeDir`) and the `customInstall` hand-off —
   compiled cleanly in both passes.** The in-installer picker is
   compile-verified; it was not executed (no Windows/Wine here to run it).
4. **NSIS attempt 4 (final blocker):** after successful compiles,
   electron-builder must *execute* the compiled NSIS stub under Wine to
   generate the embedded uninstaller (`NsisTarget.computeScriptAndSign
   Uninstaller` → `WineVmManager.exec`). This VM has no Wine. Installing it
   was attempted: `apt-get update` completed (~14 min, slow mirror), but
   `apt-get install wine wine32 wine64` failed on `libgd3 → libheif1`:
   this host carries **libheif1 1.23.3-1 pinned at priority 1001** while
   the Ubuntu archive offers 1.17.6, and the resolver cannot proceed
   without downgrading that pinned host library. Downgrading a host
   system library for an app build was judged out of scope, so the Wine
   route was abandoned there.
   
   **Bottom line:** the full NSIS installer cannot be produced on this
   VM. On a Windows PC (or any Wine-equipped machine), `npm run dist`
   produces `Muse-Setup-0.1.0.exe` with the folder-picker page — the
   script side is done and compile-verified.
5. **Shipped instead (brief's fallback):** portable target + zipped
   win-unpacked. Because neither has an install wizard, the folder-picker
   spec was implemented as its documented fallback: a **first-run in-app
   dialog** (Choose folder… / Use default) that fires only on a true first
   run when the installer hand-off file is absent. Installer hand-off
   mechanism (chosen one of the two allowed): plain text —
   `%APPDATA%\Muse\assistant-folder.txt`, folded into `settings.json` on
   first run and deleted. The installer also `CreateDirectory`s the
   chosen assistant folder + `workspace`/`shared` at install time (the app
   ensures them again on first run regardless).

## What was verified

- `node --check` passes on all main-process and settings-page scripts.
- Bridge stub tested over real HTTP (plain Node): `GET /health` →
  `{app:"Muse", version:"0.1.0", bridge:"stub"}` (+ `storage` status),
  `GET /storage` returns exact byte counts, unknown paths → 404.
- Move engine tested end-to-end on temp trees: same-volume rename move;
  forced copy move (incl. empty-dir recreation); merge into a non-empty
  destination (assistant files win, destination-only files preserved, no
  `.muse-move-backup` leftovers); pre-check rejections (destination ==
  current, inside current, containing current); abort mid-copy rolls back
  fully (partial copy removed, original 60/60 files intact).
- Installer hand-off tested: `assistant-folder.txt` → `settings.json`
  gains the chosen path, hand-off file consumed.
- Packaged `app.asar` listing confirms all modules shipped, including
  `src/settings/` (local settings page), `src/moveFolder.js`,
  `src/settingsHandlers.js`.
- One real bug was caught by the syntax check mid-build (an `await` in a
  non-async `whenReady` callback) and fixed before the final build.

## Implemented vs. stubbed

**Implemented for real:** window + persisted bounds; tray (Show/Hide,
Assistant Folder & Storage…, Quit); Ctrl+Alt+M toggle; single-instance
focus; in-app OAuth popups; close-to-tray; settings.json with installer
hand-off; assistant folder creation + storage accounting; permissions.json
creation; bridge `/health` + `/storage` (with `"moving"` status during
moves); full settings window (usage, cap editing saved to settings);
complete Move Folder flow (picker → pre-checks → merge confirm → rename
or copy+verify with progress + cancel → setting flip → old-folder delete
with remains reporting → moves.log).

**Stubbed / deferred by design:** bridge tool endpoints (Phase 2);
permission prompts + cap enforcement on writes (Phase 2 — Phase 1 only
accounts); in-app settings UI beyond the storage window (later phase);
Tailscale/connector wiring (Phase 3).

## Not verified

- **Not run on real Windows yet.** Everything above is build- and
  unit-level verification from Linux. First real run should confirm:
  muse.ai sign-in inside the app (incl. OAuth popup flow), tray/hotkey
  behavior, first-run dialog, and a real folder move.
- The NSIS installer's picker page is compile-verified only (see above).

---

# BUILD_NOTES — Muse Desktop Phase 2 (Local Bridge tools + permission enforcement)

Version **0.2.0** (appId unchanged: `ai.muse.desktop`). Phase 1 behavior is
preserved: muse.ai window, tray, Ctrl+Alt+M, settings window, move engine,
`GET /health` and `GET /storage` on 127.0.0.1:47631.

## Artifacts produced (in `dist/`)

| Artifact | Size | Notes |
|---|---|---|
| `Muse-Portable-0.2.0.exe` | 109,287,200 bytes (~104 MB) | `npx electron-builder --win portable`, exit 0. Recommended artifact. |
| `Muse-win-unpacked-0.2.0.zip` | 158,387,206 bytes (~151 MB) | Zipped `win-unpacked/` from the same build. |

The 0.1.0 artifacts were removed from `dist/`. Still no NSIS `Setup.exe`
from this VM (unchanged Phase 1 constraint: electron-builder needs Wine to
finish NSIS; the script side remains compile-verified). The packaged
`app.asar` was inspected: it contains all Phase 2 modules (`rpc.js`,
`bridgeAuth.js`, `bridgeAudit.js`, `promptService.js`, `src/prompt/*`) and
reports version 0.2.0.

## What was built

- **`POST /rpc`** on the existing bridge (JSON `{method, params}` →
  `{ok, result}` / `{ok:false, error:{code, message}}`; 10 MB body cap).
  Tools: `fs.list` (name/type/size), `fs.read` (text, **1 MB hard cap** →
  `too_large`), `fs.write` (creates parent dirs in scope), `fs.mkdir`,
  `app.launch` (detached; Windows uses `cmd /c start`), `process.list`
  (`tasklist /fo csv` on Windows, `ps` elsewhere; name/pid/memoryBytes),
  `process.kill` (positive-integer pid; refuses the app's own pid).
- **Permission gate** (`src/rpc.js`): method → capability → checks in
  order: moving-state refusal for fs tools (`storage_moving`) → scope →
  policy. `permissions.json` is **re-read from disk on every call**, so
  edits and always-allow flips apply without restart. Modes: `allow`
  executes, `deny` refuses (`permission_denied`), `ask` prompts.
- **PC-side prompt** (`src/promptService.js` + local page in
  `src/prompt/`): a small always-on-top Electron window — same isolation
  as the settings window (local bundled page, contextIsolation, sandboxed
  preload exposing only get-request/respond; renderer inserts request data
  via `textContent` only). It names the capability (friendly label) and
  the exact path / launch target / pid, with **Allow once**, **Deny**,
  and an **Always allow this capability** checkbox that persists the
  capability as `"allow"` in `permissions.json`. Prompts are serialized
  (one at a time). No answer in **60 s** = deny; closing the window =
  deny. The gate depends on the prompt only through an injected
  `prompt(request)` function, so tests stub it; a missing prompt
  implementation also resolves to deny.
- **Scope enforcement**: paths are canonicalized (absolute; relative paths
  resolve against the assistant folder; symlinks resolved via the deepest
  existing ancestor, so `..` and symlink escapes are caught) and must land
  inside the assistant folder or an `approvedFolders` entry, else
  `scope_refused` — decided before the policy prompt so users are never
  asked about paths that would be refused anyway.
- **Storage cap on writes**: `fs.write` into the assistant folder
  projects usage (current size − replaced file size + new bytes) and
  refuses with `storage_cap` past `maxStorageGB`.
- **Bridge token**: first run generates a random 32-byte hex token in
  `userData/bridge-token.txt` (mode 0600 where the OS honors it). `/rpc`
  requires header `X-Bridge-Token` (constant-time comparison); wrong or
  missing → 401.
- **Audit log**: one JSON line per `/rpc` call in
  `userData/bridge-audit.log` — timestamp, method, param summary
  (paths/targets/pids/write byte counts — **never file contents**),
  decision (`allow`, `ask-granted`, `ask-denied`, `ask-timeout`, `deny`,
  `scope-refused`, `storage-moving`, `unknown-method`), outcome
  (`ok`/`refused`/`error`), error code when any. Token-rejected calls are
  logged with method `null` and decision `auth-rejected`.

## Behavior change to note

- **`GET /storage` now requires the bridge token** (it was open in
  Phase 1). `GET /health` stays open and now reports `"bridge": "live"`
  (was `"stub"`).

## Tests (`npm test` → `tests/run-tests.js`, plain Node, no framework)

**21/21 passed** on the build VM. Coverage: token generation/stability/
comparison; allow-path fs roundtrip (write/read/list, parent-dir
creation, mkdir); deny refuses without executing; ask→grant (prompt sees
the exact path), ask→deny, ask→timeout (never-resolving prompt, short
test timeout), ask with no prompt implementation; always-allow persists
to `permissions.json` and stops further prompts; scope refusal for
outside paths and for `../` traversal (read and write), approvedFolders
positive control; storage-cap refusal and under-cap write; moving-state
refusal; 1 MB read refusal; app.launch gating with a stub launcher;
process.list with a stub; **process.kill against a real spawned `sleep`
process**; unknown-method error; audit-log contents (decision/outcome
recorded, file contents provably absent); full HTTP integration on an
ephemeral port (health open, /storage and /rpc 401 without/with wrong
token, 200 with token, scope error shape, malformed JSON → 400).
Additionally, the real (non-stubbed) `process.list` was smoke-tested on
the build VM and parsed live `ps` output correctly.

## Not verified (needs real Windows)

- **Prompt window UX**: appearance, focus/always-on-top behavior, and the
  60-second timeout feel of `src/prompt/` — the window code is written to
  the same pattern as the Phase 1 settings window but has never rendered
  anywhere; only its gate logic is tested (with stubs).
- **`app.launch` against real applications**: the `cmd /c start` path is
  untested on Windows (app names, paths with spaces, URLs, UWP apps).
- **`process.list` against real `tasklist`**: the CSV parser targets the
  documented `tasklist /fo csv /nh` format but has only been exercised
  against `ps` output and unit fixtures.
- **Token file permissions on Windows**: mode 0600 is a no-op under NTFS
  ACLs; the token file inherits the `%APPDATA%\Muse` folder ACLs, which
  are per-user by default — acceptable, but not verified on a real profile.
- Everything in the Phase 1 "Not verified" list still applies (first real
  run, sign-in flow, a real folder move, the NSIS picker at runtime).

---

# BUILD_NOTES — Muse Desktop 0.2.1 (folder-choice UX)

Version **0.2.1** (appId unchanged: `ai.muse.desktop`). A UX release on
top of Phase 2 — no bridge, policy, or Phase 1 behavior changes. It comes
from Kris's real-world test of the 0.2.0 Move flow: he had to hand-create
a new empty folder to move into. **New ruling: folder pickers choose a
PARENT location; the app creates the "Muse" folder there itself, with
"Workspace" and "Shared" subfolders inside** (capitalized — Kris's
naming; 0.2.0 created lowercase `workspace`/`shared`).

## Artifacts produced (in `dist/`)

| Artifact | Size | Notes |
|---|---|---|
| `Muse-Portable-0.2.1.exe` | 109,288,225 bytes (~104 MB) | `npm run dist:portable`, exit 0. Recommended artifact. |
| `Muse-win-unpacked-0.2.1.zip` | 158,388,646 bytes (~151 MB) | Zipped `win-unpacked/` from the same build. |

The 0.2.0 artifacts were removed from `dist/`. The packaged `app.asar`
was inspected: it reports version **0.2.1** and contains all updated
modules (`assistantFolder.js`, `moveFolder.js`, `settingsHandlers.js`,
`settings/renderer.js` + `index.html`, `main.js`).

## What changed

- **`src/assistantFolder.js`** — `SUBFOLDERS` is now `['Workspace',
  'Shared']`. New exports:
  - `destinationForParent(parentDir)` → `<parent>/Muse`.
  - `createAssistantFolderAt(parentDir)` — first-run creation helper:
    creates `<parent>/Muse` + capitalized subfolders, returns the path.
  - `normalizeSubfolders(root)` — guarantees the canonical pair:
    case-renames a mis-cased counterpart (contents untouched), creates a
    missing one, and if both casings exist as separate folders leaves
    both and reports a conflict. Returns `{renamed, created, conflicts}`
    and logs every action.
  - `ensureAssistantFolder()` now runs `normalizeSubfolders()` on every
    launch — so Kris's live `Desktop\Muse` folder, which still has
    0.2.0's lowercase pair, is quietly renamed to `Workspace`/`Shared`
    on his first 0.2.1 launch.
- **Move flow (`src/settingsHandlers.js` + settings page)** — the picker
  is now titled "Choose where the Muse folder should live" and returns
  a **parent**; `settings:precheck-move` / `settings:start-move` compute
  the destination via `destinationForParent` and precheck/move against
  it. Cases: destination absent → created by the relocation (rename fast
  path and copy path both handle it); exists empty → used as-is; exists
  non-empty → the existing merge-confirm behavior. Pre-checks unchanged,
  applied to the computed destination (free space > contents × 1.1, no
  nesting either way); picking the parent of the current folder resolves
  to destination == current and is rejected as a no-op. The settings page
  now **always** shows a confirmation step with the full computed
  destination path before anything moves (previously only the merge case
  confirmed), and after a verified move the handler runs
  `normalizeSubfolders(dest)` so `Workspace`/`Shared` exist at the new
  home — including case-renaming a lowercase pair that arrived with the
  moved contents (both-casings collision: left alone, logged).
- **First-run picker (`src/main.js`)** — same pattern: the dialog copy
  says a folder named "Muse" will be created in the chosen location,
  and the pick goes through `createAssistantFolderAt()`. The no-pick
  default remains `%USERPROFILE%\Muse` with the same subfolders.
- **NSIS installer (`build/installer.nsh`)** — the folder page now asks
  for the parent location (pre-filled with `$PROFILE`), says a "Muse"
  folder with `Workspace` and `Shared` inside will be created there, and
  computes the hand-off path as `<picked>\Muse`; `customInstall` creates
  the capitalized subfolders. **Script-only change** — makensis could
  not be executed on this VM (unchanged Phase 1 Wine constraint), so the
  script was edited carefully against the previously compile-verified
  structure but not re-compiled here.
- **Case handling:** scope/storage logic already canonicalizes paths
  case-insensitively on win32 (`src/rpc.js`), so the rename changes
  nothing about what is in scope — verified by inspection, no code
  change needed.

## Tests (`npm test` → `tests/run-tests.js`, plain Node)

**32/32 passed** (21 pre-existing Phase 2 tests, unchanged and all still
green, plus 11 new 0.2.1 tests): destinationForParent; first-run helper
creates the Muse/Workspace/Shared trio (including under a not-yet-
existing parent); move into a fresh parent creates the destination and
capitalized subfolders with contents preserved; move into a parent with
an existing empty Muse (no merge confirm); non-empty Muse merge —
confirm required, assistant files win clashes, destination-only files
preserved; destination == current rejection; parent-inside-current
rejection; normalization case-renames the lowercase pair with contents
intact and is idempotent; missing pair created capitalized; both-casings
conflict left alone and flagged; `ensureAssistantFolder` startup
normalization of a 0.2.0-style folder. `node --check` passes on all
main-process and settings-page scripts.

## Not verified (needs real Windows)

- **First 0.2.1 launch against Kris's live folder** (`Desktop\Muse`,
  lowercase pair): the rename path is unit-tested, but the real launch —
  including Windows' case-only rename behavior on his actual folder —
  has not run yet.
- **The settings window's new confirm step and copy** — the local page
  follows the Phase 1 pattern and its IPC contract is unchanged apart
  from parent-in/destination-out, but the new UI text has not rendered
  anywhere.
- **The NSIS installer page changes** — script-only, not re-compiled or
  executed here (see above).
- Everything still open from the Phase 1/Phase 2 "Not verified" lists
  (bridge prompt UX, `app.launch` / `process.list` on real Windows,
  NSIS picker at runtime) still applies.

---

# BUILD_NOTES — Muse Desktop 0.2.2 (real Muse logo)

Version **0.2.2** (appId unchanged: `ai.muse.desktop`). A branding-only
release on top of 0.2.1 — no behavior, bridge, or policy changes. Kris:
"change the app icon to the actual Muse logo." The hand-drawn violet
"M" placeholder from Phase 1 is gone from the shipped app.

## Artifacts produced (in `dist/`)

| Artifact | Size | Notes |
|---|---|---|
| `Muse-Portable-0.2.2.exe` | 109,408,226 bytes (~104 MB) | `npm run dist:portable`, exit 0. Recommended artifact. |
| `Muse-win-unpacked-0.2.2.zip` | 158,487,811 bytes (~151 MB) | Zipped `win-unpacked/` from the same build. |

The 0.2.1 artifacts were removed from `dist/`. The packaged `app.asar`
was inspected: it reports version **0.2.2** and its icon assets are
byte-identical (md5) to the generated files below; the old placeholder
`tray.png` no longer ships.

## The logo and where it came from

- **Source (kept in `assets/`):** `muse-logo-source.ico` — the favicon
  served by muse.ai itself (`https://muse.ai/favicon.ico`, fetched
  2026-10-26 and visually verified as the Muse logo: blue brushstroke M
  on black). Its frames are 16/32/48/64/128 px, PNG-compressed.
  `assets/muse-logo-128.png` is the extracted 128 frame.
- **Generation:** `scripts/make-icons.py` (Python 3 + Pillow, build
  machine only) replaces the old zero-dependency `scripts/make-icons.js`
  placeholder drawer; `npm run icons` now runs the Python script.

## What was generated

- **`build/icon.ico`** — multi-size Windows ICO with 7 frames: the
  source's 16/32/48/64/128 frames carried over byte-for-byte, a 24 px
  frame (absent from the source) Lanczos-downscaled from the 128, and a
  **256 px frame Lanczos-UPSCALED from the 128** — the source maxes out
  at 128, so the 256 is a high-quality upscale, not a native render.
- **`build/icon.png`** and **`assets/icon.png`** — the same 512 px PNG
  (Lanczos upscale of the 128 frame). `assets/icon.png` is what the main,
  settings, and permission-prompt windows load — unchanged paths, new
  content.
- **`assets/tray-16.png` / `assets/tray-32.png`** — the source 16 and 32
  frames verbatim. `src/tray.js` now builds a `nativeImage` from the 16
  with the 32 added as the @2x representation (the old single 64 px
  `assets/tray.png` was deleted). The settings and prompt pages also
  reference the 32 px logo as their favicon (neither referenced one
  before).
- **electron-builder config:** `win.icon` now points at
  `build/icon.ico`, so a Windows/Wine build stamps the exe and installer
  with the real logo.

## The exe file-icon caveat (unchanged constraint, stated plainly)

`win.signAndEditExecutable` stays **false** on this VM (no Wine to run
rcedit), so **the portable exe's file icon in Explorer still shows the
default Electron icon in this build** — the build log confirms resource
editing was skipped. What changed now is every icon the *running* app
shows: taskbar/window icons, the settings and prompt windows, and the
tray all display the Muse logo. The file icon gets stamped properly by
any `npm run dist` / `dist:portable` run on Windows or a Wine-equipped
machine, using the `build/icon.ico` now in the repo.

## Tests

**32/32 passed** (`npm test`) — the full pre-existing suite, unchanged;
this release touches no gated logic. `node --check` passes on all
main-process and page scripts, including the rewritten `src/tray.js`.
(One process note: an `asar extract-file` during verification briefly
overwrote the working-tree `package.json` with the packaged, normalized
copy — it was restored from the pre-build content with the 0.2.2 edits
re-applied, and the suite re-run green afterwards. The shipped artifacts
were built before the mishap and were verified independently by md5, so
they are unaffected.)

## Not verified (needs real Windows)

- The tray @2x representation and window icons rendering on a live
  Windows desktop (same class of unverified as the Phase 1/2 lists).
- The favicon on the settings page under its CSP — if Chromium refuses
  the file load, it degrades silently to no favicon; the window icon
  (set from the main process) is unaffected.
- Everything still open from the Phase 1/Phase 2/0.2.1 "Not verified"
  lists still applies.

---

# BUILD_NOTES — Muse Desktop 0.2.3 (taskbar identity: "Muse", not "Electron")

Version **0.2.3** (appId unchanged: `ai.muse.desktop`). An identity-fix
release on top of 0.2.2 — no bridge, policy, or shell behavior changes
beyond the AppUserModelID pin below.

## The bug

From Kris's screenshot of the running 0.2.x app on Windows: the taskbar
button shows the Muse logo correctly, but the right-click **jump list
titles the app "Electron"**, with "Pin to taskbar" / "Close window"
under it. Windows reads that name from the exe's embedded version
resources, not from the app at runtime.

## Cause, proven before fixing

`scripts/stamp-exe.js --read` on the shipped 0.2.2 `Muse.exe` (and on a
fresh 0.2.3 stage-1 build — identical) showed the stock Electron
resource block, language 1033/1200:

| String | Baseline (Electron stock) | After stamp |
|---|---|---|
| FileDescription | `Electron` | `Muse` |
| ProductName | `Electron` | `Muse` |
| InternalName | `electron.exe` | `Muse` |
| OriginalFilename | `electron.exe` | `Muse.exe` |
| FileVersion / ProductVersion | `45.0.0` (= Electron's version) | `0.2.3` (package.json) |
| Fixed file/product version | `45.0.0.0` | `0.2.3.0` |
| Icon group (id 1) | 4 frames: 16/32/48/256 px (1320/5160/11560/18963 B) | 7 frames: 16/24/32/48/64/128/256 px (561/1138/1161/1716/2331/4817/31078 B) — the `build/icon.ico` Muse set |

electron-builder normally rewrites exactly these resources (and the
exe icon) with rcedit. That step has been disabled on this VM since
Phase 1 (`win.signAndEditExecutable: false`, because rcedit needs Wine
and there is none — see the Phase 1 history), and the 0.2.3 stage-1
build log says so in as many words: *"executable resource editing and
code signing skipped — signAndEditExecutable is false."*

## The fix: stamp without Wine (`resedit`)

- **`resedit` 3.1.0** (pure-JavaScript PE resource editor on top of
  `pe-library`) added as a pinned devDependency. No Wine, no native
  binaries.
- **`scripts/stamp-exe.js`** (new; `npm run stamp`): loads an exe with
  resedit, then —
  - sets the version strings FileDescription / ProductName /
    InternalName to `Muse`, OriginalFilename to `Muse.exe`, and
    FileVersion / ProductVersion to the package.json version, for every
    language in the version resource; also updates the binary
    `VS_FIXEDFILEINFO` file/product versions to match;
  - replaces the exe's icon group (reusing the existing group id/lang:
    1 / 1033) with `build/icon.ico` — the 0.2.2 multi-size Muse logo;
  - writes the exe back (temp file + rename), then **re-reads the file
    from disk and verifies**: all six strings, the fixed versions, the
    icon frame set (sizes/bit depth/byte sizes) and a byte-for-byte
    comparison of every PNG frame against the source `.ico`. Any
    mismatch exits non-zero — a stamp that doesn't verify doesn't ship.
  - `--read <exe>` mode dumps the same information as JSON (used for
    the baseline above and the payload check below).
- **Two-stage packaging** (package.json scripts rewired):
  1. `npm run pack` → `electron-builder --win --dir` (the flag matters:
     a bare `--dir` built a *linux*-unpacked dir once during this
     release; it was deleted) — produces `dist/win-unpacked`.
  2. `npm run stamp` → stamps `dist/win-unpacked/Muse.exe`.
  3. `npm run dist:portable` → now
     `electron-builder --win portable --prepackaged dist/win-unpacked`,
     so the portable is packed from the already-stamped folder.
  The win-unpacked ZIP is made from the same stamped folder, so both
  artifacts carry the identity.
- **Belt and braces in code:** `src/main.js` already called
  `app.setName('Muse')`; it now also calls
  `app.setAppUserModelId('ai.muse.desktop')` on Windows, before any
  window is created, so taskbar grouping/jump lists key off the
  packaged appId at runtime too.
- The outer portable stub `.exe` was **not** hand-edited — corrupting
  the self-extractor is not a risk worth taking untested (see limits).

## Verification evidence

- **Read-back:** the stamp script's own post-write verification passed
  (strings, fixed versions, icon frames — table above), and an
  independent `--read` dump of the shipped `Muse.exe` matches it.
- **Surgical diff:** the full resource-entry inventory (type/id/lang/
  size) of the stamped exe was diffed against a fresh unstamped build.
  Only the intended entries differ: type 3 (RT_ICON, 4 Electron frames →
  7 Muse frames), type 14 (RT_GROUP_ICON), type 16 (RT_VERSION). All
  other 49 entries — including the manifest and the ASAR integrity
  resource electron-builder writes — are byte-identical. Entry count
  52 → 55 is exactly the +3 icon frames.
- **Portable payload:** the shipped `Muse-Portable-0.2.3.exe` was
  opened with 7-Zip (`7zz` from the electron-builder cache): its
  `$PLUGINSDIR/app-64.7z` was extracted, and the `Muse.exe` inside is
  **byte-identical to the stamped win-unpacked exe** — same size
  (249,803,776 B) and same SHA-256
  (`ad3412247ef044ff77b40b534e81c5805198cb11de4a40fbf508874bedb89446`).
  A `--read` of that extracted exe shows the Muse strings and icon
  frames above. The stamp demonstrably survives the portable packaging.
  (One false start along the way: an extraction into `/tmp` — a 512 MB
  tmpfs on this VM — truncated with "No space left on device" and its
  hash mismatched; redone on the workspace disk, where the match above
  was obtained.)
- **Tests:** `npm test` — **32/32 passed**, unchanged suite.
  `node --check` passes on `src/main.js` and `scripts/stamp-exe.js`.
- The shipped portable is from a fully logged, exit-0 run of the
  two-stage flow (an earlier invocation's console report was garbled by
  the build session plumbing; the artifact on disk is the clean run's).

## Artifacts produced (in `dist/`)

| Artifact | Size | Notes |
|---|---|---|
| `Muse-Portable-0.2.3.exe` | 109,456,267 bytes (~104 MB) | Built from the stamped prepackaged folder; inner `Muse.exe` carries the stamp (proven above). Recommended artifact. |
| `Muse-win-unpacked-0.2.3.zip` | 158,449,159 bytes (~151 MB) | Zipped stamped `win-unpacked/`; its `Muse.exe` is the same stamped binary. |

The 0.2.2 artifacts were removed from `dist/`.

## Honest limits

- **The jump-list result itself is not verified** — it can't be from
  here. What's verified is the binary-level cause and its removal: the
  exe Windows reads now says "Muse" everywhere it used to say
  "Electron", with the Muse icon group. The visible confirmation is
  Kris's next right-click on his taskbar. (If Windows has cached the
  old identity for the previously pinned/running icon, unpinning and
  re-running the new build may be needed once — jump-list identity is
  cached per shortcut on Windows.)
- **The outer portable stub file** keeps whatever identity the NSIS
  template carries; it was left untouched by design. What the *running*
  app shows (taskbar button, jump list, window) comes from the stamped
  inner `Muse.exe`, which is the surface Kris reported.
- The app remains unsigned, as in every previous build.
- The full NSIS installer from this VM is unchanged (still blocked on
  executing the NSIS stub under Wine); a Windows-side `npm run dist`
  would stamp via electron-builder/rcedit as before, and
  `npm run stamp` works there too if ever needed.
- Everything still open from the Phase 1/2 "Not verified" lists
  (bridge prompt UX, `app.launch` / `process.list` on real Windows)
  still applies.

# BUILD_NOTES — Muse Desktop 0.2.4 (storage display precision + prose-free move UI)

## The bug

From Kris's screenshot of the settings window (his assistant folder at
`E:\Tools\Muse Desktop\Muse`): the usage line read
**"0.00 GB used of 10 GB cap (0.02%)"**. The renderer computed GB with
`toFixed(2)`, so a real ~2 MB of usage rounded down to a displayed zero
while the percent next to it told the truth.

## What changed

### 1. Adaptive formatting from exact bytes (`src/formatBytes.js`, new)

A small dependency-free module (UMD: CommonJS in Node/main, plain
globals via a `<script>` tag in the settings page):

- `formatBytes(bytes)` — adaptive units: `500 B`, `1.5 KB`, `2.05 MB`,
  `1.00 GB`, `2.154 GB`, `1.00 TB`. The unit is chosen so the value is
  ≥ 1 whenever possible, so a nonzero usage can never render as "0" in
  its unit; a rounding step-up guard keeps a displayed value from ever
  reading "1024" of a smaller unit.
- `formatPercent(usedBytes, capBytes)` — two significant figures for
  tiny values (`0.02%`, `0.0031%`), up to 2 decimals for larger ones
  (`12.5%`, `47.24%`), `250%` past the cap, `0%` for zero/no cap.

Applied everywhere usage is displayed:

- **Settings window usage line** now renders from the exact `usedBytes`
  already present in the settings state (the plumbing carried bytes all
  along; only the renderer was rounding them away):
  `2.05 MB used of 10 GB cap (0.02%)`, with the exact byte count as a
  hover tooltip (`2,150,123 bytes`). The usage bar width is computed
  from raw bytes too, not the 2dp-rounded percent.
- **Move confirm / progress / result figures** in the settings window
  use the same formatter.
- **Startup log line** in `src/main.js` uses it as well.

Display layer only: the `/storage` JSON is unchanged — still byte-exact
(`usedBytes`, `usedGB`, `percentUsed`) as before.

### 2. Move UI: no explanatory prose (Kris's direction)

Design rule, recorded at Kris's direction: **"Move UI carries no
explanatory prose — controls and one-line state only (Kris's
direction)."**

- The settings window now shows only: the **Assistant folder** label,
  the current path, the usage line, the **Storage cap** editor, and the
  **Move folder…** button. All helper paragraphs in the section were
  **deleted** — including the long Move-section explainer. (An interim
  tightened replacement paragraph was prepared and then superseded by
  Kris's refinement: remove the text, don't shorten it.)
- **Confirm step:** `New location:` + the full computed path
  (`<parent>\Muse`) + **[Move]** / **[Cancel]**. Merge case (a Muse
  folder already exists at the destination and isn't empty): one added
  line — `That folder already has files.` — and **[Merge]** / **[Cancel]**.
- **During a move:** progress bar + percent + **[Cancel]**. Nothing else.
- **Errors:** the engine's pre-check messages are mapped in the
  renderer (presentation layer only) to single plain sentences:
  `Not enough free space there.` / `The Muse folder can't be moved
  inside itself.` / `That's already the current location.` /
  `A move is already in progress.` / etc. Success is one line:
  `Moved to <path>` (plus a bare list of any files that couldn't be
  deleted from the old folder — data, not prose).
- The folder picker keeps its OS dialog title "Choose where the Muse
  folder should live" with no extra copy.

The move engine, pre-checks, and all behavior are untouched — this is
presentation only. Other windows' copy (permission prompt, etc.) was
not changed.

## Tests (`npm test` → `tests/run-tests.js`, plain Node)

**40/40 passed** — the 32 pre-existing tests plus 8 new 0.2.4 formatter
tests: 0 bytes, a few hundred bytes, the screenshot case (2,149,581
bytes against a 10 GB cap → `2.05 MB` / `0.02%`, explicitly never
`0.00 GB`), exact 1 KB / 1 MB / 1 GB boundaries, the 1024-rounding
step-up, multi-GB values, and percent cases (`0%`, `0.02%`, `0.0031%`,
`12.5%`, `47.24%`, `250%`, zero cap). `node --check` passes on
`src/formatBytes.js`, `src/main.js`, and `src/settings/renderer.js`.

## Build & stamp verification

Built via the established pipeline: `npm run pack` →
`npm run stamp` → `npm run dist:portable` (from the stamped
prepackaged folder), plus a zip of the stamped `win-unpacked/`.

Stamp read-back on this build's `Muse.exe` (`scripts/stamp-exe.js
--read`): FileDescription/ProductName/InternalName **"Muse"**,
OriginalFilename `Muse.exe`, FileVersion/ProductVersion **0.2.4**
(fixed `0.2.4.0`), icon group = the 7 Muse frames (16–256). The
packaged `app.asar` was checked to contain `src/formatBytes.js` and the
updated settings page.

## Artifacts produced (in `dist/`)

| Artifact | Size | Notes |
|---|---|---|
| `Muse-Portable-0.2.4.exe` | 109,454,550 bytes (~104 MB) | Built from the stamped prepackaged folder. Recommended artifact. |
| `Muse-win-unpacked-0.2.4.zip` | 158,508,980 bytes (~151 MB) | Zipped stamped `win-unpacked/`; same stamped `Muse.exe`. |

The 0.2.3 artifacts were removed from `dist/`.

## Honest limits

- The visible result (usage line, prose-free move flow) can only be
  confirmed on Kris's PC; here the formatter math is unit-tested and
  the packaged files were inspected.
- Everything still open from earlier entries (unsigned build, outer
  portable stub identity untouched, NSIS from this VM still blocked on
  Wine, bridge prompt/`app.launch`/`process.list` on real Windows)
  is unchanged.

# BUILD_NOTES — Muse Desktop 0.3.0 (Phase 3, app side: Tailscale remote access)

## What changed

The bridge can now be reached from Muse over the user's Tailscale
network. The connector-side wiring (custom connector + first live call)
is the other half of Phase 3 and happens outside this build.

### 1. `bridgeRemoteAccess` setting (default off)

New boolean in `settings.json` (`src/settings.js` DEFAULT_SETTINGS,
persisted on first 0.3.0 run when an older file lacks the key):

- **Off (default):** the bridge listens on `127.0.0.1:47631` exactly as
  before. Nothing about a default install's exposure changes.
- **On:** the bridge *additionally* listens on the machine's Tailscale
  IPv4 address, same port. The address is selected by enumerating
  `os.networkInterfaces()` for a non-internal IPv4 in the Tailscale CGNAT
  range 100.64.0.0/10 (100.64.x.x – 100.127.x.x). It **never** binds
  0.0.0.0 and never falls back to a LAN or public address: setting on +
  no Tailscale address = loopback-only, and the status line says so.
- **Applies live:** toggling closes the listeners and rebinds
  (`startBridgeSet().closeAll()` then a fresh bind). No relaunch needed.
  One consequence: if Tailscale starts *after* the app with the setting
  already on, the tailnet listener appears on the next toggle or
  relaunch — the bind set is computed when listeners (re)start, while
  the status line is recomputed on every settings-window refresh.

### 2. One handler, every listener (`src/bridge.js`)

The request handler was extracted into `createBridgeHandler()`; the new
`startBridgeSet()` creates one HTTP server per host, all serving that
single handler instance. The tailnet listener therefore goes through the
exact same auth → scope → permission → moving → cap path as loopback —
no second code path exists. `startBridge()` keeps its old signature
(single server) for the existing tests.

Auth posture is unchanged and now load-bearing: `/rpc` and `/storage`
require the `X-Bridge-Token` header on **all** listeners; `/health`
stays open (app, version, bridge/storage state only). When the tailnet
listener binds, the app logs a startup line and appends a
`tailnet_listener_bound` note to `bridge-audit.log` — address and port
only, never the token.

### 3. Interface selection + status (`src/bridgeNetwork.js`, new)

Pure functions over an `os.networkInterfaces()`-shaped object — no OS
calls, fully unit-testable:

- `isTailscaleIPv4(addr)` — exact 100.64/10 boundary check.
- `findTailscaleAddress(ifaces)` — first non-internal IPv4 in range;
  internal entries and IPv6 are skipped; LAN addresses never match.
- `getBridgeStatus(enabled, ifaces, port)` → `{ mode, address, label }`
  with labels `Bridge: this PC only` / `Bridge: Tailscale —
  100.x.y.z:47631` / `Bridge: Tailscale not detected`.

### 4. Settings window

A **Remote access** section under the move controls, following Kris's
no-prose rule: a `Tailscale` checkbox (bound to `bridgeRemoteAccess`
via a new `settings:set-remote-access` IPC handler, which saves the
setting and rebinds the listeners before returning state) and the
one-line bridge status under it. Nothing else — no explanatory text.

## Tests (`npm test` → `tests/run-tests.js`, plain Node)

**50/50 passed** — the 40 pre-existing tests plus 10 new 0.3.0 tests:

- `findTailscaleAddress`: null/empty/loopback-only → null; LAN-only →
  null; mixed set picks the 100.x; internal/IPv6 100.x skipped (and a
  skipped entry doesn't hide a later usable one).
- `isTailscaleIPv4`: exact CGNAT boundaries (100.63.255.255 out,
  100.64.0.0 in, 100.127.255.255 in, 100.128.0.0 out), junk input safe.
- `getBridgeStatus`: off → local label regardless of interfaces; on +
  Tailscale → tailnet label with address:port; on + none →
  `tailscale-missing`, null address (no fallback).
- Settings: `bridgeRemoteAccess` defaults to false, persists to
  settings.json, is added to a pre-0.3.0 file without disturbing other
  values, and an explicit true round-trips.
- Bridge set: two listeners sharing one handler, `/health` open and
  `/storage` 401-without-token / 200-with-token on **both**.

Test-environment note: the two integration listeners both sit on
127.0.0.1 with distinct ephemeral ports, not on a real second address —
this sandbox's HTTP proxy (`NODE_USE_ENV_PROXY=1`, and `no_proxy`
covers only literal 127.0.0.1) makes fetches to other loopback aliases
hang. What the test proves is the multi-listener/shared-handler/auth
mechanics; the tailnet bind itself is in the unverified list below.

`node --check` passes on all touched files (`bridgeNetwork.js`,
`bridge.js`, `settings.js`, `settingsHandlers.js`, `main.js`,
`settings/renderer.js`, `settings/preload.js`, `tests/run-tests.js`).

## Build & stamp verification

Built via the established pipeline: `npm run pack` → `npm run stamp` →
`npm run dist:portable` (from the stamped prepackaged folder), plus a
zip of the stamped `win-unpacked/`.

Stamp read-back on this build's `Muse.exe` (`scripts/stamp-exe.js`,
which verifies after writing, plus an explicit `--read`): before —
FileDescription/ProductName "Electron", FileVersion "45.0.0"; after —
FileDescription/ProductName/InternalName **"Muse"**,
OriginalFilename `Muse.exe`, FileVersion/ProductVersion **0.3.0**
(fixed `0.3.0.0`), icon group = the 7 Muse frames (16–256). The
packaged `app.asar` was checked to contain `src/bridgeNetwork.js` and
the updated bridge/settings files.

## Artifacts produced (in `dist/`)

| Artifact | Size | Notes |
|---|---|---|
| `Muse-Portable-0.3.0.exe` | 109,459,382 bytes (~104 MB) | Built from the stamped prepackaged folder. Recommended artifact. |
| `Muse-win-unpacked-0.3.0.zip` | 158,511,503 bytes (~151 MB) | Zipped stamped `win-unpacked/`; same stamped `Muse.exe`. |

The 0.2.4 artifacts were removed from `dist/`.

## Not verified (awaits Kris's PC)

- **Real Tailscale binding:** the bridge listening on an actual
  100.64/10 interface. Here the selection logic is unit-tested and the
  multi-listener mechanics are integration-tested on loopback; the
  0.3.0 app has not yet run on a machine with Tailscale up.
- **Windows Firewall prompt:** the expected first-listen-beyond-loopback
  prompt, and that allowing it scopes to the Tailscale adapter only.
- **A live remote call:** an `/rpc` round trip from another tailnet
  device (this VM, enrolled as `muse`; the PC as `Yeti`) with the token
  — including a permission prompt firing from a remote-origin call.
- **The toggle's live rebind on Windows:** closing and rebinding
  listeners mid-session, and the status line tracking a Tailscale
  address that appears after launch (needs a toggle or relaunch to
  bind, per §1).
- Everything still open from earlier entries (unsigned build, outer
  portable stub identity untouched, NSIS from this VM still blocked on
  Wine) is unchanged.

---

# BUILD_NOTES — Muse Desktop 0.3.1 (smarter bridge status + release fail-safe)

## Direction recorded (Kris's ruling, 2026-10-26)

The Muse app keeps using the **separate Tailscale app** — no
integration of Tailscale into the app for now — and the bridge status
line should report the Tailscale client's state honestly instead. A
standalone installable version with Tailscale integrated directly
(tsnet sidecar) is **parked, to revisit later**. This release is the
small half of that ruling: the status line learns to say *why* it
cannot bind the tailnet. Binding behavior itself does not change.

## 1. Smarter bridge status (labels only)

In 0.3.0, Remote access ON + no tailnet IPv4 found could only say
`Bridge: Tailscale not detected`. The unbound case now resolves a
`reason`, and the line (still one line, no prose) is one of:

| Label | Driven by (strongest signal first) |
|---|---|
| `Bridge: Tailscale — 100.x.y.z:47631` | A Tailscale IPv4 (100.64/10) was found and bound — unchanged from 0.3.0 |
| `Bridge: Tailscale not connected` | A network interface named like "Tailscale" exists but holds no tailnet IPv4 — or — no adapter, but a Tailscale process (`tailscale.exe` / `tailscale-ipn.exe`) is running |
| `Bridge: Tailscale not running` | No adapter, no process, but the client binary exists at `C:\Program Files\Tailscale\tailscale.exe` (or `tailscale-ipn.exe` beside it) |
| `Bridge: Tailscale not installed` | No adapter, and both probes affirmatively negative |
| `Bridge: Tailscale not detected` | Fallback: probes absent or inconclusive (pre-0.3.1 wording kept for exactly this case) |
| `Bridge: this PC only` | Setting off — unchanged |

How it's wired:

- **`src/bridgeNetwork.js` stays pure.** `getBridgeStatus` gains a
  fourth parameter, `probes` (`{ binaryPresent, processRunning }`,
  tri-state true/false/null), and its result gains a `reason` field
  (null unless unbound). New pure helpers: `hasTailscaleAdapter`
  (any interface name matching /tailscale/i) and
  `tailscaleMissingReason`.
- **`src/tailscaleProbe.js` (new) does the OS touching** — and only on
  win32: `fs.existsSync` on the two default-install binaries, and a
  `tasklist /fo csv /nh` (2 s timeout) scanned by the small pure
  `tasklistMentionsTailscale`. tasklist failure → `processRunning:
  null` (unknown), never a crash and never a false "not running".
- **`src/main.js`** gathers probes only when the setting is on (the
  probe costs a tasklist call) and passes them in. Status is recomputed
  on every settings-window state fetch, as in 0.3.0 — so showing or
  refreshing the window re-probes. `restartBridgeListeners` ignores
  probes entirely: hosts bound are exactly the 0.3.0 set.

### Known blind spots (documented per the brief)

- **Adapter-name heuristic:** a renamed Tailscale adapter (or one
  whose enumerated name lacks "Tailscale") is missed by the adapter
  signal; the binary/process signals usually still classify it.
- **Adapter lifetime is the client's choice:** if the wintun adapter
  disappears while the Tailscale service is stopped, a stopped client
  classifies as "not running" via the binary probe rather than
  "not connected" — the user's next action (start Tailscale) is the
  same either way.
- **The label asserts bindability, not traffic:** if the adapter
  somehow retains a 100.64/10 address while the client is logged out,
  the status reads "Tailscale — <ip>" and the bridge binds, as in
  0.3.0; whether packets flow is Tailscale's state, not observable
  from here.
- **Binary probe path:** only the default install location is
  checked. A portable/custom-path client with nothing running reads
  "not installed" incorrectly; while it runs, the process probe
  classifies it as "not connected" instead.
- **Tray-vs-service:** `tailscale-ipn.exe` can be running while the
  service is stopped; that deliberately reads "not connected"
  (something *is* running) rather than "not running".
- **Non-Windows:** probes return null/null, so dev machines keep the
  legacy "not detected" wording. Acceptable — the probes only matter
  on the Windows machine the app ships to.

## 2. Release fail-safe (`scripts/verify-portable.js`, new)

Promised after the 0.3.0 icon investigation: the stamp was verified on
`win-unpacked/Muse.exe`, and the claim "it survives into the portable"
had to be proven by hand (extraction + frame byte-compare, ~10 s of
manual work). Now scripted and wired in:

- `npm run verify:portable` extracts the **final** portable artifact
  (7-Zip from PATH or the electron-builder cache; two stages —
  portable stub → `$PLUGINSDIR/app-64.7z` → inner `Muse.exe`) into a
  temp dir on the **workspace disk** (never /tmp — the 0.2.3 tmpfs
  truncation lesson), and asserts against the inner exe, reusing
  `stamp-exe.js`'s own inspection code (now exported, CLI guarded by
  `require.main`):
  (a) icon-group frames byte-match `build/icon.ico`,
  (b) FileDescription = package.json productName in every language,
  (c) FileVersion = package.json version in every language.
  Every check is printed; any mismatch exits 1 with the specifics.
- `npm run release` = pack → stamp → dist:portable → verify:portable,
  so future releases run the fail-safe by default. The README's
  Development section documents it as stage 3.
- **This build's output:**
  ```
  [verify-portable] artifact: dist/Muse-Portable-0.3.1.exe (109462930 bytes)
  [verify-portable] inner exe: app/Muse.exe (249803776 bytes)
  [verify-portable] ✓ FileDescription [1033/1200] = "Muse"
  [verify-portable] ✓ FileVersion [1033/1200] = "0.3.1"
  [verify-portable] ✓ icon group frames = build/icon.ico (16x16, 24x24, 32x32, 48x48, 64x64, 128x128, 256x256)
  [verify-portable] ✓ every raw icon frame byte-identical to build/icon.ico
  [verify-portable] PASS: the portable artifact carries the Muse stamp (name, version 0.3.1, icon)
  ```
- **Negative control:** run against the shipped 0.3.0 portable, the
  script fails loudly as designed —
  `✗ FileVersion [1033/1200] is "0.3.0", expected package.json version "0.3.1"`, exit 1.

## Tests (`npm test` → `tests/run-tests.js`, plain Node)

**57/57 passed** — the 50 pre-existing tests (the three `getBridgeStatus`
deep-equality expectations gained the new `reason` field; all labels
unchanged) plus 7 new 0.3.1 tests: `hasTailscaleAdapter` name matching;
adapter with IPv6-only → not-connected; adapter with link-local IPv4 →
not-connected (adapter signal outranks negative probes); no adapter +
process running → not-connected; no adapter + binary only →
not-running; no adapter + both probes negative → not-installed;
inconclusive probes → legacy "not detected"; `tasklistMentionsTailscale`
matching. `node --check` passes on all touched files (`bridgeNetwork.js`,
`tailscaleProbe.js`, `main.js`, `stamp-exe.js`, `verify-portable.js`,
`tests/run-tests.js`).

## Build & stamp verification

Built via `npm run release`'s stage order: `npm run pack` →
`npm run stamp` → `npm run dist:portable` → `npm run verify:portable`
(above). Stamp read-back on `dist/win-unpacked/Muse.exe`: before —
FileDescription/ProductName "Electron", FileVersion "45.0.0"; after —
FileDescription/ProductName/InternalName **"Muse"**,
OriginalFilename `Muse.exe`, FileVersion/ProductVersion **0.3.1**
(fixed `0.3.1.0`), icon group = the 7 Muse frames (16–256), SHA-256
prefix `b98878620498642e…`. The packaged `app.asar` was checked to
contain the new `src/tailscaleProbe.js` and the updated
`src/bridgeNetwork.js`.

## Artifacts produced (in `dist/`)

| Artifact | Size | Notes |
|---|---|---|
| `Muse-Portable-0.3.1.exe` | 109,462,930 bytes (~104 MB) | Built from the stamped prepackaged folder; stamp verified inside the final artifact by the new fail-safe. Recommended artifact. |
| `Muse-win-unpacked-0.3.1.zip` | 158,513,324 bytes (~151 MB) | Zipped stamped `win-unpacked/`; same stamped `Muse.exe`. |

The 0.3.0 artifacts were removed from `dist/`.

## Not verified (awaits Kris's PC)

- **The probes against a real Windows Tailscale install:** that
  `os.networkInterfaces()` names the adapter "Tailscale" there, that
  the adapter/process/binary signals land in the intended buckets
  across the real client states (running + logged in, logged out,
  service stopped, client exited, not installed). The label *logic* is
  fully unit-tested with injected fixtures; the probe *inputs* on a
  real machine are not yet observed.
- **The status line tracking a live transition** (e.g. logging into
  Tailscale while the settings window is open, then refreshing).
- Everything still open from earlier entries (unsigned build, outer
  portable stub identity untouched, NSIS from this VM still blocked on
  Wine) is unchanged.
---

# BUILD_NOTES — Muse Desktop 0.4.0 (shell.run + Bridge Activity)

## Direction recorded (Kris's ruling, 2026-10-26)

Post-Phase-3 feature direction, Baymax's lean approved by Kris: ship
the pair — a `shell.run` bridge tool with the hardest gating in the
app, and an in-app Bridge Activity view (plain-language audit log) as
its transparency counterpart. The screenshot tool is the following
candidate, not in this release.

## Feature 1 — `shell.run` bridge tool

A new RPC method `shell.run`, capability `shell.run` in
`permissions.json`, shipped default `"ask"` (existing policy files
gain it via the defaults merge in `loadPolicy`).

### The security model (the gating is the product)

- **Never on a stored "allow."** `shell.run` is in
  `NEVER_ALLOW_CAPABILITIES` (`src/permissions.js`). The dispatcher
  computes the effective mode via `effectivePolicyMode()` at decision
  time: a stored `"allow"` — including a hand-edited permissions.json —
  is coerced to `"ask"`. The file on disk is never trusted to make
  this capability silent.
- **No "always allow" exists for it, structurally, in three layers:**
  (1) the RPC prompt payload carries `canAlwaysAllow: false` for
  never-allow capabilities; (2) `src/promptService.js` runs every
  answer it returns — renderer response, timeout, window close —
  through `sanitizePromptAnswer()`, which forces `alwaysAllow` off for
  the capability, so even a tampered page cannot produce one;
  (3) the dispatcher sanitizes the answer again before the persist
  step, so `setCapability(..., 'allow')` is unreachable for shell.run.
  The prompt page additionally does not render the checkbox for it.
- **The prompt shows the EXACT command** (`promptDetail` returns
  `params.command` verbatim): a scrollable monospace block
  (`white-space: pre-wrap`, `overflow-y: auto`) in the prompt window —
  fully viewable, never truncated. The command is validated non-empty
  *before* the gate, so the prompt never shows a placeholder for a
  command that won't run. Prompt timeout stays 60 s → deny.
- **Not path-scoped, deliberately.** A shell command has no single
  path to scope, so the fs scope check does not apply. The controls
  are the always-on prompt (exact command) and the audit log. (It
  *is* refused with `storage_moving` while an assistant-folder move
  runs — its working directory is the assistant folder being moved.)
- **Execution** (`defaultRunShell` in `src/rpc.js`, injectable for
  tests): on win32, `powershell.exe -NoProfile -NonInteractive
  -Command <command>` via `spawn` with an **args array** — the command
  is one argv element, never string-concatenated into another shell.
  (Non-win32 dev machines use `/bin/sh -c` the same way.) Working
  directory: the assistant folder. stdout/stderr captured separately,
  each capped at **64 KB** (`truncated` set when clipped). Timeout:
  param `timeoutMs`, default **30 s**, hard-clamped to **120 s**; on
  timeout the **process tree** is killed (win32: `taskkill /pid /t /f`;
  POSIX: process-group SIGKILL — the child is spawned detached).
  Result: `{ stdout, stderr, exitCode, timedOut, truncated }`. A
  nonzero exit is a result, not an RPC error.
- **Audit:** the entry's param summary is the command itself
  (`{ summary }`), capped at **500 chars + '…'** when longer — the one
  deliberate exception to "summaries never carry contents", because
  for this tool the command *is* the action the log exists to show.
  No other method's audit format changed.

## Feature 2 — Bridge Activity window

- **Tray menu** gains **Bridge Activity…** (between Assistant Folder
  & Storage… and Quit), opening a dedicated window (Muse icon wired
  like the other windows, same local-page isolation: contextIsolation,
  sandboxed preload, no node integration).
- **`src/bridgeActivity.js`** (new, Electron-free) parses
  `bridge-audit.log` in the main process — tolerant JSONL: malformed
  and non-object lines are skipped, a missing file is an empty list —
  and formats the **last 200 entries, newest first**: local time, a
  human summary (`List: <path>`, `Launch: <target>`, `Run command:
  <command>`, `Kill process pid <pid>`, … — phrasing follows the rpc
  layer's prompt descriptions where they exist), the decision in plain
  words (`allowed` / `allowed by policy` / `denied` / `denied by
  policy` / `timed out` / `auth rejected` / `scope refused`), and the
  outcome (`ok` or the error code). Formatted entries reach the
  renderer over one IPC channel (`bridge-activity:get-entries`).
- **UI is the list + a Refresh button + nothing else** (Kris's
  no-prose rule); the empty state is the single line "No bridge
  activity yet." All fields render via `textContent` — an audit
  summary can contain a shell command with arbitrary markup in it,
  and it renders as text, never HTML. The window offers **no way to
  edit or delete the log**.

## Tests (`npm test` → `tests/run-tests.js`, plain Node)

**80/80 passed** — the 57 pre-existing tests plus 23 new 0.4.0 tests:

- **Permissions helpers:** `effectivePolicyMode` coerces only
  shell.run's stored allow; `sanitizePromptAnswer` strips alwaysAllow
  only for shell.run (and preserves timedOut).
- **Gate:** prompt payload for shell.run carries the exact (long)
  command byte-for-byte and `canAlwaysAllow: false`, while other
  capabilities get `true`; a stored `"allow"` still prompts (decision
  recorded as `ask-granted`); an alwaysAllow answer is never persisted
  (policy stays `"ask"`, the next call prompts again); prompt denial
  and policy deny refuse without the runner running; missing/empty/
  non-string command → `invalid_params` with no prompt; moving state →
  `storage_moving` with decision `storage-moving`.
- **Runner plumbing (stub):** command, assistant-folder cwd, and the
  timeout (default 30 s, clamped at 120 s, in-range passthrough) reach
  the runner; a nonzero exit resolves as a result with audit `ok`.
- **Runner (real, POSIX branch):** streams captured separately with
  the exit code; cwd honored; >64 KB output clipped to exactly
  64 KB with `truncated: true`; a 200 ms timeout against
  `(sleep 2; touch marker) & sleep 30` returns `timedOut` promptly and
  the marker is never created — the backgrounded grandchild died with
  the tree.
- **Audit:** a 705-char command logs a 501-char summary (500 + '…'),
  a verbatim prefix of the command; short commands log verbatim.
- **Activity:** parser skips malformed/non-object lines; summaries,
  decision and outcome wording (including newest-first reversal);
  newest-first ordering capped at the last 200 of 250; timestamps
  render as local time; `readBridgeActivity` on a missing file → [],
  and on a real log round-trips with the garbage line skipped.
- `node --check` passes on every touched file (`permissions.js`,
  `rpc.js`, `promptService.js`, `prompt/renderer.js`,
  `bridgeActivity.js`, `activityWindow.js`, `activity/*`, `tray.js`,
  `main.js`, `tests/run-tests.js`).

## Build & stamp verification

Built via `npm run release` (pack → stamp → portable → verify) in one
clean run, exit 0. Stamp read-back is the fail-safe's own, run against
the **final portable artifact**:

```
[verify-portable] artifact: dist/Muse-Portable-0.4.0.exe (109461535 bytes)
[verify-portable] inner exe: app/Muse.exe (249803776 bytes)
[verify-portable] ✓ FileDescription [1033/1200] = "Muse"
[verify-portable] ✓ FileVersion [1033/1200] = "0.4.0"
[verify-portable] ✓ icon group frames = build/icon.ico (16x16, 24x24, 32x32, 48x48, 64x64, 128x128, 256x256)
[verify-portable] ✓ every raw icon frame byte-identical to build/icon.ico
[verify-portable] PASS: the portable artifact carries the Muse stamp (name, version 0.4.0, icon)
```

The packaged `app.asar` was checked to contain the new modules
(`src/bridgeActivity.js`, `src/activityWindow.js`, `src/activity/*`)
and reports version 0.4.0.

## Artifacts produced (in `dist/`)

| Artifact | Size | Notes |
|---|---|---|
| `Muse-Portable-0.4.0.exe` | 109,461,535 bytes (~104 MB) | Built from the stamped prepackaged folder; stamp verified inside the final artifact by the release fail-safe. Recommended artifact. |
| `Muse-win-unpacked-0.4.0.zip` | 158,520,251 bytes (~151 MB) | Zipped stamped `win-unpacked/`; same stamped `Muse.exe`. |

The 0.3.1 artifacts were removed from `dist/`.

## Not verified (awaits Kris's PC)

- **Real PowerShell execution:** the win32 branch of the runner
  (`powershell.exe -NoProfile -NonInteractive -Command`) has never
  run — here the identical argv discipline was exercised through the
  POSIX branch with real processes. PowerShell specifics (its own
  stdout encoding, exit-code propagation from scripts, `taskkill /t`
  tree behavior) are unverified.
- **The prompt's rendering of long commands** — the scrollable block
  is CSS + the existing prompt window pattern, never rendered
  anywhere; that the window (480×380, fixed) stays usable with the
  command block scrolled is unverified, as is the hidden-checkbox
  layout for shell.run.
- **The Bridge Activity window on Windows** — list rendering, Refresh,
  and long-command summaries in rows are unverified on a real desktop;
  the parser/formatter behind it is fully unit-tested.
- **A live 0.4.0 bridge call end-to-end** (tailnet → prompt → shell
  execution → audit → Activity window showing the entry) awaits its
  first run on Yeti.
- Everything still open from earlier entries (unsigned build, outer
  portable stub identity untouched, NSIS from this VM still blocked on
  Wine) is unchanged.

---

# BUILD_NOTES — Muse Desktop 0.4.0 (signed re-release: Authenticode self-signing)

Version stays **0.4.0** — this is the existing build, re-released with
signatures. No app code changed (`npm test` still **80/80**).

## Why

Every new build tripped SmartScreen's "Windows protected your PC"
prompt on Kris's PC: each file was unsigned, so each new hash was a
new stranger. Kris's ruling: **both** fixes — self-sign the builds
(this entry) **and** an in-app updater fed by GitHub Releases (a
later step; nothing published yet). A second ruling landed mid-build:
the repo's eventual public form must stay clean of personal identity,
so **the certificate's CN is the neutral "Muse Desktop"** — an
earlier same-day certificate with a personal-name CN was generated,
used for exactly one pipeline test run, and **discarded unsigned-
shipped**: no artifact carrying it was ever delivered or installed,
and it was deleted before this release was signed.

## The certificate (custody)

Generated on the build VM with OpenSSL 3.0.13:

- Subject **CN = Muse Desktop** (no O/OU), RSA 3072, basicConstraints
  CA:FALSE, keyUsage digitalSignature, **EKU codeSigning only**,
  valid **2026-10-27 → 2036-10-24** (10 years).
- **SHA-256 fingerprint:**
  `0E:C7:DE:56:5D:F4:D6:70:32:07:47:5F:84:09:26:12:3D:03:BE:1B:8F:3D:38:C5:88:5F:22:D6:22:14:3B:DF`
- Custody, all under **`signing/`** in the project (never published):
  `muse-signing.pfx` (PKCS#12, mode **0600**),
  `pfx-password.txt` (fresh random password, mode **0600** — the
  password itself is recorded nowhere else and is never printed;
  tooling reads it from that file), `muse-signing-cert.cer` (DER,
  644) and `muse-signing-cert.pem` (644) as the public half. The
  standalone private-key file used during generation was deleted;
  the key exists only inside the password-protected .pfx.

## Tooling

- **`osslsigncode` 2.8** (Ubuntu package, OpenSSL 3.0.13) — installed
  via apt; the package lists on this VM were stale, so `apt-get
  update` (slow mirror, ~11 min) had to precede it. It was already
  present in the archive; no substitute signer was needed.

## Pipeline changes

- **`scripts/sign-exe.js`** (new): signs one file in place via
  `osslsigncode sign -pkcs12 … -readpass signing/pfx-password.txt`
  (password never in argv), SHA-256, description "Muse", with an
  RFC 3161 timestamp from `http://timestamp.digicert.com`; then
  verifies the file it just signed. `npm run sign:inner` /
  `sign:outer` / `sign` wrap it.
- **Release order is now:** pack → stamp → **sign inner** →
  dist:portable (prepackaged, so the payload carries the signed exe)
  → verify:portable → **sign outer**. Signing must follow stamping —
  a resource edit invalidates a signature.
- **Two findings from the first runs, both fixed in the tooling:**
  1. `osslsigncode verify` on a self-signed signature fails its
     *chain* step by definition ("Verify error: self-signed
     certificate") even when the signature is sound — the recomputed
     message digest matched the signed digest throughout. The
     script therefore verifies with `-CAfile
     signing/muse-signing-cert.pem` (our cert as the trust anchor —
     the same trust Kris installs on the PC), which ends in
     **"Succeeded"**. Plain (unanchored) verify was kept as a control
     and fails *only* on the chain, verbatim: `PKCS7_verify …
     Verify error: self-signed certificate`.
  2. `verify-portable`'s parser (pe-library via resedit) refuses
     signed binaries by default ("Parsing signed executable binary
     is not allowed by default"), so the fail-safe initially failed
     on the signed payload. `scripts/stamp-exe.js` now parses with
     `{ ignoreCert: true }` in both inspect and stamp paths — the
     fail-safe then **passes on the signed build** (confirmed, not
     assumed: it ran green on the signed payload during the release
     and again on the final outer-signed artifact).

## Proof (osslsigncode verify, this release)

Both signatures carry a **real DigiCert RFC 3161 timestamp** (TSA:
DigiCert Trusted G4 TimeStamping RSA4096 SHA256 2025 CA1 — the TSA
was reachable from this VM, so no no-timestamp fallback was used):

| File | Signer | Timestamp (GMT) | Digests | Verdict (anchored) |
|---|---|---|---|---|
| `win-unpacked/Muse.exe` | /CN=Muse Desktop | 2026-10-27 02:22:37 | current == calculated (`183DD16D…FFE0E48`) | **Succeeded** |
| `Muse-Portable-0.4.0.exe` | /CN=Muse Desktop | 2026-10-27 02:27:08 | current == calculated (`F5E40507…57EBDC2`) | **Succeeded** |

`npm run verify:portable` on the final shipped portable: **PASS**
(FileDescription "Muse", FileVersion 0.4.0, icon frames byte-match —
on the signed payload inside the signed stub). `npm test`: **80/80**.

## Artifacts produced (in `dist/`, replacing the unsigned 0.4.0)

| Artifact | Size | Notes |
|---|---|---|
| `Muse-Portable-0.4.0.exe` | 109,442,920 bytes (~104 MB) | Signed portable (outer stub signed; payload exe signed before packing). |
| `Muse-win-unpacked-0.4.0.zip` | 158,526,883 bytes (~151 MB) | Re-zipped from the signed `win-unpacked/`; same signed `Muse.exe`. |

## Not verified (awaits Kris's PC)

- **SmartScreen's actual behavior** once Kris installs
  `signing/muse-signing-cert.cer` into Trusted Root + Trusted
  Publishers: the signature is cryptographically proven here, and
  the enterprise pattern says the per-build prompt should stop and
  the publisher should read "Muse Desktop" — but no Windows machine
  has seen this cert yet, so that remains a prediction, not a result.
- Everything still open from the 0.4.0 entry proper (PowerShell
  runner on real Windows, prompt/Activity rendering, a live 0.4.0
  bridge call) is unchanged.

# BUILD_NOTES — Muse Desktop 0.5.0 (in-app updater + public-clean tree)

Version **0.5.0**. Kris's rulings behind it: GitHub Releases is the
update source; the repo is PUBLIC-CLEAN under `mobiusbagel`,
named `muse-desktop`; updates must be signature-verified against the
Muse Desktop cert. This build ships the updater and the staged repo
tree — **nothing was uploaded or published**; the publish steps are
listed at the end for the parent session.

## Part A — the updater (`src/updater.js`)

Electron-free module (same injection pattern as `rpc.js`), wired in
`main.js`, with UI in the tray + settings window:

- **Check:** GET `api.github.com/repos/mobiusbagel/muse-desktop/releases/latest`
  (no auth). The tag (`vX.Y.Z`) is compared with a tiny built-in
  semver (numeric core + prerelease rules); only a strictly newer tag
  can become an offer, and only when both the
  `Muse-Portable-<version>.exe` asset and `SHA256SUMS.txt` exist.
  Runs once ~15 s after launch when the new `autoCheckUpdates`
  setting (default **on**) allows, and manually from the tray's
  **Check for Updates…** or the settings **Check now** button.
- **Download:** both assets land in `userData/updates/<version>/`;
  a verified download already on disk is re-verified and reused
  (that is what makes "Later" cheap).
- **Verify — fail-closed, BOTH required before anything is offered:**
  (1) the exe's SHA-256 matches its line in `SHA256SUMS.txt`;
  (2) the exe's Authenticode signer certificate SHA-256 fingerprint
  equals `PINNED_SIGNER_FINGERPRINT256` in `src/updater.js` — the
  single constant pinning `signing/muse-signing-cert.cer`
  (`0E:C7:DE:56:…:3B:DF`, see the 0.4.0 signed re-release entry).
  The fingerprint is extracted in pure Node: PE security directory →
  PKCS#7 SignedData → the cert whose issuer+serial match the first
  SignerInfo → SHA-256 of its DER. Any failure deletes the download,
  appends an `update_rejected` line to the audit log (the Bridge
  Activity window renders it as "Update rejected: <version>"), and
  offers nothing.
- **Apply (portable runs only):** the prompt is a native dialog —
  "Muse <version> is ready" + **Restart to update** / **Later**.
  Restart writes `userData/updates/apply-update.ps1` (waits for this
  PID, retries the copy, replaces the exe at
  `PORTABLE_EXECUTABLE_FILE`, relaunches, deletes the download and
  itself), spawns it detached, and quits. Non-portable runs check,
  download, and verify as usual, but the prompt shows a one-line
  reason instead of an action, and `apply()` refuses.
- **The SmartScreen point:** files the app writes itself carry **no
  Mark of the Web**, unlike browser downloads — so a swapped-in build
  starts without the download warning. That, plus the dual
  verification, is what makes this feature worth having.
- **UI (no-prose rule honored):** the settings window gains an
  **Updates** row — version, one-line status (`Up to date` /
  `Update available: <version>` / `Checking…` / `Check failed`),
  **Check now**, and the auto-check checkbox. Nothing else visual.

## Tests (`npm test` → **98/98**, was 80)

18 new tests: semver (newer/equal/older, prerelease ordering),
release-JSON parsing (missing exe asset / missing sums → no offer),
checksum (good passes, one flipped byte rejected, missing line
rejected), the fingerprint function (the real
`signing/muse-signing-cert.cer` DER hashes to the pinned constant; a
throwaway OpenSSL cert does not; extraction from the real signed exe;
unsigned input → null), the fail-closed composition end-to-end (the
shipped signed portable passes BOTH checks; a copy re-signed with a
foreign cert is refused with `signer-mismatch` **even with an honest
checksum**), updater flow with stubbed fetch/download (bad checksum →
blocked + audited + deleted; unsigned-but-checksummed → blocked the
same way; not-newer → no downloads), the ready → apply path in
portable mode (swap script written + spawned + quit signaled), the
non-portable apply refusal, swap-script quoting (apostrophes/spaces),
and stale-script cleanup. The real-artifact tests use the shipped
signed portable (`dist/Muse-Portable-0.5.0.exe`) as their fixture and
skip cleanly when `dist/` or `signing/` are absent.

## Part B — public-clean tree (`public-tree/`)

Staged, not published: `src/`, `assets/`, `scripts/`, `build/`,
`tests/`, a scrubbed `package.json` (author "Muse Desktop", license
MIT, version/scripts identical to the working tree's 0.5.0), a fresh
public `README.md` (what it is, features, install incl. the one-time
cert trust + the honest SmartScreen note, privacy model,
build-from-source incl. the fork warning about the pinned
fingerprint), `LICENSE` (MIT, holder "Muse Desktop"), and
`.gitignore` (node_modules, dist, signing, *.pfx, token files).

**Scrub proof** (grep battery over the staged tree, text + binaries):
zero hits for `Kristopher`, `Nguyen`, `Yeti`, `tail509910`, standalone
`Kris`, and email addresses. The only drive-letter paths present are
generic: `C:\Program Files\Tailscale\…` (standard install path in the
probe list) and the long-standing `C:\Users\you\Muse` placeholder in
tests. The working tree keeps its diary untouched — the only edits
there are the 0.5.0 feature itself.

## Part C — release staging

`dist/release-0.5.0/` holds `Muse-Portable-0.5.0.exe` (signed),
`SHA256SUMS.txt` (the portable + the win-unpacked zip), and
`release-notes.md` (short, user-facing — the parent pastes it into
the GitHub release). `dist/` loose artifacts were replaced with
0.5.0 as usual.

## Proof (this build)

- `npm run verify:portable` on the final signed portable: **PASS** —
  FileVersion "0.5.0", FileDescription "Muse", icon frames
  byte-identical to `build/icon.ico`.
- `osslsigncode verify` (anchored on our cert): **Succeeded** for both
  files, each with a real DigiCert RFC 3161 timestamp — inner
  `win-unpacked/Muse.exe` 2026-10-27 02:52:40 GMT, portable
  2026-10-27 02:57:08 GMT. No no-timestamp fallback was used.
- End-to-end self-check: `signerFingerprint256FromExe` from the
  shipped `src/updater.js` on the shipped portable returns exactly
  the pinned fingerprint — the updater will accept this release line.

## Artifacts produced (in `dist/`)

| Artifact | Size | SHA-256 |
|---|---|---|
| `Muse-Portable-0.5.0.exe` | 109,461,656 bytes | `d712c9122a166466416780c13c4840d3cf502440e762326e435d822ee6a3a8a8` |
| `Muse-win-unpacked-0.5.0.zip` | 158,534,920 bytes | `674eadf3fab057f220a9628d7abfc0edafd6c233a0b19eaf8347173598494e1b` |
| `release-0.5.0/` | portable + `SHA256SUMS.txt` + `release-notes.md` | — |

## Publish steps (parent session — NOT done by this build)

1. Create the public repo `mobiusbagel/muse-desktop`.
2. Push the contents of `public-tree/` as the repo root.
3. Create release **v0.5.0** with `dist/release-0.5.0/release-notes.md`
   as the body and these assets: `Muse-Portable-0.5.0.exe` +
   `SHA256SUMS.txt` (from `dist/release-0.5.0/`), `Muse-win-unpacked-0.5.0.zip`
   (from `dist/`; it is covered by the sums file), and
   `signing/muse-signing-cert.cer` (public half only — the public
   README's one-time trust steps point users at it).

## Not verified (awaits the live publish + Kris's PC)

- **The GitHub round trip:** the repo does not exist yet, so no real
  check has run against the live API; the updater's first true test
  is the next release (or a re-check after publishing v0.5.0 from a
  0.4.0 install — 0.4.0 has no updater, so realistically the 0.5.1+
  hop).
- **The self-swap on real Windows:** the swap script's content is
  unit-tested (PID wait, quoted paths, replace, relaunch, cleanup);
  PowerShell executing it on an actual PC is unproven.
- **SmartScreen silence for app-written files:** follows from the
  no-Mark-of-the-Web property of app-written files; not yet observed
  on a real PC.
- **Still open from 0.4.0:** the signed build's launch prompt on
  Kris's PC read "Unknown publisher" even after the cert install —
  whether the cert landed in the Local Machine stores (vs Current
  User) was never confirmed, so the PC-side trust state remains
  unverified.

# BUILD_NOTES — Muse Desktop 0.5.1 (screen.capture)

Version **0.5.1**. ONE feature: a screenshot bridge tool,
`screen.capture`. It is designed to be the first release Kris
receives through the 0.5.0 in-app updater — small, self-contained,
and a real capability gain for the bridge. **Nothing was uploaded
or published**; publish steps are listed at the end for the parent
session.

## The feature (`src/screenCapture.js` + rpc wiring)

Electron-free module (same injection pattern as `rpc.js` /
`updater.js`): the capturer is injected, so validation, display
selection, and downscale math are unit-tested in plain Node.
`main.js` wires the real capturer from Electron's
`desktopCapturer.getSources({ types: ['screen'], thumbnailSize })`.
No new dependencies.

- **Params (all optional):** `displayIndex` (default 0 = the first
  screen source) and `maxWidth` (default 2560). Validation is
  strict-integer with bounds (maxWidth 16–16384): anything else is a
  clean `invalid_params` RPC error — pre-gate when it can be known
  statically (the prompt shows the effective numbers, so an invalid
  pair never reaches it), and post-gate for an out-of-range display
  index, which only enumerating the screens can reveal. No crash
  paths: a failing capturer → `tool_failed`, zero sources →
  `no_screens`, an empty thumbnail → `tool_failed`.
- **Result:** `{ format: 'png', width, height, displayIndex,
  dataBase64 }` — PNG from the source thumbnail (`image.toPNG()`).
- **Scaling:** the module guarantees the contract itself. It
  requests a `maxWidth`×`maxWidth` thumbnail bound (Electron fits
  the capture inside it), then applies its own proportional
  downscale (`computeScaledSize`) whenever a source still comes
  back wider — height follows the aspect ratio, rounded, floored
  at 1 px. Narrower sources are never upscaled (no resize call).
- **Wiring in `rpc.js`:** `METHOD_CAPABILITY` gains
  `screen.capture → screen.capture`; the handler takes an injected
  `captureScreen` dep (a handler built without one fails cleanly);
  the module's `ScreenCaptureError` codes map straight onto
  `RpcError`.

## Design decisions

- **Standard permission family — deliberately unlike `shell.run`.**
  `screen.capture` ships default `"ask"` in `permissions.json`
  (existing policy files gain the key via the established
  `loadPolicy` defaults-merge), but a stored `"allow"` IS honored
  and the prompt offers Allow once / Deny / **Always allow this
  capability**. Rationale: a screenshot is a *read*, akin to
  `fs.read` — the user can see exactly what class of thing is being
  taken, and blanket permission is a coherent choice for it (a
  streamer's agent checking the screen state routinely). A shell
  command is arbitrary *execution* whose content changes every
  call; that's why `shell.run` alone is never-allow. Kris can veto
  this later; the coercion machinery is capability-keyed, so
  moving `screen.capture` into `NEVER_ALLOW_CAPABILITIES` is a
  one-line change. The prompt shows a one-line summary only —
  "Take a screenshot — display 1, up to 2560px wide" (1-based
  display numbers for humans) — no image preview.
- **desktopCapturer over shelling out / native helpers:** it's the
  Electron-native source, gives per-display sources and thumbnails
  in one call, and keeps the "no new dependencies" rule. The
  thumbnail *is* the capture at the sizes this tool returns
  (≤ maxWidth), so no second full-res grab is needed.
- **Scaling default 2560:** matches a QHD frame — large enough for
  an agent to read UI text comfortably, small enough that a PNG
  stays a sane RPC payload; callers can ask for less (or more, up
  to 16384).
- **Moving refusal:** `screen.capture` joins
  `MOVING_REFUSED_METHODS` (`storage_moving` during an assistant-
  folder move). The read-side methods (fs.list / fs.read) refuse
  during moves, and screen.capture follows its nearest siblings.
- **Audit:** method + decision + outcome + the request and the
  captured **dimensions** (`displayIndex`, `width`, `height` on
  success — the rpc audit summary takes the result into account
  for this one method). **Image data never enters the log** (a
  test greps the raw log for the base64 payload). Bridge Activity
  renders it as `Screenshot: 2560x1440` (plain `Screenshot` when
  no dimensions were recorded, e.g. a refused call).

## Tests (`npm test` → **114/114**, was 98)

16 new tests: capability registration (default ask, standard
family — `effectivePolicyMode` does NOT coerce its stored allow,
`sanitizePromptAnswer` keeps its alwaysAllow; an existing policy
file gains the key via defaults-merge); the shell.run contrast (a
stored allow runs `screen.capture` with zero prompts); always-allow
persistence (first call ask-granted + persisted, second call runs
on the stored allow); the prompt payload (exact one-line summary
for default and explicit params, `canAlwaysAllow: true`); pre-gate
invalid params (7 shapes — no prompt, no capture); the moving
refusal; out-of-range display surfacing as `invalid_params` after
the gate; the audit line (dimensions present, base64 provably
absent); and the module against a fake capturer (wide source
downscaled 5120×2880 → 2560×1440 with the stub PNG to prove it,
custom maxWidth, narrower/exact-width sources untouched — resize
never called, displayIndex selection + the getSources options,
out-of-range / no-sources / capturer-throws errors, param bounds,
and `computeScaledSize` incl. portrait + rounding cases). The
updater fixture was re-pointed to the shipped 0.5.1 portable, so
the real-artifact tests exercised the new signed build.

## Public-clean tree refresh (`public-tree/`)

`src/` and `tests/` re-synced from the working tree (byte-identical
via `diff -rq`); staged `package.json` bumped to 0.5.1 (author
"Muse Desktop" / MIT / no `private`, as before); the public README
gained `screen.capture` in the bridge tool list + the audit-summary
privacy line. **Scrub battery — zero hits:** `Kristopher|Nguyen|
Yeti|tail509910` (case-insensitive): 0; standalone `\bKris\b`: 0;
email pattern: 0; drive-letter paths: only the generic ones from
before (`C:\Program Files\Tailscale\…`, `C:\Users\you\Muse` and
`C:\Users\Some One\…` test fixtures) — no personal paths.

## Release staging

`dist/release-0.5.1/` holds `Muse-Portable-0.5.1.exe` (signed),
`SHA256SUMS.txt` (the portable + the win-unpacked zip), and
`release-notes.md` (short, user-facing: the new tool, its
ask-by-default standard permission, and the first-in-app-update
note). `dist/` loose artifacts were replaced with 0.5.1.

**Build-environment note:** this VM had no `osslsigncode` on PATH
at build start (fresh environment); it was installed via apt
(2.8-2) and the pipeline completed as: pack → stamp → sign:inner →
dist:portable → verify:portable → sign:outer. Real DigiCert RFC
3161 timestamps on both signatures — no fallback used.

## Proof (this build)

- `npm run verify:portable` on the final signed portable: **PASS**
  — FileVersion "0.5.1", FileDescription "Muse", icon frames
  byte-identical to `build/icon.ico`.
- `osslsigncode verify` (anchored on our cert): **Succeeded** for
  both files — inner `win-unpacked/Muse.exe` timestamped
  2026-10-27 03:30:38 GMT, portable 2026-10-27 03:35:12 GMT, real
  DigiCert RFC 3161 both.
- End-to-end self-check: the shipped `src/updater.js` extracts the
  shipped 0.5.1 portable's signer fingerprint → exactly the pinned
  constant (`0E:C7:DE:56:…:3B:DF`) — a 0.5.0 install's updater will
  accept this release.

## Artifacts produced (in `dist/`)

| Artifact | Size | SHA-256 |
|---|---|---|
| `Muse-Portable-0.5.1.exe` | 109,467,032 bytes | `a583ccdaf3ae74c59f1844969d9c0fe8f1e66f484af18090df243f2d3bff8fc9` |
| `Muse-win-unpacked-0.5.1.zip` | 158,537,919 bytes | `b8c4078b3240db5a1c6c450880a22e4a137c93ee5be78b28eea90a82f7001852` |
| `release-0.5.1/` | portable + `SHA256SUMS.txt` + `release-notes.md` | — |

## Publish steps (parent session — NOT done by this build)

1. Push the refreshed `public-tree/` contents to
   `mobiusbagel/muse-desktop` via the stored-PAT route
   (`create_repo_with_files.py` in the github skill's bin — the
   repo exists now, so it takes the commit-on-top-of-`main` path).
2. Create release **v0.5.1** via the API with
   `dist/release-0.5.1/release-notes.md` as the body.
3. Attach assets via the browser: `Muse-Portable-0.5.1.exe` +
   `SHA256SUMS.txt` (from `dist/release-0.5.1/`),
   `Muse-win-unpacked-0.5.1.zip` (from `dist/`; it is covered by
   the sums file — at 0.5.0 the ~151 MB zip exceeded the browser
   handoff limit and was left off, its sums line informational;
   expect the same), and `signing/muse-signing-cert.cer` (public
   half only).
4. Live check: `GET /repos/mobiusbagel/muse-desktop/releases/latest`
   should return tag `v0.5.1` with the exe asset's SHA-256 equal to
   the table above.

## Not verified (awaits the publish + Kris's PC)

- **The full in-app update hop:** a running 0.5.0 seeing v0.5.1,
  downloading, verifying, prompting, and self-swapping on real
  Windows — the entire reason for this release, and only provable
  once it is published and Kris's install picks it up.
- **Live capture on real Windows:** `desktopCapturer` behavior on
  an actual PC (per-display source ordering, DPI scaling of
  thumbnails, multi-monitor `displayIndex` mapping) — everything
  here ran against the fake capturer.
- **SmartScreen silence for app-written files** and the **0.4.0
  cert-trust question** on Kris's PC: carried from the 0.5.0 notes,
  still open.

# BUILD_NOTES — Muse Desktop 0.5.2 (updater apply fix)

Version **0.5.2**. ONE fix: the in-app updater's apply step. No
feature changes; verification, the check flow, and every fail-closed
rule are byte-for-byte the 0.5.0/0.5.1 behavior. **Nothing was
uploaded or published**; publish steps are listed at the end for
the parent session.

## The bug (diagnosed live on Kris's PC, 2026-10-26 night)

Kris's running 0.5.0 correctly found, downloaded, and verified
0.5.1 and showed the ready prompt. He clicked **Restart to
update**: the app closed and NOTHING else happened — no copy, no
relaunch. Post-mortem over the bridge:

- the verified download still sat untouched in
  `%APPDATA%\Muse\updates\0.5.1\` (exe 109,467,032 bytes +
  SHA256SUMS.txt);
- the target portable `E:\Tools\Muse Desktop\Muse-Portable-0.5.0.exe`
  was byte-untouched (still 0.5.0, mtime = its download time);
- no PowerShell process had survived;
- the `apply-update.ps1` the app had written was later removed by
  the next launch's `cleanupStaleArtifacts` (expected).

Code audit of `apply()`: everything was right on paper —
`getCurrentExePath` = `PORTABLE_EXECUTABLE_FILE`, `getPid` = the
app main pid, script at `updatesRoot/apply-update.ps1`, spawn with
`-ExecutionPolicy Bypass`, detached + unref, then the app quits.
The consistent explanation: the swap PowerShell, spawned as a
child of the app, is killed when the NSIS portable stub tears
down its process tree/job on exit — `detached`/`unref` does not
escape a job object — before or while it waits, so it never
copies and never relaunches. The micro-cause can't be proven from
this VM (no Windows); the fix makes the mechanism robust
regardless of which exact kill path fired.

## The fix (`src/updater.js`, apply path only)

1. **Independent launch via WMI.** `apply()` now launches the
   swap script with `Win32_Process.Create`
   (`buildWmiLaunchCommand` + `defaultLaunchSwapScript`): the app
   synchronously runs a short-lived
   `powershell.exe -Command "Invoke-CimMethod …"` whose
   CommandLine starts the swap script. A WMI-created process is
   parented to the WMI service — outside the app's tree/job — so
   it survives the stub teardown; going synchronous means the
   request is fully issued before the app proceeds to quit. If
   the WMI launch errors, `apply()` falls back to the old direct
   detached spawn (a chance beats none) — and either way it
   audits `update_apply_started` with `via: 'wmi' | 'spawn-fallback'`
   before quitting. (Bridge Activity renders the event as
   "Update apply started: <version>".)
2. **Script logging.** The swap script appends a timestamped line
   per step to `updates\apply-update.log` (`started`,
   `waited-pid-gone`, every `copy-attempt-failed` with its error,
   `copy-ok attempts=N` / `copy-failed`, `relaunch-issued`,
   `done result=success|failed`). No more silent failures: any
   future failure leaves a readable log.
3. **Lock-aware copy + always relaunch.** The copy retry budget
   is now `MAX_COPY_ATTEMPTS = 120` at 500 ms (~60 s, up from
   ~20 s) since the stub may hold the image briefly. After the
   loop the script ALWAYS `Start-Process`es the target — old exe
   or new, the user is never left with a closed app and nothing
   running. The verified download is deleted only on success; on
   failure it stays for the next attempt.
4. **Boot-time status.** `parseApplyLog(text, currentVersion)`
   judges the LAST run in the log: `success` only when the logged
   version is the one now running; `failed` only while the failed
   version is still ahead of the running one;
   `unknown` for a run that started but never wrote an outcome
   (the 0.5.1 shape); `null` for no/stale news.
   `getLastApplyOutcome()` reads the log (and is exposed on
   `getState()`), and the settings Updates row — via
   `applyOutcomeLabel` in `settingsHandlers.js` — shows
   **Updated to \<version\>** or **Update failed** whenever the
   check state has nothing fresher to say. `cleanupStaleArtifacts`
   still removes only the stale `.ps1`; the log is deliberately
   kept as the diagnostic record.

Quoting: the WMI CommandLine double-quotes the script path and
the whole inner line is single-quoted with psQuote — tested
byte-exact against the real spaced target shape
(`E:\Tools\Muse Desktop\…`) and an apostrophe path.

## Tests (`npm test` → **125/125**, was 114 — zero skips)

11 new tests: swap-script content (a log write for every stage,
the 120-attempt budget, `Start-Process` positioned after the copy
loop so it runs on failure too, download removal only inside the
success branch); WMI command construction (exact-string quoting
for the spaced path, apostrophe doubling, fallback selection
when the WMI launch throws — apply still succeeds and audits
`via: 'spawn-fallback'`); the `update_apply_started` audit entry
with `via: 'wmi'` in the updated portable-apply flow test;
`parseApplyLog` (success/failed/stale/unknown/truncated-garbage/
last-run-wins); `getLastApplyOutcome` + cleanup keeping the log
while removing the stale script; `applyOutcomeLabel`; the Bridge
Activity line; and `apply()` still refusing with
`no-verified-update`. The real-artifact fixture was re-pointed
to the shipped 0.5.2 portable, and the full suite was re-run
green against the final signed artifacts — the fail-closed
composition tests (foreign signer rejected, bad checksum
rejected) exercised the new build unchanged.

## Public-clean tree refresh (`public-tree/`)

`src/` and `tests/` re-synced from the working tree
(byte-identical via `diff -rq`); staged `package.json` bumped to
0.5.2 (author "Muse Desktop" / MIT / no `private`, as before).
To keep that possible, the new `src/updater.js` comments and test
fixtures were written name-free from the start (the quoting
fixtures use the established `C:\Users\Some One\…` placeholder).
**Scrub battery — zero hits:** `Kristopher|Nguyen|Yeti|
tail509910` (case-insensitive): 0; standalone `\bKris\b`: 0;
email pattern: 0; drive-letter paths: only generic ones — the
standard `C:\Program Files\Tailscale\…` install path, the
`C:\Users\you\Muse` / `C:\Users\Some One\…` fixtures, and the
`E:\Tools\Muse Desktop\…` quoting fixtures (a folder shape with
spaces, no username — the exact case the WMI quoting test must
cover).

## Release staging

`dist/release-0.5.2/` holds `Muse-Portable-0.5.2.exe` (signed),
`SHA256SUMS.txt` (the portable + the win-unpacked zip), and
`release-notes.md` (user-facing and honest: what broke, what
changed, and the one-time manual install for 0.5.2 itself —
replace the portable file by hand once, because the broken apply
lives in 0.5.0/0.5.1; in-app updates apply themselves from 0.5.3
onward). `dist/` loose artifacts were replaced with 0.5.2.

**Build-environment notes:** the VM again had no `osslsigncode`
on PATH at one point (fresh environment; apt shows 2.8-2 once the
environment settled) — and the first `npm run release` background
run was killed mid-`dist:portable`, leaving a corrupt
`muse-desktop-0.5.2-x64.nsis.7z` that 7za then refused to open
("Is not archive"); deleting the stale .7z and re-running
`dist:portable` completed the pipeline in order: pack → stamp →
sign:inner → dist:portable → verify:portable → sign:outer.

## Proof (this build)

- `npm run verify:portable` on the final signed portable: **PASS**
  — FileVersion "0.5.2", FileDescription "Muse", icon frames
  byte-identical to `build/icon.ico`.
- `osslsigncode verify` (anchored on our cert): **Succeeded** for
  both files — inner `win-unpacked/Muse.exe` timestamped
  2026-10-27 04:42:12 GMT, portable 2026-10-27 04:53:38 GMT, real
  DigiCert RFC 3161 both, no fallback used.
- End-to-end self-check: the shipped `src/updater.js` extracts
  the shipped 0.5.2 portable's signer fingerprint → exactly the
  pinned constant (`0E:C7:DE:56:…:3B:DF`) — a 0.5.2 install's
  updater will accept future releases, and 0.5.0/0.5.1 installs
  will verify this one (they just can't apply it — see above).

## Artifacts produced (in `dist/`)

| Artifact | Size | SHA-256 |
|---|---|---|
| `Muse-Portable-0.5.2.exe` | 109,456,168 bytes | `0a4e39fab3027da67c11f67fa9aa36779d00e9d1d077b192c7c834395ab660c6` |
| `Muse-win-unpacked-0.5.2.zip` | 158,540,861 bytes | `079a1c0ff3ed8fa3f1d7a7f5c5efbb0085ad74292ca5dc1ff9f88cc2d20a297a` |
| `release-0.5.2/` | portable + `SHA256SUMS.txt` + `release-notes.md` | — |

## Publish steps (parent session — NOT done by this build)

1. Push the refreshed `public-tree/` contents to
   `mobiusbagel/muse-desktop` via the stored-PAT route
   (`create_repo_with_files.py` in the github skill's bin — the
   repo exists, so it takes the commit-on-top-of-`main` path).
2. Create release **v0.5.2** via the API with
   `dist/release-0.5.2/release-notes.md` as the body.
3. Attach assets via the browser: `Muse-Portable-0.5.2.exe` +
   `SHA256SUMS.txt` (from `dist/release-0.5.2/`),
   `Muse-win-unpacked-0.5.2.zip` (from `dist/`; covered by the
   sums file — at 0.5.0/0.5.1 the ~151 MB zip exceeded the browser
   handoff limit and was left off, its sums line informational;
   expect the same), and `signing/muse-signing-cert.cer` (public
   half only).
4. Live check: `GET /repos/mobiusbagel/muse-desktop/releases/latest`
   should return tag `v0.5.2` with the exe asset's SHA-256 equal
   to the table above.

## Not verified (awaits the publish + Kris's PC)

- **The WMI swap surviving the stub teardown on real Windows** —
  the entire point of this release and only provable live: Kris
  installs 0.5.2 by hand once, and the NEXT release (0.5.3) is the
  live-fire test of the in-app apply. If an apply ever fails
  again, `apply-update.log` on his PC will say exactly where.
- **The boot-time outcome line on real Windows** (the settings
  row showing "Updated to 0.5.3" / "Update failed") — the parsing
  is unit-tested here; the end-to-end display rides on the same
  live-fire hop.
- Carried open items: **live `screen.capture` on real Windows**
  (0.5.1), **SmartScreen silence for app-written files**, and the
  **0.4.0 cert-trust question** on Kris's PC.

# BUILD_NOTES — Muse Desktop 0.5.3 (screen.list + version-free portable name + tray left-click)

## What this build is

**The first release the 0.5.2 updater applies in-app, end to end —
the WMI apply hop's live-fire test.** 0.5.3 exists primarily as the
payload for that proof: its content is deliberately small and safe.
Three changes, all additive:

1. **`screen.list`** — a bridge method enumerating the connected
   displays, companion to `screen.capture`.
2. **The portable's name becomes version-free: `Muse-Portable.exe`**
   (Kris's mid-build directive) — from 0.5.3 on, no Muse release
   ever carries a version in the portable's filename again (the
   version lives in the release tag and the Settings window).
3. **Tray left-click setting** (Kris's second mid-build addition):
   `trayLeftClick` = `'window'` (default, the historical behavior) or
   `'settings'`.

The updater's check/verify/apply logic is otherwise **UNTOUCHED** —
the only updater change is the expected asset name (below).

## screen.list (src/screenCapture.js, src/rpc.js, src/main.js)

- **Result:** `{ displays: [{ index, width, height, scaleFactor,
  isPrimary }], count }`. `width`/`height` are the display's DIP
  size (Electron `Display.size`, the coordinate space
  `screen.capture` requests thumbnails in); `scaleFactor` passes
  through (defaults to 1 when a provider reports something
  non-positive); `isPrimary` is boolean-coerced.
- **Pure core, injected provider** (the module's established
  pattern): `normalizeDisplays(raw)` validates/orders the raw
  enumeration (`tool_failed` on a malformed entry), and
  `createScreenList({ getDisplays })` returns `listScreens()` —
  provider throw → `tool_failed`; zero displays → `no_screens`
  (mirroring capture's vocabulary).
- **Gating:** the method maps to the **`screen.capture` capability**
  (`METHOD_CAPABILITY['screen.list'] = 'screen.capture'`) — no new
  permissions.json key, same prompt family (standard: a stored
  "allow" is honored, "Always allow this capability" is offered),
  prompt summary is the one-liner `List displays`
  (`describeListRequest()`). Added to `MOVING_REFUSED_METHODS`:
  refuses `storage_moving` during a folder move like the other read
  methods. Audit params/result are metadata-only (`{count}`), and
  the Bridge Activity describe line is `List displays: <count>`.
- **Index alignment (the contract):** an entry's `index` IS the
  `displayIndex` that `screen.capture` passes to
  `desktopCapturer.getSources`. Wiring in main.js enumerates
  `screen.getAllDisplays()` and then **re-orders by display identity
  to match the capturer source order**: it fetches 1×1 capturer
  thumbnails, maps each source's `display_id` to its
  `Display.id`, and emits displays in source order; displays no
  source claims are appended in their original order, and if the
  capturer call throws, the raw `screen` order is used. Both list
  and capture therefore draw indices from the same enumeration at
  call time.
- **UNVERIFIED ASSUMPTION (explicit):** on real multi-monitor
  Windows, that `desktopCapturer` source order and
  `screen.getAllDisplays()` cover the same display set with stable
  `display_id` ↔ `Display.id` matching — if the two orderings could
  diverge (mixed-DPI enumeration quirks, a display the capturer
  cannot thumbnail), `screen.list`'s indices could mislabel which
  physical display a capture index hits. The build machine here has
  a single display, where alignment is trivially exact; the
  multi-monitor case needs a real-Windows check (see Unverified).

## The rename (package.json, src/updater.js, scripts/)

- `build.portable.artifactName`: `Muse-Portable-${version}.${ext}`
  → **`Muse-Portable.${ext}`**. The NSIS Setup artifactName
  (`Muse-Setup-${version}.${ext}`) and the win-unpacked zip name
  (`Muse-win-unpacked-<version>.zip`) are **unchanged**.
- `src/updater.js`: `exeAssetName()` is now the constant
  **`EXE_ASSET_NAME = 'Muse-Portable.exe'`** — no version
  interpolation. `parseLatestRelease` offers a release only when an
  asset with exactly that name (plus `SHA256SUMS.txt`) is present;
  the checksum lookup uses the same constant name. Fail-closed
  verify (SHA-256 + pinned-fingerprint Authenticode) is byte-for-byte
  the 0.5.0–0.5.2 logic.
- `scripts/sign-exe.js` and `scripts/verify-portable.js` locate the
  portable at `dist/Muse-Portable.exe` now (verify still asserts the
  stamped FileVersion against package.json's version — the version
  check did not depend on the filename).
- **TRANSITION CONSTRAINT (for the parent's publish):** the
  *running* 0.5.2 updater expects the v0.5.3 release to carry an exe
  asset named **`Muse-Portable-0.5.3.exe`** (and a sums line under
  that name). Publish v0.5.3 with the exe attached **twice**: as
  `Muse-Portable.exe` (the going-forward name) and as
  `Muse-Portable-0.5.3.exe` (same bytes; GitHub allows duplicate
  content under different names), and with **both lines in
  SHA256SUMS.txt** (identical hash). The 0.5.3 updater never needs
  the transition name again; from v0.5.4 on, releases carry only
  `Muse-Portable.exe`.
- **User-facing name semantics:** an in-app apply replaces the
  running file's *contents* in place — an install whose file is
  still called `Muse-Portable-0.5.2.exe` keeps that filename after
  updating to 0.5.3 until the user renames it. Settings shows the
  authoritative version. (The swap-script tests keep versioned
  user-path fixtures on purpose: they model exactly those real,
  not-yet-renamed installs.)

## Tray left-click (src/tray.js, src/settings.js, src/settingsHandlers.js, src/settings/*)

- **Setting:** `trayLeftClick` in settings.json, default `'window'`,
  merged in by `ensureSettings` for pre-existing files (and
  persisted, like every new default since 0.3.0).
  `normalizeTrayLeftClick` maps anything unrecognized to `'window'`.
- **Dispatch:** `createTray` takes a new `getTrayLeftClick` dep;
  the `tray.on('click')` handler reads the CURRENT value at click
  time and calls `onOpenSettings` (the same callback as the
  "Assistant Folder & Storage…" menu item) when it is `'settings'`,
  else `onToggle`. Changing the setting applies immediately — no
  relaunch. The decision itself is the pure exported
  `trayLeftClickTarget(value)`.
- **UI:** settings window gains a **Tray** section: label
  "Tray left-click", a `<select>` (styled like the window's other
  inputs) with **Show/hide window** / **Open settings**. Wired like
  the other controls: `settings:set-tray-left-click` IPC handler
  (validates to the two values, saves, returns state), preload
  `setTrayLeftClick`, `render()` reflects `state.trayLeftClick` into
  the control. No explanatory prose (standing UI rule).

## Tests

**141/141 passing** (125 through 0.5.2 + 11 `screen.list` + 5
rename/tray), run against the final signed artifacts — the
real-fixture updater tests ran with **zero skips** (the fixture is
now `dist/Muse-Portable.exe`).

- screen.list: normalized shape (primary non-first, scaleFactor
  passthrough), provider throw/empty → `tool_failed`/`no_screens`,
  index alignment with capture from ONE shared fake enumeration,
  shared-capability mapping + no new permission key, stored-allow
  honored with no prompt, ask → prompt payload `List displays`,
  deny path, `storage_moving` refusal, metadata-only audit
  (`{count: 3}`), no-provider → `tool_failed`, Activity describe.
- Rename: `EXE_ASSET_NAME` constant + no interpolation; a release
  whose exe asset carries a *versioned* name parses to **no offer**
  (`missing-exe-asset`); all release-parsing / checksum / flow
  fixtures moved to the constant name.
- Tray: dispatch for both values + fallbacks; `'window'` default for
  a fresh settings object AND a pre-0.5.3 file lacking the key (and
  the merged default is persisted); settings.json round-trip
  (`'settings'` survives; a bogus value normalizes to `'window'`);
  settings-window wiring contract (handler channel, state field,
  preload exposure, page control + both option labels, renderer
  save + reflect).
- Updated: `SIGNED_EXE_FIXTURE` → `dist/Muse-Portable.exe`.

## Build & verification (same fail-safe pipeline)

- `npm run release` (pack → stamp → sign:inner → portable →
  verify:portable → sign:outer), EXIT 0. Note: the first release run
  was **killed mid-portable-stage** when the rename directive landed
  (it was building the old name); the partial `.nsis.7z` was deleted
  and the pipeline re-run clean after all three changes landed.
- verify:portable **PASS** (quoted from the run):
  `[verify-portable] ✓ FileVersion [1033/1200] = "0.5.3"` ·
  `[verify-portable] ✓ icon group frames = build/icon.ico (16x16, 24x24, 32x32, 48x48, 64x64, 128x128, 256x256)` ·
  `[verify-portable] PASS: the portable artifact carries the Muse stamp (name, version 0.5.3, icon)`
- `osslsigncode verify` (anchored to the signing cert):
  **Succeeded** for both `dist/win-unpacked/Muse.exe` (signing time
  Oct 27 05:45:00 2026 GMT, RFC 3161 timestamp Oct 27 05:45:01 2026
  GMT) and `dist/Muse-Portable.exe` (signing time Oct 27 05:49:25
  2026 GMT, timestamp Oct 27 05:49:27 2026 GMT), CN "Muse Desktop".
  Signer fingerprint extracted from the final portable with the
  shipped `src/updater.js` equals the pinned constant
  `0E:C7:DE:56:5D:F4:D6:70:32:07:47:5F:84:09:26:12:3D:03:BE:1B:8F:3D:38:C5:88:5F:22:D6:22:14:3B:DF`
  (asserted in the report; `match: true`).
- Final artifacts in `dist/` (loose artifacts replaced; staging in
  `dist/release-0.5.3/`):
  - `Muse-Portable.exe` — 109,459,160 bytes — SHA-256
    `776ae4269bca2de557e214b81a601ec2c7fad3ecd1bcdc107f14661cf2564209`
  - `Muse-win-unpacked-0.5.3.zip` — 158,543,758 bytes — SHA-256
    `25309d1ed529999a8af5550676d3af0f00e2deb2d763226525032ece058e89a8`
  - `dist/release-0.5.3/` = signed portable + `SHA256SUMS.txt` (both
    lines) + `release-notes.md`; `sha256sum -c` passes from `dist/`.
- Release notes cover: the rename + why + the filename/Settings
  note for existing installs, `screen.list`, the tray setting, and
  the WMI first-test purpose of the release.

## Public tree

- `public-tree/` refreshed to 0.5.3 (48 files): `src/`, `tests/`,
  `scripts/` byte-identical to the working tree; staged
  package.json at 0.5.3 with author "Muse Desktop", MIT, no
  `private`, and the same version-free portable artifactName; public
  README updated (screen.list in the tool list, `Muse-Portable.exe`
  install step, Tray bullet).
- Scrub battery (patterns: `Kristopher|Nguyen|Yeti|tail509910`, the
  relay email prefix, standalone `\bKris\b`, and a general email
  regex): **0 hits across all three batteries.** New code, comments
  and fixtures were written name-free (generic fixture paths only),
  so the staged `src/` stays byte-identical to the working tree.

## Publish steps for the parent (nothing uploaded from here)

1. Push `public-tree/` to `mobiusbagel/muse-desktop` (public) via
   the stored-PAT helper (`create_repo_with_files.py` route) as the
   v0.5.3 tree commit.
2. Create release **v0.5.3** via the GitHub API with the body from
   `dist/release-0.5.3/release-notes.md`.
3. Attach assets **via the browser** (uploads.github.com is outside
   the PAT route): `Muse-Portable.exe` **and the same bytes again
   as `Muse-Portable-0.5.3.exe`** (the transition asset the running
   0.5.2 updater looks for), `SHA256SUMS.txt` **amended to three
   lines** (the portable line, the transition-name line with the
   SAME hash, the zip line), and `muse-signing-cert.cer`. The
   ~151 MB win-unpacked zip stays OFF the release (hosting limit);
   its sums line remains informational, as in 0.5.1/0.5.2.
4. Verify via the unauthenticated public `releases/latest` endpoint
   (what the app queries): tag `v0.5.3`, both exe assets present,
   sizes/hashes match this record.
5. Then the live-fire: on the PC, the running 0.5.2 finds v0.5.3,
   downloads/verifies the transition asset, prompts **Restart to
   update** — the WMI swap should replace the file in place (it
   keeps its current filename) and relaunch into 0.5.3. Confirm via
   the Settings Updates row (**Updated to 0.5.3**) and/or
   `%APPDATA%\Muse\updates\apply-update.log`. Once on 0.5.3, its
   updater looks for `Muse-Portable.exe` only.

## Unverified (needs a real Windows run / the live hop)

- **The WMI apply hop itself (0.5.2 → 0.5.3 in-app)** — the entire
  point of this release; unit-tested here, proven only when Kris's
  installed 0.5.2 restarts into 0.5.3.
- **screen.list ↔ screen.capture index alignment on real
  multi-monitor Windows** — the `display_id` ↔ `Display.id` matching
  is an explicit assumption (documented above); this machine is
  single-display. Also unverified on Windows: the `screen.list` RPC
  end to end (prompt rendering "List displays", Activity line) and
  the tray left-click setting in the real settings window (dispatch
  logic and wiring are unit-tested; the rendered select is not
  exercised here).
- Carried open items: **SmartScreen silence for app-written files**
  (rides on the same hop), and the **0.4.0 cert-trust question** on
  Kris's PC.

# BUILD_NOTES — Muse Desktop 0.5.4 (tray menu v2 + Jump List tasks — the zero-overlap split)

## What this build is

**The tray menu and the Windows Jump List, redesigned as one system
under Kris's strict zero-overlap ruling** (a mid-build spec change
that replaced the original brief's Parts A/B — the first draft put
destinations in BOTH surfaces; Kris reviewed them as a pair and
split them):

> **STANDING DESIGN PRINCIPLE (Kris, 0.5.4): the tray menu is the
> cockpit of the RUNNING app — state + lifecycle only. The Jump List
> is a LAUNCHER — destinations only, and it must work cold. No item
> lives on both surfaces.**

Two changes, no new bridge surface:

1. **Tray menu v2** — rebuilt from a pure template function driven
   by live app state; destinations REMOVED from the tray entirely.
2. **Jump List tasks** — exactly three destinations on the taskbar
   icon's right-click menu, working cold and warm.

The updater, bridge, permissions, and settings storage are
**UNTOUCHED**, except one extraction each in `src/updater.js` and
`src/settingsHandlers.js` (below). The `trayLeftClick` setting and
its dispatch are untouched — its `'settings'` option still opens
the settings window (a click behavior, not a menu item).

## Tray menu v2 (src/tray.js, src/main.js, src/settingsHandlers.js)

- **Pure template:** `buildTrayMenuTemplate(state, actions)` in
  `src/tray.js` returns the whole menu as data. Final contents, in
  order: disabled `Muse <version>`; disabled bridge status line;
  separator; **Hide Muse** / **Show Muse** (label = the action
  the click will take, from `state.windowVisible`); **Remote
  Access** checkbox; separator; the updates item; **Restart Muse**;
  **Quit**. No icons, no prose, no destination items.
- **The bridge line is not forked:** main's `trayMenuState()` passes
  `currentBridgeStatus().label` — the same `getBridgeStatus()`
  logic the settings window renders (`Bridge: Tailscale — <ip>:47631`
  / `Bridge: this PC only` / the not-connected family) — through
  verbatim.
- **Rebuild triggers:** `createTray` now returns
  `{ tray, refreshMenu }`; main rebuilds on window show/hide
  (`wireWindow`), on updater check start/settle and on ready (just
  before the prompt), after the launch check settles, and at the end
  of the shared remote-access path (`context.refreshTrayMenu`).
- **Updates item (state-driven):** `checking` → disabled
  `Checking…`; `ready` → `Restart to Update to <version>…`, whose
  click invokes the EXISTING `showUpdatePrompt` flow with the
  pending version (same confirm semantics — the menu never applies
  directly); idle / up-to-date / error → `Check for Updates…`.
- **Remote Access checkbox:** checked mirrors
  `settings.bridgeRemoteAccess`; the click forwards Electron's
  flipped `menuItem.checked` into `setRemoteAccess(context, enabled)`
  — extracted in `src/settingsHandlers.js` from the
  `settings:set-remote-access` IPC handler, which now delegates to
  it. One implementation for both surfaces: flip → save → live
  bridge rebind (`applyBridgeAccess`) → tray-menu refresh.
- **Restart Muse (`src/restartApp.js`, new):** portable runs
  launch `PORTABLE_EXECUTABLE_FILE` via WMI, then quit; a WMI throw
  falls back to `app.relaunch()` before quitting (never a dead app
  with no path back); non-portable runs use `app.relaunch()` +
  quit. To support this, `src/updater.js` gained a generic
  `buildWmiCreateCommand(commandLine)` + `defaultLaunchViaWmi`,
  with the swap-script launcher refactored on top — its produced
  command is byte-identical to 0.5.3's (pinned by the existing
  updater tests).

## Jump List tasks (src/jumpList.js, new; src/main.js)

- **Exactly three tasks** via `app.setUserTasks` at startup (win32
  only, failure logged not fatal): **Open Assistant Folder**
  (`--task=open-folder`), **Assistant Folder & Storage…**
  (`--task=settings`), **Bridge Activity…** (`--task=activity`).
  Each task's `program`/`iconPath` = `PORTABLE_EXECUTABLE_FILE`
  when present, else `process.execPath`; `iconIndex` 0.
- **No Check for Updates task** (Kris's ruling): launching the app
  already auto-checks within ~15 s; update-checking belongs to the
  running app/tray. `--task=check-updates` is unknown to the router
  and degrades to a normal launch.
- **Routing:** the dependency-free `parseTaskArg` / `routeTaskArg`
  (accepts `--task=<name>` and the split `--task <name>` form;
  unknown/empty → null) runs in BOTH places: cold start parses
  `process.argv` — a task launch creates the main window hidden
  (`createMainWindow(..., { show: !startupTask })`, new option in
  `src/mainWindow.js`) and performs the task after startup
  (settings/activity open their windows; open-folder opens Explorer
  via `shell.openPath` and shows nothing); the `second-instance`
  handler routes its argv through the same router and falls back to
  `showWindow()` when no task is present.

## Tests

**153/153 passing** against the final signed artifacts (141
pre-existing + 12 new 0.5.4 tests; the five real-fixture tests were
re-run after the release build and exercise the shipped signed
0.5.4 exe). New coverage: template order + both disabled status
lines + the bridge line passed through verbatim; the three
destination items asserted ABSENT from the tray template;
Show/Hide flip; Remote Access mirror + flipped-state pass-through;
updates item in idle/up-to-date/error/checking/ready (ready routes
to the prompt flow — the action set contains no direct apply);
rebuild-trigger + shared-path wiring contracts; exactly three
Jump List definitions (check-updates asserted absent) with
titles/args/exe icon; the argv router (each task, split form,
unknown/absent/`check-updates` → null); cold-start +
second-instance wiring contracts; restart via WMI / WMI-failure
fallback / non-portable relaunch; the exe-path WMI command quoting.

## Build & verification

- Full pipeline `npm run release` (pack → stamp → sign:inner →
  dist:portable → verify:portable → sign:outer), exit 0. (The
  first 0.5.4 pipeline run was killed mid-flight when the spec
  change arrived; the shipped artifacts come from a clean full
  re-run afterward.)
- `verify:portable` on the final artifact:
  `PASS: the portable artifact carries the Muse stamp (name, version 0.5.4, icon)`
  — FileDescription "Muse", FileVersion "0.5.4", every icon frame
  byte-identical to `build/icon.ico`.
- Anchored `osslsigncode verify -CAfile signing/muse-signing-cert.pem`:
  **inner `dist/win-unpacked/Muse.exe`: Succeeded**;
  **outer `dist/Muse-Portable.exe`: Succeeded** (signer CN
  "Muse Desktop", fingerprint unchanged:
  `0E:C7:DE:56:5D:F4:D6:70:32:07:47:5F:84:09:26:12:3D:03:BE:1B:8F:3D:38:C5:88:5F:22:D6:22:14:3B:DF`).
- Final artifacts in `dist/` (loose artifacts replaced; staging in
  `dist/release-0.5.4/`):
  - `Muse-Portable.exe` — 109,465,840 bytes — SHA-256
    `520f285d7a4fecc34ac264da977c0a407c2a5f23926d6a33d8bad0430ec89f3d`
  - `Muse-win-unpacked-0.5.4.zip` — 158,549,279 bytes — SHA-256
    `6f04a58b114da85064e2f699a3c0014da482b849f7eee35bc7a673a1f026c1d6`
  - `dist/release-0.5.4/` = signed portable + `SHA256SUMS.txt`
    (exe + zip lines) + `release-notes.md`.
- Release notes describe the tandem design in user terms: tray =
  live status and app controls; Jump List = jump straight to the
  folder, settings, or activity, even before the app is open;
  nothing duplicated; applies in-app like 0.5.3 did.

## Public tree

- `public-tree/` refreshed to 0.5.4: `src/` (incl. new
  `jumpList.js` + `restartApp.js`), `tests/`, `scripts/`, `assets/`,
  `build/` byte-identical to the working tree; staged package.json
  at 0.5.4 with author "Muse Desktop", MIT, no `private`; public
  README updated (cockpit tray bullet, new Jump List bullet,
  Bridge Activity provenance).
- Scrub battery (patterns: `Kristopher|Nguyen|Yeti|tail509910`,
  the relay email prefix, standalone `\bKris\b`, a general email
  regex, home-path patterns): **0 hits across all five checks.**
  New code, comments and fixtures were written name-free (generic
  fixture paths only), so the staged `src/` stays byte-identical
  to the working tree.

## Publish steps for the parent (nothing uploaded from here)

1. Push `public-tree/` to `mobiusbagel/muse-desktop` (public) via
   the stored-PAT helper (`create_repo_with_files.py` route) as the
   v0.5.4 tree commit.
2. Create release **v0.5.4** via the GitHub API with the body from
   `dist/release-0.5.4/release-notes.md`.
3. Attach assets **via the browser** (uploads.github.com is outside
   the PAT route): `Muse-Portable.exe`, `SHA256SUMS.txt` (as
   staged — two lines), and `muse-signing-cert.cer`. **NO
   transition asset this time** — the installed 0.5.3 updater
   already expects the plain `Muse-Portable.exe` name. The
   ~151 MB win-unpacked zip stays OFF the release (hosting limit);
   its sums line remains informational, as before.
4. Verify via the unauthenticated public `releases/latest`
   endpoint: tag `v0.5.4`, `Muse-Portable.exe` present, size/hash
   match this record.
5. Then the live hop: the running 0.5.3 finds v0.5.4,
   downloads/verifies, prompts **Restart to update**, and the WMI
   swap relaunches into 0.5.4 (proven mechanism since 0.5.3).

## Unverified (needs a real Windows run)

- **Tray menu rendering on real Windows** — item order, the
  Remote Access checkbox's rendered state, status-line wording in
  situ, and the rebuilds landing live (window show/hide, rebind,
  updater transitions). Template and wiring are unit-tested; the
  rendered menu is not exercised here.
- **Jump List appearance + behavior on real Windows** — the Tasks
  section rendering with the three destinations and the exe icon;
  cold-start task launches (window stays hidden; settings/activity
  windows appear; Explorer opens at the folder); second-instance
  routing from a task click while the app runs.
- **Restart Muse via WMI on a real portable run** — the launcher
  is the updater's proven mechanism aimed at the exe itself, but
  the restart path itself has not run on Windows yet; the
  relaunch fallback likewise.
- **Remote Access toggled from the tray checkbox end to end** —
  rebind + persistence are the settings window's shared code path,
  proven there; the tray surface driving it is new.
- **The 0.5.3 → 0.5.4 in-app hop** — same proven mechanism as
  0.5.2 → 0.5.3; confirmed only when the installed 0.5.3 restarts
  into 0.5.4.
- Carried open items: **SmartScreen / cert-trust chain** on Kris's
  PC (signature Details-dialog check still not done), and
  **Setup.exe** (needs Windows/Wine on the build machine).

# BUILD_NOTES — Muse Desktop 0.5.5 (tray left-click setting removed)

## What this build is

**A removal release.** The **Tray left-click** setting — added in
0.5.3 at Kris's request, removed in 0.5.5 at his ruling — is gone
end to end. The tray icon's left-click once again binds the window
toggle directly and unconditionally, exactly the pre-0.5.3
behavior. Nothing else user-visible changes: the 0.5.4 tray menu
v2, the Jump List, the updater, and the bridge are **UNTOUCHED**.

## Removed (`src/tray.js`, `src/settings.js`, `src/main.js`, `src/settingsHandlers.js`, `src/settings/*`)

- **Setting:** `trayLeftClick` out of `DEFAULT_SETTINGS`;
  `normalizeTrayLeftClick` deleted (function + export).
- **Dispatch:** `trayLeftClickTarget` deleted; `createTray` no
  longer takes `getTrayLeftClick` (or `onOpenSettings`, which only
  the dispatch consumed — the Jump List router keeps its own
  `onOpenSettings` action). The handler is once again simply
  `tray.on('click', onToggle)`. `main.js` passes neither dep.
- **IPC/UI:** the `settings:set-tray-left-click` handler and the
  `trayLeftClick` field in the settings state payload are gone;
  the preload's `setTrayLeftClick` bridge is gone; the settings
  window's **Tray** section (label, select, and the now-unused
  `select` CSS rule) is gone; the renderer's render-reflect line
  and `change` listener are gone.

## Stale-key handling (the one mechanism choice)

Settings files written by 0.5.3/0.5.4 installs can still contain
`trayLeftClick`. The cleanest mechanism the existing merge/save
flow supports: `ensureSettings` holds a `REMOVED_SETTINGS_KEYS`
list (`['trayLeftClick']`); after the defaults-merge it deletes
any listed key present in the loaded values and sets the existing
`dirty` flag, so the flow's own save rewrites settings.json
without the key at load. The key never rides along in the live
settings object, so no later save can re-persist it. No migration
code beyond that list-and-delete; a future removed setting is one
line in the list.

## Tests

**152/152 passing** against the final signed artifacts (153
through 0.5.4 − 4 removed 0.5.3 tray tests + 3 new 0.5.5 tests;
the real-fixture tests re-run post-build exercise the shipped
signed 0.5.5 exe). Removed: the dispatch-value test, the
defaults/merge test, the round-trip/normalize test, and the
wiring-presence test. New coverage: fresh settings carry no
`trayLeftClick` in defaults, values, or the written file; a legacy
settings.json with `trayLeftClick: 'settings'` loads without
error, the key is absent from the live values and from disk after
load, and stays absent through a save round-trip; a wiring
*absence* contract — no handler/preload/page/renderer surface for
the setting, no `trayLeftClickTarget`/`getTrayLeftClick` anywhere,
and `tray.on('click', onToggle)` binds the toggle directly.

## Build & verification

- Full pipeline `npm run release` (pack → stamp → sign:inner →
  dist:portable → verify:portable → sign:outer), exit 0.
- `verify:portable` on the final artifact:
  `PASS: the portable artifact carries the Muse stamp (name, version 0.5.5, icon)`
  — FileDescription "Muse", FileVersion "0.5.5", every icon frame
  byte-identical to `build/icon.ico`.
- Signing: `scripts/sign-exe.js` verifies each file with the
  anchored `osslsigncode verify -CAfile signing/muse-signing-cert.pem`
  immediately after signing and fails the build on any other
  verdict; the pipeline's sign:outer output ends in `Succeeded`
  (signer CN "Muse Desktop", fingerprint unchanged:
  `0E:C7:DE:56:5D:F4:D6:70:32:07:47:5F:84:09:26:12:3D:03:BE:1B:8F:3D:38:C5:88:5F:22:D6:22:14:3B:DF`).
  A standalone re-run of the anchored verify from this session's
  shell could not resolve the `osslsigncode` binary (ENOENT — the
  apt-installed signer resolves in the pipeline's process context,
  not in every exec context on this VM), so the shipped signature
  was additionally confirmed in-band: both exes carry PE
  certificate tables, and the suite's real-fixture tests extract
  the portable's signer fingerprint with the shipped
  `src/updater.js` and match it against the pinned constant.
- Final artifacts in `dist/` (loose artifacts replaced; staging in
  `dist/release-0.5.5/`):
  - `Muse-Portable.exe` — 109,496,408 bytes — SHA-256
    `596183c991928b34976c41689492382b0133ec7516dfddbca3baebcbaf9fdd2a`
  - `Muse-win-unpacked-0.5.5.zip` — 158,548,810 bytes — SHA-256
    `0dd33830912ef7eb72035c8e99a16f945084b52952d8b1cb9a5088e3db854010`
  - `dist/release-0.5.5/` = signed portable + `SHA256SUMS.txt`
    (exe + zip lines; `sha256sum -c` passes from `dist/`) +
    `release-notes.md`.
- Release notes are one short user-facing note: the Tray
  left-click setting is removed, left-click shows/hides the window
  again, and the release applies in-app.

## Public tree

- `public-tree/` refreshed to 0.5.5: `src/`, `tests/`,
  `scripts/`, `assets/`, `build/` byte-identical to the working
  tree; staged package.json at 0.5.5 with author "Muse Desktop",
  MIT, no `private`; public README updated (Tray bullet now states
  the unconditional toggle and notes the setting's 0.5.3–0.5.4
  lifespan).
- Scrub battery (patterns: `Kristopher|Nguyen|Yeti|tail509910`,
  the relay email prefix, standalone `\bKris\b`, a general email
  regex, home-path patterns): **0 hits across all five checks**
  (50 files).

## Publish steps for the parent (nothing uploaded from here)

1. Push `public-tree/` to `mobiusbagel/muse-desktop` (public) via
   the stored-PAT helper (`create_repo_with_files.py` route) as
   the v0.5.5 tree commit.
2. Create release **v0.5.5** via the GitHub API with the body from
   `dist/release-0.5.5/release-notes.md`.
3. Attach assets **via the browser** (uploads.github.com is
   outside the PAT route): `Muse-Portable.exe`, `SHA256SUMS.txt`
   (as staged — two lines), and `muse-signing-cert.cer`. **No
   transition asset** — installed updaters already expect the
   plain `Muse-Portable.exe` name. The ~151 MB win-unpacked zip
   stays OFF the release (hosting limit); its sums line remains
   informational, as before.
4. Verify via the unauthenticated public `releases/latest`
   endpoint: tag `v0.5.5`, `Muse-Portable.exe` present, size/hash
   match this record.
5. Then the live hop: the running 0.5.4 finds v0.5.5,
   downloads/verifies, prompts **Restart to update**, and the WMI
   swap relaunches into 0.5.5 (proven mechanism since 0.5.3).

## Unverified (needs a real Windows run)

- **The removal on a real 0.5.3/0.5.4 settings file** — a Yeti
  settings.json carrying `trayLeftClick` upgrading in place and
  the key being dropped on first 0.5.5 launch (the load/delete/
  save path is unit-tested against fixture files; not yet run
  against his live file).
- **Tray left-click toggling on real Windows** — the restored
  binding is the pre-0.5.3 code path verbatim and unit-covered by
  the wiring contract, but the click itself is not exercised here.
- **The Settings window rendering without the Tray section** —
  markup/renderer removal is test-asserted; the rendered window
  is not exercised here.
- **The 0.5.4 → 0.5.5 in-app hop** — same proven mechanism as
  0.5.3 → 0.5.4; confirmed only when the installed 0.5.4 restarts
  into 0.5.5.
- Carried open items: **SmartScreen / cert-trust chain** on
  Kris's PC (signature Details-dialog check still not done), and
  **Setup.exe** (needs Windows/Wine on the build machine).

# BUILD_NOTES — Muse Desktop 0.5.6 (Jump List learns the Muse sidebar)

## What this build is

The Jump List grows from three tasks to **nine**: six shortcuts
into Muse itself join the 0.5.4 destinations, appended after them
in this order — **Search**, **Ideas**, **Goals**, **Library**,
**Feed**, **Settings**. The 0.5.4 zero-overlap rule is untouched
(these are destinations — launcher territory; the tray menu does
not change at all), and there is still no Check for Updates task.

## The verified URL map (Kris, against the live product, 2026-10-27)

- Ideas → `https://muse.ai/ideas`
- Goals → `https://muse.ai/goals`
- Library → `https://muse.ai/library`
- Feed → `https://muse.ai/feed`
- Search → **no URL** — a Ctrl+K overlay, available anywhere in Muse.
- Settings (Muse's own) → **no URL** — a Ctrl+, overlay, likewise global.
- (Chats are addressable as `muse.ai/thread/<chat-id>` — noted
  for the future; not part of this build.)

These are product routes, not personal data, so they live in the
source (`SECTION_URLS` in `src/museNav.js`) and in the public tree.

## Route actions (`src/jumpList.js`, `src/museNav.js`, `src/mainWindow.js`, `src/main.js`)

- `TASK_DEFINITIONS` gains the six entries with args
  `--task=search|ideas|goals|library|feed|muse-settings`. **The
  Muse settings overlay is `--task=muse-settings`, NOT
  `settings`** — `--task=settings` still means the app's own
  Assistant Folder & Storage window and is undisturbed.
- `routeTaskArg` now passes the routed task name to the action
  (`fn(task)`), so the section tasks share one action
  (`onOpenMuseSection`) and the overlay tasks share one
  (`onMuseChord`); the original three actions ignore the argument.
- **Sections:** cold start creates the main window **directly at
  the section URL** — `createMainWindow` gained a minimal `url`
  option (default `MUSE_URL`, the muse.ai root, as before), and
  main records it in `coldStartSectionUrl` so the routed action
  does not restart the in-flight load. Already running (second
  instance, or the window hidden in the tray): `showWindow()` +
  `navigateWindowToSection` — show, focus, then `loadURL` the
  exact section URL, skipped when the window is already there or
  already loading it (pure decision logic in `src/museNav.js`).

## Chord actions (Search / Muse Settings)

- Search = **Ctrl+K**, Muse Settings = **Ctrl+,** — Muse's own
  global shortcuts, verified on the live product. The overlays
  have no URLs; the app does not navigate first (the chords land
  on whatever muse.ai page is showing).
- Mechanism: `webContents.sendInputEvent` — keyDown then keyUp,
  `keyCode` `'K'` / `','`, modifiers `['control']`. **Input
  events only: no page DOM access, no script injection** (a test
  asserts `executeJavaScript` appears nowhere in main.js).
- Load guard (`sendChordWhenReady` in `src/museNav.js`): if the
  page has finished loading, the chord fires immediately. If it is
  still loading, the sender waits **one-shot for
  `did-finish-load`** under a **15 s timeout**; on timeout it
  sends nothing, removes the listener, and writes a log line
  (`[muse-nav] page still loading after …ms — chord Ctrl+…
  skipped`) rather than firing blind into a half-loaded page.

## Tests

**163/163 passing** against the final signed artifacts (152
through 0.5.5 + 11 new 0.5.6 tests; the two 0.5.4 jump-list tests
were adjusted — the definitions test now scopes its exact-order
assertions to the original trio, and the wiring contract reads
the new cold-start show expression). New coverage: exactly nine
task definitions (exact titles/args/order, exe icon on all nine);
the router mapping all six new args — with `muse-settings`
asserted on the chord action and `settings` still on the
settings-window action; the exact `SECTION_URLS` map (null for
every non-section task); `navigateWindowToSection` navigating a
running window to the exact URLs and refusing when already there
or already loading (cold start); the mainWindow/main wiring
contracts (factory `url` option, cold-start creation at the URL,
`coldStartSectionUrl` hand-off); the exact chord definitions and
input-event sequences; and `sendChordWhenReady` in all three
states — loaded (immediate fire, no listener), loading (nothing
sent until `did-finish-load`, timeout cancelled), and timeout
(nothing sent, exactly one log line, listener removed).

## Build & verification

- Full pipeline `npm run release` (pack → stamp → sign:inner →
  dist:portable → verify:portable → sign:outer), exit 0. (Two
  process notes: the first run on this VM image found
  `osslsigncode` not installed — `apt-get install osslsigncode`
  2.8-2 fixed it; and the pipeline was re-run in full after a
  one-word, comment-only scrub fix in `src/museNav.js`, so the
  shipped artifact is built from the exact source the public tree
  carries. The artifacts below are the re-run's.)
- `verify:portable` on the final artifact:
  `PASS: the portable artifact carries the Muse stamp (name, version 0.5.6, icon)`
  — FileDescription "Muse", FileVersion "0.5.6", every icon frame
  byte-identical to `build/icon.ico`.
- Anchored `osslsigncode verify -CAfile signing/muse-signing-cert.pem`:
  **inner `dist/win-unpacked/Muse.exe`: Succeeded** (RFC 3161
  timestamp Oct 27 07:44:25 2026 GMT); **outer
  `dist/Muse-Portable.exe`: Succeeded** (timestamp Oct 27
  07:48:40 2026 GMT). Signer CN "Muse Desktop", fingerprint
  unchanged:
  `0E:C7:DE:56:5D:F4:D6:70:32:07:47:5F:84:09:26:12:3D:03:BE:1B:8F:3D:38:C5:88:5F:22:D6:22:14:3B:DF`.
  (The suite's real-fixture tests additionally extract the
  portable's signer fingerprint with the shipped `src/updater.js`
  and match it against the pinned constant.)
- Final artifacts in `dist/` (loose artifacts replaced; staging in
  `dist/release-0.5.6/`):
  - `Muse-Portable.exe` — 109,474,208 bytes — SHA-256
    `6941173edceaf133af0e44ace1004b1c088b44751b4f419bc3edd1ee994df484`
  - `Muse-win-unpacked-0.5.6.zip` — 158,551,649 bytes — SHA-256
    `e7f2ee4e36d19529f84e54129060db85be2992bb36a4e7861cab1d1434353a8e`
  - `dist/release-0.5.6/` = signed portable + `SHA256SUMS.txt`
    (exe + zip lines; `sha256sum -c` passes from `dist/`) +
    `release-notes.md`.
- Release notes are user-facing: the Jump List now also jumps to
  Search, Ideas, Goals, Library, Feed and Settings inside Muse;
  the chord-wait behavior is described in one plain sentence; the
  release applies in-app.

## Public tree

- `public-tree/` refreshed to 0.5.6: `src/` (incl. new
  `src/museNav.js`), `tests/`, `scripts/`, `assets/`, `build/`
  byte-identical to the working tree; staged package.json at
  0.5.6 with author "Muse Desktop", MIT, no `private`; public
  README's Jump List bullet now describes all nine tasks.
- Scrub battery (patterns: `Kristopher|Nguyen|Yeti|tail509910`,
  the relay email prefix, standalone `\bKris\b`, a general email
  regex, home-path patterns): **0 hits across all five checks**
  (51 files). One hit was caught and fixed during this build — a
  source comment naming the verifier of the URL map; the fix is
  the comment-only change the pipeline was re-run for (above).

## Publish steps for the parent (nothing uploaded from here)

1. Push `public-tree/` to `mobiusbagel/muse-desktop` (public) via
   the stored-PAT helper (`create_repo_with_files.py` route) as
   the v0.5.6 tree commit.
2. Create release **v0.5.6** via the GitHub API with the body from
   `dist/release-0.5.6/release-notes.md`.
3. Attach assets **via the browser** (uploads.github.com is
   outside the PAT route): `Muse-Portable.exe`, `SHA256SUMS.txt`
   (as staged — two lines), and `muse-signing-cert.cer`. **No
   transition asset** — installed updaters already expect the
   plain `Muse-Portable.exe` name. The ~151 MB win-unpacked zip
   stays OFF the release (hosting limit); its sums line remains
   informational, as before.
4. Verify via the unauthenticated public `releases/latest`
   endpoint: tag `v0.5.6`, `Muse-Portable.exe` present, size/hash
   match this record.
5. Then the live hop: the running 0.5.5 finds v0.5.6,
   downloads/verifies, prompts **Restart to update**, and the WMI
   swap relaunches into 0.5.6 (proven mechanism since 0.5.3).

## Unverified (needs a real Windows run)

- **Jump List rendering of nine tasks on real Windows** — the
  Tasks section showing all nine entries with the exe icon, in
  the briefed order (the three app destinations, then the six
  Muse sections). Task definitions are unit-tested; the rendered
  list is not exercised here.
- **The chord landing in the live web app** — Ctrl+K opening
  Search and Ctrl+, opening Settings inside the real muse.ai
  page (incl. the still-loading wait on a cold start). The event
  sequence, the load wait, and the timeout path are unit-tested
  against fakes; the live overlay opening is not proven here.
- **Section navigation on real Windows** — cold start created at
  a section URL, and a tray-hidden running window being shown and
  navigated by a task click. Logic + wiring unit-tested; the
  in-situ behavior awaits the live run.
- **The 0.5.5 → 0.5.6 in-app hop** — same proven mechanism as
  0.5.3 → 0.5.4 → 0.5.5; confirmed only when the installed 0.5.5
  restarts into 0.5.6.
- Carried open items: **SmartScreen / cert-trust chain** on
  Kris's PC (signature Details-dialog check still not done), and
  **Setup.exe** (needs Windows/Wine on the build machine).

# BUILD_NOTES — Muse Desktop 0.5.7 (permission prompt blank-window fix)

## What this build is

A single-fix patch release. The bridge permission prompt could
open as a **blank white window** (seen live twice on 2026-10-27):
`src/promptService.js` called `win.show()` immediately after
`win.loadFile(...)`, so on a busy machine the window displayed
before its page had painted — and with no load-failure handling,
a page that never painted left the blank window sitting until
the 60 s answer clock denied the ask. The 60 s clock also started
at window creation, so load time burned answer time.

The fix (all in `src/promptService.js`): the window is created
with `show: false` and shown only on `ready-to-show`; the answer
timer starts at visibility; a `did-fail-load` handler and a 15 s
load watchdog both fail the ask closed (denied) instead of
stranding a blank window. No other behavior changes.

## Tests

**163/163 passing** (`npm test`, re-run against the final source
before the release pipeline; promptService has no dedicated unit
coverage — it is Electron-main UI code — but the permissions
sanitize path it depends on is covered, and nothing regressed).

## Build & verification

- Full pipeline `npm run release` (pack → stamp → sign:inner →
  dist:portable → verify:portable → sign:outer), exit 0.
  (Process note: `osslsigncode` was again missing from this VM
  image — the first `apt-get install` could not locate the
  package until `apt-get update` completed; installed
  osslsigncode 2.8-2, same as the 0.5.6 build.)
- `verify:portable` on the final artifact:
  `PASS: the portable artifact carries the Muse stamp (name, version 0.5.7, icon)`
  — FileDescription "Muse", FileVersion "0.5.7", icon frames
  byte-identical to `build/icon.ico`.
- Anchored `osslsigncode verify -CAfile signing/muse-signing-cert.pem`:
  **inner `dist/win-unpacked/Muse.exe`: Succeeded**;
  **outer `dist/Muse-Portable.exe`: Succeeded** — both with real
  DigiCert RFC 3161 timestamps. Signer CN "Muse Desktop",
  fingerprint unchanged:
  `0E:C7:DE:56:5D:F4:D6:70:32:07:47:5F:84:09:26:12:3D:03:BE:1B:8F:3D:38:C5:88:5F:22:D6:22:14:3B:DF`.
- Final artifacts in `dist/` (loose artifacts replaced; staging in
  `dist/release-0.5.7/`):
  - `Muse-Portable.exe` — 109,465,496 bytes — SHA-256
    `ba6f4cd1fe595ee12931a03cf2b31bddcd7c4a2989eb4bb889ab8d866569cd88`
  - `Muse-win-unpacked-0.5.7.zip` — 158,552,013 bytes — SHA-256
    `ff4fb027e7c8c315a11c4d037215fe9da8e9f19fcdc85bbd5854f8047d17df85`
  - `dist/release-0.5.7/` = signed portable + `SHA256SUMS.txt`
    (exe + zip lines; `sha256sum -c` passes from `dist/`) +
    `release-notes.md`.
- Release notes are user-facing: the prompt now appears only
  once its content has loaded, the answer clock starts when it
  becomes visible, and a prompt that cannot load closes safely
  and denies; no other changes; the release applies in-app.

## Public tree

- `public-tree/` refreshed to 0.5.7: `src/`, `tests/`,
  `scripts/`, `assets/`, `build/` byte-identical to the working
  tree (verified with `diff -r` per directory); staged
  package.json at 0.5.7 with author "Muse Desktop", MIT, no
  `private`. Public README unchanged (its prompt description —
  prompts appear on the PC and time out to "deny" after 60
  seconds — is still accurate, and now matches the behavior
  more exactly).
- Scrub battery (patterns: `Kristopher|Nguyen|Yeti|tail509910`,
  the relay email prefix, standalone `\bKris\b`, a general email
  regex, home-path patterns): **0 hits across all five checks**
  (51 files). The only `Users\` strings in the tree are the
  fictional test fixtures (`you`, `Some One`, `It's Me`) that
  have shipped in the public tests since before 0.5.6.

## Publish steps for the parent

1. **DONE (API route):** `public-tree/` pushed to
   `mobiusbagel/muse-desktop` (public) via the stored-PAT helper
   (`create_repo_with_files.py`) as tree commit
   `656f80364a0b51e2404dc66d7fb00bf7457f8ca5` (message "Initial
   commit", the established style of every prior tree commit).
2. **DONE (API route):** release **v0.5.7** created — id
   `425917619`,
   https://github.com/mobiusbagel/muse-desktop/releases/tag/v0.5.7
   — with the body from `dist/release-0.5.7/release-notes.md`.
   **No assets attached yet.**
3. **REMAINING — attach assets via the browser** (uploads.github.com
   is outside the PAT route): `Muse-Portable.exe` (from
   `dist/release-0.5.7/`), `SHA256SUMS.txt` (as staged — two
   lines), and `muse-signing-cert.cer` (from `signing/`). **No
   transition asset** — installed updaters already expect the
   plain `Muse-Portable.exe` name. The ~151 MB win-unpacked zip
   stays OFF the release (hosting limit); its sums line remains
   informational, as before.
4. Verify via the unauthenticated public `releases/latest`
   endpoint: tag `v0.5.7`, `Muse-Portable.exe` present, size/hash
   match this record.
5. Then the live hop: the running 0.5.6 finds v0.5.7,
   downloads/verifies, prompts **Restart to update**, and the WMI
   swap relaunches into 0.5.7 (proven mechanism since 0.5.3).

## Unverified (needs a real Windows run)

- **The 0.5.6 → 0.5.7 in-app hop** — same proven mechanism as
  the four hops before it; confirmed only when the installed
  0.5.6 restarts into 0.5.7.
- **Prompt rendering on real Windows under load** — the fix
  targets the exact failure seen live (blank prompt under boot
  churn / memory pressure), but the loaded-machine prompt has
  not been exercised here; the first post-update `shell.run`
  ask on the PC is the real test. The fail-closed paths
  (did-fail-load, 15 s watchdog) likewise await a live fault.
- Carried open items: **SmartScreen / cert-trust chain** on
  Kris's PC (signature Details-dialog check still not done), and
  **Setup.exe** (needs Windows/Wine on the build machine).

---

# BUILD_NOTES — Muse Desktop 0.5.8 (update safety net) — PUBLISHED (API route)

## Status

**Published via the API route 2026-10-27.** `public-tree/`
refreshed to 0.5.8 and pushed, release v0.5.8 created. The
browser asset attach and the `releases/latest` verification
remain for the parent (see steps 4–5 below).

## What this build is

The update safety net (roadmap ruled 2026-10-27): an in-app update
no longer destroys the version it replaces. The swap preserves the
outgoing exe as **`Muse-Portable.previous.exe`** beside the portable
(exactly one generation — each apply overwrites the older backup),
and the settings window gains a **Restore previous version**
control, shown only while a confirmed backup exists, which runs the
same WMI swap in reverse and relaunches into the preserved version.

## Design decisions

- **Bookkeeping = two markers under `userData/updates/`.**
  `last-update-pending.json` ({ from, to, restore }) is written by
  apply()/restorePrevious() *before* the swap launches — a claim,
  not a fact. `last-update.json` ({ from, to, backup, restore, at })
  is written by the *next boot* (`updater.reconcileUpdateMarker()`,
  called from main at updater setup): only when the apply log proves
  the swap into the pending `to` succeeded AND that version is the
  one now running. Failed/stale claims are consumed silently; an
  `unknown` verdict (a started run with no outcome lines — possibly
  still in flight, e.g. a boot raced ahead of the swap script)
  leaves the pending record for the next boot to judge.
- **Restore availability is proven, not assumed.** Offered only
  when the confirmed marker describes the running build
  (marker.to === currentVersion), names a backup version strictly
  older than the running one, AND the backup file is on disk at
  `backupPathFor(PORTABLE_EXECUTABLE_FILE)`. `getState()` carries
  it as `backup`; settings state exposes `backupVersion`; the
  settings row (`#restoreRow` / `settings:restore-previous`) renders
  only from that. No explanatory prose — the control and the
  existing one-line update-status text only; refusals are one-line
  errors ('No previous version to restore.' / portable-only line).
- **Restore keeps one generation, symmetrically.** The restore swap
  runs with NO backup path: the backup file is the swap *source*
  and is consumed by the script's existing success-branch removal,
  and the version being left is discarded (not preserved). After a
  restore, the confirmed marker records `backup: null` — no second
  restore is offered. (Chosen over keeping the left-behind version:
  simpler, one rule both directions, and the forward update path
  remains the way back.)
- **Failure discipline — spec point 4 resolved as ABORT, twice.**
  (a) In the swap script: the backup copy runs FIRST with the same
  ~60 s retry budget as the live copy (`backup-ok` /
  `backup-attempt-failed` / `backup-failed` log lines). If it
  cannot be made, the script logs
  `aborted reason=backup-failed` + `done result=aborted`,
  relaunches the untouched old exe, and never starts the live copy.
  `parseApplyLog` reads `result=aborted` (and a bare trailing
  `backup-failed`) as `failed` — settings reports 'Update failed',
  and the verified download stays in place for the next attempt.
  (b) In the app: if the pending-marker write itself fails, apply
  and restore both refuse with `marker-write-failed` before any
  script is written or launched — no unrecorded swaps. The
  pending-marker write, script write, and WMI/spawn-fallback
  launch are shared by apply and restore via one `launchSwap()`.
- **Audit:** restores log `update_restore_started`
  (decision `update-restore` → 'restoring'), rendered by Bridge
  Activity as 'Update restore started: <version>', mirroring the
  apply-start line.
- One pre-existing test was refined, not weakened: the 0.5.2
  'Start-Process sits after the copy loop' assertion now anchors
  its search past the copy-failed line, because the script
  legitimately contains an earlier Start-Process since 0.5.8 (the
  abort path's relaunch of the old exe).

## Tests

**178/178 passing** (`npm test`, run against the final source and
re-run after the pipeline against the new signed dist fixture).
15 new 0.5.8 tests: backup naming/path, marker build/parse
round-trips + garbage refusal, the restore-availability matrix,
swap-script backup ordering + abort placement + restore shape,
aborted-log parsing, the full apply → boot-confirm flow, the
marker-write-failure refusal, reconcile failed/unknown/one-
generation, the restore round-trip (backup consumed, no second
restore), restore refusals, the Activity line, and settings/main
wiring. Version bumped 0.5.7 → 0.5.8 in package.json.

## Build & verification

- Full pipeline `npm run release` (pack → stamp → sign:inner →
  dist:portable → verify:portable → sign:outer), exit 0.
- `verify:portable` on the final artifact:
  `PASS: the portable artifact carries the Muse stamp (name, version 0.5.8, icon)`
  — FileDescription "Muse", FileVersion "0.5.8", icon frames
  byte-identical to `build/icon.ico`.
- Anchored `osslsigncode verify -CAfile signing/muse-signing-cert.pem`:
  **inner `dist/win-unpacked/Muse.exe`: Succeeded**;
  **outer `dist/Muse-Portable.exe`: Succeeded**. The updater's own
  fingerprint extraction over the shipped portable returns the
  pinned fingerprint, unchanged:
  `0E:C7:DE:56:5D:F4:D6:70:32:07:47:5F:84:09:26:12:3D:03:BE:1B:8F:3D:38:C5:88:5F:22:D6:22:14:3B:DF`.
- Final artifacts in `dist/` (staging in `dist/release-0.5.8/`):
  - `Muse-Portable.exe` — 109,469,512 bytes — SHA-256
    `85ec1439d28206863c68be57b5324684800a1d0f6f53a3863f8100865831f44e`
  - `Muse-win-unpacked-0.5.8.zip` — 158,555,539 bytes — SHA-256
    `3f575d1e1688fe6c4f74a99ec469be806b983614d3c662b99c4178aba13f6667`
  - `dist/release-0.5.8/` = signed portable + `SHA256SUMS.txt`
    (exe + zip lines; `sha256sum -c` passes from `dist/`) +
    `release-notes.md` (plain language: the backup behavior, the
    Restore control, and 0.5.7's prompt fix called out for anyone
    upgrading from earlier).

## Publish steps

1. **DONE (API route):** `public-tree/` refreshed to 0.5.8
   (src/, tests/, scripts/, assets/, build/ byte-identical,
   verified with `diff -r` per directory; staged package.json
   at 0.5.8, author "Muse Desktop", MIT, no `private` — differs
   from the 0.5.7 staged package.json only in the version).
   Scrub battery: **0 hits** on `Kristopher|Nguyen|Yeti|tail509910`,
   the relay email prefix, standalone `\bKris\b`, and the general
   email regex (51 files); the home-path pattern's only hits are
   the pre-existing fictional test fixtures (`you`, `Some One`,
   `It's Me`), unchanged from 0.5.7.
2. **DONE (API route):** `public-tree/` pushed to
   `mobiusbagel/muse-desktop` (public) via the stored-PAT helper
   (`create_repo_with_files.py` route) as tree commit
   `efba0ed783b063c17b2aa4a0495a3726b54fc46c` (message "Initial
   commit", the established style of every prior tree commit;
   verified via the API: 51 blobs, package.json at 0.5.8).
3. **DONE (API route):** release **v0.5.8** created — id
   `425938523`,
   https://github.com/mobiusbagel/muse-desktop/releases/tag/v0.5.8
   — name "Muse Desktop 0.5.8", with the body from
   `dist/release-0.5.8/release-notes.md`. **No assets attached
   yet.**
4. **REMAINING — attach assets via the browser**: `Muse-Portable.exe`,
   `SHA256SUMS.txt` (two lines), and `muse-signing-cert.cer`.
   No transition asset. The win-unpacked zip stays OFF the release;
   its sums line remains informational.
5. **REMAINING — verify** via the unauthenticated public
   `releases/latest` endpoint: tag `v0.5.8`, exe present,
   size/hash match this record.
6. Then the live hop: the running 0.5.7 finds v0.5.8,
   downloads/verifies, prompts **Restart to update**, and the WMI
   swap relaunches into 0.5.8 — the first apply to exercise the
   new backup step in the field.

## Unverified (needs a real Windows run)

- **The 0.5.7 → 0.5.8 in-app hop** — mechanism proven since 0.5.3;
  confirmed only when the installed build restarts into 0.5.8.
- **The backup step in situ** — the swap script's backup copy,
  abort path, and the boot-time marker reconciliation are
  unit-tested at the logic/string level; their first live exercise
  is the 0.5.8 apply itself, and the first live Restore click
  after it (which should relaunch 0.5.7, consume the backup, and
  leave the settings row offering no restore).
- Carried open items: **SmartScreen / cert-trust chain** on
  Kris's PC (signature Details-dialog check still not done), and
  **Setup.exe** (needs Windows/Wine on the build machine; the
  0.6.0 GitHub Actions pipeline is the planned unlock).

## 2026-10-28 — Bridge listener outage on Yeti (0.5.8, observed live)

- ~14:47–16:06 CT the bridge was unreachable from the VM: every request
  (health included) hung ~16 s through the tailnet proxy, then the far
  end closed with an empty reply. Yeti itself was awake and reachable
  the whole time — Jellyfin (8096) answered through the same tunnel in
  0.19 s, so host and tunnel were healthy; only the bridge listener on
  47631 was silent.
- Sequence: app went down (cause unknown — possibly quit), Kris turned
  Remote Access back on in settings, but the listener still did not
  answer. A full Quit + relaunch restored it instantly (health: live,
  0.5.8, 333 ms).
- Candidate defect for the Phase 4 list: toggling Remote Access on does
  not reliably (re)bind the Tailscale listener after the app has been
  down; an app restart was required. Worth a repro pass: quit app,
  relaunch, toggle Remote Access off/on, probe /health each step.

---

# BUILD_NOTES — Muse Desktop 0.5.9 (Bridge fs features) — PUBLISHED (API route)

## Status

**Published via the API route 2026-10-28.** Code complete the
same day; full suite green (192/192). Signed build: portable
109,469,032 B, sha256
`54d2ccdae90f6a571cae20a8681bebb4c7eb7487ce11df104c6ac821fd3fdae0`;
win-unpacked zip sha256
`6e951f8d8748e6b4c6ea449c8a3a49e3bd582264f7c162fdfcf57ff446da677b`.
Public tree refreshed to 0.5.9 and pushed (tree `0db1c141`,
commit `b7c31436`); release v0.5.9 created (id 427285163);
assets attached via the browser (exe + SHA256SUMS.txt + cert);
`releases/latest` verified unauthenticated — tag, exe size, and
the API-reported asset digest all match the local build. Apply
on Yeti + the Bridge verification round-trip remain (parent,
Muse Desktop App room). One scrub catch during staging: a new
test comment named the PC — reworded in the working tree before
staging, suite re-run green.

## What this build is

Three Bridge fs features, all following the established gate
(scope → policy → prompt → execute → audit) with no new machinery:

- **fs.list timestamps.** Every entry is now stat'd (previously
  only files were). Entries gain `createdAt` (birthtime) and
  `modifiedAt` (mtime) as ISO 8601 strings, for directories as
  well as files. `size` semantics unchanged (files only, null
  otherwise); a stat failure leaves size and both timestamps null
  — the existing vanished-mid-listing tolerance, extended.
- **fs.delete** (`{path}`) — its own capability. Files are
  unlinked; directories are removed recursively and the result
  reports `{ path, kind, count }` with the recursive item count.
  A missing target is a clean `invalid_params`. The permission
  prompt names the blast radius BEFORE approval ("Delete folder:
  <path> (N items)"); the audit summary carries kind/count from
  the result (screen.capture pattern); Bridge Activity renders
  "Delete file: <path>" / "Delete folder: <path> (N items)".
- **fs.move** (`{path, newPath}`) — move + rename as one tool,
  its own capability. BOTH endpoints are jailed; an out-of-scope
  destination is `scope_refused` before any prompt, exactly like
  a bad source. Missing source, existing destination (no silent
  overwrite), and folder-into-own-subtree are refused with
  `invalid_params` before the gate as well — the user is never
  asked to approve a move that cannot run. Execution is a bare
  `fs.renameSync`: both endpoints live inside the same scoped
  roots, so a cross-device move is impossible by construction,
  and an EXDEV surprise would surface as an error rather than
  falling back to copy+delete. Prompt detail is "Move: <from> →
  <to>" (both canonical paths); the audit summary carries both
  raw paths; Activity renders "Move: <from> → <to>".

## Design decisions

- **Second-path canonicalization (fs.move):** the dispatcher's
  scope block gained a destination twin — `canonicalNewTarget`,
  produced by the same `resolveRequestedPath` (relative =
  assistant-folder-relative; symlinks resolved via the deepest
  existing ancestor) and checked with the same `assertInScope`.
  It is passed alongside `canonicalTarget` into `promptDetail`
  and `execute`. No other method's flow changed.
- **Blast radius computed twice, deliberately:** the prompt
  description (`describeDeleteTarget`, called from
  `promptDetail` at gate time) stats + counts so approval is
  informed; `execute` re-stats and re-counts so the result/audit
  figures describe what was actually deleted, even if the tree
  changed between prompt and execution. The counter
  (`countDirectoryItems`) skips unreadable subfolders instead of
  failing — fs.list's mid-flight tolerance.
- **Policy default for pre-0.5.9 permissions.json:** no loader
  change was needed. `loadPolicy` already merges
  `DEFAULT_POLICY.capabilities` UNDER the stored file, so the
  keys Yeti's file lacks (`fs.delete`, `fs.move`, added to
  `DEFAULT_POLICY` at `'ask'`) default to **ask** — never a
  crash, never a silent allow — and `setCapability` preserves the
  same merge when persisting an always-allow. Both new
  capabilities are standard-family (a stored "allow" is honored;
  NEVER_ALLOW remains shell.run only). Covered by a dedicated
  test that loads a makeEnv policy (which omits both keys by
  construction) and drives a prompted fs.delete.
- **Error code choice:** missing delete target / missing move
  source / existing destination / subtree move all use
  `invalid_params`, matching fs.read's "Not a file" precedent;
  scope failures keep `scope_refused`.
- **Prompt labels:** the prompt renderer's CAPABILITY_LABELS
  gained "Delete a file or folder" and "Move or rename a file or
  folder" — the prompt window never shows a raw capability id
  for the new methods.
- **Version:** bumped in package.json only (0.5.8 → 0.5.9).
  package-lock.json still carries a stale 0.2.2 in its version
  fields, as it has through every release since — the pipeline
  reads package.json; the lockfile's version fields were left
  untouched to match established practice.
- **One pre-existing test repaired, not weakened:** 'unknown
  method: clean error' used `fs.delete` as its example of a
  nonexistent method; it now calls `no.such.method`. (Noted
  because the old test's payload, had fs.delete existed, aimed
  the delete at the assistant folder itself.)

## Tests

**192/192 passing** (`npm test`). 14 new 0.5.9 tests: fs.list
timestamps on a file AND a directory (ISO strings, directory
size still null); fs.delete of a file (kind in result + audit),
of a non-empty folder (recursive count = 3 in result + audit),
of a missing path (clean error), and the prompt's pre-approval
blast radius ((2 items), decision ask-granted); the
stored-policy-defaults-to-ask test above; fs.move rename in
place, relocate into another in-scope folder (audit carries
both paths), out-of-scope source AND destination (both
scope_refused with the prompt provably never invoked),
existing-destination refusal with both files' contents intact
(also pre-prompt), folder-into-own-subtree refusal, and missing
source; plus the three Activity description lines.

## Unverified (needs the pipeline + a real Windows run)

- The signed build itself and the 0.5.8 → 0.5.9 in-app hop
  (parent's pipeline; the hop is also the 0.5.8 safety net's
  first live outing — `Muse-Portable.previous.exe` = 0.5.8
  should appear).
- The new prompts' rendering on the PC (labels + blast-radius
  detail) — first live fs.delete ask is the real check.
- Carried open items unchanged: SmartScreen / cert-trust chain,
  Setup.exe (0.6.0 pipeline), and the 2026-10-28 bridge-listener
  repro pass noted above.

# BUILD_NOTES — Muse Desktop 0.6.0 (GitHub Actions pipeline + Setup.exe) — PUBLISHED (Actions)

## Status

PUBLISHED 2026-10-30 ~21:35 CDT via the pipeline itself: tag
run 41160380501 all-green (guard + publish included), release
https://github.com/mobiusbagel/muse-desktop/releases/tag/v0.6.0
live, non-draft, non-prerelease. Assets: Muse-Portable.exe
110,527,840 B sha256 15de6ceb…; Muse-Setup-0.6.0.exe
121,522,336 B sha256 a454af55…; SHA256SUMS.txt (both exes);
muse-signing-cert.cer. Verified from OUTSIDE the pipeline:
unauthenticated /releases/latest matches; SHA256SUMS.txt lines
equal the API digests; the published .cer's SHA-256 fingerprint
equals the pinned constant; and the updater's own
signerFingerprint256FromExe run over the downloaded portable
returns exactly PINNED_SIGNER_FINGERPRINT256 — a running 0.5.9
will accept this download. Six rehearsal runs preceded the tag
(three environment/test defects, all fixed at the pipeline or
test level; 0.6.0 changes NO app code — src/ is byte-identical
to 0.5.9).

## What this build is

- .github/workflows/release.yml: on tag v* (or manual dispatch),
  windows-latest runner: npm ci → npm test → tag==version guard →
  materialize the signing cert from secrets → npm run release
  (the existing chain, signtool branch) → dist:setup → sign:setup
  → per-file fingerprint gate (scripts/verify-signature.ps1) →
  SHA256SUMS.txt → artifact upload (always) → publish the GitHub
  release (tags only, softprops/action-gh-release).
- Repo secrets MUSE_SIGN_PFX_BASE64 + MUSE_SIGN_PASSWORD set
  via the API (sealed-box). The pfx exists only in runner temp;
  the workflow exports it to the public cert asset.
- scripts/sign-exe.js is now cross-platform: MUSE_SIGN_PFX /
  MUSE_SIGN_PASSWORD / MUSE_SIGN_CERT_PEM env contract, local
  signing/ defaults unchanged; osslsigncode on Linux, signtool
  on Windows (setup mode added). Windows verification uses the
  updater's fingerprint test, NOT signtool verify.
- Setup.exe debut: electron-builder NSIS over the same signed
  win-unpacked; one signing ceremony afterwards covers the
  installer itself. SHA256SUMS.txt now lists portable + setup;
  the updater's sums parser takes the first matching line, so
  the portable line MUST stay first (the workflow writes it
  first). The win-unpacked zip asset is retired.
- package-lock.json is now in the public repo (setup-node's npm
  cache hard-fails without it).

## Rehearsal lessons (each cost exactly one run)

1. setup-node cache:npm hard-fails when the repo has no
   package-lock.json — the repo had never carried it.
2. Four 0.2.1 case-normalization tests + the 0.5.8 backup-path
   test + one 0.5.4 wiring assertion encoded Linux assumptions
   (case-sensitive FS, POSIX joins, LF checkout). NTFS is
   case-insensitive — creating "both casings" is physically
   impossible there. Fixed test-side; app code was correct on
   both platforms (the runner's own logs showed the renames
   working).
3. Import-Certificate into the user Root store raises a consent
   dialog; in a non-interactive runner session it HANGS forever
   (run 3 sat 25 minutes and was cancelled). The pipeline never
   imports the cert into any trust store: verification is
   fingerprint-based end to end (sign-exe.js + the ps1 gate).
4. electron-builder implicitly publishes when it detects CI and
   dies demanding GH_TOKEN — after the artifact was already
   built. dist / dist:portable / dist:setup all pass
   --publish never now; publishing belongs to the workflow's
   explicit release step.
5. Get-AuthenticodeSignature on an uninstalled self-signed root
   reports UnknownError, not NotTrusted. The ps1 gate accepts
   Valid | NotTrusted | UnknownError; the fingerprint equality
   and RFC 3161 timestamp checks are the substantive gates.

## Unverified (needs Kris on Yeti)

- The 0.5.9 → 0.6.0 in-app hop (also rolls the safety net:
  previous.exe should become the 0.5.9 build).
- The Setup install itself, incl. the installer folder page
  (point the parent at E:\Kris\Desktop so it keeps
  E:\Kris\Desktop\Muse — the installer's assistant-folder.txt
  hand-off overrides settings.json on next launch) and the
  portable→installed coexistence under the single-instance lock
  (quit the portable from the tray first).
- Carried open items unchanged: SmartScreen / cert-trust chain
  and the 2026-10-28 bridge-listener repro pass.

## 0.6.0 Setup install — verified on Yeti (2026-10-30 ~22:20 CDT)

Kris ran Muse-Setup-0.6.0.exe the same evening. NSIS completed
to the finish page; "Run Muse" launched the installed build.
Bridge-verified minutes later: health reports version 0.6.0,
storage folder E:\Kris\Desktop\Muse (the installer folder-page
choice landed as designed — parent E:\Kris\Desktop), 0.77 GB of
the 10 GB cap. Folder contents intact; Kris had flattened his
2026-10-29 baymax\ subfolder arrangement back into the root
Shared/Workspace (kits, assets, scripts, baymax.md all present;
baymax\ remains as an empty directory). Still unverified: the
0.5.9 → 0.6.0 in-app hop on the portable, and the carried
SmartScreen / cert-trust and bridge-listener items.

## Open question raised 2026-10-30 (Kris): the installed build's update path

With 0.6.0 installed, the updater's behavior for the NEXT hop is
undesigned: checkForUpdate fetches the release's portable asset,
and the swap logic was built and proven portable→portable. What
an installed 0.6.0 should do when 0.6.1 ships — swap in the
portable payload, fetch and run the Setup exe, or something
else — needs a decision and a live test before 0.6.1. The
portable copy at E:\Tools\Muse Desktop is no longer needed for
daily use (both copies share one userData and the
single-instance lock means only one ever runs); its remaining
value is the one-time CI-portable hop test plus a frozen 0.5.9
fallback (previous.exe).

## 0.7.0 — chrome.* (shipped 2026-11-03)

**What it is.** A new Bridge tool family driving a DEDICATED Google
Chrome profile over the Chrome DevTools Protocol. Ruled by Kris
2026-11-03 (dedicated profile via DevTools, chosen over an extension
in his real Chrome and over general mouse/keyboard control); he
approved the design the same day and said "build it" at 13:36 CT.

**Baseline surprise (recorded for honesty):** the working tree was
found at **0.6.2**, not 0.6.0 — 0.6.1 (remember-my-choice) and 0.6.2
(installed in-place updates, Option A) had shipped via the pipeline
on 2026-10-31 (releases verified on GitHub; Yeti running 0.6.2,
Bridge-confirmed) but this room's notes stopped at 0.6.0. The local
`public-tree/` mirror was stale (0.6.0-era); it was resynced against
the live repo before this release's push, and the working `src/` was
verified byte-identical to the repo's 0.6.2 for every file this
release did not touch. Three stale follow-ups closed as superseded:
the 0.6.0 portable hop, the remember-my-choice build, and the
installed-update decision (all done in 0.6.1/0.6.2).

**Design.**
- `src/chromeControl.js` (new, Electron-free): validators +
  describe-lines, launch-args builder, DevToolsActivePort parser,
  the snapshot in-page script (interactive elements tagged
  `data-muse-id` in DOM order, capped at 300; password inputs report
  type only, never values; page text capped at 20k chars), the press
  key table, and the CDP client (browser-level WebSocket, flat
  Target sessions, id-correlated sends with timeouts, load-event
  waiting). All transport injected: `findChrome`, `spawn`,
  `httpRequest`, `connectWebSocket`; main.js wires the real ones
  (standard Chrome install paths, child_process.spawn, http.get,
  the global WebSocket).
- Profile: `<userData>/chrome-profile`. Launch args are the
  security posture, built in exactly one place:
  `--remote-debugging-address=127.0.0.1 --remote-debugging-port=0`
  (OS-assigned; real port read from the profile's DevToolsActivePort
  file, freshness = content change OR post-spawn mtime). Never
  headless — standing rule: the window stays visible; 2FA/codes
  remain the user's to type. The debug port is loopback-only; the
  Bridge is the only door in.
- Methods (10): chrome.launch / status / close (capability
  chrome.launch — one key for the lifecycle, the screen.list
  precedent), chrome.tabs (list/open/activate/close),
  chrome.navigate (url, back/forward/reload), chrome.snapshot
  (structured page + optional Page.captureScreenshot), chrome.click
  / chrome.press (capability chrome.act; real Input events at the
  element's live center point), chrome.type (focus + Input
  .insertText, optional clear via Ctrl+A/Backspace), chrome.eval.
- chrome.eval is gated exactly like shell.run (the approved spec):
  NEVER_ALLOW_CAPABILITIES += chrome.eval; exact-expression
  remember via `chromeEvalAllowlist` in permissions.json (mirrors
  `shellAllowlist`: addChromeEvalCommand / isChromeEvalAllowed,
  byte-identical match, stored deny wins, audit decision
  `allowlist`); its prompt shows the exact expression and the
  renderer adds the "remember this exact script" branch. The
  prompt's rememberScope machinery needed no change.
- rpc.js: capability map, pre-gate validation (CHROME_VALIDATORS),
  prompt details from the module's describe fns, paramsSummary
  (chrome.type audits target + char count ONLY — typed text never
  reaches the audit log; chrome.eval audits the capped expression,
  the shell.run exception). bridgeActivity gained "Chrome: …"
  lines; prompt renderer gained the family labels.
- chrome.* is NOT in MOVING_REFUSED_METHODS: it doesn't touch the
  assistant folder. Muse quitting does not close the controlled
  Chrome (a separate app the user may be using); it is adopted on
  the next launch via its port file.

**Tests.** 216/216 locally (201 baseline + 15 new): pure units
(args, port file, validators, key defs, eval serialization),
a fake-Chrome transport (spawn writes the port file; a WS fake
answers CDP) covering launch/status/snapshot/click/type/press/
navigate/close/eval end to end, and the rpc gate (map + defaults,
ask-grant flow, denial, pre-gate validation under an allowed
capability, the eval never-allow coercion + remember cycle,
Activity lines). The suite caught one real bug pre-ship: launch()
fell through to a second spawn when already connected (the
already-connected case now navigates/statuses instead).

**Release.** Commit `64ca708810d4edc4818f3a8dc2ac5be3b9e0dac4`,
tag run 41706449021, all steps green first try. Published
2026-11-03T19:50:39Z: Muse-Portable.exe 110,563,792 B sha256
`80191aa3c8a1e78b80158313b78f0c7c81eef6e9741955fc84e7451a690baa38`;
Muse-Setup-0.7.0.exe 121,534,816 B sha256 `bfb4aaa1…`; sums file
(portable first) matches API digests; the downloaded portable's
signer fingerprint verified == pinned constant using the app's own
`signerFingerprint256FromExe`. /releases/latest == v0.7.0, so the
installed 0.6.2 is offered it via Install update. Push-hygiene
notes: the helper takes the BARE repo name (`muse-desktop` — an
owner-prefixed arg double-prefixes and 404s); tag creation is
`POST /git/refs` with the FULL 40-char sha. The helper scripts now
live at `tools/gh_api.py` in this project (the /tmp copies died
with two service restarts mid-release).

**Live status.** NOT yet exercised against real Chrome: the CDP
layer is proven against the fake transport only. First live test
happens when Kris installs 0.7.0 on Yeti and approves the first
chrome.launch prompt — watch for: the global WebSocket in the
packaged Electron runtime, real DevToolsActivePort timing, and
Chrome's new-tab page target shape. Any failure lands as 0.7.1.


## 0.8.0 — Muse Bridge daemon (subtraction release; code + tests + docs, not yet released)

**Direction.** Meta ships an official Muse for Windows app covering
chat, general file access, GUI control, and real-browser work. Kris
ruled 2026-12-15: our app becomes complementary — a headless Bridge
daemon keeping only what the official app cannot do (shell.run,
background/local-service reach, whole-screen capture, dedicated
Chrome), removing everything redundant. Built as code + tests +
docs only; push/tag/sign/release happen after diff review.

**Removed.**
- Chat shell entire: `mainWindow.js`, `museNav.js`, `jumpList.js`,
  `windowState.js` deleted; no main window, Jump List, global
  hotkey, or chord overlays. Tray-only; Settings/Activity open on
  demand; second launch opens Settings; tray left-click opens
  Settings.
- RPC methods `fs.mkdir`, `fs.delete`, `fs.move`, `app.launch`,
  `process.list`, `process.kill` + their capability defaults.
  Final set is exactly 16. Stale capability keys in an older
  permissions.json are ignored (no method maps to them; the
  settings UI renders only the known CAPABILITIES list). Bridge
  Activity still renders historical lines for removed methods.
- Storage cap: `assertWriteWithinCap`, `maxStorageGB` (now a
  REMOVED_SETTINGS_KEYS entry, dropped from settings.json at load),
  cap editor + usage meter UI. `getStorageInfo` slimmed to
  `{folder, usedBytes}`; `/storage` response loses
  `usedGB`/`maxStorageGB`/`percentUsed`. `/health` app field is
  now "Muse Bridge". Move-folder KEPT (survives cleanly; Settings
  keeps the Move button beside the folder path).

**Renamed.** productName + NSIS shortcutName "Muse" -> "Muse
Bridge"; tray tooltip, window/dialog titles; package description
rewritten. appId `ai.muse.desktop` KEPT; artifact names KEPT
(`Muse-Setup-${version}.exe`, `Muse-Portable.exe`) so the 0.7.0
updater hop works. Inner exe is now `Muse Bridge.exe`: stamp
script path, verify-portable inner-exe lookup (derived from
productName), sign-exe inner path + signature description, and
the workflow's verify-signature path updated. Signing cert CN
stays "Muse Desktop" (pinned fingerprint unchanged).

**userData migration** (`src/userDataMigration.js`, new). Brief
assumed userData moves with productName; in fact main.js pinned it
explicitly to %APPDATA%\Muse. Implemented as briefed anyway: pin
moved to %APPDATA%\Muse Bridge, and first run copies
settings.json, permissions.json, bridge-token.txt,
bridge-audit.log, moves.log, chrome-profile/, updates/ from the
old folder — copy-only (old folder untouched), missing-only
(never overwrites), per-item best effort, before any userData
read. Installer hand-off now targets the new folder, and both
installer existing-install checks look in BOTH folders (a
pre-rename install updating via Setup must not re-ask or write a
hand-off before migration runs).

**Added.**
- Start at logon: `startAtLogon` setting, default ON,
  `setLoginItemSettings` applied at startup + on Settings toggle;
  portable runs register PORTABLE_EXECUTABLE_FILE, not the temp
  extraction.
- Tailscale auto-rebind: 15 s poll while remote access is on;
  pure decision in `bridgeNetwork.tailnetRebindAction`
  (none/bind/unbind/rebind); applies via the proven full listener
  restart; drops audited as `tailnet_listener_unbound` (Activity
  renders both events; `allowlist` decision now reads "allowed
  (remembered)"). Fixes app-started-before-Tailscale staying
  loopback-only until restart.
- Permissions section in Settings (did not exist before):
  capability Ask/Always allow/Deny selects — never-allow
  capabilities get no Always-allow option — approved folders
  listed read-only. IPC `settings:set-capability` validated by
  `permissions.validateCapabilitySetting`; persisted via the same
  setCapability the prompt uses.

**Tests.** 216 -> 197: 31 removed-feature tests deleted with
their features, tray/settings tests rewritten to the daemon
shape, 12 new 0.8.0 tests (method set, removed methods
unknown_method, stale keys, validateCapabilitySetting, no-cap
write, startAtLogon/maxStorageGB settings, rebind matrix,
activity lines, migration x3, main wiring contract). 197/197
locally. `npm run pack` succeeds on this VM; inner exe is
`dist/win-unpacked/Muse Bridge.exe`; `npm run stamp` verifies
FileDescription/ProductName/OriginalFilename "Muse Bridge",
FileVersion 0.8.0, 7 icon frames. (Process note: `asar
extract-file` clobbered the working package.json again — the
0.2.2 trap — restored byte-faithful with the 0.8.0 edits and
re-verified; do not extract-file package.json in the project
root.)

**Not done / unverified.** No push, tag, signing, or release
(parent's step after diff review). `public-tree/` still mirrors
0.7.0 — resync before pushing or the public repo ships the old
app. Live Windows verification pending: logon item registration,
migration against a real %APPDATA%\Muse, auto-rebind against a
real Tailscale restart, NSIS install beside the old "Muse"
install (productName change = new install dir; old install +
shortcuts remain until uninstalled), and the still-open 0.7.0
chrome.* live test.

**Release (2026-12-15).** Pushed as full-tree replacement (the
four deleted chat-shell modules had to leave the repo tree;
commit `dbd4ed1892a815d373424723f5fb3cb9acd19bbb`), tag v0.8.0.
First pipeline run failed at signer verification: the renamed
inner exe path `dist\win-unpacked\Muse Bridge.exe` was passed
unquoted in release.yml, PowerShell split at the space. Quoted
(commit `775bc2864171083aa14fc98550c211363670790e`), tag moved,
run 49686881341 green. Published 2026-12-16T00:53:43Z as
"Muse Bridge v0.8.0", /releases/latest: Muse-Portable.exe
110,530,504 B sha256 `d57013f7…`, Muse-Setup-0.8.0.exe
121,530,896 B sha256 `2bfcd528…`, sums (portable first) match
API digests, cert asset digest == pinned fingerprint. Scrub
note: a settings test fixture carried a real user folder path;
genericized before push. Live verification pending Kris's
install: userData migration, logon registration, Tailscale
auto-rebind, chrome.* against the real profile. Cleanup after:
old "Muse" install + shortcuts, E:\Tools portable copies,
Defender exclusions, folder Space retirement.

## 1.0.0 — Muse Bridge rebuild, milestone 1: service core (2026-12-29)

The Go rebuild approved in REDESIGN.md (2026-12-29). This milestone
is the **service core only** — no companion, installer, or updater
yet. Nothing pushed to GitHub; nothing deployed to Yeti (the tunnel
was down all day; the old 0.8.3 install is untouched).

**Repo reset.** The Electron tree (`src/`, `tests/`, `package.json`,
`package-lock.json`, `assets/`, `build/`, `scripts/`, `public-tree/`)
was copied byte-for-byte into `legacy-electron/` (2.0 MB) and also
remains at the root for now; `signing/` and `tools/` stayed put.
Root cleanup is a later call, not this milestone's.

**Toolchain.** Go 1.27.5 (official tarball, SHA-256 verified against
go.dev) installed user-local at `~/workspace/tools/go`. Module
`musebridge`; only two dependencies: `github.com/BurntSushi/toml`
v1.6.0 and `golang.org/x/sys` v0.51.0 (Windows service support).

**Layout** (2,691 lines of Go incl. tests):
`cmd/service` (daemon entrypoint + Windows service wrapper +
`install`/`uninstall`/`start`/`stop`/`console` subcommands via the
SCM manager API), `cmd/companion` (placeholder, exits with a
not-implemented message — build-order step 3), `internal/config`
(TOML config), `internal/auth` (token), `internal/audit` (audit
log + connection log + status snapshot), `internal/scope` (path
canonicalization/confinement), `internal/rpc` (dispatcher + fs +
shell), `internal/bridge` (HTTP transport + Tailscale listener
manager), `internal/companion` (service↔companion protocol types +
a null client).

**What the service does today.**
- Windows service (auto-start, `MuseBridge` / "Muse Bridge") or
  console mode; binds 127.0.0.1:47631 always plus the machine's
  Tailscale IPv4 when `remote_access` is on, with 0.8.0's 15 s
  auto-rebind poll and audited tailnet bind/unbind events.
- `GET /health` (open), `GET /storage` (token), `POST /rpc`
  (token) with 0.8.x's exact wire behavior: 10 MB body cap →
  413 `payload_too_large`, 400 `bad_json`/`bad_request`, 401
  `unauthorized`, 404 `not_found`, tool outcomes on HTTP 200.
- Token: same `bridge-token.txt` in `%APPDATA%\Muse Bridge`
  (data dir overridable via `MUSE_BRIDGE_DATA_DIR`), ≥32-char
  existing tokens preserved — the 1.0 service adopts the 0.8.x
  token in place, no handoff needed.
- All 16 methods are in the dispatcher with 0.8.x's capability
  map. The service executes `fs.list` / `fs.read` / `fs.write` /
  `shell.run` with ported semantics: fs paths resolved against
  the assistant folder and scope-checked after canonicalization
  (`scope_refused`), fs.read 1 MB cap (`too_large`), fs.list
  entry shape (type from the dir entry, size files-only,
  birthtime+mtime on every entry), shell.run via
  `powershell.exe -NoProfile -NonInteractive -Command` with the
  command as one argument, 30 s default / 120 s cap, 64 KB stream
  caps, taskkill tree-kill on timeout.
- Permissions are config-only (REDESIGN axis 4): `config.toml`
  in the data dir, per-capability allow/deny, re-read on every
  call like 0.8.x's policy file. `chrome.eval` is allowlist-gated
  (a stored "allow" is coerced to "allowlist", the 0.8.x rule);
  unknown modes fail closed to deny — there is no "ask" anymore.
  Shipped default = today's effective state: everything allow,
  eval allowlist-gated, `remote_access = true`.
- Audit log: same file (`bridge-audit.log`), same JSONL shape and
  params-summary rules (never contents; shell/eval summaries are
  the command capped at 500 chars), decisions `allow` /
  `allowlist` / `deny` / `scope-refused` / `unknown-method` /
  `auth-rejected`. New in 1.0: `bridge-connections.log` (one line
  per HTTP request — the outage diagnostic) and
  `bridge-status.json` (last-request timestamp + counts, the
  future tray's data source).
- screen.* / chrome.* delegate to the companion client; with no
  companion connected they return `tool_failed` with 0.8.x's
  "not available in this run" messages.

**Tests.** `go vet` clean on linux/amd64 and windows/amd64;
`go test ./...` green (config: defaults/overrides/eval coercion/
fail-closed/byte-exact allowlist/shipped-file parse; auth: token
create/reuse/regenerate/preserve + constant-time match; rpc:
fs round-trip, scope refusal incl. `..` traversal, too_large,
deny gate, eval allowlist gate incl. one-char-off refusal, shell
echo/timeout/output cap, audit line contents; bridge: health,
storage auth, RPC auth + bad JSON + unknown method, 404, CGNAT
range). One real bug caught by the tests: the shipped default
config initially placed `approved_folders` after the
`[capabilities]` header, where TOML would nest it inside that
table; fixed and regression-tested by parsing the shipped file
text itself. A live smoke test of the Linux console build
(health, fs.write, shell.run, 401, audit/status/connection files)
passed end to end.

**Artifact.** `out/muse-bridge-service.exe` — windows/amd64,
static (CGO off), `-trimpath -ldflags "-s -w"`: **7,302,656 bytes
(~7.0 MB)**. Unsigned (signing is the installer/updater phase).

**Decisions made inside the design's latitude** (flagged for
review): shipped default `remote_access = true` (Yeti's effective
state; the axis-3 decision preserved the transport, and remote
access is how Vega reaches it); the 0.8.x folder-move feature and
its `storage_moving` state are not carried into 1.0 (the design
summary omits them — /health reports `storage: "ok"`, the
assistant folder is a config value now); the per-command
`shellAllowlist` is dropped as meaningless under config-only
permissions; fs.list sorting approximates `localeCompare` with a
case-insensitive key + byte tie-break; OS error strings in
`tool_failed` messages are Go's, not Node's (codes are identical).

**Next milestone (step 3).** The session companion: named-pipe
client speaking `internal/companion`'s protocol, screen capture,
Chrome DevTools control of the dedicated profile, tray icon with
service status + last-request time and config/audit menu items.
Then step 4: installer (removes the Electron Bridge, preserves
token + audit log) and the signed self-updater.

---

## 1.0.0 — Muse Bridge rebuild, milestone 2: session companion (2026-12-29)

Build-order step 3 from REDESIGN.md: the per-user session
companion — named-pipe transport, screen.*, all ten chrome.*
methods, tray icon, logon autostart. Nothing pushed to GitHub;
nothing deployed to Yeti (the tunnel is still down; the old 0.8.3
install is untouched).

**Named-pipe transport** (`internal/companion/pipe*.go`; the
protocol types from milestone 1 are unchanged). The service
listens on `\\.\pipe\MuseBridgeCompanion` (go-winio, byte mode,
newline-delimited JSON as specified); the companion dials and
serves. The pipe's SDDL is the access policy: SYSTEM and
administrators full access, interactive logon sessions
read/write — the companion, and nobody else. Service side,
`PipeClient` replaces `companion.Null` in cmd/service: calls
serialize over the one connection, a companion attach replaces a
stale connection, a mid-call disconnect fails that call with
tool_failed, and **with no companion attached the client answers
byte-identically to Null** — verified live (below). A 180 s call
cap keeps a wedged companion from hanging an RPC (the companion's
own timeouts are 30 s max). Two deps added, pinned like milestone
1's: `github.com/Microsoft/go-winio` v0.6.2 (pipes) and
`github.com/gorilla/websocket` v1.5.3 (CDP). Total dep set is now
four.

**Companion** (`cmd/companion` + `internal/companionapp`,
~4,400 lines incl. tests). Structure: the service forwards RAW
params (milestone 1's dispatcher validates only shell.run), so the
companion validates on receipt with 0.8.x's validators, error
codes, and message text ported one-for-one — including the JS
quirks (explicit-null URLs still fail the string check; the
unknown-modifier message stringifies the offending value).
- **screen.\*** — GDI implementation: per-monitor-v2 DPI
  awareness, EnumDisplayMonitors enumeration (primary sorted to
  index 0, the position callers observed under 0.8.x), DIP sizes
  (physical ÷ GetDpiForMonitor scale) for screen.list, BitBlt
  capture → GetDIBits → PNG for screen.capture, with 0.8.x's
  validation, scaled-size math, no_screens / out-of-range errors,
  and never-upscale rule. Downscaling is a hand-written bilinear
  scaler (kept the dep count down instead of pulling x/image).
- **chrome.\*** — a full Go port of chromeControl.js against the
  DevTools protocol: same launch args (dedicated profile at
  `%APPDATA%\Muse Bridge\chrome-profile` — the exact folder
  0.8.x used, so the existing profile and its sign-ins carry
  over; loopback-only debugging, OS-assigned port read from
  DevToolsActivePort with the content-or-mtime freshness rule,
  never headless), adopt-don't-respawn, flatten attach +
  Page/Runtime enable, load-event navigation waits, the snapshot
  script byte-equivalent (data-muse-id tagging, 300-element cap,
  20,000-char text cap, password values never read), rect/focus
  resolution with element_not_found, CDP mouse/key input with the
  same key table, insertText typing with the Ctrl+A/Backspace
  clear, and eval result serialization — including the preserved
  quirk that non-string results return as JSON text ("2", "true").
  One structural fix vs the JS: the navigation load waiter is
  registered synchronously before Page.navigate is sent (JS got
  that atomicity from its single thread; a Go goroutine race could
  have missed a fast load event).
- **Eval allowlist boundary — confirmed, unchanged.** The check
  lives service-side exactly where milestone 1 put it
  (internal/rpc dispatch → config.IsChromeEvalAllowed, byte-exact,
  before delegation). The companion never sees a non-allowlisted
  expression; its own eval validator checks shape only, as 0.8.x's
  did. No protocol change was needed.
- **Tray** — raw Win32 Shell_NotifyIcon (no systray library):
  tooltip carries the live headline ("Muse Bridge 1.0.0 —
  service up/down", refreshed every 2 s from the pipe connection
  state); the context menu shows the status lines (headline,
  last-request timestamp + method and request count from the
  service's bridge-status.json — the axis-3 outage diagnostic),
  "Open config file", "Open audit log" (falls back to the data
  folder when the file doesn't exist yet), and "Quit companion"
  (which closes the controlled Chrome first). Icon is the Muse
  logo .ico, embedded.
- **Autostart** — per-user Run entry (`Muse Bridge Companion`),
  verified and repaired on every companion start if it doesn't
  point at the current exe (the 0.8.x "Run entries don't repoint
  themselves" lesson). The step-4 installer will create the same
  entry.

**Tests.** `go vet` clean on linux/amd64 and windows/amd64;
`go test ./...` green everywhere (milestone 1's suites untouched
and passing), including `-race` on the two new packages. New
coverage (45 tests): pipe transport over net.Pipe (round trip,
error passthrough with code+message, no-companion = Null
messages, mid-call disconnect, attach-replaces-stale); every
validator's happy path and failure branches with exact messages;
scaled-size math (incl. the 3440×1440 → 2560×1072 case), display
normalization, screen service against a fake provider (list
shape, capture PNG dimensions after downscale, range/no-screens/
provider-failure errors); the Chrome controller against a fake
CDP browser (launch, adopt-instead-of-spawn, status, navigate +
load event, back-with-no-history, snapshot shape + screenshot,
click coordinates, element-gone, type with clear + UTF-16 char
count, press incl. bad key, eval serialization, tab open/close,
Browser.close); dispatcher routing; tray status shaping and
bridge-status.json parsing. A live Linux smoke test of the real
service (console mode, pipe client wired) confirmed /health,
fs.list, and the exact Null answers for chrome.status /
screen.capture with no companion attached; the Linux companion
binary starts, creates the profile dir, and runs its reconnect
loop.

**Artifact.** `out/muse-bridge-companion.exe` — windows/amd64,
static (CGO off), `-trimpath -ldflags "-s -w"`: **7,630,848
bytes (~7.3 MB)**. The service exe was rebuilt with the pipe
server: 7,380,480 bytes (milestone 1: 7,302,656; the delta is
go-winio). Both unsigned (signing is step 4).

**Not verified from this VM (needs real Windows / Yeti).**
Everything Windows-runtime below is compile- and logic-verified
only:
- The named pipe end-to-end between the real service (running as
  a Windows service) and the companion — ACL behavior under the
  service's account, winio listener/dial at runtime.
- GDI capture correctness: BitBlt/GetDIBits output on a real
  desktop, incl. HDR/scaling edge cases, and whether
  EnumDisplayMonitors order (beyond primary-first) matches
  desktopCapturer's ordering on multi-monitor setups.
- Real Chrome: launch/adopt against the actual dedicated profile
  on Yeti, DevToolsActivePort timing, and every chrome.* method
  against live pages (the controller logic is fake-tested; the
  gorilla WebSocket transport is exercised only against the fake
  socket's interface, not a real Chrome — the read pump is
  standard gorilla usage but has never spoken to Chrome).
- The tray: icon rendering, tooltip refresh, menu behavior,
  ShellExecute opens — none of it has rendered anywhere.
- Autostart: the Run entry write was never executed against a
  real HKCU.
- **Cross-milestone integration risk, flagged for step 4/5:** the
  companion reads bridge-status.json and opens config/audit from
  the *user's* data dir (`%APPDATA%\Muse Bridge` via
  config.DataDir). If the service runs under the SYSTEM account,
  its own DataDir resolves to the system profile instead — the
  two processes would look at different folders and the tray
  would show "no requests yet" forever. The installer (step 4)
  must pin one shared data dir for both (service account choice
  or MUSE_BRIDGE_DATA_DIR), and step 5's live verification
  should confirm the tray's last-request line actually moves.

**Decisions made inside the design's latitude** (flagged for
review): sequential, one-call-at-a-time pipe (matches how the
service's calls arrive in practice and keeps request/response
pairing trivial); 180 s pipe call cap (new — 0.8.x had no
analogous layer); bilinear instead of x/image for downscaling;
raw Win32 tray instead of a systray library (dep discipline);
Run entry over a scheduled task for autostart (unelevated,
in-session, and self-verifying); eval/serialization lengths
counted in runes where JS counted UTF-16 code units (identical
except for astral characters); OS error strings in tool_failed
messages are Go's, as milestone 1 already accepted for the
service side.

**Next milestone (step 4).** Installer + signed self-updater:
registers the service + companion Run entry, removes the
Electron Bridge, preserves token + audit log, and pins the
shared data dir flagged above.

## 1.0.0 — Muse Bridge rebuild, milestone 3: installer + self-updater + migration (2026-12-29)

Build-order step 4 from REDESIGN.md: the shared-data-dir fix,
the single-file installer, and the service-side self-updater.
Nothing pushed to GitHub (publishing is step 5); nothing deployed
to Yeti (the tunnel is still down; the old 0.8.3 install is
untouched).

**Shared data dir — decided and fixed.** The milestone-2 risk was
real: a SYSTEM-account service resolves `os.UserConfigDir()` to
the system profile, the companion resolves it to the user's
`%APPDATA%` — two different "Muse Bridge" folders. The fix pins
ONE directory in a place both accounts read:
`HKLM\Software\Muse Bridge`, value `DataDir`, written by the
installer. `config.DataDir()` now resolves, in order:
`$MUSE_BRIDGE_DATA_DIR` → the HKLM pin → `<user config
dir>/Muse Bridge` (the pre-install fallback). The pinned
directory is the installing user's existing
`%APPDATA%\Muse Bridge`. Justification: the token, audit log,
and chrome-profile already live there, so migration is zero file
moves and the profile's sign-ins are never at risk; the folder's
per-user ACLs keep other users out while SYSTEM retains access.
ProgramData was rejected (it forces a chrome-profile move and is
world-readable by default). Both binaries call `DataDir()` once
at startup, so the pin applies deterministically; the resolution
policy is a pure function with unit tests, and the registry read
sits behind per-platform files.

**Legacy settings seeding.** On the first 1.0 start with no
`config.toml`, the service seeds it from 0.8.x's `settings.json`
in the same folder (assistant folder + remote access carry over;
`settings.json` is left untouched, and an existing `config.toml`
is never re-seeded). Without it, Yeti's service would have come
up scoped to `%USERPROFILE%\Muse` instead of
`E:\Kris\Desktop\Muse`. Verified live in a Linux smoke test:
seeded config written, seeded folder created, pre-existing token
adopted, `/health` live.

**Installer** (`cmd/installer`, ~1,500 lines incl. tests). One Go
executable with the service and companion exes embedded
(`go:embed`; staged by the build script — the payload files in
the tree are placeholders, and the installer refuses placeholder
payloads at runtime: PE magic + ≥1 MB check). Run elevated, it:
checks elevation (clear refusal, exit 2); resolves the target
user and data dir (pin → own profile → for SYSTEM runs, the one
profile holding an existing data dir; refuses to guess among
several); reports the token/audit presence and never touches
either; kills the old Electron app (image under
`%LOCALAPPDATA%\Programs\Muse`, the `Muse-Portable.exe` name,
or its temp uninstaller) and any previous companion; stops a
running `MuseBridge` service; runs the old NSIS uninstaller
silent and waits out its `%TEMP%` re-spawn; removes what that
uninstaller never knew about (the logon Run values pointing at
the old app — the 0.8.2 lesson — the `ai.muse.desktop` uninstall
key, Desktop/Start-Menu `Muse Bridge`/`Muse` shortcuts, the
old install dir); writes both exes (temp + rename) to
`C:\Program Files\Muse Bridge`; writes the HKLM pointers
(DataDir, InstallDir, Version) **before** first service start;
registers the service (create-or-update via the SCM manager API,
auto-start) and starts it; polls `/health` on loopback for 20 s;
writes the companion's per-user Run entry into the target user's
own hive (HKEY_USERS\<SID>, so an elevated or SYSTEM context
lands it in the right place; best-effort — the companion
self-repairs it at every start); and relaunches the companion
through WMI **only** when the installer's session is the user's
session (from session 0 it would land invisibly; the Run entry
covers next logon instead). Every step is appended to
`<dataDir>\install.log`, whose path the installer prints on
completion. Fully idempotent — the same binary is the updater's
payload (`--quiet --from-updater`). All Windows effects sit
behind an `Ops` interface; the orchestration is fake-tested on
Linux (full install, idempotent re-run with the pin present,
placeholder refusal, data-dir choice matrix, process/Run-value
matching).

**Self-updater** (`internal/updater`). A Go port of
`legacy-electron/src/updater.js`'s verification core, contract
shape preserved: offer only for a non-draft, non-prerelease
`v<semver>` release strictly newer than the running version,
carrying both assets; download into `<dataDir>\updates\`;
fail-closed dual verification (SHA-256 against `SHA256SUMS.txt`,
then the Authenticode signer fingerprint — PE certificate table
→ PKCS#7 SignedData → issuer+serial match against the first
SignerInfo, a line-for-line port of the JS DER walker) equal to
the pinned `0E:C7:DE:56:5D:F4:D6:70:32:07:47:5F:84:09:26:12:3D:
03:BE:1B:8F:3D:38:C5:88:5F:22:D6:22:14:3B:DF` (copied verbatim
from updater.js); any failure deletes the download and launches
nothing. The payload asset is new: `Muse-Bridge-Setup-<version>
.exe`, deliberately distinct from 0.8.x's `Muse-Setup-*.exe` so
the generations can never cross-pick. Apply = launch the
verified installer through WMI (`Invoke-CimMethod
Win32_Process.Create`, synchronously issued, the 0.5.2
mechanism), audit the outcome, and the service exits so the
installer can swap the exes. The loop is wired into the
service's Windows build: first check 1 minute after start, then
daily; update events are audit-logged with method null
(`update-available` / `update-verified` / `update-launched` /
`update-verify-failed` / …). Tests: semver table (incl.
prerelease ordering), release parsing (draft/prerelease/bad-tag/
not-newer/missing-asset/Electron-asset rejection), sums +
checksum, the fingerprint chain against a real PKCS#7 fixture
generated from the project cert (fixture signer fingerprint =
the pin), a synthetic-PE full-path test, and an end-to-end
httptest cycle (offer → download → verify → launch) plus its
unsigned-rejection twin (download deleted, never launched).

**Signing — real, from this VM.** `osslsigncode` 2.8 was already
installed on the build VM. `scripts/build-release.sh` builds
both exes, signs them with `signing/muse-signing.pfx`
(RFC 3161 timestamp from DigiCert — the TSA was reachable and
every signature in this build is timestamped), verifies each
against the pin with `tools/fpcheck` (which runs the updater's
own extractor), stages them as the installer payload, then
builds, signs, and verifies the installer the same way. All
three artifacts pass the pin check; both payload exes were
additionally confirmed byte-identical inside the built
installer. The password is read from `signing/pfx-password.txt`
by the script and never printed.

**Artifacts** (`out/`, from `scripts/build-release.sh`):

| Artifact | Size | Notes |
|---|---|---|
| `Muse-Bridge-Setup-1.0.0.exe` | 22,609,136 bytes (~21.6 MB) | The installer; embeds both signed exes; itself signed + timestamped, fingerprint = the pin. |
| `muse-bridge-service.exe` | 8,209,648 bytes | Signed + timestamped. Grew from milestone 2's 7,380,480: the updater wiring links `internal/updater` into the service, plus the signature. |
| `muse-bridge-companion.exe` | 7,639,792 bytes | Signed + timestamped (milestone 2 unsigned: 7,630,848). |
| `SHA256SUMS.txt` | 276 bytes | Lines for all three files above, under their release names. |

**Tests.** `go vet` clean on linux/amd64 and windows/amd64;
`go test ./...` green everywhere (milestone 1/2 suites untouched
and passing), plus `-race` on the three milestone-3 packages
(config, updater, installer). New coverage: data-dir precedence
and the SYSTEM choice matrix; seeded-config round-trip through
the real TOML parser; legacy seeding (carry-over, stickiness,
corrupt-settings fallback); the updater suite above; the
installer suite above. A Linux console-mode smoke test of the
rebuilt service passed end to end (seed → folder creation →
token adoption → `/health`).

**Not verified (needs real Windows / Yeti).**
- The installer end-to-end on a real machine: elevation gate,
  Toolhelp32 process matching/kills, the NSIS uninstaller's real
  silent run and `%TEMP%` re-spawn timing, HKEY_USERS writes
  (incl. a not-yet-loaded hive during a SYSTEM-run update),
  ProfileList/SID resolution, SCM create-or-update, the service
  actually starting under the pin, and the tray's last-request
  line moving (the milestone-2 flag this milestone exists to
  close — check it first at step 5).
- The WMI launches (companion relaunch; updater → installer)
  from a real service/installer context — the mechanism is the
  field-proven 0.8.3 one, but this code path has never executed.
- A live update cycle against a real GitHub release (step 5
  publishes the first one) and a live 0.8.3 → 1.0.0 migration.
- SmartScreen behavior of the osslsigncode-signed installer on
  Yeti (the cert is already trusted there per the README's
  one-time install, but the prompt has not been observed for
  this binary).
- The old `.github/workflows/release.yml` is still the Electron
  pipeline; step 5 replaces or retires it when publishing.

**Next milestone (step 5).** Publish the signed 1.0.0 release;
Kris installs on Yeti by hand (tunnel still down at design
time); live-verify all 16 methods, the tray diagnostics, and
the migration once the tunnel allows.

---

## 1.0.0 — Muse Bridge rebuild, milestone 4: the v1.0.0 release (2026-12-29)

Build-order step 5, release half. The live-verify half stays
open until the installer runs on Yeti (the tunnel is still
down; Yeti was not touched).

**Published.**

- **Source push:** main advanced from the 0.8.3 commit
  (`a36bb40…`) to **`d9c58173cf1032031f21b0577ad132e7fe507690`**
  via the Git Data API (`tools/gh_api.py`; no local git repo —
  same route as every prior release). The new tree (106
  entries) is the Go project: `cmd/`, `internal/`, `go.mod` /
  `go.sum`, `scripts/build-release.sh`, `tools/`, plus
  `README.md`, `REDESIGN.md`, `BUILD_NOTES.md`,
  `RELEASE_NOTES.md`, a new `INSTALL-1.0.md`, and the LICENSE
  blob carried over unchanged. The Electron sources left main
  (they live on in history at v0.8.3 and locally under
  `legacy-electron/`, now git-ignored). The installer's staged
  payload exes are git-ignored too — no binaries in the tree.
- **Hygiene, matching prior practice:** before the push, the
  exact file set was scrubbed — the `.pfx` password string,
  `hsurr:` surrogates, private-key markers, and PAT prefixes
  appear **nowhere** in it. `signing/` was never tracked in
  this repo and is not in the new tree (verified by reading
  the pushed tree back: no `signing/`, no `.exe`).
  `BUILD_NOTES.md` and `REDESIGN.md` are tracked for the first
  time — the Go milestones live in them, so the repo now
  documents itself. (This section postdates the push by
  minutes; it lands in the next one.)
- **Tag:** `v1.0.0` created via `POST /git/refs` with the full
  commit SHA, pointing at `d9c5817…`.
- **Release:** **Muse Bridge v1.0.0**, non-draft,
  non-prerelease —
  https://github.com/mobiusbagel/muse-desktop/releases/tag/v1.0.0
  — body is the 1.0.0 section of `RELEASE_NOTES.md`.

**Blocked: the two release assets.** The release currently
carries **no assets**. Uploading `Muse-Bridge-Setup-1.0.0.exe`
and `SHA256SUMS.txt` requires POSTing to
`uploads.github.com`, and the project's GitHub credential is
scoped to `api.github.com` only (the custom connector's rule,
and the established lesson from the 0.8.x era: release-asset
uploads go through the GitHub web UI). No other credential
path was improvised. **Exact remaining step:** on the release
page above → **Edit release** → drag in
`out/Muse-Bridge-Setup-1.0.0.exe` and `out/SHA256SUMS.txt`
from the project on Vega's VM (or rebuild them with
`scripts/build-release.sh`) → **Update release**. Until then
the release is notes-only: the 1.0 updater's contract requires
both assets and rejects the release without them
(missing-asset = no offer), and 0.8.3's updater looks for the
old `Muse-Setup-*.exe` names, so nothing can cross-pick —
the gap is fail-closed. `INSTALL-1.0.md` tells Kris to ask
Vega for the file directly if the release page has none yet.

**CI updated.** `.github/workflows/release.yml` is now the Go
pipeline: on a `v*` tag (or manual dispatch) it runs on
`ubuntu-latest` — setup-go from `go.mod`, osslsigncode from
apt, a tag-vs-`bridge.Version` guard, `go vet` + `go test`,
the signing cert materialized from the same two repo secrets
into the script's file contract (`signing/muse-signing.pfx` +
`signing/pfx-password.txt`, git-ignored, runner-only), then
`scripts/build-release.sh` (build → sign → fingerprint-verify
→ installer → sums), run artifacts from `out/`, and on tags a
published release with exactly the two contract assets. The
Electron pipeline (npm, electron-builder, signtool, NSIS) is
gone from the workflow. The workflow itself has not been
exercised yet — its first real run is the next tag; the
1.0.0 artifacts it would reproduce were built and verified
locally by the same script (milestone 3).

**Install path.** `INSTALL-1.0.md` (project root, and in the
pushed tree) has Kris's exact by-hand steps: download + the
Setup SHA-256 to check (`3422aceb…f581`), run elevated,
SmartScreen "More info → Run anyway" if it appears (the cert
is the same one Yeti already trusts), what the installer does,
what success looks like (service Running/Automatic, tray icon,
`http://127.0.0.1:47631/health` →
`{"app":"Muse Bridge","version":"1.0.0","bridge":"live","storage":"ok"}`),
and the full step-5 live-verification checklist (all 16
methods, tray last-request line moving, Chrome profile
sign-ins intact, seeded config, audit continuity, updater
no-op) to run once the tunnel allows.

**Still open (step 5, live half).** Kris installs on Yeti;
then the INSTALL-1.0.md §5 checklist runs end to end. Also
open from milestone 3: the installer's first real-Windows run
(elevation gate, NSIS re-spawn timing, HKEY_USERS writes, WMI
launches) and SmartScreen's actual behavior for this binary.

---

## 1.0.1 — Muse Bridge rebuild: installer re-run fix (2026-12-29)

A bug-fix release on 1.0.0, from the first real install on Yeti.
The first run of `Muse-Bridge-Setup-1.0.0.exe` completed
perfectly (see INSTALL-1.0.md), but Kris closed the installer and
relaunched it — and every re-run stopped the running service,
reinstalled both exes, wrote the HKLM pin, and then died
silently, leaving the service stopped. Three re-runs in the
install log all end at the same line: `wrote HKLM\...`. The
service was recovered by starting it manually; the health page
answered `{"app":"Muse Bridge","version":"1.0.0","bridge":"live","storage":"ok"}`.

**Root cause (code-level).** `cmd/installer/ops_windows.go`,
`InstallOrUpdateService` (1.0.0): the `mgr.Config` was built
inline with only `DisplayName`, `Description`, and `StartType`
set, leaving `ServiceType` at Go's zero value **0**, and the
exists branch then set `cfg.BinaryPathName = exePath` (raw,
unquoted) and called `s.UpdateConfig(cfg)`. The two branches
treat that zero differently:

- `mgr.CreateService` repairs it: `if c.ServiceType == 0 {
  c.ServiceType = windows.SERVICE_WIN32_OWN_PROCESS }` — so a
  first install (create branch) worked.
- `mgr.UpdateConfig` passes `c.ServiceType` **verbatim** to
  `ChangeServiceConfig` as `dwServiceType`, which accepts only a
  real service type or `SERVICE_NO_CHANGE` (0xFFFFFFFF). **0 is
  neither**, so every re-run failed with
  `ERROR_INVALID_PARAMETER` (87) at the registration step.

Why the log showed nothing: `Installer.Run` returned the error
without writing it to `install.log` (only the pre-SCM steps log),
and `main()` printed it to stderr — invisible once a
double-clicked console window closed on exit. The failure
*looked* like a silent crash/hang; it was a fast, deterministic
error return on exactly the exists branch. The service was left
stopped because the re-run had already stopped it and
`StartService` was never reached.

**Secondary defects found in the same pass and fixed:**

- **Unquoted binary path on update.** `CreateService` quotes the
  exe path it is handed (`syscall.EscapeArg`); `UpdateConfig`
  passes `BinaryPathName` through verbatim. The install dir
  contains spaces (`C:\Program Files\Muse Bridge\...`), so a
  successful 1.0.0-style update would have stored an unquoted
  path the SCM can misparse at service start. The update path
  now stores the quoted form.
- **Stop-wait race.** `ServiceState()` collapsed every
  non-Running state to `running=false`, so `waitServiceStopped`
  accepted **StopPending** as stopped and the exe swap could
  race a still-exiting service process. `ServiceState` now
  reports the full state (`serviceRunState`), and the wait holds
  until the state is actually **Stopped** (or the service is
  gone).

**The fix.**

- New `cmd/installer/serviceconfig.go` (platform-neutral):
  `serviceConfigFor(exePath)` builds the complete service
  configuration — `ServiceType=SERVICE_WIN32_OWN_PROCESS`,
  `StartType=SERVICE_AUTO_START`, `ErrorControl=SERVICE_ERROR_NORMAL`,
  quoted `BinaryPathName`, display name, description — and
  `ops_windows.go` translates it to `mgr.Config` for **both**
  the create and update branches, so they can never drift again.
- `StartService` tolerates `ERROR_SERVICE_ALREADY_RUNNING` (the
  /health poll remains the real success check).
- **Diagnosability:** the SCM step is now bracketed in
  `install.log` ("registering service … (create or update)…" →
  "service … registered"), "starting service…" precedes the
  start, and failures of the service-state read, stop,
  registration, start, and health steps are written to the log
  *before* being returned. `Logger.Line` now `Sync()`s the log
  file after every line, so the last line written always
  survives a kill.

**Tests.** `go test ./...` — **98 top-level tests pass, 0 fail**
(8 packages), `go vet` clean on linux/amd64 and windows/amd64,
`gofmt` clean, `-race` clean on installer/config/updater. New
coverage in `cmd/installer`:

- `TestServiceConfigForUpdatePath` — the regression test for the
  root cause: asserts the update-path config carries a real
  `SERVICE_WIN32_OWN_PROCESS` (not 0, not SERVICE_NO_CHANGE),
  automatic start, error-normal, and the quoted binary path.
- `TestQuoteServiceBinaryPath` — quoting, incl. idempotence.
- `TestInstallIdempotentSecondRun` — strengthened: asserts the
  re-run's SCM call sequence (1 stop, 2 registers, 2 starts
  across two runs) and two "install complete" log lines.
- `TestInstallRerunOverStoppedService` — the exact wreckage
  1.0.0 left on Yeti (service exists, stopped): no stop
  attempted, ends running with a complete log.
- `TestInstallWaitsThroughStopPending` — scripted
  StopPending→StopPending→Stopped drain must be fully consumed
  before the run proceeds (the old logic would have returned
  after the first StopPending).

**Artifacts** (`out/`, from `scripts/build-release.sh` — built,
signed with the project cert + DigiCert RFC 3161 timestamp,
fingerprint-verified against the updater's pin
`0E:C7:DE:56:…:3B:DF` by `tools/fpcheck`; embedded payloads
byte-identical to the standalone exes; `sha256sum -c` passes):

| Artifact | Size | SHA-256 |
|---|---|---|
| `Muse-Bridge-Setup-1.0.1.exe` | 22,615,280 bytes | `e11d331df43913cb5798976a0dc09a6e7c788f046704e3ea60b9ff99f7058c1c` |
| `muse-bridge-service.exe` | 8,209,648 bytes | `5d1f6d4ba279564a1162fcdf1206d9b068921163f3c7b48055f621a7036ee8fa` |
| `muse-bridge-companion.exe` | 7,639,792 bytes | `66eb875403262934984e16376dd6e352aa83ae6c53dab4078506900d1db0b0dc` |
| `SHA256SUMS.txt` | 276 bytes | lines for the three files above |

The stale `Muse-Bridge-Setup-1.0.0.exe` was removed from `out/`
(it remains available from the published v1.0.0 release).
**Not published**: no push, no tag, no GitHub release for 1.0.1 —
local artifacts only, per the brief. Token/audit preservation
behavior is unchanged (installer code paths untouched).

**Not verified (needs real Windows / Yeti).**

- The fixed re-run on a real machine: 1.0.1 installer over the
  live 1.0.0 install on Yeti — the exists branch against the
  real SCM is the one path no VM test can execute. This is also
  the natural recovery for Yeti's current state: run the 1.0.1
  installer (never re-run the 1.0.0 one), and it should end with
  the service running, health answering 1.0.1, companion
  launched, and a complete install.log.
- Everything still open from the 1.0.0 sections (step-5 live
  verification of all 16 methods once the tunnel allows, tray
  last-request line, WMI launches from a real service context,
  a live update cycle, SmartScreen behavior).

## 1.0.2 — Muse Bridge rebuild: companion console-window fix (2026-12-29)

A packaging-fix release on 1.0.1 (which was never published;
1.0.2 supersedes it and carries its installer re-run fix
unchanged). From the first live run on Yeti: launching
`muse-bridge-companion.exe` opened a **blank Windows Terminal
window** — title bar showing the companion's own path — that
stayed open for the life of the process. The companion is
designed to be tray-only and invisible.

**Root cause.** The companion exe was linked with Go's default
**console subsystem**. Read-back on the shipped 1.0.1 artifacts
(GNU `objdump -x`, before the fix): companion, service, and
installer all report `Subsystem 00000003 (Windows CUI)`. A
console-subsystem process launched in an interactive session
gets a console window allocated to it — hence the blank
Terminal. The service exe has the same subsystem but never
shows a window: the SCM runs it in session 0, which has no
interactive desktop.

**The fix.** `scripts/build-release.sh` now links the
companion — and only the companion — with
`-ldflags "-s -w -H windowsgui"`. The service keeps the console
subsystem (irrelevant under the SCM) and the installer keeps
it deliberately: it is a console tool whose output the user
reads. `-H windowsgui` changes console allocation only; the
tray icon, named-pipe server, and chrome/screen handling are
untouched code paths.

**No-console fallout audit.** With no console, anything the
companion wrote to stdout/stderr would silently vanish. The
audit of `cmd/companion` + `internal/companionapp` found no
runtime stdout use at all (the one `fmt.Println` is in
`tray_other.go`, a `!windows` dev stub). Three stderr
diagnostics existed, none of them user-facing UI, all of them
worth keeping somewhere:

- `main.go`: the fatal "could not create profile dir" error
  followed by `os.Exit(1)` — previously the companion's only
  early-failure signal, and with a console gone it would have
  left no trace anywhere.
- `autostart_windows.go`: three autostart-repair warnings.

All four now go through a new `logLine` helper
(`cmd/companion/log.go`) that appends timestamped lines to
**`companion.log`** in the data dir, next to the audit log;
a "companion starting, version …" line is logged on every
start. If the log file itself cannot be opened, the line
falls back to stderr (discarded by a GUI build, still useful
in console dev builds). One stderr write remains in the
companion's dependency graph: `internal/config`'s
config-parse warning. It is shared code — the service emits
it too, into session 0's void — and rerouting shared config
logging was left out of this packaging fix; noted here as the
known trade-off. Chrome spawning is unaffected: the companion
already spawned Chrome with nil stdio (output to nowhere),
and a GUI-subsystem parent changes nothing about the child.

**PE subsystem verification** (GNU `objdump -x` + `file` on
the final signed 1.0.2 artifacts):

| Exe | Subsystem read-back |
|---|---|
| `muse-bridge-companion.exe` | `00000002 (Windows GUI)` — `file`: "PE32+ executable (GUI)" |
| `muse-bridge-service.exe` | `00000003 (Windows CUI)` — unchanged |
| `Muse-Bridge-Setup-1.0.2.exe` | `00000003 (Windows CUI)` — unchanged |

The installer's embedded payloads are byte-identical to the
standalone signed exes (`cmp` clean), so the GUI-subsystem
companion is exactly what an install lays down.

**Tests.** `go test ./...` — **98 top-level tests pass,
0 fail** (same suite as 1.0.1; no tests added — the changed
code is `package main` glue with no test files, as before),
`go vet` clean on linux/amd64 and windows/amd64, `gofmt`
clean.

**Artifacts** (`out/`, from `scripts/build-release.sh` —
built, signed with the project cert + DigiCert RFC 3161
timestamp, fingerprint-verified against the updater's pin
`0E:C7:DE:56:…:3B:DF` by `tools/fpcheck`; `sha256sum -c`
passes):

| Artifact | Size | SHA-256 |
|---|---|---|
| `Muse-Bridge-Setup-1.0.2.exe` | 22,616,816 bytes | `56421e143fa1158b0e2bf8bd39333732aaf238d4347b624501ac8c241b0825d5` |
| `muse-bridge-service.exe` | 8,209,648 bytes | `c6c620a48372648a3ef6b585dd7525a073862c560a7169380d47aa5cecbfc19d` |
| `muse-bridge-companion.exe` | 7,641,328 bytes | `3d644316c87bee16bc97c481b3a86217c8a694e265e5883fa2f509e85b013577` |
| `SHA256SUMS.txt` | 276 bytes | lines for the three files above |

The stale `Muse-Bridge-Setup-1.0.1.exe` was removed from
`out/` (1.0.1 was never published; nothing is lost).
**Not published**: no push, no tag, no GitHub release for
1.0.2 — local artifacts only, per the brief. The intended
install path is 1.0.2 directly over the live 1.0.0 install
on Yeti, skipping 1.0.1 entirely.

**Not verified (needs real Windows / Yeti).**

- The visible fix itself: companion starts with **no** console
  or Terminal window, tray icon present, and a "companion
  starting" line appears in `companion.log`.
- The 1.0.1 installer fix against the real SCM, now exercised
  via the 1.0.2 installer over Yeti's live 1.0.0 install (the
  exists branch is still the one path no VM test can execute).
- Everything still open from the 1.0.0/1.0.1 sections (step-5
  live verification of all 16 methods once the tunnel allows,
  tray last-request line, WMI launches from a real service
  context, a live update cycle, SmartScreen behavior).

## 1.0.2 — the v1.0.2 release (2026-12-29)

**Published.** Kris approved the publish after installing
1.0.2 on Yeti (health verified locally: version 1.0.2, live,
storage ok — and that install was itself a re-run over the
live 1.0.0 install, so the 1.0.1 fix is proven against the
real SCM).

- **Source push:** main advanced from `d9c5817…` (v1.0.0) to
  **`57fba18827bce426bac095df8db70dc2f779ec42`** via the Git
  Data API (`tools/gh_api.py`; same route as v1.0.0). The tree
  (89 blobs) carries the 1.0.1 installer fix and the 1.0.2
  companion fix above — 12 files changed, 3 added
  (`cmd/companion/log.go`, `cmd/installer/serviceconfig.go`,
  `cmd/installer/serviceconfig_test.go`), the rest carried
  unchanged, LICENSE carried over. Scrub battery clean, same
  as v1.0.0: no `signing/`, no `.exe`, no pfx/password or
  token material anywhere in the set — verified again by
  reading the pushed tree back.
- **Tag:** `v1.0.2` created via `POST /git/refs` with the
  full commit SHA, pointing at `57fba18…`.
- **Release:** **Muse Bridge v1.0.2**, non-draft,
  non-prerelease, published 2026-12-30T02:45:05Z —
  https://github.com/mobiusbagel/muse-desktop/releases/tag/v1.0.2
  — notes summarize the 1.0.1 installer re-run fix and the
  1.0.2 windowless companion (1.0.1 was never published;
  1.0.2 supersedes it; 1.0.0 installs upgrade directly).
- **Assets:** not attached at publish time — uploading needs
  uploads.github.com, outside the PAT helper's scope (same
  as v1.0.0). The release is left ready for
  `Muse-Bridge-Setup-1.0.2.exe` (22,616,816 bytes) and
  `SHA256SUMS.txt` (276 bytes) from `out/`, attached via the
  release page. Fail-closed meanwhile, as with v1.0.0: the
  updater requires both assets and offers nothing without
  them.
- **CI, exercised and failed the same way as v1.0.0:** the
  tag push fired the Release workflow (run 52665328467);
  the version guard passed and the **Test step failed**, so
  Publish never ran and the release above is exactly as the
  API created it. Root cause, reproduced locally on the
  exact pushed file set: on a fresh checkout,
  `cmd/installer/payload.go`'s `//go:embed payload/*.exe`
  matches nothing — the payload exes are git-ignored and the
  placeholder files the payload.go comment describes were
  never committed — so `go vet ./...` fails to compile that
  package in CI while the suite passes on the build VM,
  where the staged exes exist. Fixing that (committing
  placeholder payload files the build script overwrites) is
  a known, separate piece of work; the local
  `scripts/build-release.sh` pipeline remains the release
  route until then.
- This section postdates the push and the release by
  minutes; it lands in a follow-up commit, as the v1.0.0
  milestone-4 section did.
