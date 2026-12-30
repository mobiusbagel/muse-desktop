package companionapp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Chrome control for the session companion (chrome.*), ported
// from 0.8.x chromeControl.js: drive a DEDICATED Google Chrome
// profile over the Chrome DevTools Protocol. The two standing
// rules carry over: the controlled window stays VISIBLE (never
// headless), and the debug endpoint is loopback-only, always.
//
// The profile lives at <data dir>/chrome-profile — the same
// folder the Electron build used under %APPDATA%\Muse Bridge, so
// the 1.0 companion adopts the existing profile, sign-ins and all.
//
// Transport is injected (process spawn, loopback HTTP, WebSocket)
// so the controller's logic is testable off Windows; cdp.go and
// chrome_windows.go wire the real ones.

const (
	DefaultLaunchWaitMs     = 20_000
	DefaultNavigateWaitMs   = 20_000
	DefaultCommandTimeoutMs = 30_000
	PortPollIntervalMs      = 200
	chromeNotFoundMessage   = "Google Chrome was not found in its standard install locations on this PC."
	chromeLaunchFailMessage = "Chrome did not report a DevTools port in time. If a Chrome window for the dedicated profile is already open without debugging, close it and retry."
	connectionClosedMessage = "The connection to Chrome closed."
	devtoolsNoWSMessage     = "Chrome did not offer a DevTools websocket."
	attachRefusedMessage    = "Chrome refused the tab attach."
	snapshotNoReturnMessage = "The page did not return a snapshot."
	pageScriptFailPrefix    = "Page script failed: "
	elementGoneSuffix       = " is not on the page anymore — take a fresh chrome.snapshot."
	browserCloseRaceMs      = 2_000
	childKillGraceMs        = 300
)

// WSSocket is the minimal WebSocket surface the controller needs.
type WSSocket interface {
	Send(text string) error
	OnMessage(fn func(text string))
	OnClose(fn func())
	Close() error
}

// Process is a spawned Chrome process.
type Process interface {
	// Done closes when the process exits.
	Done() <-chan struct{}
	Kill() error
}

// ChromeDeps injects the OS pieces of Chrome control.
type ChromeDeps struct {
	ProfileDir       string
	FindChrome       func() string
	Spawn            func(exe string, args []string) (Process, error)
	HTTPRequest      func(url string) (map[string]any, error)
	ConnectWebSocket func(url string) (WSSocket, error)

	LaunchWaitMs       int
	NavigateWaitMs     int
	CommandTimeoutMs   int
	PortPollIntervalMs int
}

// BuildLaunchArgs ports buildLaunchArgs. The argument set is the
// security posture, built in one place and never ad hoc:
// dedicated profile only, loopback debugging, OS-assigned port,
// and no --headless, ever.
func BuildLaunchArgs(profileDir, url string, hasURL bool) []string {
	args := []string{
		"--user-data-dir=" + profileDir,
		"--remote-debugging-address=127.0.0.1",
		"--remote-debugging-port=0",
		"--no-first-run",
		"--no-default-browser-check",
	}
	if hasURL {
		args = append(args, url)
	}
	return args
}

// ParseDevToolsActivePort ports parseDevToolsActivePort:
// line 1 = port, line 2 = browser WS path.
func ParseDevToolsActivePort(text string) (port int, browserPath string, ok bool) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 {
		return 0, "", false
	}
	p, err := strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil || p <= 0 || p > 65535 {
		return 0, "", false
	}
	if len(lines) > 1 {
		browserPath = strings.TrimRight(lines[1], "\r")
	}
	return p, browserPath, true
}

type targetInfo struct {
	TargetID string
	URL      string
	Title    string
}

type cdpOutcome struct {
	result json.RawMessage
	err    error
}

type pendingCall struct {
	method string
	ch     chan cdpOutcome
}

type cdpMessage struct {
	ID        int             `json:"id"`
	Method    string          `json:"method"`
	SessionID string          `json:"sessionId"`
	Params    json.RawMessage `json:"params"`
	Result    json.RawMessage `json:"result"`
	Error     *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// ChromeControl is the CDP controller. All methods mirror the
// 0.8.x controller's contract (see the method table in
// chromeControl.js's header).
type ChromeControl struct {
	profileDir       string
	findChrome       func() string
	spawn            func(exe string, args []string) (Process, error)
	httpRequest      func(url string) (map[string]any, error)
	connectWebSocket func(url string) (WSSocket, error)

	launchWait       time.Duration
	navigateWait     time.Duration
	commandTimeout   time.Duration
	portPollInterval time.Duration

	mu             sync.Mutex
	child          Process
	childExited    bool
	port           int
	chromeVersion  string
	ws             WSSocket
	nextID         int
	pending        map[int]*pendingCall
	sessions       map[string]string // targetId -> sessionId
	loadWaiters    map[string][]chan struct{}
	activeTargetID string
}

// NewChromeControl builds a controller from injected deps,
// applying 0.8.x's default timeouts for any left at zero.
func NewChromeControl(deps ChromeDeps) *ChromeControl {
	c := &ChromeControl{
		profileDir:       deps.ProfileDir,
		findChrome:       deps.FindChrome,
		spawn:            deps.Spawn,
		httpRequest:      deps.HTTPRequest,
		connectWebSocket: deps.ConnectWebSocket,
		launchWait:       msOr(deps.LaunchWaitMs, DefaultLaunchWaitMs),
		navigateWait:     msOr(deps.NavigateWaitMs, DefaultNavigateWaitMs),
		commandTimeout:   msOr(deps.CommandTimeoutMs, DefaultCommandTimeoutMs),
		portPollInterval: msOr(deps.PortPollIntervalMs, PortPollIntervalMs),
		nextID:           1,
		pending:          map[int]*pendingCall{},
		sessions:         map[string]string{},
		loadWaiters:      map[string][]chan struct{}{},
	}
	return c
}

func msOr(v, def int) time.Duration {
	if v <= 0 {
		return time.Duration(def) * time.Millisecond
	}
	return time.Duration(v) * time.Millisecond
}

func (c *ChromeControl) portFilePath() string {
	return filepath.Join(c.profileDir, "DevToolsActivePort")
}

func (c *ChromeControl) readPortFileRaw() (string, bool) {
	data, err := os.ReadFile(c.portFilePath())
	if err != nil {
		return "", false
	}
	return string(data), true
}

func (c *ChromeControl) clearConnectionLocked() {
	for id, p := range c.pending {
		delete(c.pending, id)
		p.ch <- cdpOutcome{err: toolErr("tool_failed", connectionClosedMessage)}
	}
	c.sessions = map[string]string{}
	c.loadWaiters = map[string][]chan struct{}{}
	c.ws = nil
	c.port = 0
	c.activeTargetID = ""
}

func (c *ChromeControl) routeMessage(raw string) {
	var msg cdpMessage
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		return
	}
	c.mu.Lock()
	if msg.ID != 0 {
		if p, ok := c.pending[msg.ID]; ok {
			delete(c.pending, msg.ID)
			c.mu.Unlock()
			if msg.Error != nil {
				text := msg.Error.Message
				if text == "" {
					text = "unknown"
				}
				p.ch <- cdpOutcome{err: toolErr("tool_failed", fmt.Sprintf("Chrome DevTools error on %s: %s", p.method, text))}
			} else {
				p.ch <- cdpOutcome{result: msg.Result}
			}
			return
		}
	}
	switch msg.Method {
	case "Page.loadEventFired":
		if msg.SessionID != "" {
			waiters := c.loadWaiters[msg.SessionID]
			delete(c.loadWaiters, msg.SessionID)
			c.mu.Unlock()
			for _, ch := range waiters {
				close(ch)
			}
			return
		}
	case "Target.targetDestroyed":
		var params struct {
			TargetID string `json:"targetId"`
		}
		_ = json.Unmarshal(msg.Params, &params)
		if params.TargetID != "" {
			delete(c.sessions, params.TargetID)
			if c.activeTargetID == params.TargetID {
				c.activeTargetID = ""
			}
		}
	}
	c.mu.Unlock()
}

// send issues one CDP command and waits for its response.
func (c *ChromeControl) send(method string, params any, sessionID string, timeout time.Duration) (json.RawMessage, error) {
	c.mu.Lock()
	ws := c.ws
	if ws == nil {
		c.mu.Unlock()
		return nil, notRunning()
	}
	id := c.nextID
	c.nextID++
	p := &pendingCall{method: method, ch: make(chan cdpOutcome, 1)}
	c.pending[id] = p
	c.mu.Unlock()

	payload := map[string]any{"id": id, "method": method, "params": params}
	if sessionID != "" {
		payload["sessionId"] = sessionID
	}
	data, _ := json.Marshal(payload)
	if err := ws.Send(string(data)); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, toolErr("tool_failed", fmt.Sprintf("Could not send %s to Chrome: %s", method, err.Error()))
	}
	select {
	case out := <-p.ch:
		return out.result, out.err
	case <-time.After(timeout):
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, toolErr("tool_failed", fmt.Sprintf("Chrome DevTools did not answer %s in time.", method))
	}
}

func (c *ChromeControl) sendDefault(method string, params any, sessionID string) (json.RawMessage, error) {
	return c.send(method, params, sessionID, c.commandTimeout)
}

func (c *ChromeControl) connect(port int) error {
	version, err := c.httpRequest(fmt.Sprintf("http://127.0.0.1:%d/json/version", port))
	if err != nil {
		return err
	}
	wsURL, _ := version["webSocketDebuggerUrl"].(string)
	if wsURL == "" {
		return toolErr("tool_failed", devtoolsNoWSMessage)
	}
	ws, err := c.connectWebSocket(wsURL)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.ws = ws
	c.port = port
	c.chromeVersion, _ = version["Browser"].(string)
	c.mu.Unlock()
	ws.OnMessage(c.routeMessage)
	ws.OnClose(func() {
		c.mu.Lock()
		if c.ws == ws {
			c.clearConnectionLocked()
		}
		c.mu.Unlock()
	})
	return nil
}

// tryAdopt connects to an already-running controlled Chrome (its
// port file is in the profile). False when there is nothing to
// adopt.
func (c *ChromeControl) tryAdopt() bool {
	raw, present := c.readPortFileRaw()
	if !present {
		return false
	}
	port, _, ok := ParseDevToolsActivePort(raw)
	if !ok {
		return false
	}
	return c.connect(port) == nil
}

func (c *ChromeControl) ensureConnected() error {
	c.mu.Lock()
	connected := c.ws != nil
	c.mu.Unlock()
	if connected {
		return nil
	}
	if c.tryAdopt() {
		return nil
	}
	return notRunning()
}

func (c *ChromeControl) listPageTargets() ([]targetInfo, error) {
	raw, err := c.sendDefault("Target.getTargets", map[string]any{}, "")
	if err != nil {
		return nil, err
	}
	var decoded struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			URL      string `json:"url"`
			Title    string `json:"title"`
		} `json:"targetInfos"`
	}
	_ = json.Unmarshal(raw, &decoded)
	out := []targetInfo{}
	for _, t := range decoded.TargetInfos {
		if t.Type == "page" {
			out = append(out, targetInfo{TargetID: t.TargetID, URL: t.URL, Title: t.Title})
		}
	}
	return out, nil
}

func (c *ChromeControl) publicTab(t targetInfo) map[string]any {
	return map[string]any{
		"targetId": t.TargetID,
		"url":      t.URL,
		"title":    t.Title,
		"active":   t.TargetID == c.activeTargetID,
	}
}

func (c *ChromeControl) attach(targetID string) (string, error) {
	c.mu.Lock()
	if sid, ok := c.sessions[targetID]; ok {
		c.mu.Unlock()
		return sid, nil
	}
	c.mu.Unlock()
	raw, err := c.sendDefault("Target.attachToTarget", map[string]any{"targetId": targetID, "flatten": true}, "")
	if err != nil {
		return "", err
	}
	var decoded struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(raw, &decoded)
	if decoded.SessionID == "" {
		return "", toolErr("tool_failed", attachRefusedMessage)
	}
	c.mu.Lock()
	c.sessions[targetID] = decoded.SessionID
	c.mu.Unlock()
	if _, err := c.sendDefault("Page.enable", map[string]any{}, decoded.SessionID); err != nil {
		return "", err
	}
	if _, err := c.sendDefault("Runtime.enable", map[string]any{}, decoded.SessionID); err != nil {
		return "", err
	}
	return decoded.SessionID, nil
}

func (c *ChromeControl) activeSession() (string, string, error) {
	if err := c.ensureConnected(); err != nil {
		return "", "", err
	}
	targets, err := c.listPageTargets()
	if err != nil {
		return "", "", err
	}
	if len(targets) == 0 {
		raw, err := c.sendDefault("Target.createTarget", map[string]any{"url": "about:blank"}, "")
		if err != nil {
			return "", "", err
		}
		var created struct {
			TargetID string `json:"targetId"`
		}
		_ = json.Unmarshal(raw, &created)
		c.mu.Lock()
		c.activeTargetID = created.TargetID
		c.mu.Unlock()
		targets, err = c.listPageTargets()
		if err != nil {
			return "", "", err
		}
	}
	c.mu.Lock()
	active := c.activeTargetID
	c.mu.Unlock()
	found := false
	for _, t := range targets {
		if t.TargetID == active {
			found = true
			break
		}
	}
	if !found && len(targets) > 0 {
		active = targets[0].TargetID
		c.mu.Lock()
		c.activeTargetID = active
		c.mu.Unlock()
	}
	sid, err := c.attach(active)
	if err != nil {
		return "", "", err
	}
	return active, sid, nil
}

// Status implements chrome.status.
func (c *ChromeControl) Status() (any, error) {
	c.mu.Lock()
	connected := c.ws != nil
	c.mu.Unlock()
	if !connected {
		c.tryAdopt()
	}
	c.mu.Lock()
	connected = c.ws != nil
	c.mu.Unlock()
	if !connected {
		return map[string]any{"running": false, "profileDir": c.profileDir}, nil
	}
	tabs := []any{}
	if targets, err := c.listPageTargets(); err == nil {
		for _, t := range targets {
			tabs = append(tabs, c.publicTab(t))
		}
	}
	c.mu.Lock()
	out := map[string]any{
		"running":    true,
		"profileDir": c.profileDir,
		"port":       c.port,
		"tabs":       tabs,
	}
	if c.chromeVersion != "" {
		out["chromeVersion"] = c.chromeVersion
	} else {
		out["chromeVersion"] = nil
	}
	if c.activeTargetID != "" {
		out["activeTargetId"] = c.activeTargetID
	} else {
		out["activeTargetId"] = nil
	}
	c.mu.Unlock()
	return out, nil
}

// Launch implements chrome.launch: adopt a running instance when
// there is one, otherwise spawn and wait for the DevTools port.
func (c *ChromeControl) Launch(p LaunchParams) (any, error) {
	c.mu.Lock()
	connected := c.ws != nil
	c.mu.Unlock()
	if connected {
		if p.HasURL {
			if _, err := c.Navigate(NavigateParams{URL: p.URL}); err != nil {
				return nil, err
			}
		}
		return c.Status()
	}
	if c.tryAdopt() {
		if p.HasURL {
			if _, err := c.Navigate(NavigateParams{URL: p.URL}); err != nil {
				return nil, err
			}
		}
		return c.Status()
	}
	exe := c.findChrome()
	if exe == "" {
		return nil, toolErr("tool_failed", chromeNotFoundMessage)
	}
	before, beforePresent := c.readPortFileRaw()
	spawnStartedAt := time.Now()
	child, err := c.spawn(exe, BuildLaunchArgs(c.profileDir, p.URL, p.HasURL))
	if err != nil {
		return nil, fmt.Errorf("could not launch Chrome: %w", err)
	}
	c.mu.Lock()
	c.child = child
	c.childExited = false
	c.mu.Unlock()
	go func() {
		<-child.Done()
		c.mu.Lock()
		if c.child == child {
			c.childExited = true
			ws := c.ws
			c.clearConnectionLocked()
			c.child = nil
			c.mu.Unlock()
			if ws != nil {
				ws.Close()
			}
			return
		}
		c.mu.Unlock()
	}()

	deadline := time.Now().Add(c.launchWait)
	connectedNow := false
	for time.Now().Before(deadline) {
		raw, present := c.readPortFileRaw()
		if present {
			// Fresh = content changed, or the file was rewritten
			// after the spawn began (a same-port relaunch can
			// produce identical content; the write time is the
			// tell — the 0.8.x rule).
			fresh := !beforePresent || raw != before
			if !fresh {
				if info, statErr := os.Stat(c.portFilePath()); statErr == nil {
					fresh = !info.ModTime().Before(spawnStartedAt.Add(-time.Second))
				}
			}
			if fresh {
				if port, _, ok := ParseDevToolsActivePort(raw); ok {
					if err := c.connect(port); err == nil {
						connectedNow = true
						break
					}
					// Port file landed before the server was
					// ready; keep polling.
				}
			}
		}
		time.Sleep(c.portPollInterval)
	}
	if !connectedNow {
		return nil, toolErr("tool_failed", chromeLaunchFailMessage)
	}
	// Settle on a tab session so the first action is prompt.
	if _, _, err := c.activeSession(); err != nil {
		return nil, err
	}
	return c.Status()
}

// Close implements chrome.close.
func (c *ChromeControl) Close() (any, error) {
	c.mu.Lock()
	child := c.child
	ws := c.ws
	c.mu.Unlock()
	if ws != nil {
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = c.send("Browser.close", map[string]any{}, "", time.Duration(browserCloseRaceMs)*time.Millisecond)
		}()
		select {
		case <-done:
		case <-time.After(time.Duration(browserCloseRaceMs) * time.Millisecond):
		}
		ws.Close()
		c.mu.Lock()
		c.clearConnectionLocked()
		c.mu.Unlock()
	}
	if child != nil {
		time.Sleep(time.Duration(childKillGraceMs) * time.Millisecond)
		c.mu.Lock()
		exited := c.childExited
		c.mu.Unlock()
		if !exited {
			_ = child.Kill()
		}
	}
	c.mu.Lock()
	c.child = nil
	c.mu.Unlock()
	return map[string]any{"closed": true}, nil
}
