// Package companionapp is the session companion's tool layer:
// parameter validation ported from 0.8.x, the screen provider, and
// the Chrome DevTools controller. cmd/companion wires it to the
// named pipe and the tray.
//
// Validation mirrors 0.8.x's rpc.js flow: in the Electron build the
// validators ran in the service process before the permission gate;
// in 1.0 the service forwards raw params and the companion validates
// on receipt (the one policy check that must precede delegation —
// chrome.eval's allowlist — is shape-independent and stays
// service-side in internal/rpc + internal/config). Error codes and
// messages are 0.8.x's, unchanged.
package companionapp

import (
	"math"
	"net/url"
	"strconv"
	"strings"

	"musebridge/internal/companion"
)

func toolErr(code, msg string) *companion.ToolError {
	return &companion.ToolError{Code: code, Message: msg}
}

func invalidParams(msg string) *companion.ToolError {
	return toolErr("invalid_params", msg)
}

func notRunning() *companion.ToolError {
	return toolErr("not_running", "The controlled Chrome is not running. Call chrome.launch first.")
}

// jsDisplayString renders a JSON value the way a JS template
// literal would, for error messages that embed the offending value.
func jsDisplayString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case nil:
		return "null"
	case bool:
		if t {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return "undefined"
	}
}

// strParam reads a string param; ok is false when absent or not a
// string (JSON params carry only the shapes encoding/json makes).
func strParam(params map[string]any, key string) (string, bool) {
	v, present := params[key]
	if !present {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// intParam reads an integer param the way JS Number.isInteger saw
// it: a JSON number with no fractional part.
func intParam(params map[string]any, key string) (int, bool, bool) {
	v, present := params[key]
	if !present {
		return 0, false, true
	}
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return 0, true, false
	}
	return int(f), true, true
}

// ---------------------------------------------------------------------------
// screen.capture params (0.8.x screenCapture.js)
// ---------------------------------------------------------------------------

const (
	DefaultDisplayIndex = 0
	DefaultMaxWidth     = 2560
	MinMaxWidth         = 16
	MaxMaxWidth         = 16384
)

// CaptureParams is screen.capture's validated parameter set.
type CaptureParams struct {
	DisplayIndex int
	MaxWidth     int
}

// ValidateCaptureParams ports validateCaptureParams: all params
// optional; anything non-integer or out of bounds is a caller bug
// reported as invalid_params, never clamped silently.
func ValidateCaptureParams(params map[string]any) (CaptureParams, error) {
	out := CaptureParams{DisplayIndex: DefaultDisplayIndex, MaxWidth: DefaultMaxWidth}
	if v, present, valid := intParam(params, "displayIndex"); present {
		if !valid || v < 0 {
			return out, invalidParams(`screen.capture "displayIndex" must be a non-negative integer.`)
		}
		out.DisplayIndex = v
	}
	if v, present, valid := intParam(params, "maxWidth"); present {
		if !valid || v < MinMaxWidth || v > MaxMaxWidth {
			return out, invalidParams(`screen.capture "maxWidth" must be an integer between 16 and 16384.`)
		}
		out.MaxWidth = v
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// chrome.* params (0.8.x chromeControl.js)
// ---------------------------------------------------------------------------

// assertHTTPURL ports assertHttpUrl: non-empty, parses, http(s) —
// with the one literal exception "about:blank".
func assertHTTPURL(value, what string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", invalidParams(what + " requires a non-empty string URL.")
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return "", invalidParams(what + " URL does not parse: " + value)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" && value != "about:blank" {
		return "", invalidParams(what + " only allows http(s) URLs, got: " + value)
	}
	return value, nil
}

// LaunchParams is chrome.launch's validated set (URL optional).
type LaunchParams struct {
	URL    string
	HasURL bool
}

func ValidateLaunchParams(params map[string]any) (LaunchParams, error) {
	var out LaunchParams
	// JS: `params.url !== undefined` — an explicit null still goes
	// through assertHttpUrl and fails its string check there.
	if v, present := params["url"]; present {
		s, _ := v.(string)
		u, err := assertHTTPURL(s, "chrome.launch")
		if err != nil {
			return out, err
		}
		out.URL, out.HasURL = u, true
	}
	return out, nil
}

// TabsParams is chrome.tabs' validated set.
type TabsParams struct {
	Action   string
	URL      string
	TargetID string
}

func ValidateTabsParams(params map[string]any) (TabsParams, error) {
	out := TabsParams{Action: "list"}
	if v, present := params["action"]; present {
		s, ok := v.(string)
		if !ok {
			return out, invalidParams(`chrome.tabs "action" must be one of: list, open, activate, close.`)
		}
		out.Action = s
	}
	switch out.Action {
	case "list", "open", "activate", "close":
	default:
		return out, invalidParams(`chrome.tabs "action" must be one of: list, open, activate, close.`)
	}
	if out.Action == "open" {
		s, _ := strParam(params, "url")
		u, err := assertHTTPURL(s, "chrome.tabs open")
		if err != nil {
			return out, err
		}
		out.URL = u
	}
	if out.Action == "activate" || out.Action == "close" {
		s, _ := strParam(params, "targetId")
		if s == "" {
			return out, invalidParams("chrome.tabs " + out.Action + ` requires a "targetId" from a tab list.`)
		}
		out.TargetID = s
	}
	return out, nil
}

// NavigateParams is chrome.navigate's validated set: exactly one
// of URL / Action is set.
type NavigateParams struct {
	URL    string
	Action string
}

func ValidateNavigateParams(params map[string]any) (NavigateParams, error) {
	var out NavigateParams
	if v, present := params["url"]; present {
		s, _ := v.(string)
		u, err := assertHTTPURL(s, "chrome.navigate")
		if err != nil {
			return out, err
		}
		out.URL = u
		return out, nil
	}
	if action, present := strParam(params, "action"); present {
		switch action {
		case "back", "forward", "reload":
			out.Action = action
			return out, nil
		}
	}
	return out, invalidParams(`chrome.navigate requires a "url", or "action": back | forward | reload.`)
}

// SnapshotParams is chrome.snapshot's validated set.
type SnapshotParams struct {
	Screenshot bool
}

func ValidateSnapshotParams(params map[string]any) SnapshotParams {
	b, _ := params["screenshot"].(bool)
	return SnapshotParams{Screenshot: b}
}

// Ref is an element reference: a snapshot id ("e3") or a raw CSS
// selector (0.8.x normalizeRef).
type Ref struct {
	ID       string
	Selector string
}

// Value is the reference as result fields report it: the id when
// there is one, else the selector.
func (r Ref) Value() string {
	if r.ID != "" {
		return r.ID
	}
	return r.Selector
}

// Label is the reference as error messages name it.
func (r Ref) Label() string {
	if r.ID != "" {
		return "element " + r.ID
	}
	return `selector "` + r.Selector + `"`
}

func normalizeRef(params map[string]any, method string) (Ref, error) {
	if s, _ := strParam(params, "id"); s != "" {
		return Ref{ID: s}, nil
	}
	if s, _ := strParam(params, "selector"); s != "" {
		return Ref{Selector: s}, nil
	}
	return Ref{}, invalidParams(method + ` requires an element "id" from chrome.snapshot, or a CSS "selector".`)
}

// ClickParams is chrome.click's validated set.
type ClickParams struct{ Ref Ref }

func ValidateClickParams(params map[string]any) (ClickParams, error) {
	ref, err := normalizeRef(params, "chrome.click")
	return ClickParams{Ref: ref}, err
}

// TypeParams is chrome.type's validated set.
type TypeParams struct {
	Ref   Ref
	Text  string
	Clear bool
}

func ValidateTypeParams(params map[string]any) (TypeParams, error) {
	var out TypeParams
	ref, err := normalizeRef(params, "chrome.type")
	if err != nil {
		return out, err
	}
	out.Ref = ref
	text, _ := strParam(params, "text")
	if text == "" {
		return out, invalidParams(`chrome.type requires a non-empty string "text".`)
	}
	out.Text = text
	out.Clear, _ = params["clear"].(bool)
	return out, nil
}

// Modifier bits for chrome.press (CDP Input.dispatchKeyEvent).
const (
	ModAlt     = 1
	ModControl = 2
	ModMeta    = 4
	ModShift   = 8
)

var modifierBits = map[string]int{"Alt": ModAlt, "Control": ModControl, "Meta": ModMeta, "Shift": ModShift}

// PressParams is chrome.press's validated set (modifiers already
// folded into the CDP bitmask).
type PressParams struct {
	Key       string
	Modifiers int
}

func ValidatePressParams(params map[string]any) (PressParams, error) {
	var out PressParams
	key, _ := strParam(params, "key")
	if key == "" {
		return out, invalidParams(`chrome.press requires a non-empty string "key" (e.g. "Enter", "Tab", "a").`)
	}
	out.Key = key
	if v, present := params["modifiers"]; present && v != nil {
		names, ok := v.([]any)
		if !ok {
			return out, invalidParams(`chrome.press "modifiers" must be an array of: Alt, Control, Meta, Shift.`)
		}
		for _, raw := range names {
			name, _ := raw.(string)
			bit, known := modifierBits[name]
			if !known {
				return out, invalidParams(`chrome.press: unknown modifier "` + jsDisplayString(raw) + `" (Alt, Control, Meta, Shift).`)
			}
			out.Modifiers |= bit
		}
	}
	return out, nil
}

// EvalParams is chrome.eval's validated set. The allowlist check
// itself is NOT here: it runs service-side before delegation
// (internal/rpc), byte-exact against the raw expression. This
// validator only enforces the shape, exactly as 0.8.x's did.
type EvalParams struct {
	Expression string
}

func ValidateEvalParams(params map[string]any) (EvalParams, error) {
	var out EvalParams
	expr, _ := strParam(params, "expression")
	if strings.TrimSpace(expr) == "" {
		return out, invalidParams(`chrome.eval requires a non-empty string "expression".`)
	}
	out.Expression = expr
	return out, nil
}
