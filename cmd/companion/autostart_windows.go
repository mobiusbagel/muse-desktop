//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows/registry"
)

// Logon autostart for the companion: a per-user Run entry,
// verified on every start. Chosen over a scheduled task or a
// service-side launcher because the companion must run in the
// interactive session, unelevated, as the user — exactly what a
// Run entry does. The step-4 installer will create the same
// entry; the companion's verify-and-repair keeps it true when
// the exe moves (portable swaps, version folders).
const (
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = "Muse Bridge Companion"
)

func ensureAutostart(dataDir string) {
	exe, err := os.Executable()
	if err != nil {
		logLine(dataDir, "autostart: no exe path: %v", err)
		return
	}
	want := `"` + exe + `"`
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		logLine(dataDir, "autostart: open Run key: %v", err)
		return
	}
	defer key.Close()
	current, _, err := key.GetStringValue(runValueName)
	if err == nil && current == want {
		return // already correct — the common case, stay silent
	}
	if err := key.SetStringValue(runValueName, want); err != nil {
		logLine(dataDir, "autostart: set Run value: %v", err)
	}
}
