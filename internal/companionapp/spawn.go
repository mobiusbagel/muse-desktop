package companionapp

import (
	"os/exec"
)

// execProcess adapts an os/exec.Cmd to the Process interface.
type execProcess struct {
	cmd  *exec.Cmd
	done chan struct{}
}

// SpawnProcess starts exe with args and returns its Process
// handle. The child is detached from stdio (0.8.x spawned with
// stdio: 'ignore'); its output goes nowhere.
func SpawnProcess(exe string, args []string) (Process, error) {
	cmd := exec.Command(exe, args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &execProcess{cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func (p *execProcess) Done() <-chan struct{} { return p.done }

func (p *execProcess) Kill() error {
	if p.cmd.Process == nil {
		return nil
	}
	return p.cmd.Process.Kill()
}
