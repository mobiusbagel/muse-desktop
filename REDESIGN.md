# Muse Bridge — Redesign (started 2026-12-29)

Kris's direction: remove and completely rebuild the Muse Bridge, **redesign first, then build**. This file is the design record; nothing gets built until the design is settled here.

## Starting point: 0.8.3 (what exists today)

- Electron app ("Muse Bridge", appId `ai.muse.desktop`), tray-only, installed at `%LOCALAPPDATA%\Programs\Muse` on Yeti.
- 16 RPC methods: `fs.list`, `fs.read`, `fs.write`, `shell.run`, `screen.capture`, `screen.list`, `chrome.launch`, `chrome.status`, `chrome.close`, `chrome.tabs`, `chrome.navigate`, `chrome.snapshot`, `chrome.click`, `chrome.press`, `chrome.type`, `chrome.eval`.
- Transport: HTTP on Yeti's Tailscale address, port 47631; token auth (`X-Bridge-Token`); Vega reaches it only through the runtime tunnel proxy (port 3130 swap).
- Permissions model: per-capability Ask / Always allow in Settings; `shell.run` has Kris's blanket always-allow toggle (Settings-only); `chrome.eval` exact-script allowlist only. All calls audit-logged on the PC.
- Dedicated Chrome profile under the app's userData (Kris-seat tooling, NOT Petra's named Chrome profile).
- Signed updater (self-signed cert pinned in the app), GitHub releases on `mobiusbagel/muse-desktop` as hosting only; the app is personal-only, never publicly distributed.
- Start-at-logon; Tailscale auto-rebind polling (15 s).

## Lessons the redesign must not relearn

- Installer/updater child processes die with the app's process tree — external launches need WMI or an equivalent outside parent (0.8.3 fix).
- Logon Run entries do not repoint themselves on install-path changes; the app must verify its own registration.
- Token custody: the Secure Vault surrogate swap does NOT work over the Tailscale tunnel proxy; the helper reads a local token file on Vega's VM by Kris's explicit direction. Any redesign keeps this constraint unless the transport changes.
- `chrome.snapshot` text caps at 20,000 chars and concatenates panes; long-page reads go through `chrome.eval` + `document.body.innerText`. Snapshot also returns empty when the dedicated Chrome window is minimized.
- `fs.write` is text-only; binary transfer is base64 parts + shell decode (≤3 MB raw per part, decode parts separately, never concatenate base64 first).
- Interactive `shell.run` through the current stack caps ~120 s; long PC work runs detached with logs in Shared.
- The tunnel is a single point of failure outside the app's control (2026-12-29 outage: daemon healthy, tunnel dead ~17 h and counting at design start). The app cannot fix the tunnel, but the design can make outages more diagnosable (e.g., a local status surface that distinguishes "daemon down" from "daemon fine, tunnel dead").

## Design axes (to settle with Kris, one at a time)

1. **Form factor / stack** — DECIDED 2026-12-29: **slim native daemon**, single executable, minimal UI. Not Electron.
2. **Capability set** — DECIDED 2026-12-29: **keep all 16 methods**, split across two processes: the service owns files/shell; a small per-user **session companion** owns `screen.*` and `chrome.*` (a Windows service session cannot see the desktop or drive Chrome).
3. **Transport & identity** — DECIDED 2026-12-29: **same transport** (Tailscale bind, port 47631, token header, token file on Vega's VM) **plus built-in outage diagnostics**: companion-visible "last request received at" timestamp and a small daemon-side connection log, so an outage can be localized (daemon vs tunnel) at a glance. No backup transport.
4. **Permissions model** — DECIDED 2026-12-29 (Kris, over Vega's lean): **no prompts at all.** Every capability is pre-set allow or deny in a config the daemon reads; nothing asks in the moment. The audit log still records every call. Consequences: the config file + the token are the whole security boundary; the old blanket-shell toggle is moot (shell is simply "allow" in config, consistent with Kris's 2026-12-15 direction); `chrome.eval` keeps its exact-script allowlist, now expressed as allowlist entries in the config instead of prompt-remembering.
5. **UI footprint** — DECIDED 2026-12-29: **tray icon only** (companion): live status incl. last-request-received timestamp, menu items to open the config file and the audit log. Config is a plain editable file; no settings window.
6. **Install/update** — DECIDED 2026-12-29: **installer + signed self-updater** (same trust model as 0.8.x: release repo hosting, SHA-256 + pinned-certificate verification), with the process-tree lesson designed in from the start.

## Decisions

- 2026-12-29: Form factor = slim native daemon, single-exe, minimal UI (Kris picked Vega's lean over an Electron rebuild).
- 2026-12-29: Capability set = all 16 RPC methods kept; service + session companion split (companion owns screen.* and chrome.*).
- 2026-12-29: Transport unchanged (Tailscale + token, port 47631) + built-in outage diagnostics (last-request timestamp in the companion, daemon connection log).
- 2026-12-29: Permissions = config-only, NO prompts. Per-capability allow/deny in config; chrome.eval keeps an exact-script allowlist in config; audit log on everything.
- 2026-12-29: UI = tray icon (companion) with status + last-request time; menu opens config and audit log; config is a plain file.
- 2026-12-29: Install/update = installer + signed self-updater (pinned cert, hash-verified), WMI-style external launch designed in.

## Design summary (as decided 2026-12-29)

**Muse Bridge, rebuilt**: a slim native daemon in two parts.

- **Service** (Windows service, starts at boot, no desktop): HTTP listener on the Tailscale address + loopback, port 47631, token auth. Owns `fs.list`, `fs.read`, `fs.write`, `shell.run`. Reads a plain-file config for per-capability allow/deny; writes the audit log and a connection log (every request timestamped — the outage diagnostic).
- **Session companion** (per-user, autostart at logon): owns `screen.*` and all `chrome.*` against the dedicated Chrome profile; shows the tray icon with live status (service up/down, last request received at) and menu items to open the config and the audit log. Service↔companion talk over a local named pipe.
- **Permissions**: config-only, no prompts anywhere. `chrome.eval` gated by an exact-script allowlist stored in the config. Audit log records every call and its allow/deny outcome.
- **Install/update**: one installer registers the service + companion and **uninstalls the old Electron Bridge**; self-updater pulls signed releases (SHA-256 + pinned cert fingerprint, same cert as 0.8.x), swaps the exe, restarts the service. **Migration**: the installer preserves the existing Bridge token and audit log from `%APPDATA%\Muse Bridge`, so Vega's helper keeps working with no token handoff.
- **Versioning**: new codebase, version restarts at **1.0.0**; product name stays "Muse Bridge".

## Implementation choices (Vega's, unless Kris objects)

- **Language: Go** — single static exe for both parts, first-class Windows service support, cross-compiles from Vega's Linux VM, no runtime to install on Yeti.
- Chrome control via the DevTools protocol directly (what the Electron build effectively did through Electron's debugger APIs).
- Config format: a small hand-editable text format (TOML), commented, with the shipped default = today's effective state (shell allow, eval allowlist, everything else allow except as Kris sets).

## Approval

- 2026-12-29 19:34 CST: **Design approved by Kris — build started.**

## Build order (after Kris approves the design)

1. ✅ DONE (2026-12-29, milestone 1): Electron tree preserved in a `legacy-electron/` subfolder (copied, originals still at root pending a later cleanup call); new Go tree scaffolded in place (module `musebridge`, `cmd/` + `internal/`). Branch-based archival was replaced by the subfolder per the build assignment.
2. ✅ DONE (2026-12-29, milestone 1): Service core complete — listener + Tailscale auto-rebind, token auth, TOML config (allow/deny + eval allowlist), audit + connection logs + status snapshot, fs + shell methods with 0.8.3 semantics, Windows service wrapper; `go vet` clean (linux + windows), unit tests green, windows/amd64 service exe cross-compiled (7,302,656 bytes). Detail: BUILD_NOTES.md "1.0.0 — milestone 1".
3. ✅ DONE (2026-12-29, milestone 2): Session companion complete — named-pipe transport (service listens, companion dials; protocol types unchanged), GDI screen capture/list, full Chrome DevTools control of the dedicated profile (adopts the 0.8.x profile in place), raw-Win32 tray with service status + last-request time and config/audit menu items, self-verifying Run-entry autostart; `go vet` clean (linux + windows), tests green incl. a fake-CDP controller suite, windows/amd64 companion exe cross-compiled (7,630,848 bytes). Detail: BUILD_NOTES.md "1.0.0 — milestone 2". One integration risk flagged there for step 4: the installer must pin a single shared data dir for service and companion (a SYSTEM-account service resolves DataDir to the system profile, not the user's %APPDATA%).
4. ✅ DONE (2026-12-29, milestone 3): Installer + self-updater complete — shared data dir pinned via `HKLM\Software\Muse Bridge` (both processes resolve it through `config.DataDir()`); single-file Go installer (`cmd/installer`, embeds both exes) removes the Electron Bridge, preserves token/audit in place, seeds config from legacy settings, registers the service + companion Run entry; service-side updater (`internal/updater`) ports the 0.8.x fail-closed contract (SHA256SUMS + pinned signer fingerprint `0E:C7:DE:56:…:3B:DF`, WMI launch) with the new asset name `Muse-Bridge-Setup-<version>.exe`. All three exes are really signed from this VM (osslsigncode + DigiCert timestamp) and fingerprint-verified; installer cross-compiled to `out/Muse-Bridge-Setup-1.0.0.exe` (22,609,136 bytes). Detail: BUILD_NOTES.md "1.0.0 — milestone 3".
5. ◐ RELEASE HALF DONE (2026-12-29, milestone 4): v1.0.0 published — main at commit `d9c58173cf1032031f21b0577ad132e7fe507690` (Go tree pushed via the Git Data API, `signing/` never tracked, secret scrub clean), tag `v1.0.0`, non-draft release at https://github.com/mobiusbagel/muse-desktop/releases/tag/v1.0.0 with the 1.0.0 notes; `.github/workflows/release.yml` rewritten as the Go pipeline; `INSTALL-1.0.md` written (by-hand install steps + the §5 verification checklist). **One blocked step:** the release carries no assets yet — uploading `Muse-Bridge-Setup-1.0.0.exe` + `SHA256SUMS.txt` needs uploads.github.com, outside the PAT helper's api.github.com-only scope; attach them via the release page's Edit UI (exact steps in BUILD_NOTES.md milestone 4). Fail-closed meanwhile: the 1.0 updater rejects asset-less releases, and 0.8.3's updater can't see the new asset names. STILL OPEN: Kris installs on Yeti by hand (tunnel still down); live-verify all 16 methods once the tunnel allows.
