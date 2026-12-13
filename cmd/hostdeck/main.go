// Command hostdeck is the HostDeck game server manager.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/hostdeck/hostdeck/blueprints"
	"github.com/hostdeck/hostdeck/internal/api"
	"github.com/hostdeck/hostdeck/internal/auth"
	"github.com/hostdeck/hostdeck/internal/backup"
	"github.com/hostdeck/hostdeck/internal/blueprint"
	"github.com/hostdeck/hostdeck/internal/config"
	"github.com/hostdeck/hostdeck/internal/db"
	"github.com/hostdeck/hostdeck/internal/events"
	"github.com/hostdeck/hostdeck/internal/metrics"
	"github.com/hostdeck/hostdeck/internal/scheduler"
	"github.com/hostdeck/hostdeck/internal/server"
	"github.com/hostdeck/hostdeck/web"
)

const usage = `HostDeck %s - self-hosted game server manager

Usage:
  hostdeck run [--dev] [--addr :8420] [--data DIR]   start the panel and servers
  hostdeck reset-password <user> [--data DIR] [--disable-2fa]
                                                     set a new random password, sign out everywhere
  hostdeck version                                   print the version
`

// openBrowser is set when HostDeck was started with no command (a double-click on Windows):
// it then runs the panel with defaults and opens it in the browser.
var openBrowser bool

func main() {
	if len(os.Args) < 2 {
		openBrowser = true
		os.Args = append(os.Args, "run")
		fmt.Printf("HostDeck %s - starting the panel. Keep this window open; close it to stop HostDeck.\n\n", config.Version)
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = cmdRun(os.Args[2:])
	case "reset-password":
		err = cmdResetPassword(os.Args[2:])
	case "version", "--version", "-v":
		fmt.Println("HostDeck", config.Version)
	case "help", "--help", "-h":
		fmt.Printf(usage, config.Version)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n"+usage, os.Args[1], config.Version)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		pauseIfOwnWindow()
		os.Exit(1)
	}
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	dev := fs.Bool("dev", false, "development mode (data in ./data, debug logs, Vite origins allowed)")
	addr := fs.String("addr", ":8420", "listen address")
	dataDir := fs.String("data", "", "data directory")
	fs.Parse(args)

	cfg := config.Config{Addr: *addr, DataDir: *dataDir, Dev: *dev}
	if cfg.DataDir == "" {
		cfg.DataDir = config.DefaultDataDir(cfg.Dev)
	}
	if abs, err := filepath.Abs(cfg.DataDir); err == nil {
		cfg.DataDir = abs
	}

	level := slog.LevelInfo
	if cfg.Dev {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	if err := cfg.EnsureDirs(); err != nil {
		return fmt.Errorf("data dir %s: %w", cfg.DataDir, err)
	}
	logger.Info("starting HostDeck", "version", config.Version, "data", cfg.DataDir, "addr", cfg.Addr, "dev", cfg.Dev)

	database, err := db.Open(cfg.DBPath(), cfg.SecretPath())
	if err != nil {
		return err
	}
	defer database.Close()
	_ = database.MarkStaleBackupsFailed(context.Background())
	_ = database.PurgeExpiredSessions(context.Background())

	bps, err := blueprint.Load(blueprints.FS)
	if err != nil {
		logger.Error("loading blueprints", "err", err)
	}
	custom, err := blueprint.Load(os.DirFS(cfg.BlueprintsDir()))
	if err != nil {
		logger.Error("loading custom blueprints", "dir", cfg.BlueprintsDir(), "err", err)
	}
	bps = blueprint.Merge(bps, custom)
	logger.Info("blueprints loaded", "count", len(bps), "custom", len(custom))

	hub := events.NewHub()
	backups := backup.NewService(database, cfg.BackupsDir(), logger)
	mgr := server.New(server.Options{Config: cfg, DB: database, Hub: hub, Backups: backups, Blueprints: bps, Logger: logger})
	if err := mgr.Load(context.Background()); err != nil {
		return err
	}
	sched := scheduler.New(database, mgr, logger)
	mgr.OnDelete(sched.RemoveServer)
	if err := sched.Start(context.Background()); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sampler := metrics.NewSampler(config.Version, cfg.DataDir)
	go sampler.Run(ctx, 2*time.Second)
	go purgeSessions(ctx, database)

	authSvc := auth.New(database)
	handler := api.New(ctx, api.Deps{
		DB: database, Auth: authSvc, Servers: mgr, Backups: backups, Scheduler: sched,
		Hub: hub, Metrics: sampler, UI: web.FS(), ImageDir: filepath.Join(cfg.CacheDir(), "images"), Logger: logger, Dev: cfg.Dev,
	})

	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", cfg.Addr, err)
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return context.Background() },
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	panelURL := "http://localhost" + portOf(cfg.Addr)
	logger.Info("HostDeck panel ready", "url", panelURL)
	if openBrowser {
		fmt.Printf("\n  Panel: %s  (opening in your browser)\n\n", panelURL)
		launchBrowser(panelURL)
	}

	mgr.AutoStart()

	select {
	case <-ctx.Done():
		logger.Info("shutting down: stopping servers")
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server", "err", err)
		}
	}
	stop() // a second Ctrl-C now kills the process

	shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = srv.Shutdown(shCtx)
	cancel()
	schCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	sched.Stop(schCtx)
	cancel()
	// Game servers get their own stop timeout (up to ~60 s) before being killed.
	mgrCtx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	mgr.Shutdown(mgrCtx)
	cancel()
	logger.Info("HostDeck stopped")
	return nil
}

func portOf(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return ":" + port
}

func purgeSessions(ctx context.Context, d *db.DB) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_ = d.PurgeExpiredSessions(ctx)
		}
	}
}

func cmdResetPassword(args []string) error {
	var username string
	var rest []string
	for _, a := range args {
		if username == "" && len(a) > 0 && a[0] != '-' {
			username = a
			continue
		}
		rest = append(rest, a)
	}
	fs := flag.NewFlagSet("reset-password", flag.ExitOnError)
	dataDir := fs.String("data", "", "data directory")
	dev := fs.Bool("dev", false, "use the dev data directory (./data)")
	disable2FA := fs.Bool("disable-2fa", false, "also turn off two-factor authentication")
	fs.Parse(rest)
	if username == "" && fs.NArg() > 0 {
		username = fs.Arg(0)
	}
	if username == "" {
		return errors.New("usage: hostdeck reset-password <user> [--data DIR] [--disable-2fa]")
	}
	dir := *dataDir
	if dir == "" {
		dir = config.DefaultDataDir(*dev)
		if _, err := os.Stat(filepath.Join(dir, "hostdeck.db")); err != nil && !*dev {
			if _, err2 := os.Stat(filepath.Join("data", "hostdeck.db")); err2 == nil {
				dir = "data"
			}
		}
	}
	cfg := config.Config{DataDir: dir}
	if _, err := os.Stat(cfg.DBPath()); err != nil {
		return fmt.Errorf("no HostDeck database in %s (use --data)", dir)
	}
	database, err := db.Open(cfg.DBPath(), cfg.SecretPath())
	if err != nil {
		return err
	}
	defer database.Close()
	ctx := context.Background()
	u, err := database.GetUserByName(ctx, username)
	if err != nil {
		return fmt.Errorf("user %q not found", username)
	}
	svc := auth.New(database)
	pw := auth.RandomPassword()
	if err := svc.SetPassword(ctx, u, pw); err != nil {
		return err
	}
	if err := database.DeleteSessionsExcept(ctx, u.ID, ""); err != nil {
		return err
	}
	if *disable2FA {
		if err := svc.DisableTOTP(ctx, u); err != nil {
			return err
		}
	}
	_ = database.Audit(ctx, "", "cli", "user.password_reset", u.Username, "")
	fmt.Printf("New password for %s: %s\n", u.Username, pw)
	if *disable2FA {
		fmt.Println("Two-factor authentication disabled.")
	}
	fmt.Println("All sessions of this user were signed out.")
	return nil
}
