//go:build windows

package rpc

import (
	"os"
	"syscall"
	"time"
)

// birthTime reads the Windows creation time from the file's
// attribute data (Go's os.FileInfo has no portable birthtime).
func birthTime(info os.FileInfo) time.Time {
	if d, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, d.CreationTime.Nanoseconds())
	}
	return info.ModTime()
}
