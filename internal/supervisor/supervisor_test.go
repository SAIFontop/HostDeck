package supervisor

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// The test binary doubles as a tiny fake game server when HD_FAKE_SERVER is set.
//
//	FAKE_MODE=normal  prints "Booting", then "Done! ready" and reads commands:
//	                  stop -> "Stopping" exit 0; crash -> exit 3; list -> players line; hang -> ignore stop
//	FAKE_MODE=crash   exits 7 right away
func TestMain(m *testing.M) {
	if os.Getenv("HD_FAKE_SERVER") == "1" {
		fakeServer()
		return
	}
	os.Exit(m.Run())
}

func fakeServer() {
	if os.Getenv("FAKE_MODE") == "crash" {
		fmt.Println("boom")
		os.Exit(7)
	}
	signal.Ignore(os.Interrupt) // must stop via the stop command or be killed
	fmt.Println("Booting")
	time.Sleep(100 * time.Millisecond)
	fmt.Println("\x1b[32mDone! ready\x1b[0m")
	hang := false
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		switch strings.TrimSpace(sc.Text()) {
		case "stop":
			if hang {
				continue
			}
			fmt.Println("Stopping")
			os.Exit(0)
		case "crash":
			os.Exit(3)
		case "list":
			fmt.Println("There are 2 of a max of 10 players online")
		case "hang":
			hang = true
			fmt.Println("hanging")
		default:
			fmt.Println("echo:", sc.Text())
		}
	}
	// stdin closed: keep running if hanging (forces kill), else exit cleanly.
	if hang {
		select {}
	}
}

type recorder struct {
	mu     sync.Mutex
	states []State
	lines  []string
}

func (r *recorder) state(s State) { r.mu.Lock(); r.states = append(r.states, s); r.mu.Unlock() }
func (r *recorder) line(l string) { r.mu.Lock(); r.lines = append(r.lines, l); r.mu.Unlock() }
func (r *recorder) has(sub string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.lines {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

func newFake(t *testing.T, mode string, autoRestart bool) (*Supervisor, *recorder) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	s := New(Options{
		ID:      "test",
		LogPath: t.TempDir() + "/console.log",
		Resolve: func() (Spec, error) {
			return Spec{
				Exe: exe, Args: []string{"-test.run=^$"},
				Env:            []string{"HD_FAKE_SERVER=1", "FAKE_MODE=" + mode},
				Dir:            t.TempDir(),
				StopCommand:    "stop",
				StopTimeout:    1500 * time.Millisecond,
				ReadyPattern:   regexp.MustCompile(`Done! ready`),
				PlayersPattern: regexp.MustCompile(`There are (\d+) of a max of (\d+) players`),
				ListCommand:    "list",
			}, nil
		},
		AutoRestart:     func() bool { return autoRestart },
		OnState:         rec.state,
		OnLine:          rec.line,
		RestartDelay:    100 * time.Millisecond,
		PlayersInterval: 200 * time.Millisecond,
	})
	t.Cleanup(func() {
		ctx, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		s.Close(ctx)
	})
	return s, rec
}

func waitFor(t *testing.T, s *Supervisor, want State) {
	t.Helper()
	ctx, c := context.WithTimeout(context.Background(), 10*time.Second)
	defer c()
	if err := s.WaitState(ctx, want); err != nil {
		t.Fatalf("waiting for %s: still %s", want, s.State())
	}
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestStartReadyStop(t *testing.T) {
	s, rec := newFake(t, "normal", false)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if st := s.State(); st != Starting && st != Running {
		t.Fatalf("after start: %s", st)
	}
	waitFor(t, s, Running)
	if err := s.Start(); err != ErrBusy {
		t.Fatalf("double start: %v", err)
	}
	if err := s.Command("hello"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "echo", func() bool { return rec.has("echo: hello") })

	// Player polling via listCommand + playersPattern.
	eventually(t, "players", func() bool { st := s.Stats(); return st != nil && st.Players == 2 && st.MaxPlayers == 10 })

	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, Stopped)
	if !rec.has("Stopping") {
		t.Fatal("stop command was not delivered")
	}
	if s.Stats() != nil {
		t.Fatal("stats must be nil when stopped")
	}
	if err := s.Command("x"); err != ErrNotRunning {
		t.Fatalf("command when stopped: %v", err)
	}
	lines := s.Lines(1000)
	if len(lines) == 0 || !strings.Contains(strings.Join(lines, "\n"), "Booting") {
		t.Fatal("console ring buffer missing output")
	}
	eventually(t, "stopped notification", func() bool {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		return len(rec.states) > 0 && rec.states[len(rec.states)-1] == Stopped
	})
	rec.mu.Lock()
	got := fmt.Sprint(rec.states)
	rec.mu.Unlock()
	if !strings.HasPrefix(got, "[starting running") {
		t.Fatalf("state sequence %s", got)
	}
}

func TestStopTimeoutKills(t *testing.T) {
	s, rec := newFake(t, "normal", false)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, Running)
	_ = s.Command("hang")
	eventually(t, "hang ack", func() bool { return rec.has("hanging") })
	start := time.Now()
	s.Stop()
	waitFor(t, s, Stopped)
	if d := time.Since(start); d < time.Second {
		t.Fatalf("killed too early: %v", d)
	}
	eventually(t, "timeout notice", func() bool { return rec.has("Stop timed out") })
}

func TestKill(t *testing.T) {
	s, _ := newFake(t, "normal", true)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, Running)
	if err := s.Kill(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, Stopped)
	time.Sleep(300 * time.Millisecond) // no auto-restart after a deliberate kill
	if s.State() != Stopped {
		t.Fatalf("restarted after kill: %s", s.State())
	}
}

func TestCrashWithoutAutoRestart(t *testing.T) {
	s, _ := newFake(t, "normal", false)
	s.Start()
	waitFor(t, s, Running)
	s.Command("crash")
	waitFor(t, s, Crashed)
	// Crashed servers can be started again.
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, Running)
}

func TestAutoRestartThenCrashLoopGuard(t *testing.T) {
	s, rec := newFake(t, "crash", true)
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, Crashed)
	eventually(t, "crash-loop guard notice", func() bool { return rec.has("Crash-loop guard") })
	n := 0
	rec.mu.Lock()
	for _, l := range rec.lines {
		if strings.Contains(l, "Process started") {
			n++
		}
	}
	rec.mu.Unlock()
	if n != 3 {
		t.Fatalf("expected 3 launches before giving up, got %d", n)
	}
}

func TestAutoRestartRecovers(t *testing.T) {
	s, rec := newFake(t, "normal", true)
	s.Start()
	waitFor(t, s, Running)
	s.Command("crash")
	eventually(t, "restart notice", func() bool { return rec.has("Restarting in") })
	eventually(t, "second launch", func() bool {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		n := 0
		for _, l := range rec.lines {
			if strings.Contains(l, "Process started") {
				n++
			}
		}
		return n == 2
	})
	waitFor(t, s, Running)
}

func TestStopDuringRestartDelay(t *testing.T) {
	s, _ := newFake(t, "normal", true)
	s.opt.RestartDelay = 2 * time.Second
	s.Start()
	waitFor(t, s, Running)
	s.Command("crash")
	eventually(t, "pending restart", func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.run == nil && s.state == Starting
	})
	s.Stop()
	if s.State() != Stopped {
		t.Fatalf("got %s", s.State())
	}
	time.Sleep(2500 * time.Millisecond)
	if s.State() != Stopped {
		t.Fatal("restart timer fired after stop")
	}
}

func TestRestart(t *testing.T) {
	s, rec := newFake(t, "normal", false)
	s.Start()
	waitFor(t, s, Running)
	ctx, c := context.WithTimeout(context.Background(), 10*time.Second)
	defer c()
	if err := s.Restart(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, Running)
	if !rec.has("Stopping") {
		t.Fatal("restart did not stop first")
	}
}

func TestResolveError(t *testing.T) {
	s := New(Options{ID: "x", Resolve: func() (Spec, error) { return Spec{}, fmt.Errorf("no java") }})
	if err := s.Start(); err == nil || !strings.Contains(err.Error(), "no java") {
		t.Fatalf("got %v", err)
	}
	if s.State() != Stopped {
		t.Fatalf("state %s", s.State())
	}
}

func TestRing(t *testing.T) {
	r := NewRing(3)
	if len(r.Last(10)) != 0 {
		t.Fatal("empty")
	}
	for i := 1; i <= 5; i++ {
		r.Append(fmt.Sprint(i))
	}
	if got := strings.Join(r.Last(10), ","); got != "3,4,5" {
		t.Fatal(got)
	}
	if got := strings.Join(r.Last(2), ","); got != "4,5" {
		t.Fatal(got)
	}
}
