//go:build !windows

package rpc

import (
	"os"
	"time"
)

// birthTime on non-Windows platforms falls back to the modification
// time (development builds only; the shipped target is Windows,
// where the real creation time is read).
func birthTime(info os.FileInfo) time.Time {
	return info.ModTime()
}
