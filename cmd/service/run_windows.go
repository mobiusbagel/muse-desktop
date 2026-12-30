//go:build windows

package main

import (
	"fmt"
	"os"
	"os/signal"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// ServiceName is the Windows service name; DisplayName is what
// Services shows.
const (
	ServiceName = "MuseBridge"
	DisplayName = "Muse Bridge"
)

// platformCommand handles install/uninstall/start/stop/console
// subcommands. Returns true when the command was handled (main
// should exit).
func platformCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "install":
		must(runMgr("install"))
	case "uninstall":
		must(runMgr("uninstall"))
	case "start":
		must(runMgr("start"))
	case "stop":
		must(runMgr("stop"))
	case "console":
		app, err := buildApp()
		must(err)
		runConsole(app)
	default:
		return false
	}
	return true
}

func must(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "[service] %v\n", err)
		os.Exit(1)
	}
}

func runMgr(action string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	switch action {
	case "install":
		s, err := m.CreateService(ServiceName, exe, mgr.Config{
			DisplayName: DisplayName,
			Description: "Muse Bridge daemon: permission-configured file, shell, screen and Chrome tools for Muse over loopback and Tailscale.",
			StartType:   mgr.StartAutomatic,
		})
		if err != nil {
			return err
		}
		defer s.Close()
		fmt.Println("service installed:", ServiceName)
	case "uninstall":
		s, err := m.OpenService(ServiceName)
		if err != nil {
			return err
		}
		defer s.Close()
		if _, err := s.Control(svc.Stop); err == nil {
			// Give it a moment to stop before deletion.
			time.Sleep(500 * time.Millisecond)
		}
		if err := s.Delete(); err != nil {
			return err
		}
		fmt.Println("service removed:", ServiceName)
	case "start":
		s, err := m.OpenService(ServiceName)
		if err != nil {
			return err
		}
		defer s.Close()
		return s.Start()
	case "stop":
		s, err := m.OpenService(ServiceName)
		if err != nil {
			return err
		}
		defer s.Close()
		_, err = s.Control(svc.Stop)
		return err
	}
	return nil
}

// runService runs under the Service Control Manager when Windows
// started us as a service, and as a console app otherwise.
func runService(app *app) {
	isService, err := svc.IsWindowsService()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[service] could not determine session: %v\n", err)
		os.Exit(1)
	}
	if isService {
		if err := svc.Run(ServiceName, &serviceHandler{app: app}); err != nil {
			fmt.Fprintf(os.Stderr, "[service] svc.Run failed: %v\n", err)
			os.Exit(1)
		}
		return
	}
	runConsole(app)
}

func runConsole(app *app) {
	app.listeners.Start(app.remoteAccess)
	fmt.Println("Muse Bridge running (console mode). Ctrl+C to stop.")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig
	app.listeners.CloseAll()
}

type serviceHandler struct {
	app *app
}

func (h *serviceHandler) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}
	h.app.listeners.Start(h.app.remoteAccess)
	changes <- svc.Status{State: svc.Running, Accepts: accepted}
	for req := range r {
		switch req.Cmd {
		case svc.Interrogate:
			changes <- req.CurrentStatus
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending}
			h.app.listeners.CloseAll()
			changes <- svc.Status{State: svc.Stopped}
			return false, 0
		}
	}
	return false, 0
}
