//go:build windows

package companion

import (
	"net"
	"time"

	"github.com/Microsoft/go-winio"
)

// PipeSecurityDescriptor is the pipe's whole access policy: the
// service (SYSTEM) and local administrators have full access, and
// interactive logon sessions may read/write — that is the per-user
// companion, and nobody else. Network logons get nothing.
const PipeSecurityDescriptor = "D:(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGW;;;IU)"

// StartServer listens on the companion pipe and attaches every
// accepted connection to client. It runs for the life of the
// process; call it once from a goroutine.
func StartServer(client *PipeClient) {
	for {
		ln, err := winio.ListenPipe(PipeName, &winio.PipeConfig{
			SecurityDescriptor: PipeSecurityDescriptor,
			InputBufferSize:    1 << 20,
			OutputBufferSize:   1 << 20,
		})
		if err != nil {
			// Most likely another service instance owns the pipe.
			// Retry rather than die: the service must stay up for
			// fs/shell even if the companion channel never opens.
			time.Sleep(5 * time.Second)
			continue
		}
		for {
			conn, err := ln.Accept()
			if err != nil {
				break
			}
			// Detachment is lazy: if this companion dies with no
			// call in flight, the next Call's write/read fails and
			// detaches it (see PipeClient.Call). A fresh Attach
			// replaces the stale connection outright.
			client.Attach(conn)
		}
		ln.Close()
	}
}

// DialPipe connects to the service's companion pipe, waiting up to
// timeout for it to appear (the service may start after logon).
func DialPipe(timeout time.Duration) (net.Conn, error) {
	return winio.DialPipe(PipeName, &timeout)
}
