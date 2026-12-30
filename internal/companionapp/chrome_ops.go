package companionapp

import (
	"encoding/json"
	"time"
	"unicode/utf16"
)

// Tabs implements chrome.tabs.
func (c *ChromeControl) Tabs(p TabsParams) (any, error) {
	if err := c.ensureConnected(); err != nil {
		return nil, err
	}
	switch p.Action {
	case "open":
		raw, err := c.sendDefault("Target.createTarget", map[string]any{"url": p.URL}, "")
		if err != nil {
			return nil, err
		}
		var created struct {
			TargetID string `json:"targetId"`
		}
		_ = json.Unmarshal(raw, &created)
		c.mu.Lock()
		c.activeTargetID = created.TargetID
		c.mu.Unlock()
		if _, err := c.attach(created.TargetID); err != nil {
			return nil, err
		}
	case "activate":
		if _, err := c.sendDefault("Target.activateTarget", map[string]any{"targetId": p.TargetID}, ""); err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.activeTargetID = p.TargetID
		c.mu.Unlock()
		if _, err := c.attach(p.TargetID); err != nil {
			return nil, err
		}
	case "close":
		if _, err := c.sendDefault("Target.closeTarget", map[string]any{"targetId": p.TargetID}, ""); err != nil {
			return nil, err
		}
		c.mu.Lock()
		delete(c.sessions, p.TargetID)
		if c.activeTargetID == p.TargetID {
			c.activeTargetID = ""
		}
		c.mu.Unlock()
	}
	targets, err := c.listPageTargets()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	active := c.activeTargetID
	found := false
	for _, t := range targets {
		if t.TargetID == active {
			found = true
			break
		}
	}
	if !found {
		if len(targets) > 0 {
			active = targets[0].TargetID
		} else {
			active = ""
		}
		c.activeTargetID = active
	}
	tabs := make([]any, 0, len(targets))
	for _, t := range targets {
		tabs = append(tabs, c.publicTab(t))
	}
	c.mu.Unlock()
	var activeOut any
	if active != "" {
		activeOut = active
	}
	return map[string]any{"tabs": tabs, "activeTargetId": activeOut}, nil
}

// registerLoadWaiter subscribes to the session's next load
// event. It runs synchronously BEFORE the navigation command is
// sent — the JS original registered its waiter in the same tick,
// and a fast load event must not be able to beat the registration.
func (c *ChromeControl) registerLoadWaiter(sessionID string) chan struct{} {
	ch := make(chan struct{})
	c.mu.Lock()
	c.loadWaiters[sessionID] = append(c.loadWaiters[sessionID], ch)
	c.mu.Unlock()
	return ch
}

// awaitLoad resolves true when the load event fires, false when
// the navigation wait elapses (0.8.x semantics: a timeout is a
// result, not an error).
func (c *ChromeControl) awaitLoad(sessionID string, ch chan struct{}) bool {
	select {
	case <-ch:
		return true
	case <-time.After(c.navigateWait):
		c.mu.Lock()
		waiters := c.loadWaiters[sessionID]
		for i, w := range waiters {
			if w == ch {
				c.loadWaiters[sessionID] = append(waiters[:i], waiters[i+1:]...)
				break
			}
		}
		c.mu.Unlock()
		return false
	}
}

// Navigate implements chrome.navigate.
func (c *ChromeControl) Navigate(p NavigateParams) (any, error) {
	_, sessionID, err := c.activeSession()
	if err != nil {
		return nil, err
	}
	loadCh := c.registerLoadWaiter(sessionID)
	if p.URL != "" {
		if _, err := c.sendDefault("Page.navigate", map[string]any{"url": p.URL}, sessionID); err != nil {
			return nil, err
		}
	} else if p.Action == "reload" {
		if _, err := c.sendDefault("Page.reload", map[string]any{}, sessionID); err != nil {
			return nil, err
		}
	} else if p.Action == "back" || p.Action == "forward" {
		raw, err := c.sendDefault("Page.getNavigationHistory", map[string]any{}, sessionID)
		if err != nil {
			return nil, err
		}
		var history struct {
			CurrentIndex int `json:"currentIndex"`
			Entries      []struct {
				ID int `json:"id"`
			} `json:"entries"`
		}
		_ = json.Unmarshal(raw, &history)
		idx := history.CurrentIndex
		if p.Action == "back" {
			idx--
		} else {
			idx++
		}
		if idx < 0 || idx >= len(history.Entries) {
			return nil, toolErr("tool_failed", "No page to go "+p.Action+" to.")
		}
		if _, err := c.sendDefault("Page.navigateToHistoryEntry", map[string]any{"entryId": history.Entries[idx].ID}, sessionID); err != nil {
			return nil, err
		}
	}
	didLoad := c.awaitLoad(sessionID, loadCh)
	targets, err := c.listPageTargets()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	active := c.activeTargetID
	c.mu.Unlock()
	current := targetInfo{}
	for _, t := range targets {
		if t.TargetID == active {
			current = t
			break
		}
	}
	return map[string]any{"url": current.URL, "title": current.Title, "loaded": didLoad}, nil
}

// evaluate runs one Runtime.evaluate with returnByValue +
// awaitPromise, translating page exceptions the 0.8.x way.
func (c *ChromeControl) evaluate(sessionID, expression string) (any, error) {
	raw, err := c.sendDefault("Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
	}, sessionID)
	if err != nil {
		return nil, err
	}
	var decoded struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	_ = json.Unmarshal(raw, &decoded)
	if decoded.ExceptionDetails != nil {
		detail := ""
		if decoded.ExceptionDetails.Exception != nil && decoded.ExceptionDetails.Exception.Description != "" {
			detail = decoded.ExceptionDetails.Exception.Description
		} else if decoded.ExceptionDetails.Text != "" {
			detail = decoded.ExceptionDetails.Text
		} else {
			detail = "unknown page error"
		}
		return nil, toolErr("tool_failed", pageScriptFailPrefix+capRunes(detail, 500))
	}
	if decoded.Result.Value == nil {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(decoded.Result.Value, &value); err != nil {
		return nil, nil
	}
	return value, nil
}

func capRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n])
}

// Snapshot implements chrome.snapshot.
func (c *ChromeControl) Snapshot(p SnapshotParams) (any, error) {
	_, sessionID, err := c.activeSession()
	if err != nil {
		return nil, err
	}
	value, err := c.evaluate(sessionID, SnapshotScript)
	if err != nil {
		return nil, err
	}
	page, ok := value.(map[string]any)
	if !ok {
		return nil, toolErr("tool_failed", snapshotNoReturnMessage)
	}
	elements, ok := page["elements"].([]any)
	if !ok {
		return nil, toolErr("tool_failed", snapshotNoReturnMessage)
	}
	out := map[string]any{
		"url":       strOr(page["url"]),
		"title":     strOr(page["title"]),
		"text":      strOr(page["text"]),
		"elements":  elements,
		"truncated": boolOr(page["truncated"]),
	}
	if p.Screenshot {
		raw, err := c.sendDefault("Page.captureScreenshot", map[string]any{"format": "png"}, sessionID)
		if err != nil {
			return nil, err
		}
		var shot struct {
			Data string `json:"data"`
		}
		_ = json.Unmarshal(raw, &shot)
		out["screenshot"] = map[string]any{"format": "png", "dataBase64": shot.Data}
	}
	return out, nil
}

func (c *ChromeControl) resolveRect(sessionID string, ref Ref) (float64, float64, error) {
	value, err := c.evaluate(sessionID, buildRectScript(ref))
	if err != nil {
		return 0, 0, err
	}
	rect, ok := value.(map[string]any)
	if !ok {
		return 0, 0, toolErr("element_not_found", ref.Label()+elementGoneSuffix)
	}
	x, xok := rect["x"].(float64)
	y, yok := rect["y"].(float64)
	if !xok || !yok {
		return 0, 0, toolErr("element_not_found", ref.Label()+elementGoneSuffix)
	}
	return x, y, nil
}

// Click implements chrome.click.
func (c *ChromeControl) Click(p ClickParams) (any, error) {
	_, sessionID, err := c.activeSession()
	if err != nil {
		return nil, err
	}
	x, y, err := c.resolveRect(sessionID, p.Ref)
	if err != nil {
		return nil, err
	}
	for _, eventType := range []string{"mousePressed", "mouseReleased"} {
		if _, err := c.sendDefault("Input.dispatchMouseEvent", map[string]any{
			"type": eventType, "x": x, "y": y, "button": "left", "clickCount": 1,
		}, sessionID); err != nil {
			return nil, err
		}
	}
	targets, err := c.listPageTargets()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	active := c.activeTargetID
	c.mu.Unlock()
	url := ""
	for _, t := range targets {
		if t.TargetID == active {
			url = t.URL
			break
		}
	}
	return map[string]any{"clicked": p.Ref.Value(), "url": url}, nil
}

func (c *ChromeControl) dispatchKey(sessionID string, def keyDef, modifiers int, eventType string) error {
	event := map[string]any{
		"type":                  eventType,
		"key":                   def.Key,
		"code":                  def.Code,
		"windowsVirtualKeyCode": def.VK,
		"nativeVirtualKeyCode":  def.VK,
		"modifiers":             modifiers,
	}
	if eventType == "keyDown" && def.Text != "" && modifiers&(ModControl|ModMeta) == 0 {
		event["text"] = def.Text
	}
	_, err := c.sendDefault("Input.dispatchKeyEvent", event, sessionID)
	return err
}

// Type implements chrome.type.
func (c *ChromeControl) Type(p TypeParams) (any, error) {
	_, sessionID, err := c.activeSession()
	if err != nil {
		return nil, err
	}
	focused, err := c.evaluate(sessionID, buildFocusScript(p.Ref))
	if err != nil {
		return nil, err
	}
	if b, ok := focused.(bool); !ok || !b {
		return nil, toolErr("element_not_found", p.Ref.Label()+elementGoneSuffix)
	}
	if p.Clear {
		ctrlA := keyDef{Key: "a", Code: "KeyA", VK: 65}
		if err := c.dispatchKey(sessionID, ctrlA, ModControl, "keyDown"); err != nil {
			return nil, err
		}
		if err := c.dispatchKey(sessionID, ctrlA, ModControl, "keyUp"); err != nil {
			return nil, err
		}
		backspace := specialKeys["Backspace"]
		if err := c.dispatchKey(sessionID, backspace, 0, "keyDown"); err != nil {
			return nil, err
		}
		if err := c.dispatchKey(sessionID, backspace, 0, "keyUp"); err != nil {
			return nil, err
		}
	}
	if _, err := c.sendDefault("Input.insertText", map[string]any{"text": p.Text}, sessionID); err != nil {
		return nil, err
	}
	// JS .length: UTF-16 code units.
	chars := len(utf16.Encode([]rune(p.Text)))
	return map[string]any{"typed": p.Ref.Value(), "chars": chars}, nil
}

// Press implements chrome.press.
func (c *ChromeControl) Press(p PressParams) (any, error) {
	_, sessionID, err := c.activeSession()
	if err != nil {
		return nil, err
	}
	def, err := KeyDefinition(p.Key)
	if err != nil {
		return nil, err
	}
	if err := c.dispatchKey(sessionID, def, p.Modifiers, "keyDown"); err != nil {
		return nil, err
	}
	if err := c.dispatchKey(sessionID, def, p.Modifiers, "keyUp"); err != nil {
		return nil, err
	}
	return map[string]any{"pressed": p.Key}, nil
}

// Eval implements chrome.eval. The allowlist decision was made
// service-side before this call was delegated; here the expression
// simply runs and its value is serialized the 0.8.x way.
func (c *ChromeControl) Eval(p EvalParams) (any, error) {
	_, sessionID, err := c.activeSession()
	if err != nil {
		return nil, err
	}
	value, err := c.evaluate(sessionID, p.Expression)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": SerializeEvalValue(value)}, nil
}

func strOr(v any) string {
	s, _ := v.(string)
	return s
}

func boolOr(v any) bool {
	b, _ := v.(bool)
	return b
}
