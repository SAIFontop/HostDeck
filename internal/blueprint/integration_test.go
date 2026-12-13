package blueprint

// Real-network integration checks. Opt-in:
//
//	HOSTDECK_IT=1 go test ./internal/blueprint -run Integration -v -timeout 30m
//
// HOSTDECK_IT_CACHE reuses a runtime cache between runs; HOSTDECK_IT_BLUEPRINTS limits which
// blueprints TestIntegrationBoot installs (comma separated, default minecraft-paper).

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hostdeck/hostdeck/blueprints"
)

func TestIntegrationBoot(t *testing.T) {
	if os.Getenv("HOSTDECK_IT") == "" {
		t.Skip("set HOSTDECK_IT=1 to run real-network integration tests")
	}
	bps, err := Load(blueprints.FS)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]*Blueprint{}
	for _, b := range bps {
		byID[b.ID] = b
	}
	cache := os.Getenv("HOSTDECK_IT_CACHE")
	if cache == "" {
		cache = filepath.Join(t.TempDir(), "cache")
	}
	ids := strings.Split(orDefault(os.Getenv("HOSTDECK_IT_BLUEPRINTS"), "minecraft-paper"), ",")
	for _, id := range ids {
		b := byID[strings.TrimSpace(id)]
		if b == nil {
			t.Fatalf("no blueprint %q", id)
		}
		t.Run(b.ID, func(t *testing.T) { integrationBoot(t, b, cache) })
	}
}

func integrationBoot(t *testing.T, b *Blueprint, cache string) {
	dir := filepath.Join(t.TempDir(), "server")
	agr := map[string]bool{}
	for _, a := range b.Agreements {
		agr[a.ID] = true
	}
	ports := map[string]int{}
	for _, p := range b.Ports {
		ports[p.Name] = p.Default + 7 // avoid clashing with anything already running
	}
	// Required secrets get test values; real keys can be passed as HOSTDECK_IT_KEY_<ID>.
	vars := map[string]string{}
	for _, v := range b.Variables {
		if v.Required && v.Default == "" {
			vars[v.Key] = "hostdeck123"
		}
	}
	keys := map[string]string{}
	for _, k := range b.Keys {
		if v := os.Getenv("HOSTDECK_IT_KEY_" + strings.ToUpper(k.ID)); v != "" {
			keys[k.ID] = v
		} else if k.Required {
			keys[k.ID] = "cfxk_hostdeck_integration_test"
		}
	}
	c := Context{
		ServerDir: dir, CacheDir: cache, Vars: vars, Ports: ports, Keys: keys,
		Agreements: agr, MemoryMB: 2048,
		Log: func(s string) { t.Log("[install] " + s) },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	if err := b.RunInstall(ctx, c); err != nil {
		t.Fatalf("install: %v", err)
	}
	l, err := b.ResolveStart(c)
	if err != nil {
		t.Fatalf("resolve start: %v", err)
	}
	t.Logf("launch: %s %q (dir %s, env %v)", l.Exe, l.Args, l.Dir, l.Env)

	cmd := exec.CommandContext(ctx, l.Exe, l.Args...)
	cmd.Dir = l.Dir
	cmd.Env = append(os.Environ(), l.Env...)
	stdin, _ := cmd.StdinPipe()
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	ready := regexp.MustCompile(b.Start.ReadyPattern)
	readyCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			line := sc.Text()
			t.Log("[server] " + line)
			if ready.MatchString(line) {
				select {
				case readyCh <- line:
				default:
				}
			}
		}
	}()
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait(); pw.Close() }()

	select {
	case line := <-readyCh:
		t.Logf("READY: %s", line)
	case err := <-exited:
		t.Fatalf("server exited before ready: %v", err)
	case <-time.After(5 * time.Minute):
		cmd.Process.Kill()
		t.Fatal("server not ready within 5 minutes")
	}
	if b.Stop.Command != "" {
		io.WriteString(stdin, b.Stop.Command+"\n")
	} else if runtime.GOOS == "windows" {
		// Delivering Ctrl-C to a child is the supervisor's job (console groups); just end it here.
		t.Log("stop is Ctrl-C for this game: killing in the test harness")
		cmd.Process.Kill()
	} else {
		cmd.Process.Signal(os.Interrupt)
	}
	select {
	case err := <-exited:
		t.Logf("stopped cleanly: %v", err)
	case <-time.After(time.Duration(b.Stop.TimeoutSec) * time.Second):
		cmd.Process.Kill()
		t.Error("server did not stop within the stop timeout")
	}
}
