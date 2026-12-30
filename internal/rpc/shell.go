package rpc

import (
	"bytes"
	"sync"
)

// shell.run limits (0.4.0, unchanged): 30 s default timeout, 120 s
// hard cap, each output stream captured up to 64 KB.
const (
	DefaultShellTimeoutMs = 30_000
	MaxShellTimeoutMs     = 120_000
	shellOutputCapBytes   = 64 * 1024
)

// ShellResult is shell.run's return shape — identical field names
// to 0.8.x. ExitCode is null when the process died by signal.
type ShellResult struct {
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	ExitCode  *int   `json:"exitCode"`
	TimedOut  bool   `json:"timedOut"`
	Truncated bool   `json:"truncated"`
}

// capWriter keeps the first cap bytes written to it and reports
// whether anything was dropped.
type capWriter struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	room := w.limit - w.buf.Len()
	switch {
	case room <= 0:
		w.truncated = true
	case len(p) > room:
		w.buf.Write(p[:room])
		w.truncated = true
	default:
		w.buf.Write(p)
	}
	return len(p), nil
}

func (w *capWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func (w *capWriter) Truncated() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.truncated
}

// runShell runs command via the platform shell (see the
// build-tagged implementations) with the 0.8.x contract: the
// command travels as ONE argument to powershell.exe -Command (or
// /bin/sh -c off Windows), the working directory is the assistant
// folder, the process tree is killed on timeout, and each stream
// is capped at 64 KB.
func runShell(command string, timeoutMs int, cwd string) (any, error) {
	return runShellPlatform(command, timeoutMs, cwd)
}
