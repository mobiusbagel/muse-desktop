// First-run userData migration (0.8.0 rename).
//
// The app was renamed Muse -> Muse Bridge, and its userData folder
// moved with it: %APPDATA%\Muse -> %APPDATA%\Muse Bridge. Everything
// that makes an install *this* install lives in userData — settings
// (assistant folder choice, remote access), the permission policy
// (including remembered shell commands), the bridge token, the audit
// log, and the dedicated Chrome profile — so the first 0.8.0 run
// copies those across from the old folder before anything reads them.
//
// Rules:
//   - Copy, never move: the old folder stays exactly as it was, as a
//     fallback. Deleting the user's old data unprompted is not this
//     module's call.
//   - Only what is missing: an item that already exists in the new
//     folder is never overwritten. A second run (or a run after the
//     user has already used 0.8.0) therefore copies nothing.
//   - Best effort per item: one unreadable file must not block the
//     rest, or the app start. Failures are reported in the result
//     and logged by the caller; the app then falls back to its
//     normal first-run defaults for whatever did not arrive.
//
// Electron-free and synchronous (it runs before other init reads
// userData): the caller passes both paths.
'use strict';

const fs = require('fs');
const path = require('path');

// Files copied across. moves.log and updates/ ride along with the
// brief's five: the move history is the folder's record, and
// updates/ holds the apply log + pending/confirmed markers the
// updater's safety net judges at boot — losing them mid-hop would
// orphan the rollback offer.
const MIGRATION_FILES = [
  'settings.json',
  'permissions.json',
  'bridge-token.txt',
  'bridge-audit.log',
  'moves.log',
];
const MIGRATION_DIRS = ['chrome-profile', 'updates'];

// Copy the known userData items from oldDir to newDir, skipping
// anything already present in newDir or absent in oldDir.
// Returns { copied: [name], skipped: [name], failed: [{name, error}] }.
function migrateUserData(oldDir, newDir) {
  const result = { copied: [], skipped: [], failed: [] };
  if (!oldDir || !newDir || oldDir === newDir) return result;
  let oldExists = false;
  try {
    oldExists = fs.statSync(oldDir).isDirectory();
  } catch {
    oldExists = false;
  }
  if (!oldExists) return result;

  const copyOne = (name, isDir) => {
    const from = path.join(oldDir, name);
    const to = path.join(newDir, name);
    if (!fs.existsSync(from)) return; // nothing to migrate; not a skip
    if (fs.existsSync(to)) {
      result.skipped.push(name);
      return;
    }
    try {
      fs.mkdirSync(newDir, { recursive: true });
      if (isDir) {
        fs.cpSync(from, to, { recursive: true, errorOnExist: true });
      } else {
        fs.copyFileSync(from, to, fs.constants.COPYFILE_EXCL);
      }
      result.copied.push(name);
    } catch (err) {
      result.failed.push({ name, error: err.message });
    }
  };

  for (const name of MIGRATION_FILES) copyOne(name, false);
  for (const name of MIGRATION_DIRS) copyOne(name, true);
  return result;
}

module.exports = { migrateUserData, MIGRATION_FILES, MIGRATION_DIRS };
