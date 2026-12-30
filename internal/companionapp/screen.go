package companionapp

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
)

// Display is one enumerated monitor, in the wire shape screen.list
// returns. Width/Height are device-independent pixels (the
// Electron Display.size semantics of 0.8.x), ScaleFactor the DPI
// scale (1 = 100%).
type Display struct {
	Index       int     `json:"index"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	ScaleFactor float64 `json:"scaleFactor"`
	IsPrimary   bool    `json:"isPrimary"`
}

// RawDisplay is what a platform provider enumerates before
// normalization, in capture order (index = position).
type RawDisplay struct {
	Width       float64
	Height      float64
	ScaleFactor float64
	IsPrimary   bool
}

// ScreenProvider is the platform half of screen.*: enumerate the
// session's displays and capture one as a native-resolution image.
// Windows implements it with GDI; other platforms return the
// "not available" tool errors.
type ScreenProvider interface {
	// Displays returns the raw display list in capture order.
	Displays() ([]RawDisplay, error)
	// CapturePNG grabs display index at native resolution. The
	// service applies the maxWidth downscale afterwards (the
	// 0.8.x module did the same split: capturer + module scaling).
	CaptureNative(index int) (image.Image, error)
}

// ComputeScaledSize ports computeScaledSize: proportional,
// width-driven, never upscales; height follows the aspect ratio,
// rounded, floored at 1 px.
func ComputeScaledSize(nativeWidth, nativeHeight, maxWidth int) (width, height int, scaled bool) {
	if nativeWidth <= maxWidth {
		return nativeWidth, nativeHeight, false
	}
	h := int(float64(nativeHeight)*float64(maxWidth)/float64(nativeWidth) + 0.5)
	if h < 1 {
		h = 1
	}
	return maxWidth, h, true
}

// NormalizeDisplays ports normalizeDisplays: strict about size (a
// display without a positive size means the provider is broken —
// tool_failed, not a list entry); a missing/invalid scaleFactor
// falls back to 1 rather than failing the enumeration.
func NormalizeDisplays(raw []RawDisplay) ([]Display, error) {
	out := make([]Display, 0, len(raw))
	for i, r := range raw {
		if !(r.Width > 0) || !(r.Height > 0) {
			return nil, toolErr("tool_failed", "A display came back with no size.")
		}
		scale := r.ScaleFactor
		if !(scale > 0) {
			scale = 1
		}
		out = append(out, Display{
			Index:       i,
			Width:       int(r.Width),
			Height:      int(r.Height),
			ScaleFactor: scale,
			IsPrimary:   r.IsPrimary,
		})
	}
	return out, nil
}

// ScreenService is screen.* with 0.8.x semantics on top of a
// platform provider.
type ScreenService struct {
	Provider ScreenProvider
	// Scale resamples img to width×height. Injected so the pure
	// pipeline is testable; the production implementation is the
	// bilinear scaler in scale.go.
	Scale func(img image.Image, width, height int) image.Image
}

// List implements screen.list.
func (s *ScreenService) List() (any, error) {
	raw, err := s.Provider.Displays()
	if err != nil {
		return nil, toolErr("tool_failed", "Display listing failed: "+errText(err))
	}
	if raw == nil {
		return nil, toolErr("tool_failed", "The display provider returned no display list.")
	}
	displays, err := NormalizeDisplays(raw)
	if err != nil {
		return nil, err
	}
	if len(displays) == 0 {
		return nil, toolErr("no_screens", "No screens are available to list.")
	}
	list := make([]map[string]any, len(displays))
	for i, d := range displays {
		list[i] = displayMap(d)
	}
	return map[string]any{"displays": list, "count": len(list)}, nil
}

// Capture implements screen.capture.
func (s *ScreenService) Capture(params map[string]any) (any, error) {
	p, err := ValidateCaptureParams(params)
	if err != nil {
		return nil, err
	}
	// The display count comes from the same enumeration the
	// capture index addresses, so the range error can name it
	// (0.8.x learned it from the capturer's source list).
	raw, err := s.Provider.Displays()
	if err != nil {
		return nil, toolErr("tool_failed", "Screen capture failed: "+errText(err))
	}
	if len(raw) == 0 {
		return nil, toolErr("no_screens", "No screens are available to capture.")
	}
	if p.DisplayIndex >= len(raw) {
		return nil, invalidParams(fmt.Sprintf(
			`screen.capture "displayIndex" %d is out of range: %d screen(s) available.`,
			p.DisplayIndex, len(raw)))
	}
	img, err := s.Provider.CaptureNative(p.DisplayIndex)
	if err != nil {
		return nil, toolErr("tool_failed", "Screen capture failed: "+errText(err))
	}
	if img == nil {
		return nil, toolErr("tool_failed", "The screen capture came back empty.")
	}
	bounds := img.Bounds()
	nativeW, nativeH := bounds.Dx(), bounds.Dy()
	if nativeW <= 0 || nativeH <= 0 {
		return nil, toolErr("tool_failed", "The screen capture came back with no size.")
	}
	targetW, targetH, scaled := ComputeScaledSize(nativeW, nativeH, p.MaxWidth)
	final := img
	if scaled {
		final = s.Scale(img, targetW, targetH)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, final); err != nil {
		return nil, toolErr("tool_failed", "Screen capture failed: "+errText(err))
	}
	return map[string]any{
		"format":       "png",
		"width":        targetW,
		"height":       targetH,
		"displayIndex": p.DisplayIndex,
		"dataBase64":   base64.StdEncoding.EncodeToString(buf.Bytes()),
	}, nil
}

func displayMap(d Display) map[string]any {
	return map[string]any{
		"index":       d.Index,
		"width":       d.Width,
		"height":      d.Height,
		"scaleFactor": d.ScaleFactor,
		"isPrimary":   d.IsPrimary,
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
