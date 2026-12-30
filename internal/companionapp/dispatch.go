package companionapp

import (
	"musebridge/internal/companion"
)

// Dispatcher serves the companion side of the pipe: one delegated
// request in, one response out. Validation happens here (the
// service forwards raw params — see validate.go), then the call
// routes to the screen service or the Chrome controller.
type Dispatcher struct {
	Screen *ScreenService
	Chrome *ChromeControl
}

// Handle implements companion.HandlerFunc.
func (d *Dispatcher) Handle(req companion.Request) companion.Response {
	result, err := d.dispatch(req.Method, req.Params)
	if err != nil {
		if te, ok := err.(*companion.ToolError); ok {
			return companion.Response{OK: false, Error: &companion.ErrorBody{Code: te.Code, Message: te.Message}}
		}
		return companion.Response{OK: false, Error: &companion.ErrorBody{Code: "tool_failed", Message: err.Error()}}
	}
	return companion.Response{OK: true, Result: result}
}

func (d *Dispatcher) dispatch(method string, params map[string]any) (any, error) {
	if params == nil {
		params = map[string]any{}
	}
	switch method {
	case "screen.capture":
		return d.Screen.Capture(params)
	case "screen.list":
		return d.Screen.List()
	case "chrome.launch":
		p, err := ValidateLaunchParams(params)
		if err != nil {
			return nil, err
		}
		return d.Chrome.Launch(p)
	case "chrome.status":
		return d.Chrome.Status()
	case "chrome.close":
		return d.Chrome.Close()
	case "chrome.tabs":
		p, err := ValidateTabsParams(params)
		if err != nil {
			return nil, err
		}
		return d.Chrome.Tabs(p)
	case "chrome.navigate":
		p, err := ValidateNavigateParams(params)
		if err != nil {
			return nil, err
		}
		return d.Chrome.Navigate(p)
	case "chrome.snapshot":
		return d.Chrome.Snapshot(ValidateSnapshotParams(params))
	case "chrome.click":
		p, err := ValidateClickParams(params)
		if err != nil {
			return nil, err
		}
		return d.Chrome.Click(p)
	case "chrome.type":
		p, err := ValidateTypeParams(params)
		if err != nil {
			return nil, err
		}
		return d.Chrome.Type(p)
	case "chrome.press":
		p, err := ValidatePressParams(params)
		if err != nil {
			return nil, err
		}
		return d.Chrome.Press(p)
	case "chrome.eval":
		p, err := ValidateEvalParams(params)
		if err != nil {
			return nil, err
		}
		return d.Chrome.Eval(p)
	default:
		// Unreachable through the service's dispatcher (it rejects
		// unknown methods first); kept coherent just in case.
		return nil, toolErr("unknown_method", "Unknown method: "+method)
	}
}
