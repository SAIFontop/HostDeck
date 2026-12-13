package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/hostdeck/hostdeck/internal/auth"
	"github.com/hostdeck/hostdeck/internal/backup"
	"github.com/hostdeck/hostdeck/internal/blueprint"
	"github.com/hostdeck/hostdeck/internal/config"
	"github.com/hostdeck/hostdeck/internal/db"
	"github.com/hostdeck/hostdeck/internal/events"
	"github.com/hostdeck/hostdeck/internal/metrics"
	"github.com/hostdeck/hostdeck/internal/scheduler"
	"github.com/hostdeck/hostdeck/internal/server"
)

func TestMain(m *testing.M) {
	if os.Getenv("HD_FAKE_SERVER") == "1" {
		fmt.Println("Done! ready")
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			if sc.Text() == "stop" {
				fmt.Println("bye")
				if f := os.Getenv("HD_STOP_MARKER"); f != "" {
					os.WriteFile(f, []byte("graceful"), 0o644)
				}
				os.Exit(0)
			}
			fmt.Println("echo:", sc.Text())
		}
		return
	}
	os.Exit(m.Run())
}

func testBlueprint(t *testing.T) *blueprint.Blueprint {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := blueprint.Command{Exe: exe, Args: []string{"-test.run=^$"}}
	return &blueprint.Blueprint{
		ID: "test-game", Name: "Test Game", Category: "other", OS: []string{"linux", "windows"},
		Requirements: blueprint.Requirements{Runtime: "none", MinMemoryMB: 256, RecommendedMemoryMB: 512},
		Variables:    []blueprint.Variable{{Key: "max_players", Label: "Max players", Type: "number", Default: "10"}},
		Agreements: []blueprint.Agreement{{ID: "eula", Label: "Accept EULA", Required: true,
			Write: &blueprint.FileWrite{File: "eula.txt", Content: "eula=true\n"}}},
		Keys:   []blueprint.Key{{ID: "test_key", Label: "Test key", Pattern: `^tk_[a-z0-9]+$`}},
		Ports:  []blueprint.PortSpec{{Name: "game", Default: 41000, Protocol: "tcp"}},
		Start:  blueprint.StartSpec{Linux: cmd, Windows: cmd, Env: map[string]string{"HD_FAKE_SERVER": "1"}, ReadyPattern: `Done! ready`},
		Stop:   blueprint.StopSpec{Command: "stop", TimeoutSec: 5},
		Backup: blueprint.BackupSpec{Include: []string{"*"}, Exclude: []string{"logs"}},
	}
}

type env struct {
	t   *testing.T
	srv *httptest.Server
	c   *http.Client
	mgr *server.Manager
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Config{DataDir: dir}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(cfg.DBPath(), cfg.SecretPath())
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := events.NewHub()
	bk := backup.NewService(d, cfg.BackupsDir(), log)
	mgr := server.New(server.Options{Config: cfg, DB: d, Hub: hub, Backups: bk, Blueprints: []*blueprint.Blueprint{testBlueprint(t)},
		Logger: log, PortProbe: func(int, string) bool { return true }})
	if err := mgr.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	sch := scheduler.New(d, mgr, log)
	mgr.OnDelete(sch.RemoveServer)
	sch.Start(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	h := New(ctx, Deps{DB: d, Auth: auth.New(d), Servers: mgr, Backups: bk, Scheduler: sch, Hub: hub,
		Metrics: metrics.NewSampler("test", dir), Logger: log,
		UI: fstest.MapFS{"index.html": {Data: []byte("<html>ui</html>")}, "assets/app.js": {Data: []byte("js")}}})
	srv := httptest.NewServer(h)
	t.Cleanup(func() {
		cancel()
		srv.Close()
		sctx, c := context.WithTimeout(context.Background(), 20*time.Second)
		mgr.Shutdown(sctx)
		c()
		sch.Stop(context.Background())
		d.Close()
	})
	jar, _ := cookiejar.New(nil)
	return &env{t: t, srv: srv, c: &http.Client{Jar: jar}, mgr: mgr}
}

func (e *env) do(method, path string, body any, out any) int {
	e.t.Helper()
	var r io.Reader
	ct := "application/json"
	switch b := body.(type) {
	case nil:
	case string:
		r, ct = strings.NewReader(b), "text/plain"
	case *bytes.Buffer:
		r = b
	default:
		data, _ := json.Marshal(b)
		r = bytes.NewReader(data)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, r)
	req.Header.Set("Content-Type", ct)
	if method != http.MethodGet {
		req.Header.Set("X-HostDeck", "1")
	}
	resp, err := e.c.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if out != nil {
		if s, ok := out.(*string); ok {
			*s = string(data)
		} else if err := json.Unmarshal(data, out); err != nil {
			e.t.Fatalf("%s %s: decode %q: %v", method, path, data, err)
		}
	}
	return resp.StatusCode
}

type apiErr struct {
	Error struct{ Code, Message string } `json:"error"`
}

func expect(t *testing.T, what string, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: status %d, want %d", what, got, want)
	}
}

func TestEndToEnd(t *testing.T) {
	e := newEnv(t)

	// --- setup & auth ---
	var st map[string]bool
	expect(t, "setup status", e.do("GET", "/api/setup/status", nil, &st), 200)
	if !st["needsSetup"] {
		t.Fatal("needsSetup should be true")
	}
	var ae apiErr
	expect(t, "me before setup", e.do("GET", "/api/auth/me", nil, &ae), 401)
	if ae.Error.Code != "setup_required" {
		t.Fatalf("code %q", ae.Error.Code)
	}
	// CSRF guard
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/setup", strings.NewReader(`{"username":"owner","password":"password123"}`))
	resp, _ := e.c.Do(req)
	resp.Body.Close()
	expect(t, "setup without X-HostDeck", resp.StatusCode, 403)

	var ur struct{ User db.User }
	expect(t, "setup", e.do("POST", "/api/setup", map[string]string{"username": "owner", "password": "password123"}, &ur), 200)
	if ur.User.Role != "owner" {
		t.Fatalf("role %q", ur.User.Role)
	}
	expect(t, "setup again", e.do("POST", "/api/setup", map[string]string{"username": "x", "password": "password123"}, &ae), 409)
	expect(t, "me", e.do("GET", "/api/auth/me", nil, &ur), 200)

	// second device
	jar2, _ := cookiejar.New(nil)
	e2 := &env{t: t, srv: e.srv, c: &http.Client{Jar: jar2}}
	expect(t, "login wrong", e2.do("POST", "/api/auth/login", map[string]string{"username": "owner", "password": "bad-password"}, &ae), 401)
	expect(t, "login", e2.do("POST", "/api/auth/login", map[string]string{"username": "owner", "password": "password123"}, &ur), 200)

	var sessions []auth.SessionView
	expect(t, "sessions", e.do("GET", "/api/auth/sessions", nil, &sessions), 200)
	if len(sessions) != 2 {
		t.Fatalf("want 2 sessions, got %d", len(sessions))
	}
	expect(t, "revoke others", e.do("DELETE", "/api/auth/sessions", nil, nil), 204)
	expect(t, "device 2 revoked", e2.do("GET", "/api/auth/me", nil, &ae), 401)
	expect(t, "sessions after", e.do("GET", "/api/auth/sessions", nil, &sessions), 200)
	if len(sessions) != 1 || !sessions[0].Current {
		t.Fatalf("sessions after revoke: %+v", sessions)
	}

	// users
	var u db.User
	expect(t, "create user", e.do("POST", "/api/users", map[string]string{"username": "bob", "password": "password123", "role": "user"}, &u), 200)
	expect(t, "create owner", e.do("POST", "/api/users", map[string]string{"username": "eve", "password": "password123", "role": "owner"}, &ae), 422)
	jar3, _ := cookiejar.New(nil)
	bob := &env{t: t, srv: e.srv, c: &http.Client{Jar: jar3}}
	expect(t, "bob login", bob.do("POST", "/api/auth/login", map[string]string{"username": "bob", "password": "password123"}, &ur), 200)
	expect(t, "bob lists users", bob.do("GET", "/api/users", nil, &ae), 403)

	// --- blueprints & keys ---
	var bps []map[string]any
	expect(t, "blueprints", e.do("GET", "/api/blueprints", nil, &bps), 200)
	if len(bps) != 1 || bps[0]["id"] != "test-game" {
		t.Fatalf("blueprints %+v", bps)
	}
	if _, leaked := bps[0]["install"]; leaked {
		t.Fatal("install steps must not be exposed")
	}
	expect(t, "bad key", e.do("PUT", "/api/keys/test_key", map[string]string{"value": "nope"}, &ae), 422)
	var sk map[string]any
	expect(t, "put key", e.do("PUT", "/api/keys/test_key", map[string]string{"value": "tk_abcdef123456"}, &sk), 200)
	if sk["masked"] != "tk_••••3456" || sk["set"] != true {
		t.Fatalf("stored key %+v", sk)
	}
	var keys []map[string]any
	expect(t, "keys", e.do("GET", "/api/keys", nil, &keys), 200)
	if len(keys) != 3 { // test_key + curseforge + steam_web
		t.Fatalf("keys %+v", keys)
	}

	// --- servers ---
	create := map[string]any{"name": "My Server", "blueprintId": "test-game", "variables": map[string]any{"max_players": 20},
		"agreements": map[string]bool{}, "keys": map[string]string{}, "limits": map[string]int{"memoryMB": 512}}
	expect(t, "create without eula", e.do("POST", "/api/servers", create, &ae), 422)
	create["agreements"] = map[string]bool{"eula": true}
	expect(t, "bob creates", bob.do("POST", "/api/servers", create, &ae), 403)
	var sv server.View
	expect(t, "create", e.do("POST", "/api/servers", create, &sv), 200)
	if sv.Status != "installing" || sv.Ports[0].Port != 41000 || sv.Variables["max_players"] != "20" {
		t.Fatalf("created %+v", sv)
	}
	id := sv.ID
	deadline := time.Now().Add(20 * time.Second)
	for sv.Status == "installing" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		e.do("GET", "/api/servers/"+id, nil, &sv)
	}
	if sv.Status != "stopped" {
		var logs map[string][]string
		e.do("GET", "/api/servers/"+id+"/logs", nil, &logs)
		t.Fatalf("after install: %s\n%s", sv.Status, strings.Join(logs["lines"], "\n"))
	}
	// Second server gets the next port.
	var sv2 server.View
	expect(t, "create 2", e.do("POST", "/api/servers", create, &sv2), 200)
	if sv2.Ports[0].Port != 41001 {
		t.Fatalf("second port %d", sv2.Ports[0].Port)
	}

	// --- files ---
	var body string
	expect(t, "eula written", e.do("GET", "/api/servers/"+id+"/files/content?path=/eula.txt", nil, &body), 200)
	if body != "eula=true\n" {
		t.Fatalf("eula %q", body)
	}
	expect(t, "write", e.do("PUT", "/api/servers/"+id+"/files/content?path=/config/a.txt", "hello", nil), 204)
	expect(t, "mkdir", e.do("POST", "/api/servers/"+id+"/files/mkdir", map[string]string{"path": "/plugins"}, nil), 204)
	var fl []map[string]any
	expect(t, "list", e.do("GET", "/api/servers/"+id+"/files?path=/", nil, &fl), 200)
	if fl[0]["isDir"] != true {
		t.Fatalf("dirs first: %+v", fl)
	}
	expect(t, "rename", e.do("POST", "/api/servers/"+id+"/files/rename", map[string]string{"from": "/config/a.txt", "to": "/plugins/b.txt"}, nil), 204)
	expect(t, "download", e.do("GET", "/api/servers/"+id+"/files/download?path=/plugins/b.txt", nil, &body), 200)
	if body != "hello" {
		t.Fatalf("download %q", body)
	}
	expect(t, "escape", e.do("GET", "/api/servers/"+id+"/files/content?path=/../../hostdeck.db", nil, &ae), 422)
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	fw, _ := mw.CreateFormFile("file", "up.txt")
	fw.Write([]byte("UP"))
	mw.Close()
	ureq, _ := http.NewRequest("POST", e.srv.URL+"/api/servers/"+id+"/files/upload?path=/plugins", &mp)
	ureq.Header.Set("Content-Type", mw.FormDataContentType())
	ureq.Header.Set("X-HostDeck", "1")
	uresp, err := e.c.Do(ureq)
	if err != nil {
		t.Fatal(err)
	}
	uresp.Body.Close()
	expect(t, "upload", uresp.StatusCode, 204)
	expect(t, "uploaded", e.do("GET", "/api/servers/"+id+"/files/content?path=/plugins/up.txt", nil, &body), 200)
	expect(t, "delete", e.do("POST", "/api/servers/"+id+"/files/delete", map[string]any{"paths": []string{"/config"}}, nil), 204)

	// --- power + websocket console ---
	wsURL := "ws" + strings.TrimPrefix(e.srv.URL, "http") + "/api/servers/" + id + "/ws"
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPClient: e.c, HTTPHeader: http.Header{"Origin": {e.srv.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	var msg map[string]any
	wsjson.Read(ctx, conn, &msg)
	if msg["type"] != "history" {
		t.Fatalf("first frame %+v", msg)
	}
	wsjson.Read(ctx, conn, &msg)
	if msg["type"] != "status" || msg["status"] != "stopped" {
		t.Fatalf("second frame %+v", msg)
	}
	expect(t, "start", e.do("POST", "/api/servers/"+id+"/power", map[string]string{"action": "start"}, nil), 202)
	waitFrame := func(pred func(map[string]any) bool) {
		t.Helper()
		for {
			var m map[string]any
			if err := wsjson.Read(ctx, conn, &m); err != nil {
				t.Fatalf("ws read: %v", err)
			}
			if pred(m) {
				return
			}
		}
	}
	waitFrame(func(m map[string]any) bool { return m["type"] == "status" && m["status"] == "running" })
	wsjson.Write(ctx, conn, map[string]string{"type": "command", "command": "ping"})
	waitFrame(func(m map[string]any) bool { return m["type"] == "console" && m["line"] == "echo: ping" })
	expect(t, "command", e.do("POST", "/api/servers/"+id+"/command", map[string]string{"command": "pong"}, nil), 202)
	waitFrame(func(m map[string]any) bool { return m["type"] == "console" && m["line"] == "echo: pong" })
	expect(t, "double start", e.do("POST", "/api/servers/"+id+"/power", map[string]string{"action": "start"}, &ae), 409)
	expect(t, "get running", e.do("GET", "/api/servers/"+id, nil, &sv), 200)
	if sv.Stats == nil || sv.Status != "running" {
		t.Fatalf("running server view %+v", sv)
	}
	wsjson.Write(ctx, conn, map[string]string{"type": "power", "action": "stop"})
	waitFrame(func(m map[string]any) bool { return m["type"] == "status" && m["status"] == "stopped" })

	// --- backups ---
	var b db.Backup
	expect(t, "backup", e.do("POST", "/api/servers/"+id+"/backups", map[string]string{"name": "first"}, &b), 200)
	var bl []db.Backup
	for i := 0; i < 100; i++ {
		e.do("GET", "/api/servers/"+id+"/backups", nil, &bl)
		if len(bl) == 1 && bl[0].Status != "creating" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(bl) != 1 || bl[0].Status != "ready" || bl[0].Size == 0 {
		t.Fatalf("backups %+v", bl)
	}
	expect(t, "write after backup", e.do("PUT", "/api/servers/"+id+"/files/content?path=/eula.txt", "eula=false", nil), 204)
	expect(t, "restore", e.do("POST", "/api/servers/"+id+"/backups/"+b.ID+"/restore", nil, nil), 202)
	for i := 0; i < 100; i++ {
		e.do("GET", "/api/servers/"+id+"/files/content?path=/eula.txt", nil, &body)
		if body == "eula=true\n" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if body != "eula=true\n" {
		t.Fatalf("restore did not bring eula back: %q", body)
	}

	// --- schedules ---
	expect(t, "bad cron", e.do("POST", "/api/servers/"+id+"/schedules", map[string]any{"name": "x", "cron": "nope", "actions": []map[string]string{{"type": "restart"}}, "enabled": true}, &ae), 422)
	var sc db.Schedule
	expect(t, "schedule", e.do("POST", "/api/servers/"+id+"/schedules", map[string]any{"name": "Nightly", "cron": "0 4 * * *", "actions": []map[string]string{{"type": "backup"}}, "enabled": true}, &sc), 200)
	if sc.NextRunAt == nil {
		t.Fatal("nextRunAt missing")
	}
	expect(t, "patch schedule", e.do("PATCH", "/api/servers/"+id+"/schedules/"+sc.ID, map[string]any{"enabled": false}, &sc), 200)
	if sc.Enabled || sc.NextRunAt != nil {
		t.Fatalf("disabled schedule %+v", sc)
	}

	// --- audit, system, ui ---
	var audit []map[string]any
	expect(t, "audit", e.do("GET", "/api/audit?limit=5", nil, &audit), 200)
	if len(audit) != 5 {
		t.Fatalf("audit %d", len(audit))
	}
	var sys map[string]any
	expect(t, "system", e.do("GET", "/api/system", nil, &sys), 200)
	if sys["version"] != "test" {
		t.Fatalf("system %+v", sys)
	}
	expect(t, "spa fallback", e.do("GET", "/servers/abc", nil, &body), 200)
	if !strings.Contains(body, "ui") {
		t.Fatalf("spa %q", body)
	}
	expect(t, "unknown api", e.do("GET", "/api/nope", nil, &ae), 404)

	// --- delete ---
	expect(t, "delete server", e.do("DELETE", "/api/servers/"+id, nil, nil), 204)
	expect(t, "gone", e.do("GET", "/api/servers/"+id, nil, &ae), 404)
	if ae.Error.Code != "not_found" {
		t.Fatalf("code %q", ae.Error.Code)
	}
	expect(t, "logout", e.do("POST", "/api/auth/logout", nil, nil), 204)
	expect(t, "me after logout", e.do("GET", "/api/auth/me", nil, &ae), 401)
}

func TestDashboardWSAndGracefulShutdown(t *testing.T) {
	e := newEnv(t)
	expect(t, "setup", e.do("POST", "/api/setup", map[string]string{"username": "owner", "password": "password123"}, nil), 200)
	marker := filepath.Join(t.TempDir(), "stopped.txt")
	t.Setenv("HD_STOP_MARKER", marker) // inherited by the fake server

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.srv.URL, "http")+"/api/ws",
		&websocket.DialOptions{HTTPClient: e.c, HTTPHeader: http.Header{"Origin": {e.srv.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	var m map[string]any
	if err := wsjson.Read(ctx, conn, &m); err != nil || m["type"] != "system" {
		t.Fatalf("first frame %+v %v", m, err)
	}

	var sv server.View
	expect(t, "create", e.do("POST", "/api/servers", map[string]any{"name": "S", "blueprintId": "test-game",
		"agreements": map[string]bool{"eula": true}}, &sv), 200)
	seen := map[string]bool{}
	for !seen["stopped"] {
		if err := wsjson.Read(ctx, conn, &m); err != nil {
			t.Fatalf("dashboard read: %v (seen %v)", err, seen)
		}
		if m["type"] == "server.status" && m["id"] == sv.ID {
			seen[m["status"].(string)] = true
		}
	}
	if !seen["installing"] {
		t.Fatalf("expected installing then stopped, saw %v", seen)
	}
	expect(t, "start", e.do("POST", "/api/servers/"+sv.ID+"/power", map[string]string{"action": "start"}, nil), 202)
	gotStats := false
	for !gotStats {
		if err := wsjson.Read(ctx, conn, &m); err != nil {
			t.Fatalf("waiting for stats: %v", err)
		}
		gotStats = m["type"] == "server.stats" && m["id"] == sv.ID
	}

	// Shutdown must stop running servers with their stop command, not kill them.
	sctx, c := context.WithTimeout(context.Background(), 20*time.Second)
	defer c()
	e.mgr.Shutdown(sctx)
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "graceful" {
		t.Fatalf("server was not stopped gracefully: %q %v", data, err)
	}
}
