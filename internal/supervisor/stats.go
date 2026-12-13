package supervisor

import (
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// statsCollector samples CPU and RSS of a process tree. CPU is in percent of one core.
type statsCollector struct {
	mu       sync.Mutex
	root     int32
	procs    map[int32]*process.Process
	lastScan time.Time
	lastCPU  float64
	lastMem  float64
	lastAt   time.Time
}

func newStatsCollector(pid int) *statsCollector {
	return &statsCollector{root: int32(pid), procs: map[int32]*process.Process{}}
}

func (c *statsCollector) sample() (cpu, memMB float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Avoid hammering the OS when several callers sample at once.
	if time.Since(c.lastAt) < 900*time.Millisecond && !c.lastAt.IsZero() {
		return c.lastCPU, c.lastMem
	}
	if time.Since(c.lastScan) > 10*time.Second || len(c.procs) == 0 {
		c.rescan()
	}
	var mem uint64
	for pid, p := range c.procs {
		pct, err := p.Percent(0)
		if err != nil {
			delete(c.procs, pid)
			continue
		}
		cpu += pct
		if mi, err := p.MemoryInfo(); err == nil {
			mem += mi.RSS
		}
	}
	c.lastCPU, c.lastMem, c.lastAt = cpu, float64(mem)/(1024*1024), time.Now()
	return c.lastCPU, c.lastMem
}

// rescan refreshes the set of processes in the tree, keeping existing handles
// so CPU deltas stay continuous.
func (c *statsCollector) rescan() {
	c.lastScan = time.Now()
	seen := map[int32]bool{}
	var walk func(pid int32, depth int)
	walk = func(pid int32, depth int) {
		if seen[pid] || depth > 4 {
			return
		}
		seen[pid] = true
		p, ok := c.procs[pid]
		if !ok {
			np, err := process.NewProcess(pid)
			if err != nil {
				return
			}
			p = np
			c.procs[pid] = p
			_, _ = p.Percent(0) // prime
		}
		kids, err := p.Children()
		if err != nil {
			return
		}
		for _, k := range kids {
			walk(k.Pid, depth+1)
		}
	}
	walk(c.root, 0)
	for pid := range c.procs {
		if !seen[pid] {
			delete(c.procs, pid)
		}
	}
}
