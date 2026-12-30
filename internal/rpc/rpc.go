// Package rpc is the tool dispatcher: method → capability → scope
// check (fs tools) → policy gate → tool, with one audit line per
// call. It ports 0.8.x's rpc.js with the 1.0 permissions model:
// config-only, no prompts. Where 0.8.x asked, 1.0 either allows or
// refuses — "ask" is not a mode anymore.
//
// Method set is exactly the 16 of 0.8.0. The service executes
// fs.list / fs.read / fs.write / shell.run itself; screen.* and
// chrome.* are delegated to the session companion (see the
// companion package). With no companion connected they fail with
// tool_failed, exactly as an unwired 0.8.x handler did.
package rpc

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"musebridge/internal/audit"
	"musebridge/internal/companion"
	"musebridge/internal/config"
	"musebridge/internal/scope"
)

// Error is an RPC-level error with the wire code the client sees.
type Error struct {
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

func errf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// MethodCapability maps each of the 16 methods to its capability —
// identical to 0.8.x (screen.list shares screen.capture;
// chrome.status/chrome.close share chrome.launch; chrome.click /
// chrome.press share chrome.act).
var MethodCapability = map[string]string{
	"fs.list":         "fs.list",
	"fs.read":         "fs.read",
	"fs.write":        "fs.write",
	"shell.run":       "shell.run",
	"screen.capture":  "screen.capture",
	"screen.list":     "screen.capture",
	"chrome.launch":   "chrome.launch",
	"chrome.status":   "chrome.launch",
	"chrome.close":    "chrome.launch",
	"chrome.tabs":     "chrome.tabs",
	"chrome.navigate": "chrome.navigate",
	"chrome.snapshot": "chrome.snapshot",
	"chrome.click":    "chrome.act",
	"chrome.press":    "chrome.act",
	"chrome.type":     "chrome.type",
	"chrome.eval":     "chrome.eval",
}

var fsMethods = map[string]bool{"fs.list": true, "fs.read": true, "fs.write": true}

// refusalCodes are the error codes whose audit outcome is
// "refused" rather than "error" (0.8.x's REFUSAL_CODES;
// permission_timeout and storage_moving cannot occur in 1.0 — no
// prompts, no folder moves — but stay in the set for parity).
var refusalCodes = map[string]bool{
	"permission_denied":  true,
	"permission_timeout": true,
	"scope_refused":      true,
	"storage_moving":     true,
}

// Handler dispatches RPC calls. DataDir holds config.toml, the
// token, and the logs; AssistantFolder is the startup-configured
// assistant folder; Companion receives screen.*/chrome.* calls.
type Handler struct {
	DataDir         string
	AssistantFolder string
	Companion       companion.Client
}

// Handle runs one RPC call end to end and returns its result, or
// an *Error. Exactly one audit line is appended per call.
func (h *Handler) Handle(method string, params map[string]any) (any, error) {
	if params == nil {
		params = map[string]any{}
	}
	result, decision, err := h.dispatch(method, params)
	var rpcErr *Error
	if err != nil {
		if e, ok := err.(*Error); ok {
			rpcErr = e
		} else if te, ok := err.(*companion.ToolError); ok {
			rpcErr = &Error{Code: te.Code, Message: te.Message}
		} else {
			rpcErr = &Error{Code: "tool_failed", Message: err.Error()}
		}
		outcome := "error"
		if refusalCodes[rpcErr.Code] {
			outcome = "refused"
		}
		h.writeAudit(method, params, decision, outcome, rpcErr.Code, nil)
		return nil, rpcErr
	}
	h.writeAudit(method, params, decision, "ok", "", result)
	return result, nil
}

func (h *Handler) writeAudit(method string, params map[string]any, decision, outcome, errorCode string, result any) {
	audit.AppendAudit(h.DataDir, audit.Entry{
		Method:   method,
		Params:   paramsSummary(method, params, result),
		Decision: decision,
		Outcome:  outcome,
		Error:    errorCode,
	})
}

func (h *Handler) dispatch(method string, params map[string]any) (any, string, error) {
	capability, known := MethodCapability[method]
	if !known {
		return nil, "unknown-method", errf("unknown_method", "Unknown method: %s", method)
	}

	policy := config.LoadPolicy(h.DataDir)

	// shell.run validates its command BEFORE the gate (0.8.x: the
	// prompt had to show exactly what would run; in 1.0 the audit
	// summary is the command, so the same rule holds).
	if method == "shell.run" {
		cmd, _ := params["command"].(string)
		if strings.TrimSpace(cmd) == "" {
			return nil, "none", errf("invalid_params", "shell.run requires a non-empty string \"command\" parameter.")
		}
	}

	// Scope first for the fs tools: never gate a path that will be
	// refused anyway.
	var canonicalTarget string
	if fsMethods[method] {
		rawPath, present := params["path"]
		if method == "fs.list" && (!present || rawPath == "") {
			rawPath = "."
		}
		requested, ok := rawPath.(string)
		if !ok || strings.TrimSpace(requested) == "" {
			return nil, "none", errf("invalid_params", "A non-empty \"path\" parameter is required.")
		}
		canonicalTarget = scope.Resolve(requested, h.AssistantFolder)
		if !scope.InScope(canonicalTarget, h.AssistantFolder, policy.ApprovedFolders) {
			return nil, "scope-refused", errf("scope_refused",
				"Path is outside the assistant folder and approved folders: %s", canonicalTarget)
		}
	}

	// The gate: config decides, nothing asks.
	decision := "allow"
	switch policy.EffectiveMode(capability) {
	case config.ModeDeny:
		return nil, "deny", errf("permission_denied",
			"Capability %q is set to \"deny\" in config.toml.", capability)
	case config.ModeAllowlist:
		// Only chrome.eval can resolve to allowlist mode.
		expr, _ := params["expression"].(string)
		if !policy.IsChromeEvalAllowed(expr) {
			return nil, "deny", errf("permission_denied",
				"chrome.eval expression is not on the allowlist in config.toml.")
		}
		decision = "allowlist"
	}

	result, err := h.execute(method, params, canonicalTarget)
	return result, decision, err
}

func (h *Handler) execute(method string, params map[string]any, canonicalTarget string) (any, error) {
	switch method {
	case "fs.list":
		return fsList(canonicalTarget)
	case "fs.read":
		return fsRead(canonicalTarget)
	case "fs.write":
		content, ok := params["content"].(string)
		if !ok {
			return nil, errf("invalid_params", "fs.write requires a string \"content\" parameter.")
		}
		return fsWrite(canonicalTarget, content)
	case "shell.run":
		command, _ := params["command"].(string)
		return runShell(command, shellTimeoutMs(params), h.AssistantFolder)
	default:
		// screen.* and chrome.* belong to the companion.
		return h.companion().Call(method, params)
	}
}

func (h *Handler) companion() companion.Client {
	if h.Companion != nil {
		return h.Companion
	}
	return companion.Null{}
}

// shellTimeoutMs resolves shell.run's timeout exactly as 0.8.x:
// a finite number > 0 is floored and capped at 120 s; anything
// else gets the 30 s default.
func shellTimeoutMs(params map[string]any) int {
	if v, ok := jsNumber(params["timeoutMs"]); ok && v > 0 {
		ms := int(math.Floor(v))
		if ms > MaxShellTimeoutMs {
			ms = MaxShellTimeoutMs
		}
		return ms
	}
	return DefaultShellTimeoutMs
}

// jsNumber mirrors JavaScript's Number() for the shapes a JSON
// params object can carry: numbers pass through, numeric strings
// parse, everything else is NaN (reported as not-ok).
func jsNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	}
	return 0, false
}

// capCommandForAudit caps a shell command / eval expression for
// the audit summary: first 500 chars + an ellipsis marker when
// clipped (0.8.x's AUDIT_COMMAND_CAP_CHARS).
func capCommandForAudit(command string) string {
	runes := []rune(command)
	if len(runes) <= auditCommandCapChars {
		return command
	}
	return string(runes[:auditCommandCapChars]) + "…"
}

// paramsSummary builds the audit params summary: paths / targets /
// sizes only — never file contents. shell.run and chrome.eval are
// the deliberate exceptions: the (capped) command/expression IS
// the summary. Identical rules to 0.8.x's paramsSummary.
func paramsSummary(method string, params map[string]any, result any) map[string]any {
	switch method {
	case "fs.list", "fs.read":
		return map[string]any{"path": params["path"]}
	case "fs.write":
		bytes := 0
		if s, ok := params["content"].(string); ok {
			bytes = len([]byte(s))
		}
		return map[string]any{"path": params["path"], "bytes": bytes}
	case "shell.run":
		cmd, _ := params["command"].(string)
		return map[string]any{"summary": capCommandForAudit(cmd)}
	case "screen.capture":
		summary := map[string]any{"displayIndex": params["displayIndex"]}
		if r, ok := result.(map[string]any); ok {
			if w, ok := r["width"]; ok {
				summary["width"] = w
			}
			if hgt, ok := r["height"]; ok {
				summary["height"] = hgt
			}
		}
		return summary
	case "screen.list":
		if r, ok := result.(map[string]any); ok {
			if c, ok := r["count"]; ok {
				return map[string]any{"count": c}
			}
		}
		return map[string]any{}
	case "chrome.launch":
		return map[string]any{"url": params["url"]}
	case "chrome.tabs":
		summary := map[string]any{"action": params["action"]}
		if v, ok := params["url"]; ok {
			summary["url"] = v
		}
		if v, ok := params["targetId"]; ok {
			summary["targetId"] = v
		}
		return summary
	case "chrome.navigate":
		summary := map[string]any{}
		if v, ok := params["url"]; ok {
			summary["url"] = v
		}
		if v, ok := params["action"]; ok {
			summary["action"] = v
		}
		return summary
	case "chrome.click":
		ref := params["id"]
		if ref == nil {
			ref = params["selector"]
		}
		return map[string]any{"ref": ref}
	case "chrome.type":
		ref := params["id"]
		if ref == nil {
			ref = params["selector"]
		}
		chars := 0
		if s, ok := params["text"].(string); ok {
			chars = len([]rune(s))
		}
		return map[string]any{"ref": ref, "chars": chars}
	case "chrome.press":
		return map[string]any{"key": params["key"]}
	case "chrome.eval":
		expr, _ := params["expression"].(string)
		return map[string]any{"summary": capCommandForAudit(expr)}
	default:
		return map[string]any{}
	}
}
