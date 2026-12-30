package companionapp

import (
	"image"
	"testing"

	"musebridge/internal/companion"
)

func testDispatcher() *Dispatcher {
	chrome := NewChromeControl(ChromeDeps{
		ProfileDir:       "/nonexistent-profile",
		FindChrome:       func() string { return "" },
		Spawn:            SpawnProcess,
		HTTPRequest:      HTTPJSONRequest,
		ConnectWebSocket: ConnectWebSocket,
	})
	return &Dispatcher{
		Screen: newScreenService(&fakeScreen{
			displays: []RawDisplay{{Width: 800, Height: 600, ScaleFactor: 1, IsPrimary: true}},
			img:      image.NewRGBA(image.Rect(0, 0, 8, 8)),
		}),
		Chrome: chrome,
	}
}

func TestDispatchScreenList(t *testing.T) {
	resp := testDispatcher().Handle(companion.Request{Method: "screen.list", Params: map[string]any{}})
	if !resp.OK {
		t.Fatalf("screen.list: %+v", resp.Error)
	}
	m := resp.Result.(map[string]any)
	if m["count"] != 1 {
		t.Fatalf("count = %v", m["count"])
	}
}

func TestDispatchChromeStatusNotRunning(t *testing.T) {
	resp := testDispatcher().Handle(companion.Request{Method: "chrome.status", Params: map[string]any{}})
	if !resp.OK {
		t.Fatalf("chrome.status: %+v", resp.Error)
	}
	m := resp.Result.(map[string]any)
	if m["running"] != false {
		t.Fatalf("running = %v", m["running"])
	}
}

func TestDispatchChromeTabsNotRunning(t *testing.T) {
	resp := testDispatcher().Handle(companion.Request{Method: "chrome.tabs", Params: map[string]any{"action": "list"}})
	if resp.OK || resp.Error == nil || resp.Error.Code != "not_running" {
		t.Fatalf("chrome.tabs = %+v", resp)
	}
}

func TestDispatchValidationPrecedesExecution(t *testing.T) {
	d := testDispatcher()
	resp := d.Handle(companion.Request{Method: "chrome.eval", Params: map[string]any{"expression": ""}})
	if resp.OK || resp.Error.Code != "invalid_params" {
		t.Fatalf("eval shape: %+v", resp)
	}
	resp = d.Handle(companion.Request{Method: "chrome.launch", Params: map[string]any{"url": "ftp://x"}})
	if resp.OK || resp.Error.Code != "invalid_params" {
		t.Fatalf("launch url: %+v", resp)
	}
	resp = d.Handle(companion.Request{Method: "screen.capture", Params: map[string]any{"maxWidth": float64(4)}})
	if resp.OK || resp.Error.Code != "invalid_params" {
		t.Fatalf("capture maxWidth: %+v", resp)
	}
}

func TestDispatchUnknownMethod(t *testing.T) {
	resp := testDispatcher().Handle(companion.Request{Method: "chrome.bogus", Params: map[string]any{}})
	if resp.OK || resp.Error.Code != "unknown_method" {
		t.Fatalf("unknown: %+v", resp)
	}
}
