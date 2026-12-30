// Package companion defines the service↔companion protocol for the
// methods the Windows service cannot run itself: screen.* and the
// chrome.* family live in the per-user session companion (a service
// session has no desktop). The companion implementation — named-pipe
// transport, screen capture, Chrome DevTools control, tray — is
// build-order step 3; this package fixes the shared protocol types
// now so both sides build against one definition.
//
// Wire shape (named pipe, newline-delimited JSON, one request and
// one response per message):
//
//	request:  {"method": "chrome.eval", "params": {...}}
//	response: {"ok": true, "result": {...}}
//	          {"ok": false, "error": {"code": "...", "message": "..."}}
package companion

// Request is one delegated RPC call, params already validated by
// the service's dispatcher.
type Request struct {
	Method string         `json:"method"`
	Params map[string]any `json:"params"`
}

// Response is the companion's answer. Error carries the same
// code/message pair the RPC layer surfaces to the caller.
type Response struct {
	OK     bool       `json:"ok"`
	Result any        `json:"result,omitempty"`
	Error  *ErrorBody `json:"error,omitempty"`
}

// ErrorBody is a tool-level error.
type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Client is what the RPC dispatcher delegates companion-owned
// methods to.
type Client interface {
	Call(method string, params map[string]any) (any, error)
}

// ToolError is an error with an RPC error code, returned by Client
// implementations.
type ToolError struct {
	Code    string
	Message string
}

func (e *ToolError) Error() string { return e.Message }
