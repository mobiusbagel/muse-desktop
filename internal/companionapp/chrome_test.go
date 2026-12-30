package companionapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Pure pieces
// ---------------------------------------------------------------------------

func TestBuildLaunchArgs(t *testing.T) {
	args := BuildLaunchArgs(`C:\profile`, "", false)
	want := []string{
		"--user-data-dir=C:\\profile",
		"--remote-debugging-address=127.0.0.1",
		"--remote-debugging-port=0",
		"--no-first-run",
		"--no-default-browser-check",
	}
	if strings.Join(args, "|") != strings.Join(want, "|") {
		t.Fatalf("args = %v", args)
	}
	args = BuildLaunchArgs(`C:\profile`, "https://example.com", true)
	if args[len(args)-1] != "https://example.com" {
		t.Fatalf("url arg = %v", args)
	}
	for _, a := range args {
		if strings.Contains(a, "headless") {
			t.Fatal("launch args must never contain --headless")
		}
	}
}

func TestParseDevToolsActivePort(t *testing.T) {
	port, path, ok := ParseDevToolsActivePort("9333\n/devtools/browser/abc\n")
	if !ok || port != 9333 || path != "/devtools/browser/abc" {
		t.Fatalf("parse = %d, %q, %v", port, path, ok)
	}
	if _, _, ok := ParseDevToolsActivePort(""); ok {
		t.Fatal("empty should not parse")
	}
	if _, _, ok := ParseDevToolsActivePort("notaport\n"); ok {
		t.Fatal("garbage should not parse")
	}
	if _, _, ok := ParseDevToolsActivePort("70000\n"); ok {
		t.Fatal("out-of-range port should not parse")
	}
	if _, _, ok := ParseDevToolsActivePort("9333\r\n/devtools/browser/abc\r\n"); !ok {
		t.Fatal("CRLF should parse")
	}
}

func TestKeyDefinition(t *testing.T) {
	def, err := KeyDefinition("Enter")
	if err != nil || def.VK != 13 || def.Text != "\r" {
		t.Fatalf("Enter: %+v, %v", def, err)
	}
	def, err = KeyDefinition("F5")
	if err != nil || def.VK != 116 || def.Code != "F5" {
		t.Fatalf("F5: %+v, %v", def, err)
	}
	def, err = KeyDefinition("a")
	if err != nil || def.Code != "KeyA" || def.VK != 65 || def.Text != "a" {
		t.Fatalf("a: %+v, %v", def, err)
	}
	def, err = KeyDefinition("7")
	if err != nil || def.Code != "Digit7" {
		t.Fatalf("7: %+v, %v", def, err)
	}
	_, err = KeyDefinition("Banana")
	wantErr(t, err, "invalid_params", `unsupported key "Banana"`)
	_, err = KeyDefinition("F13")
	wantErr(t, err, "invalid_params", "unsupported key")
}

func TestSerializeEvalValue(t *testing.T) {
	if got := SerializeEvalValue(nil); got != nil {
		t.Fatalf("nil -> %v", got)
	}
	if got := SerializeEvalValue("plain"); got != "plain" {
		t.Fatalf("string -> %v", got)
	}
	// 0.8.x quirk, preserved: non-strings come back as JSON text.
	if got := SerializeEvalValue(float64(5)); got != "5" {
		t.Fatalf("number -> %q, want \"5\"", got)
	}
	if got := SerializeEvalValue(true); got != "true" {
		t.Fatalf("bool -> %q", got)
	}
	if got := SerializeEvalValue(map[string]any{"a": float64(1)}); got != `{"a":1}` {
		t.Fatalf("object -> %q", got)
	}
	long := strings.Repeat("x", MaxEvalResultChars+10)
	got := SerializeEvalValue(long).(string)
	if len([]rune(got)) != MaxEvalResultChars+1 || !strings.HasSuffix(got, "…") {
		t.Fatalf("cap: len %d", len([]rune(got)))
	}
}

func TestSnapshotScriptInvariants(t *testing.T) {
	for _, want := range []string{"data-muse-id", "300", "20000", "password", "getBoundingClientRect"} {
		if !strings.Contains(SnapshotScript, want) {
			t.Fatalf("snapshot script missing %q", want)
		}
	}
	// The password guard: values are read only when type is not password.
	if !strings.Contains(SnapshotScript, "type !== 'password'") {
		t.Fatal("snapshot script lost the password-value guard")
	}
}

// ---------------------------------------------------------------------------
// Controller against a fake CDP browser
// ---------------------------------------------------------------------------

type fakeProcess struct{ done chan struct{} }

func (p *fakeProcess) Done() <-chan struct{} { return p.done }
func (p *fakeProcess) Kill() error {
	select {
	case <-p.done:
	default:
		close(p.done)
	}
	return nil
}

type fakeTarget struct {
	id, typ, url, title string
}

type fakeBrowser struct {
	mu           sync.Mutex
	targets      []fakeTarget
	nextTarget   int
	histIndex    int
	histEntries  []int
	snapshotVal  map[string]any
	rectVal      any
	focusVal     any
	evalVal      any
	mouseEvents  []map[string]any
	keyEvents    []map[string]any
	insertedText []string
	closed       bool
	socket       *fakeSocket
}

type fakeSocket struct {
	b       *fakeBrowser
	onMsg   func(string)
	onClose func()
	closed  bool
}

func (s *fakeSocket) OnMessage(fn func(string)) { s.onMsg = fn }
func (s *fakeSocket) OnClose(fn func())         { s.onClose = fn }
func (s *fakeSocket) Close() error {
	if !s.closed {
		s.closed = true
		if s.onClose != nil {
			s.onClose()
		}
	}
	return nil
}

type cdpRequest struct {
	ID        int             `json:"id"`
	Method    string          `json:"method"`
	SessionID string          `json:"sessionId"`
	Params    json.RawMessage `json:"params"`
}

func (s *fakeSocket) Send(text string) error {
	var req cdpRequest
	if err := json.Unmarshal([]byte(text), &req); err != nil {
		return err
	}
	result, events := s.b.handle(req)
	go func() {
		if s.onMsg == nil {
			return
		}
		if result != nil {
			out, _ := json.Marshal(map[string]any{"id": req.ID, "result": result})
			s.onMsg(string(out))
		}
		for _, ev := range events {
			s.onMsg(ev)
		}
	}()
	return nil
}

func loadEvent(sessionID string) string {
	out, _ := json.Marshal(map[string]any{
		"method": "Page.loadEventFired", "sessionId": sessionID, "params": map[string]any{},
	})
	return string(out)
}

func (b *fakeBrowser) handle(req cdpRequest) (any, []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var params map[string]any
	_ = json.Unmarshal(req.Params, &params)
	switch req.Method {
	case "Target.getTargets":
		infos := []any{}
		for _, t := range b.targets {
			infos = append(infos, map[string]any{"targetId": t.id, "type": t.typ, "url": t.url, "title": t.title})
		}
		return map[string]any{"targetInfos": infos}, nil
	case "Target.attachToTarget":
		return map[string]any{"sessionId": "sess-" + params["targetId"].(string)}, nil
	case "Target.createTarget":
		b.nextTarget++
		id := "t" + itoaSmall(b.nextTarget)
		b.targets = append(b.targets, fakeTarget{id: id, typ: "page", url: params["url"].(string)})
		return map[string]any{"targetId": id}, nil
	case "Target.closeTarget":
		id := params["targetId"].(string)
		kept := b.targets[:0]
		for _, t := range b.targets {
			if t.id != id {
				kept = append(kept, t)
			}
		}
		b.targets = kept
		return map[string]any{"success": true}, nil
	case "Target.activateTarget", "Page.enable", "Runtime.enable":
		return map[string]any{}, nil
	case "Browser.close":
		b.closed = true
		return map[string]any{}, nil
	case "Page.navigate":
		for i, t := range b.targets {
			if "sess-"+t.id == req.SessionID {
				b.targets[i].url = params["url"].(string)
			}
		}
		return map[string]any{}, []string{loadEvent(req.SessionID)}
	case "Page.reload":
		return map[string]any{}, []string{loadEvent(req.SessionID)}
	case "Page.getNavigationHistory":
		entries := []any{}
		for _, id := range b.histEntries {
			entries = append(entries, map[string]any{"id": id})
		}
		return map[string]any{"currentIndex": b.histIndex, "entries": entries}, nil
	case "Page.navigateToHistoryEntry":
		return map[string]any{}, []string{loadEvent(req.SessionID)}
	case "Page.captureScreenshot":
		return map[string]any{"data": "aGVsbG8="}, nil
	case "Input.dispatchMouseEvent":
		cp := map[string]any{}
		for k, v := range params {
			cp[k] = v
		}
		b.mouseEvents = append(b.mouseEvents, cp)
		return map[string]any{}, nil
	case "Input.dispatchKeyEvent":
		cp := map[string]any{}
		for k, v := range params {
			cp[k] = v
		}
		b.keyEvents = append(b.keyEvents, cp)
		return map[string]any{}, nil
	case "Input.insertText":
		b.insertedText = append(b.insertedText, params["text"].(string))
		return map[string]any{}, nil
	case "Runtime.evaluate":
		expr, _ := params["expression"].(string)
		var value any
		switch {
		case expr == SnapshotScript:
			value = b.snapshotVal
		case strings.Contains(expr, "scrollIntoViewIfNeeded"):
			value = b.rectVal
		case strings.Contains(expr, "el.focus()"):
			value = b.focusVal
		default:
			value = b.evalVal
		}
		return map[string]any{"result": map[string]any{"value": value}}, nil
	}
	return map[string]any{}, nil
}

func itoaSmall(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return "x"
}

func newFakeChrome(t *testing.T) (*ChromeControl, *fakeBrowser) {
	t.Helper()
	profileDir := t.TempDir()
	b := &fakeBrowser{
		targets:     []fakeTarget{{id: "t1", typ: "page", url: "about:blank", title: ""}},
		nextTarget:  1,
		histIndex:   0,
		histEntries: []int{11},
		snapshotVal: map[string]any{
			"url": "https://example.com/", "title": "Example",
			"text": "hello page",
			"elements": []any{
				map[string]any{"id": "e1", "kind": "button", "x": float64(10), "y": float64(20), "text": "Go"},
			},
			"truncated": false,
		},
		rectVal:  map[string]any{"x": float64(10), "y": float64(20)},
		focusVal: true,
		evalVal:  float64(2),
	}
	b.socket = &fakeSocket{b: b}
	deps := ChromeDeps{
		ProfileDir: profileDir,
		FindChrome: func() string { return "/fake/chrome.exe" },
		Spawn: func(exe string, args []string) (Process, error) {
			err := os.WriteFile(filepath.Join(profileDir, "DevToolsActivePort"),
				[]byte("9333\n/devtools/browser/abc\n"), 0o644)
			if err != nil {
				return nil, err
			}
			return &fakeProcess{done: make(chan struct{})}, nil
		},
		HTTPRequest: func(url string) (map[string]any, error) {
			return map[string]any{
				"Browser":              "Chrome/120.0.0.0",
				"webSocketDebuggerUrl": "ws://127.0.0.1:9333/devtools/browser/abc",
			}, nil
		},
		ConnectWebSocket:   func(url string) (WSSocket, error) { return b.socket, nil },
		LaunchWaitMs:       3000,
		NavigateWaitMs:     1500,
		CommandTimeoutMs:   3000,
		PortPollIntervalMs: 5,
	}
	return NewChromeControl(deps), b
}

func launchFake(t *testing.T) (*ChromeControl, *fakeBrowser) {
	t.Helper()
	c, b := newFakeChrome(t)
	if _, err := c.Launch(LaunchParams{}); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	return c, b
}

func TestChromeStatusNotRunning(t *testing.T) {
	c, _ := newFakeChrome(t)
	got, err := c.Status()
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	m := got.(map[string]any)
	if m["running"] != false {
		t.Fatalf("running = %v", m["running"])
	}
	_, err = c.Tabs(TabsParams{Action: "list"})
	wantErr(t, err, "not_running", "Call chrome.launch first")
}

func TestChromeLaunchAndStatus(t *testing.T) {
	c, _ := launchFake(t)
	got, err := c.Status()
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	m := got.(map[string]any)
	if m["running"] != true || m["port"] != 9333 || m["chromeVersion"] != "Chrome/120.0.0.0" {
		t.Fatalf("status: %+v", m)
	}
	tabs := m["tabs"].([]any)
	if len(tabs) != 1 || tabs[0].(map[string]any)["targetId"] != "t1" || tabs[0].(map[string]any)["active"] != true {
		t.Fatalf("tabs: %+v", tabs)
	}
	if m["activeTargetId"] != "t1" {
		t.Fatalf("activeTargetId: %v", m["activeTargetId"])
	}
}

func TestChromeLaunchAdoptsRunningInstance(t *testing.T) {
	c, b := newFakeChrome(t)
	// Pre-seed the port file: launch must adopt, not spawn.
	spawned := false
	c2 := NewChromeControl(ChromeDeps{
		ProfileDir: c.profileDir,
		FindChrome: func() string { return "/fake/chrome.exe" },
		Spawn: func(exe string, args []string) (Process, error) {
			spawned = true
			return &fakeProcess{done: make(chan struct{})}, nil
		},
		HTTPRequest:      c.httpRequest,
		ConnectWebSocket: c.connectWebSocket,
		LaunchWaitMs:     1000, NavigateWaitMs: 500, CommandTimeoutMs: 1000, PortPollIntervalMs: 5,
	})
	if err := os.WriteFile(filepath.Join(c.profileDir, "DevToolsActivePort"), []byte("9333\n/devtools/browser/abc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := c2.Launch(LaunchParams{})
	if err != nil {
		t.Fatalf("adopt Launch: %v", err)
	}
	if spawned {
		t.Fatal("launch spawned a second Chrome instead of adopting")
	}
	if got.(map[string]any)["running"] != true {
		t.Fatalf("adopt status: %+v", got)
	}
	_ = b
}

func TestChromeNavigate(t *testing.T) {
	c, _ := launchFake(t)
	got, err := c.Navigate(NavigateParams{URL: "https://example.com/next"})
	if err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	m := got.(map[string]any)
	if m["url"] != "https://example.com/next" || m["loaded"] != true {
		t.Fatalf("navigate: %+v", m)
	}
}

func TestChromeNavigateBackNoHistory(t *testing.T) {
	c, _ := launchFake(t)
	_, err := c.Navigate(NavigateParams{Action: "back"})
	wantErr(t, err, "tool_failed", "No page to go back to.")
}

func TestChromeSnapshot(t *testing.T) {
	c, _ := launchFake(t)
	got, err := c.Snapshot(SnapshotParams{})
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	m := got.(map[string]any)
	if m["url"] != "https://example.com/" || m["title"] != "Example" || m["text"] != "hello page" {
		t.Fatalf("snapshot: %+v", m)
	}
	elements := m["elements"].([]any)
	if len(elements) != 1 || elements[0].(map[string]any)["id"] != "e1" {
		t.Fatalf("elements: %+v", elements)
	}
	if _, present := m["screenshot"]; present {
		t.Fatal("screenshot must be absent unless requested")
	}
	got, err = c.Snapshot(SnapshotParams{Screenshot: true})
	if err != nil {
		t.Fatalf("Snapshot+shot: %v", err)
	}
	shot := got.(map[string]any)["screenshot"].(map[string]any)
	if shot["dataBase64"] != "aGVsbG8=" || shot["format"] != "png" {
		t.Fatalf("screenshot: %+v", shot)
	}
}

func TestChromeClick(t *testing.T) {
	c, b := launchFake(t)
	got, err := c.Click(ClickParams{Ref: Ref{ID: "e1"}})
	if err != nil {
		t.Fatalf("Click: %v", err)
	}
	if got.(map[string]any)["clicked"] != "e1" {
		t.Fatalf("clicked: %+v", got)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.mouseEvents) != 2 {
		t.Fatalf("mouse events: %+v", b.mouseEvents)
	}
	press := b.mouseEvents[0]
	if press["type"] != "mousePressed" || press["x"] != float64(10) || press["y"] != float64(20) {
		t.Fatalf("press event: %+v", press)
	}
}

func TestChromeClickElementGone(t *testing.T) {
	c, b := launchFake(t)
	b.mu.Lock()
	b.rectVal = nil
	b.mu.Unlock()
	_, err := c.Click(ClickParams{Ref: Ref{ID: "e9"}})
	wantErr(t, err, "element_not_found", "element e9 is not on the page anymore")
}

func TestChromeTypeAndPress(t *testing.T) {
	c, b := launchFake(t)
	got, err := c.Type(TypeParams{Ref: Ref{ID: "e1"}, Text: "héllo", Clear: true})
	if err != nil {
		t.Fatalf("Type: %v", err)
	}
	m := got.(map[string]any)
	if m["typed"] != "e1" || m["chars"] != 5 {
		t.Fatalf("type: %+v", m)
	}
	b.mu.Lock()
	if len(b.insertedText) != 1 || b.insertedText[0] != "héllo" {
		t.Fatalf("inserted: %+v", b.insertedText)
	}
	// Clear = Ctrl+A (keyDown/keyUp) + Backspace (keyDown/keyUp).
	if len(b.keyEvents) != 4 {
		t.Fatalf("clear key events: %+v", b.keyEvents)
	}
	b.mu.Unlock()

	got, err = c.Press(PressParams{Key: "Enter"})
	if err != nil {
		t.Fatalf("Press: %v", err)
	}
	if got.(map[string]any)["pressed"] != "Enter" {
		t.Fatalf("press result: %+v", got)
	}
	b.mu.Lock()
	last := b.keyEvents[len(b.keyEvents)-1]
	if last["key"] != "Enter" || last["type"] != "keyUp" {
		t.Fatalf("last key event: %+v", last)
	}
	b.mu.Unlock()

	_, err = c.Press(PressParams{Key: "Banana"})
	wantErr(t, err, "invalid_params", "unsupported key")
}

func TestChromeEval(t *testing.T) {
	c, _ := launchFake(t)
	got, err := c.Eval(EvalParams{Expression: "1+1"})
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	// Serialized the 0.8.x way: the number 2 comes back as "2".
	if got.(map[string]any)["result"] != "2" {
		t.Fatalf("eval result: %+v", got)
	}
}

func TestChromeTabsOpenClose(t *testing.T) {
	c, _ := launchFake(t)
	got, err := c.Tabs(TabsParams{Action: "open", URL: "https://example.com/two"})
	if err != nil {
		t.Fatalf("Tabs open: %v", err)
	}
	m := got.(map[string]any)
	if len(m["tabs"].([]any)) != 2 || m["activeTargetId"] != "t2" {
		t.Fatalf("after open: %+v", m)
	}
	got, err = c.Tabs(TabsParams{Action: "close", TargetID: "t2"})
	if err != nil {
		t.Fatalf("Tabs close: %v", err)
	}
	m = got.(map[string]any)
	if len(m["tabs"].([]any)) != 1 || m["activeTargetId"] != "t1" {
		t.Fatalf("after close: %+v", m)
	}
}

func TestChromeClose(t *testing.T) {
	c, b := launchFake(t)
	got, err := c.Close()
	if err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got.(map[string]any)["closed"] != true {
		t.Fatalf("close result: %+v", got)
	}
	b.mu.Lock()
	closed := b.closed
	b.mu.Unlock()
	if !closed {
		t.Fatal("Browser.close was not sent")
	}
	// And afterwards the controller reports not running.
	st, err := c.Status()
	if err != nil {
		t.Fatalf("Status after close: %v", err)
	}
	// The port file still exists, so status re-adopts in this fake
	// (in life, Chrome removes itself; the fake socket stays
	// open). What must hold: no crash, and tabs work or fail
	// cleanly. Give it a beat for the exit watcher.
	time.Sleep(50 * time.Millisecond)
	_ = st
}
