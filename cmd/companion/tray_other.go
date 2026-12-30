//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// trayDeps is what the tray (or its stand-in) needs from main.
type trayDeps struct {
	DataDir   string
	Version   string
	Connected func() bool
	OnQuit    func()
}

// runTray off Windows has no tray to show: it logs the state and
// blocks until a signal, so the pipe serve loop stays testable in
// development builds. The shipped companion is a Windows binary
// with the real tray (tray_windows.go).
func runTray(deps trayDeps) {
	fmt.Println("Muse Bridge companion running (no tray on this platform). Ctrl+C to stop.")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	if deps.OnQuit != nil {
		deps.OnQuit()
	}
}
