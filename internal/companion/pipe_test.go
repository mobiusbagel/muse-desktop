package companion

import (
	"net"
	"testing"
	"time"
)

// wirePair connects a PipeClient to a ServeConn running the given
// handler, over an in-memory pipe.
func wirePair(t *testing.T, handler HandlerFunc) *PipeClient {
	t.Helper()
	serverConn, clientConn := net.Pipe()
	client := NewPipeClient()
	client.Attach(clientConn)
	go ServeConn(serverConn, handler)
	t.Cleanup(func() { clientConn.Close() })
	return client
}

func TestPipeRoundTripResult(t *testing.T) {
	client := wirePair(t, func(req Request) Response {
		return Response{OK: true, Result: map[string]any{"echo": req.Method, "n": float64(3)}}
	})
	got, err := client.Call("chrome.status", map[string]any{})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	m, ok := got.(map[string]any)
	if !ok || m["echo"] != "chrome.status" || m["n"] != float64(3) {
		t.Fatalf("result = %#v", got)
	}
}

func TestPipeErrorPassthrough(t *testing.T) {
	client := wirePair(t, func(req Request) Response {
		return Response{OK: false, Error: &ErrorBody{Code: "not_running", Message: "The controlled Chrome is not running. Call chrome.launch first."}}
	})
	_, err := client.Call("chrome.tabs", map[string]any{"action": "list"})
	te, ok := err.(*ToolError)
	if !ok {
		t.Fatalf("err type %T: %v", err, err)
	}
	if te.Code != "not_running" || te.Message != "The controlled Chrome is not running. Call chrome.launch first." {
		t.Fatalf("err = %#v", te)
	}
}

func TestPipeNoCompanionAnswersLikeNull(t *testing.T) {
	client := NewPipeClient()
	cases := map[string]string{
		"screen.capture":  "Screen capture is not available in this run.",
		"screen.list":     "Display listing is not available in this run.",
		"chrome.snapshot": "Chrome control is not available in this run.",
	}
	for method, want := range cases {
		_, err := client.Call(method, map[string]any{})
		te, ok := err.(*ToolError)
		if !ok || te.Code != "tool_failed" || te.Message != want {
			t.Fatalf("%s: err = %v, want tool_failed %q", method, err, want)
		}
	}
}

func TestPipeMidCallDisconnect(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	client := NewPipeClient()
	client.Attach(clientConn)
	// Handler that never answers: close the server end while the
	// call is in flight.
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, err := client.Call("screen.capture", map[string]any{})
		if err == nil {
			t.Error("Call unexpectedly succeeded")
			return
		}
		te, ok := err.(*ToolError)
		if !ok || te.Code != "tool_failed" {
			t.Errorf("err = %v, want tool_failed", err)
		}
	}()
	// Give the call a moment to write its request, then hang up.
	time.Sleep(100 * time.Millisecond)
	serverConn.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Call did not return after disconnect")
	}
	if client.Connected() {
		t.Fatal("client still reports connected after disconnect")
	}
}

func TestPipeAttachReplacesStaleConnection(t *testing.T) {
	client := NewPipeClient()
	_, stale := net.Pipe()
	client.Attach(stale)
	serverConn, clientConn := net.Pipe()
	go ServeConn(serverConn, func(req Request) Response {
		return Response{OK: true, Result: map[string]any{"fresh": true}}
	})
	client.Attach(clientConn)
	got, err := client.Call("screen.list", nil)
	if err != nil {
		t.Fatalf("Call after re-attach: %v", err)
	}
	if m := got.(map[string]any); m["fresh"] != true {
		t.Fatalf("result = %#v", got)
	}
}
