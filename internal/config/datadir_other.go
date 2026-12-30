//go:build !windows

package config

// pinnedDataDir: the installer's pin lives in the Windows
// registry; other platforms have no pin.
func pinnedDataDir() string { return "" }

// PinnedDataDir is the exported form of pinnedDataDir.
func PinnedDataDir() string { return "" }
