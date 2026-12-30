package companionapp

import (
	"strings"
	"testing"

	"musebridge/internal/companion"
)

func wantErr(t *testing.T, err error, code, msgPart string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %s, got nil", code)
	}
	te, ok := err.(*companion.ToolError)
	if !ok {
		t.Fatalf("err type %T: %v", err, err)
	}
	if te.Code != code {
		t.Fatalf("code = %q, want %q (message %q)", te.Code, code, te.Message)
	}
	if msgPart != "" && !strings.Contains(te.Message, msgPart) {
		t.Fatalf("message = %q, want substring %q", te.Message, msgPart)
	}
}

func TestValidateCaptureParams(t *testing.T) {
	p, err := ValidateCaptureParams(map[string]any{})
	if err != nil || p.DisplayIndex != 0 || p.MaxWidth != 2560 {
		t.Fatalf("defaults: %+v, %v", p, err)
	}
	p, err = ValidateCaptureParams(map[string]any{"displayIndex": float64(1), "maxWidth": float64(1024)})
	if err != nil || p.DisplayIndex != 1 || p.MaxWidth != 1024 {
		t.Fatalf("explicit: %+v, %v", p, err)
	}
	_, err = ValidateCaptureParams(map[string]any{"displayIndex": float64(-1)})
	wantErr(t, err, "invalid_params", `"displayIndex" must be a non-negative integer`)
	_, err = ValidateCaptureParams(map[string]any{"displayIndex": 1.5})
	wantErr(t, err, "invalid_params", `"displayIndex" must be a non-negative integer`)
	_, err = ValidateCaptureParams(map[string]any{"displayIndex": "1"})
	wantErr(t, err, "invalid_params", `"displayIndex" must be a non-negative integer`)
	_, err = ValidateCaptureParams(map[string]any{"maxWidth": float64(8)})
	wantErr(t, err, "invalid_params", `"maxWidth" must be an integer between 16 and 16384`)
	_, err = ValidateCaptureParams(map[string]any{"maxWidth": float64(16385)})
	wantErr(t, err, "invalid_params", "between 16 and 16384")
}

func TestValidateLaunchParams(t *testing.T) {
	p, err := ValidateLaunchParams(map[string]any{})
	if err != nil || p.HasURL {
		t.Fatalf("empty: %+v, %v", p, err)
	}
	p, err = ValidateLaunchParams(map[string]any{"url": "https://example.com/"})
	if err != nil || !p.HasURL || p.URL != "https://example.com/" {
		t.Fatalf("url: %+v, %v", p, err)
	}
	p, err = ValidateLaunchParams(map[string]any{"url": "about:blank"})
	if err != nil || !p.HasURL {
		t.Fatalf("about:blank: %+v, %v", p, err)
	}
	_, err = ValidateLaunchParams(map[string]any{"url": "ftp://example.com"})
	wantErr(t, err, "invalid_params", "only allows http(s) URLs")
	_, err = ValidateLaunchParams(map[string]any{"url": ""})
	wantErr(t, err, "invalid_params", "requires a non-empty string URL")
	_, err = ValidateLaunchParams(map[string]any{"url": float64(3)})
	wantErr(t, err, "invalid_params", "requires a non-empty string URL")
}

func TestValidateTabsParams(t *testing.T) {
	p, err := ValidateTabsParams(map[string]any{})
	if err != nil || p.Action != "list" {
		t.Fatalf("default: %+v, %v", p, err)
	}
	_, err = ValidateTabsParams(map[string]any{"action": "bogus"})
	wantErr(t, err, "invalid_params", `"action" must be one of: list, open, activate, close`)
	_, err = ValidateTabsParams(map[string]any{"action": "open"})
	wantErr(t, err, "invalid_params", "requires a non-empty string URL")
	p, err = ValidateTabsParams(map[string]any{"action": "open", "url": "https://example.com"})
	if err != nil || p.URL != "https://example.com" {
		t.Fatalf("open: %+v, %v", p, err)
	}
	_, err = ValidateTabsParams(map[string]any{"action": "activate"})
	wantErr(t, err, "invalid_params", `requires a "targetId" from a tab list`)
	p, err = ValidateTabsParams(map[string]any{"action": "close", "targetId": "abc"})
	if err != nil || p.TargetID != "abc" {
		t.Fatalf("close: %+v, %v", p, err)
	}
}

func TestValidateNavigateParams(t *testing.T) {
	_, err := ValidateNavigateParams(map[string]any{})
	wantErr(t, err, "invalid_params", `requires a "url", or "action": back | forward | reload`)
	_, err = ValidateNavigateParams(map[string]any{"action": "sideways"})
	wantErr(t, err, "invalid_params", "back | forward | reload")
	p, err := ValidateNavigateParams(map[string]any{"action": "back"})
	if err != nil || p.Action != "back" || p.URL != "" {
		t.Fatalf("back: %+v, %v", p, err)
	}
	p, err = ValidateNavigateParams(map[string]any{"url": "https://example.com"})
	if err != nil || p.URL != "https://example.com" {
		t.Fatalf("url: %+v, %v", p, err)
	}
}

func TestValidateRefParams(t *testing.T) {
	_, err := ValidateClickParams(map[string]any{})
	wantErr(t, err, "invalid_params", `requires an element "id" from chrome.snapshot, or a CSS "selector"`)
	p, err := ValidateClickParams(map[string]any{"id": "e3"})
	if err != nil || p.Ref.ID != "e3" || p.Ref.Value() != "e3" || p.Ref.Label() != "element e3" {
		t.Fatalf("id ref: %+v, %v", p, err)
	}
	p, err = ValidateClickParams(map[string]any{"selector": "button.go"})
	if err != nil || p.Ref.Selector != "button.go" || p.Ref.Label() != `selector "button.go"` {
		t.Fatalf("selector ref: %+v, %v", p, err)
	}
	// id wins over selector, as in JS.
	p, err = ValidateClickParams(map[string]any{"id": "e1", "selector": "button"})
	if err != nil || p.Ref.ID != "e1" {
		t.Fatalf("id precedence: %+v, %v", p, err)
	}
}

func TestValidateTypeParams(t *testing.T) {
	_, err := ValidateTypeParams(map[string]any{"id": "e2"})
	wantErr(t, err, "invalid_params", `requires a non-empty string "text"`)
	p, err := ValidateTypeParams(map[string]any{"id": "e2", "text": "hello", "clear": true})
	if err != nil || p.Text != "hello" || !p.Clear {
		t.Fatalf("type: %+v, %v", p, err)
	}
}

func TestValidatePressParams(t *testing.T) {
	_, err := ValidatePressParams(map[string]any{})
	wantErr(t, err, "invalid_params", `requires a non-empty string "key"`)
	p, err := ValidatePressParams(map[string]any{"key": "Enter", "modifiers": []any{"Control", "Shift"}})
	if err != nil || p.Modifiers != ModControl|ModShift {
		t.Fatalf("press: %+v, %v", p, err)
	}
	_, err = ValidatePressParams(map[string]any{"key": "a", "modifiers": []any{"Bogus"}})
	wantErr(t, err, "invalid_params", `unknown modifier "Bogus" (Alt, Control, Meta, Shift)`)
	_, err = ValidatePressParams(map[string]any{"key": "a", "modifiers": "Control"})
	wantErr(t, err, "invalid_params", `"modifiers" must be an array of`)
}

func TestValidateEvalParams(t *testing.T) {
	_, err := ValidateEvalParams(map[string]any{})
	wantErr(t, err, "invalid_params", `requires a non-empty string "expression"`)
	_, err = ValidateEvalParams(map[string]any{"expression": "   "})
	wantErr(t, err, "invalid_params", "non-empty")
	p, err := ValidateEvalParams(map[string]any{"expression": " document.title "})
	if err != nil || p.Expression != " document.title " {
		t.Fatalf("eval keeps the expression verbatim: %+v, %v", p, err)
	}
}
