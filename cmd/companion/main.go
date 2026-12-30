// Command companion is the Muse Bridge session companion: the
// per-user process that owns screen.* and chrome.* (a Windows
// service session has no desktop) and shows the tray icon. It
// connects to the service over the named pipe defined in
// internal/companion and serves delegated calls from
// internal/companionapp. See REDESIGN.md, build-order step 3.
package main

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"musebridge/internal/bridge"
	"musebridge/internal/companion"
	"musebridge/internal/companionapp"
	"musebridge/internal/config"
)

func main() {
	dataDir := config.DataDir()
	profileDir := filepath.Join(dataDir, "chrome-profile")
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		// Fatal, and (GUI subsystem since 1.0.2) there is no
		// console to print it to: the log file is the only
		// place this can land.
		logLine(dataDir, "could not create profile dir %s: %v", profileDir, err)
		os.Exit(1)
	}
	logLine(dataDir, "companion starting, version %s", bridge.Version)

	chrome := companionapp.NewChromeControl(companionapp.ChromeDeps{
		ProfileDir:       profileDir,
		FindChrome:       companionapp.FindChrome,
		Spawn:            companionapp.SpawnProcess,
		HTTPRequest:      companionapp.HTTPJSONRequest,
		ConnectWebSocket: companionapp.ConnectWebSocket,
	})
	dispatcher := &companionapp.Dispatcher{
		Screen: &companionapp.ScreenService{
			Provider: companionapp.DefaultScreenProvider(),
			Scale:    companionapp.ScaleBilinear,
		},
		Chrome: chrome,
	}

	// Self-healing logon registration: the entry is verified (and
	// repaired if it points at a moved exe) on every start — the
	// 0.8.x lesson was that Run entries do not repoint themselves.
	ensureAutostart(dataDir)

	state := &connState{}
	go serveLoop(dispatcher.Handle, state)

	runTray(trayDeps{
		DataDir:   dataDir,
		Version:   bridge.Version,
		Connected: state.connected,
		OnQuit: func() {
			// Best effort: leave no controlled Chrome behind.
			_, _ = chrome.Close()
		},
	})
}

// connState is the pipe connection's liveness, shared between the
// serve loop and the tray.
type connState struct {
	up atomic.Bool
}

func (s *connState) connected() bool { return s.up.Load() }

// serveLoop keeps the companion attached to the service: dial,
// serve until the pipe drops, back off, redial. The service may
// start after the companion (logon vs boot ordering), and either
// side may restart independently — the loop absorbs both.
func serveLoop(handler companion.HandlerFunc, state *connState) {
	backoff := time.Second
	for {
		conn, err := companion.DialPipe(5 * time.Second)
		if err != nil {
			state.up.Store(false)
			time.Sleep(backoff)
			if backoff < 10*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = time.Second
		state.up.Store(true)
		companion.ServeConn(conn, handler) // blocks until the pipe drops
		state.up.Store(false)
		time.Sleep(time.Second)
	}
}
