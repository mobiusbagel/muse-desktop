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
