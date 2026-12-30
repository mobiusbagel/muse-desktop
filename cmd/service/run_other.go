//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

// platformCommand handles no subcommands off Windows (development
// builds only; the shipped target is Windows).
func platformCommand(_ []string) bool { return false }

// runService runs in the foreground until a signal arrives.
func runService(app *app) {
	app.listeners.Start(app.remoteAccess)
	fmt.Println("Muse Bridge running (console mode, non-Windows dev build).")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	app.listeners.CloseAll()
}
