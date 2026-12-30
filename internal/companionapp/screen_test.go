package companionapp

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/png"
	"testing"
)

func TestComputeScaledSize(t *testing.T) {
	cases := []struct {
		nw, nh, mw int
		w, h       int
		scaled     bool
	}{
		{1920, 1080, 2560, 1920, 1080, false}, // never upscales
		{3440, 1440, 2560, 2560, 1072, true},  // the Yeti primary at the default cap
		{100, 50, 50, 50, 25, true},
		{100, 1, 50, 50, 1, true}, // height floored at 1
		{2560, 1440, 2560, 2560, 1440, false},
	}
	for _, c := range cases {
		w, h, scaled := ComputeScaledSize(c.nw, c.nh, c.mw)
		if w != c.w || h != c.h || scaled != c.scaled {
			t.Errorf("ComputeScaledSize(%d,%d,%d) = %d,%d,%v; want %d,%d,%v",
				c.nw, c.nh, c.mw, w, h, scaled, c.w, c.h, c.scaled)
		}
	}
}

func TestNormalizeDisplays(t *testing.T) {
	out, err := NormalizeDisplays([]RawDisplay{
		{Width: 3440, Height: 1440, ScaleFactor: 1, IsPrimary: true},
		{Width: 1920, Height: 1080, ScaleFactor: 0, IsPrimary: false},
	})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(out) != 2 || out[0].Index != 0 || out[1].Index != 1 {
		t.Fatalf("indexes: %+v", out)
	}
	if out[1].ScaleFactor != 1 {
		t.Fatalf("scaleFactor fallback = %v, want 1", out[1].ScaleFactor)
	}
	_, err = NormalizeDisplays([]RawDisplay{{Width: 0, Height: 100, ScaleFactor: 1}})
	wantErr(t, err, "tool_failed", "A display came back with no size.")
}

type fakeScreen struct {
	displays []RawDisplay
	img      image.Image
	err      error
}

func (f *fakeScreen) Displays() ([]RawDisplay, error) { return f.displays, f.err }
func (f *fakeScreen) CaptureNative(index int) (image.Image, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.img, nil
}

func newScreenService(p ScreenProvider) *ScreenService {
	return &ScreenService{Provider: p, Scale: ScaleBilinear}
}

func TestScreenList(t *testing.T) {
	svc := newScreenService(&fakeScreen{displays: []RawDisplay{
		{Width: 3440, Height: 1440, ScaleFactor: 1, IsPrimary: true},
		{Width: 1920, Height: 1080, ScaleFactor: 1.25},
	}})
	got, err := svc.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	m := got.(map[string]any)
	if m["count"] != 2 {
		t.Fatalf("count = %v", m["count"])
	}
	displays := m["displays"].([]map[string]any)
	if displays[0]["width"] != 3440 || displays[0]["isPrimary"] != true || displays[1]["scaleFactor"] != 1.25 {
		t.Fatalf("displays = %+v", displays)
	}
}

func TestScreenListEmpty(t *testing.T) {
	svc := newScreenService(&fakeScreen{displays: []RawDisplay{}})
	_, err := svc.List()
	wantErr(t, err, "no_screens", "No screens are available to list.")
}

func TestScreenCaptureDownscaleAndShape(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 50))
	svc := newScreenService(&fakeScreen{
		displays: []RawDisplay{{Width: 100, Height: 50, ScaleFactor: 1, IsPrimary: true}},
		img:      img,
	})
	got, err := svc.Capture(map[string]any{"maxWidth": float64(50)})
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}
	m := got.(map[string]any)
	if m["format"] != "png" || m["width"] != 50 || m["height"] != 25 || m["displayIndex"] != 0 {
		t.Fatalf("shape: %+v", m)
	}
	raw, err := base64.StdEncoding.DecodeString(m["dataBase64"].(string))
	if err != nil {
		t.Fatalf("base64: %v", err)
	}
	decoded, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("png: %v", err)
	}
	if decoded.Bounds().Dx() != 50 || decoded.Bounds().Dy() != 25 {
		t.Fatalf("png size = %v", decoded.Bounds())
	}
}

func TestScreenCaptureRangeError(t *testing.T) {
	svc := newScreenService(&fakeScreen{
		displays: []RawDisplay{{Width: 10, Height: 10, ScaleFactor: 1}},
		img:      image.NewRGBA(image.Rect(0, 0, 10, 10)),
	})
	_, err := svc.Capture(map[string]any{"displayIndex": float64(3)})
	wantErr(t, err, "invalid_params", `"displayIndex" 3 is out of range: 1 screen(s) available.`)
}

func TestScreenCaptureProviderFailure(t *testing.T) {
	svc := newScreenService(&fakeScreen{err: errors.New("boom")})
	_, err := svc.Capture(map[string]any{})
	wantErr(t, err, "tool_failed", "Screen capture failed: boom")
	_, err = svc.List()
	wantErr(t, err, "tool_failed", "Display listing failed: boom")
}

func TestScaleBilinearDimensions(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 4))
	out := ScaleBilinear(src, 2, 2)
	if out.Bounds().Dx() != 2 || out.Bounds().Dy() != 2 {
		t.Fatalf("scaled bounds = %v", out.Bounds())
	}
}
