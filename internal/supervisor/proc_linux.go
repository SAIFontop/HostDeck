//go:build linux

package supervisor

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
)

const cgroupRoot = "/sys/fs/cgroup"

type osProc struct {
	pid    int
	cgroup string
}

func prepareCmd(cmd *exec.Cmd) {
	// Own process group so we can signal the whole tree; die if HostDeck dies.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
}

var cgroupOnce sync.Once
var cgroupErr error

func cgroupBase() (string, error) {
	cgroupOnce.Do(func() {
		if _, err := os.Stat(filepath.Join(cgroupRoot, "cgroup.controllers")); err != nil {
			cgroupErr = errors.New("cgroups v2 not available")
			return
		}
		base := filepath.Join(cgroupRoot, "hostdeck")
		if err := os.MkdirAll(base, 0o755); err != nil {
			cgroupErr = fmt.Errorf("cgroups v2: %w", err)
			return
		}
		_ = os.WriteFile(filepath.Join(cgroupRoot, "cgroup.subtree_control"), []byte("+memory +cpu"), 0)
		if err := os.WriteFile(filepath.Join(base, "cgroup.subtree_control"), []byte("+memory +cpu"), 0); err != nil {
			cgroupErr = fmt.Errorf("cgroups v2 controllers: %w", err)
		}
	})
	if cgroupErr != nil {
		return "", cgroupErr
	}
	return filepath.Join(cgroupRoot, "hostdeck"), nil
}

var cgroupWarnOnce sync.Once

// attachProc moves the process into a cgroup v2 with memory/cpu limits when limits are set.
// When cgroups are unavailable it logs once and runs without limits.
func attachProc(cmd *exec.Cmd, id string, memoryMB, cpuPercent int) (*osProc, error) {
	p := &osProc{pid: cmd.Process.Pid}
	if memoryMB <= 0 && cpuPercent <= 0 {
		return p, nil
	}
	base, err := cgroupBase()
	if err != nil {
		cgroupWarnOnce.Do(func() { slog.Warn("resource limits disabled", "err", err) })
		return p, nil
	}
	dir := filepath.Join(base, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return p, err
	}
	if memoryMB > 0 {
		v := strconv.FormatInt(int64(hardMemoryLimitMB(memoryMB))<<20, 10)
		if err := os.WriteFile(filepath.Join(dir, "memory.max"), []byte(v), 0); err != nil {
			return p, err
		}
	} else {
		_ = os.WriteFile(filepath.Join(dir, "memory.max"), []byte("max"), 0)
	}
	if cpuPercent > 0 {
		v := fmt.Sprintf("%d 100000", cpuPercent*1000)
		if err := os.WriteFile(filepath.Join(dir, "cpu.max"), []byte(v), 0); err != nil {
			return p, err
		}
	} else {
		_ = os.WriteFile(filepath.Join(dir, "cpu.max"), []byte("max 100000"), 0)
	}
	if err := os.WriteFile(filepath.Join(dir, "cgroup.procs"), []byte(strconv.Itoa(p.pid)), 0); err != nil {
		return p, err
	}
	p.cgroup = dir
	return p, nil
}

func (p *osProc) Kill() {
	if p == nil {
		return
	}
	_ = syscall.Kill(-p.pid, syscall.SIGKILL)
	if p.cgroup != "" {
		_ = os.WriteFile(filepath.Join(p.cgroup, "cgroup.kill"), []byte("1"), 0)
	}
}

func (p *osProc) Interrupt() error { return syscall.Kill(-p.pid, syscall.SIGINT) }

func (p *osProc) Close() {
	if p != nil && p.cgroup != "" {
		_ = os.Remove(p.cgroup)
	}
}
