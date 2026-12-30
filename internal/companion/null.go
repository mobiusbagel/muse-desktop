package companion

// Null is the milestone-1 Client: no companion is connected, so
// every delegated method fails cleanly — the same behavior 0.8.x
// had when its handler was built without a capturer or Chrome
// control wired in.
type Null struct{}

// Call always fails with tool_failed and the 0.8.x "not available"
// message for the method's family.
func (Null) Call(method string, _ map[string]any) (any, error) {
	msg := "Chrome control is not available in this run."
	if method == "screen.capture" || method == "screen.list" {
		msg = "Screen capture is not available in this run."
		if method == "screen.list" {
			msg = "Display listing is not available in this run."
		}
	}
	return nil, &ToolError{Code: "tool_failed", Message: msg}
}
