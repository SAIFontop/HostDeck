// Package supervisor runs one game server process: start/stop/kill, console, crash handling,
// readiness, player polling, resource limits and stats.
package supervisor

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// State is the process state (a subset of the API ServerStatus).
type State string

const (
	Stopped  State = "stopped"
	Starting State = "starting"
	Running  State = "running"
	Stopping State = "stopping"
	Crashed  State = "crashed"
)

// Spec is a fully resolved launch description.
type Spec struct {
	Exe            string
	Args           []string
	Env            []string // KEY=VALUE appended to the HostDeck environment
	Dir            string
	StopCommand    string // sent to stdin; empty = interrupt (SIGINT / CTRL_BREAK)
	StopTimeout    time.Duration
	ReadyPattern   *regexp.Regexp // nil = running as soon as started
	PlayersPattern *regexp.Regexp
	ListCommand    string
	MemoryMB       int
	CPUPercent     int // 100 = one core
}

// Options configures a Supervisor.
type Options struct {
	ID          string
	LogPath     string               // console log file ("" = none)
	Resolve     func() (Spec, error) // called on every start
	AutoRestart func() bool          // read at crash time
	OnState     func(State)          // state changes
	OnLine      func(string)         // console lines (process output and HostDeck notices)
	Logger      *slog.Logger

	RestartDelay    time.Duration // default 3s
	CrashWindow     time.Duration // default 5m
	CrashLimit      int           // default 3
	PlayersInterval time.Duration // default 30s
	RingSize        int           // default 1000
}

var (
	ErrBusy       = errors.New("server is busy (starting, running or stopping)")
	ErrNotRunning = errors.New("server is not running")
)

// Supervisor manages the lifecycle of one process.
type Supervisor struct {
	opt     Options
	ring    *Ring
	log     *logFile
	logger  *slog.Logger
	mu      sync.Mutex
	state   State
	changed chan struct{} // closed and replaced on each state change

	notifyMu     sync.Mutex
	lastNotified State

	run          *runInfo
	wantStop     bool
	restartTimer *time.Timer
	crashes      []time.Time
	players      int
	maxPlayers   int
	stats        *statsCollector
	closed       bool
}

type runInfo struct {
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	proc      *osProc
	spec      Spec
	startedAt time.Time
	done      chan struct{} // closed when the process exited and was handled
	killTimer *time.Timer
}

// New returns a stopped supervisor.
func New(o Options) *Supervisor {
	if o.RestartDelay == 0 {
		o.RestartDelay = 3 * time.Second
	}
	if o.CrashWindow == 0 {
		o.CrashWindow = 5 * time.Minute
	}
	if o.CrashLimit == 0 {
		o.CrashLimit = 3
	}
	if o.PlayersInterval == 0 {
		o.PlayersInterval = 30 * time.Second
	}
	if o.RingSize == 0 {
		o.RingSize = 1000
	}
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	return &Supervisor{
		opt:          o,
		ring:         NewRing(o.RingSize),
		log:          newLogFile(o.LogPath, 10<<20),
		logger:       o.Logger.With("server", o.ID),
		state:        Stopped,
		lastNotified: Stopped,
		changed:      make(chan struct{}),
	}
}

// State returns the current state.
func (s *Supervisor) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Lines returns up to n recent console lines.
func (s *Supervisor) Lines(n int) []string { return s.ring.Last(n) }

// Record stores a line in the console buffer and log without broadcasting it.
func (s *Supervisor) Record(line string) {
	s.ring.Append(line)
	s.log.Write(line)
}

// Notice records and broadcasts a HostDeck message.
func (s *Supervisor) Notice(format string, a ...any) {
	s.emitLine("[HostDeck] " + fmt.Sprintf(format, a...))
}

func (s *Supervisor) emitLine(line string) {
	s.Record(line)
	if s.opt.OnLine != nil {
		s.opt.OnLine(line)
	}
}

// setState must be called with mu held. Callbacks run asynchronously-safe: OnState is
// invoked after unlocking via the returned func.
func (s *Supervisor) setStateLocked(st State) func() {
	if s.state == st {
		return func() {}
	}
	s.state = st
	close(s.changed)
	s.changed = make(chan struct{})
	return s.notifyState
}

// notifyState delivers the *current* state to OnState. Calls are serialized, and every
// state change is followed by one, so the last delivered value is always the latest state.
func (s *Supervisor) notifyState() {
	if s.opt.OnState == nil {
		return
	}
	s.notifyMu.Lock()
	defer s.notifyMu.Unlock()
	st := s.State()
	if st == s.lastNotified {
		return
	}
	s.lastNotified = st
	s.opt.OnState(st)
}

// Start launches the process. Allowed from stopped or crashed.
func (s *Supervisor) Start() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("supervisor closed")
	}
	if s.state != Stopped && s.state != Crashed {
		s.mu.Unlock()
		return ErrBusy
	}
	s.wantStop = false
	s.crashes = nil
	notify := s.setStateLocked(Starting)
	s.mu.Unlock()
	notify()
	if err := s.launch(); err != nil {
		s.Notice("Start failed: %v", err)
		s.mu.Lock()
		notify := s.setStateLocked(Stopped)
		s.mu.Unlock()
		notify()
		return err
	}
	return nil
}

// launch resolves the spec and starts the process. State must already be Starting.
func (s *Supervisor) launch() error {
	spec, err := s.opt.Resolve()
	if err != nil {
		return err
	}
	if spec.Exe == "" {
		return errors.New("no start command")
	}
	cmd := exec.Command(spec.Exe, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = append(os.Environ(), spec.Env...)
	prepareCmd(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return err
	}
	pw.Close()
	proc, perr := attachProc(cmd, s.opt.ID, spec.MemoryMB, spec.CPUPercent)
	if perr != nil {
		s.logger.Warn("resource limits not applied", "err", perr)
		s.Notice("Resource limits not applied: %v", perr)
	}
	r := &runInfo{cmd: cmd, stdin: stdin, proc: proc, spec: spec, startedAt: time.Now(), done: make(chan struct{})}

	s.mu.Lock()
	s.run = r
	s.players, s.maxPlayers = 0, 0
	s.stats = newStatsCollector(cmd.Process.Pid)
	var notify func()
	if spec.ReadyPattern == nil {
		notify = s.setStateLocked(Running)
	} else {
		notify = func() {}
	}
	s.mu.Unlock()
	notify()
	s.Notice("Process started (pid %d)", cmd.Process.Pid)

	readerDone := make(chan struct{})
	go s.readOutput(r, pr, readerDone)
	go s.wait(r, pr, readerDone)
	go s.pollPlayers(r)
	return nil
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func (s *Supervisor) readOutput(r *runInfo, pr *os.File, done chan struct{}) {
	defer close(done)
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		s.emitLine(line)
		plain := ansiRe.ReplaceAllString(line, "")
		if r.spec.ReadyPattern != nil && r.spec.ReadyPattern.MatchString(plain) {
			s.mu.Lock()
			notify := func() {}
			if s.run == r && s.state == Starting {
				notify = s.setStateLocked(Running)
			}
			s.mu.Unlock()
			notify()
		}
		if r.spec.PlayersPattern != nil {
			if m := r.spec.PlayersPattern.FindStringSubmatch(plain); m != nil {
				s.mu.Lock()
				if len(m) > 1 {
					s.players, _ = strconv.Atoi(m[1])
				}
				if len(m) > 2 {
					s.maxPlayers, _ = strconv.Atoi(m[2])
				}
				s.mu.Unlock()
			}
		}
	}
}

func (s *Supervisor) wait(r *runInfo, pr *os.File, readerDone chan struct{}) {
	err := r.cmd.Wait()
	// Make sure no orphaned child keeps the pipe (and our reader) alive.
	if r.proc != nil {
		r.proc.Kill()
	}
	select {
	case <-readerDone:
	case <-time.After(2 * time.Second):
	}
	pr.Close()
	<-readerDone
	if r.proc != nil {
		r.proc.Close()
	}
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}

	s.mu.Lock()
	if r.killTimer != nil {
		r.killTimer.Stop()
	}
	s.run = nil
	s.stats = nil
	s.players = 0
	wanted := s.wantStop
	var notify func()
	var msg string
	switch {
	case wanted || s.closed:
		notify = s.setStateLocked(Stopped)
		msg = fmt.Sprintf("Server stopped (exit code %d)", code)
	case code == 0:
		notify = s.setStateLocked(Stopped)
		msg = "Server exited (exit code 0)"
	default:
		now := time.Now()
		cut := now.Add(-s.opt.CrashWindow)
		kept := s.crashes[:0]
		for _, t := range s.crashes {
			if t.After(cut) {
				kept = append(kept, t)
			}
		}
		s.crashes = append(kept, now)
		auto := s.opt.AutoRestart != nil && s.opt.AutoRestart()
		if auto && len(s.crashes) < s.opt.CrashLimit {
			notify = s.setStateLocked(Starting)
			msg = fmt.Sprintf("Server crashed (exit code %d). Restarting in %s (crash %d/%d in %s)",
				code, s.opt.RestartDelay, len(s.crashes), s.opt.CrashLimit, s.opt.CrashWindow)
			s.restartTimer = time.AfterFunc(s.opt.RestartDelay, s.autoRestart)
		} else {
			notify = s.setStateLocked(Crashed)
			if auto {
				msg = fmt.Sprintf("Server crashed (exit code %d). Crash-loop guard: %d crashes in %s, not restarting",
					code, len(s.crashes), s.opt.CrashWindow)
			} else {
				msg = fmt.Sprintf("Server crashed (exit code %d)", code)
			}
		}
	}
	s.mu.Unlock()
	close(r.done)
	s.Notice("%s", msg)
	notify()
}

func (s *Supervisor) autoRestart() {
	s.mu.Lock()
	if s.state != Starting || s.run != nil || s.wantStop || s.closed {
		s.mu.Unlock()
		return
	}
	s.restartTimer = nil
	s.mu.Unlock()
	if err := s.launch(); err != nil {
		s.Notice("Restart failed: %v", err)
		s.mu.Lock()
		notify := s.setStateLocked(Crashed)
		s.mu.Unlock()
		notify()
	}
}

func (s *Supervisor) pollPlayers(r *runInfo) {
	if r.spec.ListCommand == "" || r.spec.PlayersPattern == nil {
		return
	}
	t := time.NewTicker(s.opt.PlayersInterval)
	defer t.Stop()
	for {
		select {
		case <-r.done:
			return
		case <-t.C:
			if s.State() == Running {
				_ = s.Command(r.spec.ListCommand)
			}
		}
	}
}

// Command writes a line to the process stdin.
func (s *Supervisor) Command(line string) error {
	s.mu.Lock()
	r := s.run
	st := s.state
	s.mu.Unlock()
	if r == nil || (st != Running && st != Starting && st != Stopping) {
		return ErrNotRunning
	}
	_, err := io.WriteString(r.stdin, strings.TrimRight(line, "\r\n")+"\n")
	return err
}

// Stop asks the process to stop (stop command or interrupt) and kills it after the timeout.
// It returns immediately; use WaitStopped to block.
func (s *Supervisor) Stop() error {
	s.mu.Lock()
	switch s.state {
	case Stopped, Crashed, Stopping:
		s.mu.Unlock()
		return nil
	}
	s.wantStop = true
	if s.run == nil { // waiting for an auto-restart
		if s.restartTimer != nil {
			s.restartTimer.Stop()
			s.restartTimer = nil
		}
		notify := s.setStateLocked(Stopped)
		s.mu.Unlock()
		notify()
		return nil
	}
	r := s.run
	notify := s.setStateLocked(Stopping)
	timeout := r.spec.StopTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	r.killTimer = time.AfterFunc(timeout, func() {
		select {
		case <-r.done:
		default:
			s.Notice("Stop timed out after %s, killing", timeout)
			r.kill()
		}
	})
	s.mu.Unlock()
	notify()

	if r.spec.StopCommand != "" {
		if _, err := io.WriteString(r.stdin, r.spec.StopCommand+"\n"); err != nil {
			r.interrupt()
		}
	} else {
		r.interrupt()
	}
	return nil
}

func (r *runInfo) kill() {
	if r.proc != nil {
		r.proc.Kill()
	}
	if r.cmd.Process != nil {
		_ = r.cmd.Process.Kill()
	}
}

func (r *runInfo) interrupt() {
	if r.proc != nil && r.proc.Interrupt() == nil {
		return
	}
	_ = r.stdin.Close()
}

// Kill terminates the process tree immediately.
func (s *Supervisor) Kill() error {
	s.mu.Lock()
	s.wantStop = true
	if s.restartTimer != nil {
		s.restartTimer.Stop()
		s.restartTimer = nil
	}
	r := s.run
	if r == nil {
		notify := func() {}
		if s.state == Starting || s.state == Stopping {
			notify = s.setStateLocked(Stopped)
		}
		s.mu.Unlock()
		notify()
		return nil
	}
	notify := s.setStateLocked(Stopping)
	s.mu.Unlock()
	notify()
	r.kill()
	return nil
}

// WaitStopped blocks until the state is stopped or crashed (or ctx ends).
func (s *Supervisor) WaitStopped(ctx context.Context) error {
	for {
		s.mu.Lock()
		st, ch := s.state, s.changed
		s.mu.Unlock()
		if st == Stopped || st == Crashed {
			return nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// WaitState blocks until the state equals want (or ctx ends).
func (s *Supervisor) WaitState(ctx context.Context, want State) error {
	for {
		s.mu.Lock()
		st, ch := s.state, s.changed
		s.mu.Unlock()
		if st == want {
			return nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// StopWait stops and waits up to the stop timeout plus a margin, killing if needed.
func (s *Supervisor) StopWait(ctx context.Context) error {
	if err := s.Stop(); err != nil {
		return err
	}
	return s.WaitStopped(ctx)
}

// Restart stops (waiting) then starts.
func (s *Supervisor) Restart(ctx context.Context) error {
	if err := s.StopWait(ctx); err != nil {
		return err
	}
	return s.Start()
}

// Close stops the process (if any) and prevents further starts.
func (s *Supervisor) Close(ctx context.Context) {
	_ = s.StopWait(ctx)
	if ctx.Err() != nil {
		_ = s.Kill()
		wctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = s.WaitStopped(wctx)
		cancel()
	}
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.log.Close()
}

// Stats is a snapshot of process usage.
type Stats struct {
	CPU        float64 `json:"cpu"`
	MemoryMB   float64 `json:"memoryMB"`
	Players    int     `json:"players"`
	MaxPlayers int     `json:"maxPlayers"`
	UptimeSec  int64   `json:"uptimeSec"`
}

// Stats returns usage, or nil when no process is running.
func (s *Supervisor) Stats() *Stats {
	s.mu.Lock()
	r, sc := s.run, s.stats
	players, maxP := s.players, s.maxPlayers
	s.mu.Unlock()
	if r == nil || sc == nil {
		return nil
	}
	cpu, mem := sc.sample()
	return &Stats{CPU: cpu, MemoryMB: mem, Players: players, MaxPlayers: maxP, UptimeSec: int64(time.Since(r.startedAt).Seconds())}
}

// PID returns the main process id, or 0.
func (s *Supervisor) PID() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run == nil || s.run.cmd.Process == nil {
		return 0
	}
	return s.run.cmd.Process.Pid
}
