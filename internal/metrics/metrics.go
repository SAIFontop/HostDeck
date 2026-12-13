// Package metrics samples host information for the dashboard.
package metrics

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
)

type CPU struct {
	Model string  `json:"model"`
	Cores int     `json:"cores"`
	Usage float64 `json:"usage"`
}

type Usage struct {
	TotalMB uint64 `json:"totalMB"`
	UsedMB  uint64 `json:"usedMB"`
}

// SystemInfo is the API SystemInfo type.
type SystemInfo struct {
	Version   string `json:"version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Hostname  string `json:"hostname"`
	CPU       CPU    `json:"cpu"`
	Memory    Usage  `json:"memory"`
	Disk      Usage  `json:"disk"`
	UptimeSec uint64 `json:"uptimeSec"`
}

// Sampler keeps a fresh SystemInfo, refreshed in the background.
type Sampler struct {
	version string
	diskDir string

	mu   sync.RWMutex
	info SystemInfo
}

// NewSampler takes an initial sample. diskDir selects the volume reported as disk (the data dir).
func NewSampler(version, diskDir string) *Sampler {
	s := &Sampler{version: version, diskDir: diskDir}
	hn, _ := os.Hostname()
	s.info = SystemInfo{Version: version, OS: runtime.GOOS, Arch: runtime.GOARCH, Hostname: hn}
	s.info.CPU.Cores = runtime.NumCPU()
	if n, err := cpu.Counts(true); err == nil && n > 0 {
		s.info.CPU.Cores = n
	}
	if ci, err := cpu.Info(); err == nil && len(ci) > 0 {
		s.info.CPU.Model = ci[0].ModelName
	}
	if hi, err := host.Info(); err == nil && hi.Hostname != "" {
		s.info.Hostname = hi.Hostname
	}
	_, _ = cpu.Percent(0, false) // prime the delta
	s.refresh()
	return s
}

// Run refreshes every interval until ctx ends.
func (s *Sampler) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.refresh()
		}
	}
}

func (s *Sampler) refresh() {
	s.mu.RLock()
	info := s.info
	s.mu.RUnlock()
	if p, err := cpu.Percent(0, false); err == nil && len(p) > 0 {
		info.CPU.Usage = round1(p[0])
	}
	if vm, err := mem.VirtualMemory(); err == nil {
		info.Memory = Usage{TotalMB: vm.Total >> 20, UsedMB: vm.Used >> 20}
	}
	dir := s.diskDir
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if du, err := disk.Usage(volumeOf(dir)); err == nil {
		info.Disk = Usage{TotalMB: du.Total >> 20, UsedMB: du.Used >> 20}
	}
	if up, err := host.Uptime(); err == nil {
		info.UptimeSec = up
	}
	s.mu.Lock()
	s.info = info
	s.mu.Unlock()
}

func volumeOf(dir string) string {
	if runtime.GOOS == "windows" {
		if v := filepath.VolumeName(dir); v != "" {
			return v + `\`
		}
	}
	for {
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

// Info returns the latest sample.
func (s *Sampler) Info() SystemInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.info
}

func round1(f float64) float64 { return float64(int64(f*10+0.5)) / 10 }
