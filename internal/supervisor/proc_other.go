//go:build !windows && !linux

package supervisor

import (
	"os/exec"
	"syscall"
)

type osProc struct{ pid int }

func prepareCmd(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func attachProc(cmd *exec.Cmd, id string, memoryMB, cpuPercent int) (*osProc, error) {
	return &osProc{pid: cmd.Process.Pid}, nil
}

func (p *osProc) Kill() {
	if p != nil {
		_ = syscall.Kill(-p.pid, syscall.SIGKILL)
	}
}
func (p *osProc) Interrupt() error { return syscall.Kill(-p.pid, syscall.SIGINT) }
func (p *osProc) Close()           {}
