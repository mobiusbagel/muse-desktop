//go:build windows

package rpc

import (
	"fmt"
	"os/exec"
	"syscall"
	"time"
)

// runShellPlatform is the Windows runner: powershell.exe with the
// command as a single -Command argument (never concatenated into
// another command string), tree-killed via taskkill /t on timeout.
func runShellPlatform(command string, timeoutMs int, cwd string) (any, error) {
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", command)
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	stdout := &capWriter{limit: shellOutputCapBytes}
	stderr := &capWriter{limit: shellOutputCapBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, errf("tool_failed", "Could not start the shell: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	timedOut := false
	var waitErr error
	select {
	case waitErr = <-done:
	case <-time.After(time.Duration(timeoutMs) * time.Millisecond):
		timedOut = true
		// taskkill /t takes the whole tree, like 0.8.x.
		_ = exec.Command("taskkill", "/pid", fmt.Sprint(cmd.Process.Pid), "/t", "/f").Run()
		waitErr = <-done
	}

	var exitCode *int
	if cmd.ProcessState != nil {
		if code := cmd.ProcessState.ExitCode(); code >= 0 {
			exitCode = &code
		}
	}
	if waitErr != nil && !timedOut {
		if _, isExit := waitErr.(*exec.ExitError); !isExit {
			return nil, errf("tool_failed", "Could not run the command: %v", waitErr)
		}
	}
	return ShellResult{
		Stdout:    stdout.String(),
		Stderr:    stderr.String(),
		ExitCode:  exitCode,
		TimedOut:  timedOut,
		Truncated: stdout.Truncated() || stderr.Truncated(),
	}, nil
}
