// Command service is the Muse Bridge daemon: the Windows service
// that owns fs.list / fs.read / fs.write / shell.run and the HTTP
// transport the companion and Vega talk to. See REDESIGN.md.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"musebridge/internal/audit"
	"musebridge/internal/auth"
	"musebridge/internal/bridge"
	"musebridge/internal/companion"
	"musebridge/internal/config"
	"musebridge/internal/rpc"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println("Muse Bridge " + bridge.Version)
		return
	}
	if handled := platformCommand(os.Args[1:]); handled {
		return
	}

	app, err := buildApp()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[service] startup failed: %v\n", err)
		os.Exit(1)
	}
	startUpdater(app)
	runService(app)
}

type app struct {
	listeners    *bridge.Listeners
	remoteAccess bool
	dataDir      string
}

func buildApp() (*app, error) {
	dataDir := config.DataDir()
	cfg, err := config.LoadStartup(dataDir)
	if err != nil {
		return nil, err
	}
	token, err := auth.EnsureToken(dataDir)
	if err != nil {
		return nil, err
	}
	ensureAssistantFolder(cfg.AssistantFolder)

	status := &audit.Status{}
	// The companion pipe: the session companion attaches here and
	// receives screen.*/chrome.* calls. Until one connects, the
	// pipe client answers exactly like companion.Null (milestone 1
	// behavior), so fs/shell never depend on the companion running.
	pipeClient := companion.NewPipeClient()
	go companion.StartServer(pipeClient)
	rpcHandler := &rpc.Handler{
		DataDir:         dataDir,
		AssistantFolder: cfg.AssistantFolder,
		Companion:       pipeClient,
	}
	handler := bridge.New(bridge.Deps{
		Token: func() string { return token },
		HandleRPC: func(method string, params map[string]any) (any, error) {
			return rpcHandler.Handle(method, params)
		},
		StorageInfo: func() (map[string]any, error) {
			return bridge.StorageInfo(cfg.AssistantFolder), nil
		},
		OnAuthFailure: func() {
			audit.AppendAudit(dataDir, audit.Entry{
				Method:   nil,
				Params:   map[string]any{},
				Decision: "auth-rejected",
				Outcome:  "refused",
				Error:    "unauthorized",
			})
		},
		DataDir: dataDir,
		Status:  status,
	})
	return &app{
		listeners:    bridge.NewListeners(handler, dataDir),
		remoteAccess: cfg.RemoteAccess,
		dataDir:      dataDir,
	}, nil
}

// ensureAssistantFolder creates the assistant folder and its
// Workspace/Shared subfolders where missing (0.8.x startup
// behavior, minus the legacy lowercase-rename normalization).
func ensureAssistantFolder(root string) {
	_ = os.MkdirAll(root, 0o755)
	for _, sub := range []string{"Workspace", "Shared"} {
		_ = os.MkdirAll(filepath.Join(root, sub), 0o755)
	}
}
