package config

import (
	"os"
	"path/filepath"
)

// Shared data directory resolution (milestone 3).
//
// The service runs as SYSTEM and the companion as the interactive
// user; os.UserConfigDir() resolves differently for the two
// accounts (the system profile vs the user's %APPDATA%), which
// would put the service's config/token/audit/status in a different
// folder from the one the companion reads and opens — the tray's
// last-request line would never move. The installer therefore pins
// ONE absolute data directory in a machine-wide location both
// processes can read, and DataDir() honors it deterministically:
//
//  1. $MUSE_BRIDGE_DATA_DIR — explicit override (dev, tests).
//  2. The installer's pin (HKLM\Software\Muse Bridge, value
//     "DataDir", on Windows; see datadir_windows.go).
//  3. <user config dir>/Muse Bridge — the 0.8.x location, kept as
//     the fallback for console/dev runs with no install.
//
// The pinned location itself is the installing user's existing
// %APPDATA%\Muse Bridge: the token, audit log and chrome-profile
// already live there and migrate in place (zero file moves), its
// per-user ACLs keep other users out, and SYSTEM can still read
// and write it. ProgramData was rejected: it would force a
// chrome-profile move (risking the profile's sign-ins) and is
// world-readable by default.
const (
	// RegistryKeyPath is the HKLM key the installer writes the
	// install pointers under and the daemon reads the data-dir
	// pin from.
	RegistryKeyPath = `Software\Muse Bridge`
	// RegistryDataDirValue names the pinned data directory.
	RegistryDataDirValue = "DataDir"
	// RegistryInstallDirValue names the install folder.
	RegistryInstallDirValue = "InstallDir"
	// RegistryVersionValue names the installed version.
	RegistryVersionValue = "Version"
)

// DataDir resolves the bridge data directory per the precedence
// documented above.
func DataDir() string {
	base, err := os.UserConfigDir()
	if err != nil {
		base = "."
	}
	return resolveDataDir(os.Getenv("MUSE_BRIDGE_DATA_DIR"), pinnedDataDir(), base)
}

// resolveDataDir is the pure precedence core of DataDir, split out
// so the policy is unit-testable without a registry or an
// environment.
func resolveDataDir(envValue, pinned, userConfigBase string) string {
	if envValue != "" {
		return envValue
	}
	if pinned != "" {
		return pinned
	}
	return filepath.Join(userConfigBase, "Muse Bridge")
}
