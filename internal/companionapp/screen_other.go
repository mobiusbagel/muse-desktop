//go:build !windows

package companionapp

import (
	"errors"
	"image"
)

// UnavailableScreen is the non-Windows ScreenProvider: development
// builds only — the shipped companion is a Windows binary. Its
// errors surface through ScreenService as the 0.8.x "not
// available" style tool failures.
type UnavailableScreen struct{}

func (UnavailableScreen) Displays() ([]RawDisplay, error) {
	return nil, errors.New("display enumeration is only available on Windows")
}

func (UnavailableScreen) CaptureNative(_ int) (image.Image, error) {
	return nil, errors.New("screen capture is only available on Windows")
}

// DefaultScreenProvider returns the platform's screen provider.
func DefaultScreenProvider() ScreenProvider { return UnavailableScreen{} }
