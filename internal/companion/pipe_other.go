//go:build !windows

package companion

import (
	"errors"
	"net"
	"time"
)

// StartServer is a no-op off Windows: named pipes are the Windows
// transport, and the dev builds on other platforms keep the Null
// behavior (PipeClient with nothing attached answers like Null).
func StartServer(_ *PipeClient) {}

// DialPipe always fails off Windows (development builds only; the
// shipped companion is a Windows binary).
func DialPipe(_ time.Duration) (net.Conn, error) {
	return nil, errors.New("named pipes are only available on Windows")
}
