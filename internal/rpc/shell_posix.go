//go:build !windows

package rpc

import (
	"os/exec"
	"syscall"
	"time"
)

// runShellPlatform is the POSIX development runner: /bin/sh -c in
// its own process group, group-killed on timeout (the 0.8.x
// development behavior; Windows is the shipped target).
func runShellPlatform(command string, timeoutMs int, cwd string) (any, error) {
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir = cwd
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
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
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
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
