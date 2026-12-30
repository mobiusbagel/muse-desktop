//go:build !windows

package companionapp

// FindChrome finds nothing off Windows (development builds only;
// the shipped companion is a Windows binary).
func FindChrome() string { return "" }
