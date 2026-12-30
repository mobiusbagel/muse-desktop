# Installing Muse Bridge 1.0.2 on Yeti (by hand)

One file, one elevated run. The installer does the whole
migration: it removes the old Electron Bridge (0.8.3), keeps its
data folder exactly where it is, and installs the Go rebuild —
a Windows service plus a per-user session companion.

**1.0.2 supersedes the 1.0.1 and 1.0.0 installers.** It carries
1.0.1's installer re-run fix and additionally fixes the
companion opening a blank console window (1.0.2 links it with
the Windows GUI subsystem — see BUILD_NOTES.md, "1.0.2").
Install 1.0.2 directly over whatever 1.0.x is present. Do
**not** re-run the 1.0.0 installer: it had a defect that made
every re-run fail at service registration and leave the
service stopped (root cause and fix: BUILD_NOTES.md, "1.0.1").
The 1.0.2 installer is safe to re-run over a running or
stopped 1.0.x install.

## 1. Get the installer

**`Muse-Bridge-Setup-1.0.2.exe`** — there is no GitHub release
for 1.0.2 yet; get the file directly from Vega (it lives in the
project's `out/` folder on her VM). The Setup file's SHA-256
must be:

```
56421e143fa1158b0e2bf8bd39333732aaf238d4347b624501ac8c241b0825d5  Muse-Bridge-Setup-1.0.2.exe
```

Optional check in PowerShell before running it:

```powershell
Get-FileHash .\Muse-Bridge-Setup-1.0.2.exe -Algorithm SHA256
```

## 2. Run it elevated

Right-click `Muse-Bridge-Setup-1.0.2.exe` → **Run as
administrator**, and approve the UAC prompt. Elevation is
required (it registers a Windows service and writes an HKLM
registry pin); a non-elevated run refuses with a clear message
and exit code 2 — nothing is changed.

**SmartScreen:** the installer is signed with the project's own
self-signed certificate (CN "Muse Desktop", the same cert
0.8.x used, already trusted on Yeti from the one-time install
back then). If Windows still shows "Windows protected your PC"
for this binary, click **More info → Run anyway**.

## 3. What it does, in order

1. Finds your existing data folder (`%APPDATA%\Muse Bridge`)
   and pins it in `HKLM\Software\Muse Bridge` so the service
   (SYSTEM account) and the companion (your account) read the
   **same** folder. Your bridge token, audit log, and Chrome
   profile in that folder are **never touched** — the token
   stays the same, so Vega's side reconnects with no handoff.
2. Stops and removes the old Electron Bridge: kills the app,
   runs its NSIS uninstaller silently, and cleans up what that
   uninstaller never knew about (old logon Run values, the
   `ai.muse.desktop` uninstall key, old shortcuts, the old
   install folder under `%LOCALAPPDATA%\Programs\Muse`).
3. Writes `muse-bridge-service.exe` and
   `muse-bridge-companion.exe` to `C:\Program Files\Muse Bridge`.
4. Registers the **MuseBridge** Windows service (auto-start)
   and starts it.
5. Writes the companion's logon Run entry in your user hive
   and, because you're installing from your own session,
   relaunches the companion immediately through WMI (otherwise
   it would start at your next logon).
6. Polls the bridge health endpoint for up to 20 s before
   declaring success.

Every step is logged to `%APPDATA%\Muse Bridge\install.log`;
the installer prints that path when it finishes. Re-running
the 1.0.2 installer is safe — it is fully idempotent (the
re-run fix landed in 1.0.1 and is carried unchanged; the
1.0.0 installer's re-run was not — see the note at the top),
and a re-run is also how a manual update installs.
If a run ever fails, the log records the failing step and the
error itself, including at the service-registration step.

On first start, the service seeds `config.toml` in the data
folder from the old app's `settings.json` (assistant folder —
`E:\Kris\Desktop\Muse` — and remote-access carry over). An
existing `config.toml` is never overwritten.

## 4. What success looks like

- The installer finishes and names the `install.log` path.
- **Services** (`services.msc`) shows **MuseBridge** —
  Status: **Running**, Startup Type: **Automatic**.
- The **Muse Bridge tray icon** is present; its status shows
  the service up, and a "last request received at" line (it
  starts empty and moves the first time a request lands).
  The companion opens **no window** — no console, no Terminal;
  tray only (fixed in 1.0.2). Its startup diagnostics go to
  `%APPDATA%\Muse Bridge\companion.log`, which gains a
  "companion starting" line on each launch.
- In a browser on Yeti, **http://127.0.0.1:47631/health**
  returns exactly:

  ```json
  {"app":"Muse Bridge","version":"1.0.2","bridge":"live","storage":"ok"}
  ```

- `%APPDATA%\Muse Bridge` still holds your token file, audit
  log, and `chrome-profile` from 0.8.3 — same files, same
  folder, nothing re-created.

## 5. Post-install verification (the step-5 live pass)

Run once the Tailscale tunnel between Vega and Yeti allows —
this is Vega's checklist, executed from her side, with the two
on-Yeti glances marked:

- [ ] `GET /health` over the tailnet answers 1.0.2 (not just
      loopback).
- [ ] All **16 RPC methods** answer with the existing token:
      `fs.list`, `fs.read`, `fs.write`, `shell.run`,
      `screen.capture`, `screen.list`, `chrome.launch`,
      `chrome.status`, `chrome.tabs`, `chrome.navigate`,
      `chrome.snapshot`, `chrome.click`, `chrome.press`,
      `chrome.type`, `chrome.close`, `chrome.eval`.
- [ ] `shell.run` executes under the config's allow rule with
      **no prompt** (1.0 has no prompts — config only), and the
      call lands in the audit log.
- [ ] `chrome.eval` refuses a script that is not on the
      config's exact-script allowlist.
- [ ] *(on Yeti)* The tray's **last request received at** line
      advances as the calls above land — the outage diagnostic
      working as designed.
- [ ] The dedicated Chrome profile opens with its **existing
      sign-ins intact** (the profile was adopted in place, never
      moved).
- [ ] `screen.capture` returns a real screenshot;
      `screen.list` enumerates the displays.
- [ ] The seeded `config.toml` points at
      `E:\Kris\Desktop\Muse` as the assistant folder, and
      `fs.list` on `Shared` works against it.
- [ ] The audit log continues in the same file (pre-1.0 lines
      still present above the new ones).
- [ ] The service's first self-update check (~1 minute after
      start, then daily) is a no-op — the newest published
      release is v1.0.0, which is older than the running 1.0.2,
      so nothing is offered or launched.
- [ ] Tailscale listener: with remote access on, the service
      binds Yeti's tailnet address on port 47631 as well as
      loopback, and rebinds by itself if Tailscale restarts.
