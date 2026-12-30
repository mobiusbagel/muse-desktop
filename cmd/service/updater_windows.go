//go:build windows

package main

import (
	"context"
	"os"
	"time"

	"musebridge/internal/audit"
	"musebridge/internal/bridge"
	"musebridge/internal/updater"
)

// startUpdater runs the self-update loop for the service's
// lifetime (REDESIGN axis 6): first check a minute after start
// (the bridge is up and answering by then), then daily. When a
// verified installer has been launched, the service closes its
// listeners and exits so the installer can stop the (already
// exiting) service, swap the exes, and start it again. Update
// events land in the audit log with method null, like 0.8.x's app
// events.
func startUpdater(app *app) {
	checker := &updater.Checker{
		CurrentVersion:  bridge.Version,
		DataDir:         app.dataDir,
		LaunchInstaller: updater.LaunchInstallerViaWMI,
		Audit: func(decision, outcome string, params map[string]any) {
			audit.AppendAudit(app.dataDir, audit.Entry{
				Method:   nil,
				Params:   params,
				Decision: decision,
				Outcome:  outcome,
			})
		},
	}
	go checker.RunLoop(context.Background(), time.Minute, 24*time.Hour, func() {
		// Give the audit write a moment to flush, then get out of
		// the installer's way.
		time.Sleep(2 * time.Second)
		app.listeners.CloseAll()
		os.Exit(0)
	})
}
