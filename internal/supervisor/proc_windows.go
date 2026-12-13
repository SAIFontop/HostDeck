//go:build windows

package supervisor

import (
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// osProc holds the Job Object that contains the server's process tree.
type osProc struct {
	job windows.Handle
	pid int
}

func prepareCmd(cmd *exec.Cmd) {
	// New process group: a Ctrl-C in HostDeck's console does not hit the server, and
	// we can send CTRL_BREAK to just this group. No console window is created.
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
		HideWindow:    true,
	}
}

type jobCPURateControl struct {
	ControlFlags uint32
	Value        uint32
}

const (
	jobCPURateControlEnable  = 0x1
	jobCPURateControlHardCap = 0x4
)

// attachProc puts the process into a Job Object with memory and CPU-rate limits.
// The job is also used to kill the whole tree. Errors are non-fatal: a non-nil
// *osProc is always returned (possibly without a job).
func attachProc(cmd *exec.Cmd, id string, memoryMB, cpuPercent int) (*osProc, error) {
	p := &osProc{pid: cmd.Process.Pid}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return p, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if memoryMB > 0 {
		info.BasicLimitInformation.LimitFlags |= windows.JOB_OBJECT_LIMIT_JOB_MEMORY
		info.JobMemoryLimit = uintptr(hardMemoryLimitMB(memoryMB)) << 20
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return p, err
	}
	var limitErr error
	if cpuPercent > 0 {
		// CpuRate is in 1/100 of a percent of the whole machine.
		rate := uint32(cpuPercent * 100 / runtime.NumCPU())
		if rate < 1 {
			rate = 1
		}
		if rate > 10000 {
			rate = 10000
		}
		ci := jobCPURateControl{ControlFlags: jobCPURateControlEnable | jobCPURateControlHardCap, Value: rate}
		if _, err := windows.SetInformationJobObject(job, windows.JobObjectCpuRateControlInformation,
			uintptr(unsafe.Pointer(&ci)), uint32(unsafe.Sizeof(ci))); err != nil {
			limitErr = err
		}
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.pid))
	if err != nil {
		windows.CloseHandle(job)
		return p, err
	}
	defer windows.CloseHandle(h)
	if err := windows.AssignProcessToJobObject(job, h); err != nil {
		windows.CloseHandle(job)
		return p, err
	}
	p.job = job
	return p, limitErr
}

// Kill terminates every process in the job.
func (p *osProc) Kill() {
	if p == nil {
		return
	}
	if p.job != 0 {
		_ = windows.TerminateJobObject(p.job, 1)
		return
	}
	if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(p.pid)); err == nil {
		_ = windows.TerminateProcess(h, 1)
		windows.CloseHandle(h)
	}
}

// Interrupt sends CTRL_BREAK to the process group (works when sharing a console).
func (p *osProc) Interrupt() error {
	return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(p.pid))
}

// Close releases the job handle (killing anything left inside).
func (p *osProc) Close() {
	if p != nil && p.job != 0 {
		windows.CloseHandle(p.job)
		p.job = 0
	}
}
