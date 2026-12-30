package companionapp

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// In-page scripts and key definitions, ported from 0.8.x
// chromeControl.js. The snapshot script is the contract: it tags
// every visible interactive element with data-muse-id in DOM
// order and returns the page as structured data. Password inputs
// report their TYPE only — never a value.

const ElementIDAttr = "data-muse-id"
const MaxSnapshotElements = 300
const MaxPageTextChars = 20_000
const MaxEvalResultChars = 64 * 1024

// SnapshotScript is the exact script 0.8.x evaluated, with the
// same constants baked in (element cap 300, page text cap 20,000).
const SnapshotScript = `(() => {
  const ATTR = 'data-muse-id';
  document.querySelectorAll('[' + ATTR + ']').forEach((el) => el.removeAttribute(ATTR));
  const SELECTOR = [
    'a[href]', 'button', 'input', 'select', 'textarea', 'summary',
    '[role="button"]', '[role="link"]', '[role="textbox"]',
    '[role="checkbox"]', '[role="radio"]', '[role="tab"]',
    '[contenteditable=""]', '[contenteditable="true"]',
  ].join(',');
  const out = [];
  let n = 0;
  let truncated = false;
  for (const el of document.querySelectorAll(SELECTOR)) {
    const rect = el.getBoundingClientRect();
    const style = window.getComputedStyle(el);
    if (style.display === 'none' || style.visibility === 'hidden') continue;
    if (rect.width === 0 && rect.height === 0) continue;
    n += 1;
    if (n > 300) { truncated = true; break; }
    const id = 'e' + n;
    el.setAttribute(ATTR, id);
    const item = {
      id,
      kind: el.tagName.toLowerCase(),
      x: Math.round(rect.x + rect.width / 2),
      y: Math.round(rect.y + rect.height / 2),
    };
    const type = el.getAttribute('type');
    if (type) item.type = type;
    const text = (el.innerText || el.textContent || '').trim().replace(/\s+/g, ' ').slice(0, 120);
    if (text) item.text = text;
    const label = el.getAttribute('aria-label');
    if (label) item.label = label.slice(0, 120);
    const placeholder = el.getAttribute('placeholder');
    if (placeholder) item.placeholder = placeholder.slice(0, 120);
    if (el.tagName === 'A' && el.href) item.href = el.href.slice(0, 300);
    if ((el.tagName === 'INPUT' || el.tagName === 'TEXTAREA') && type !== 'password') {
      if (el.value) item.value = String(el.value).slice(0, 200);
    }
    if (el.tagName === 'SELECT' && el.value) item.value = String(el.value).slice(0, 200);
    if ('checked' in el && (type === 'checkbox' || type === 'radio')) item.checked = Boolean(el.checked);
    if (el.disabled) item.disabled = true;
    out.push(item);
  }
  const text = (document.body ? document.body.innerText : '').slice(0, 20000);
  return { url: location.href, title: document.title, text, elements: out, truncated };
})()`

// jsQuote quotes a string as a JS/JSON string literal (no HTML
// escaping — selectors must survive verbatim).
func jsQuote(s string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimRight(b.String(), "\n")
}

func refLookup(ref Ref) string {
	if ref.ID != "" {
		return `document.querySelector('[data-muse-id="' + ` + jsQuote(ref.ID) + ` + '"]')`
	}
	return `document.querySelector(` + jsQuote(ref.Selector) + `)`
}

// buildRectScript resolves a ref to its center point, scrolling
// it into view first; null when the element is gone.
func buildRectScript(ref Ref) string {
	return `(() => {
    const el = ` + refLookup(ref) + `;
    if (!el) return null;
    el.scrollIntoViewIfNeeded ? el.scrollIntoViewIfNeeded() : el.scrollIntoView({ block: 'center' });
    const rect = el.getBoundingClientRect();
    return { x: Math.round(rect.x + rect.width / 2), y: Math.round(rect.y + rect.height / 2) };
  })()`
}

func buildFocusScript(ref Ref) string {
	return `(() => { const el = ` + refLookup(ref) + `; if (!el) return false; el.focus(); return true; })()`
}

// ---------------------------------------------------------------------------
// Key definitions for chrome.press (CDP Input.dispatchKeyEvent)
// ---------------------------------------------------------------------------

type keyDef struct {
	Key  string
	Code string
	VK   int
	Text string // "" = no text payload
}

var specialKeys = map[string]keyDef{
	"Enter":      {Key: "Enter", Code: "Enter", VK: 13, Text: "\r"},
	"Tab":        {Key: "Tab", Code: "Tab", VK: 9},
	"Escape":     {Key: "Escape", Code: "Escape", VK: 27},
	"Backspace":  {Key: "Backspace", Code: "Backspace", VK: 8},
	"Delete":     {Key: "Delete", Code: "Delete", VK: 46},
	"ArrowLeft":  {Key: "ArrowLeft", Code: "ArrowLeft", VK: 37},
	"ArrowUp":    {Key: "ArrowUp", Code: "ArrowUp", VK: 38},
	"ArrowRight": {Key: "ArrowRight", Code: "ArrowRight", VK: 39},
	"ArrowDown":  {Key: "ArrowDown", Code: "ArrowDown", VK: 40},
	"Home":       {Key: "Home", Code: "Home", VK: 36},
	"End":        {Key: "End", Code: "End", VK: 35},
	"PageUp":     {Key: "PageUp", Code: "PageUp", VK: 33},
	"PageDown":   {Key: "PageDown", Code: "PageDown", VK: 34},
	" ":          {Key: " ", Code: "Space", VK: 32, Text: " "},
	"Space":      {Key: " ", Code: "Space", VK: 32, Text: " "},
}

// KeyDefinition ports keyDefinition: special keys, F1–F12, or a
// single character; anything else is invalid_params.
func KeyDefinition(name string) (keyDef, error) {
	if def, ok := specialKeys[name]; ok {
		return def, nil
	}
	if n, ok := parseFKey(name); ok {
		return keyDef{Key: name, Code: name, VK: 111 + n}, nil
	}
	if utf8.RuneCountInString(name) == 1 {
		r, _ := utf8.DecodeRuneInString(name)
		upper := strings.ToUpper(name)
		upperR, _ := utf8.DecodeRuneInString(upper)
		isLetter := upperR >= 'A' && upperR <= 'Z'
		isDigit := r >= '0' && r <= '9'
		code := ""
		switch {
		case isLetter:
			code = "Key" + upper
		case isDigit:
			code = "Digit" + name
		}
		return keyDef{Key: name, Code: code, VK: int(upperR), Text: name}, nil
	}
	return keyDef{}, invalidParams(fmt.Sprintf(
		`chrome.press: unsupported key %s. Use a special key (Enter, Tab, Escape, `+
			`Backspace, Delete, arrows, Home, End, PageUp, PageDown, Space, F1-F12) or a single character.`,
		strconv.Quote(name)))
}

func parseFKey(name string) (int, bool) {
	if len(name) < 2 || name[0] != 'F' {
		return 0, false
	}
	n, err := strconv.Atoi(name[1:])
	if err != nil || n < 1 || n > 12 || name != "F"+strconv.Itoa(n) {
		return 0, false
	}
	return n, true
}

// SerializeEvalValue ports serializeEvalValue: undefined → null,
// strings pass through, everything else becomes its JSON text
// (yes — numbers and booleans come back as strings like "5" and
// "true"; that is 0.8.x's behavior and it is preserved). Overlong
// output is cut at 64K chars with an ellipsis marker. Lengths are
// counted in runes; JS counted UTF-16 code units — identical for
// the BMP, off only for astral characters.
func SerializeEvalValue(value any) any {
	if value == nil {
		return nil
	}
	if s, ok := value.(string); ok {
		return capEvalString(s)
	}
	data, err := json.Marshal(value)
	if err != nil {
		return capEvalString(fmt.Sprintf("%v", value))
	}
	return capEvalString(string(data))
}

func capEvalString(s string) string {
	runes := []rune(s)
	if len(runes) <= MaxEvalResultChars {
		return s
	}
	return string(runes[:MaxEvalResultChars]) + "…"
}
