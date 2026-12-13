// Package server manages game server instances: creation, install, power, deletion, stats.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hostdeck/hostdeck/internal/apperr"
	"github.com/hostdeck/hostdeck/internal/backup"
	"github.com/hostdeck/hostdeck/internal/blueprint"
	"github.com/hostdeck/hostdeck/internal/config"
	"github.com/hostdeck/hostdeck/internal/db"
	"github.com/hostdeck/hostdeck/internal/events"
	"github.com/hostdeck/hostdeck/internal/supervisor"
)

// Options configures a Manager.
type Options struct {
	Config     config.Config
	DB         *db.DB
	Hub        *events.Hub
	Backups    *backup.Service
	Blueprints []*blueprint.Blueprint
	Logger     *slog.Logger
	PortProbe  PortProbe // default HostPortFree
}

// Manager owns every server instance.
type Manager struct {
	cfg     config.Config
	db      *db.DB
	hub     *events.Hub
	backups *backup.Service
	log     *slog.Logger
	probe   PortProbe

	bpList []*blueprint.Blueprint
	bps    map[string]*blueprint.Blueprint

	mu       sync.RWMutex
	insts    map[string]*Instance
	createMu sync.Mutex // serializes port allocation

	onDelete []func(id string)

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// Instance is one server at runtime.
type Instance struct {
	mu            sync.Mutex
	rec           *db.Server
	bp            *blueprint.Blueprint
	sup           *supervisor.Supervisor
	installing    bool
	installCancel context.CancelFunc
	installDone   chan struct{}
	progress      float64
	restoring     bool
	deleted       bool
}

func New(o Options) *Manager {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.PortProbe == nil {
		o.PortProbe = HostPortFree
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &Manager{
		cfg: o.Config, db: o.DB, hub: o.Hub, backups: o.Backups, log: o.Logger, probe: o.PortProbe,
		bps: map[string]*blueprint.Blueprint{}, insts: map[string]*Instance{},
		ctx: ctx, cancel: cancel,
	}
	for _, b := range o.Blueprints {
		if b == nil || b.ID == "" {
			continue
		}
		if _, dup := m.bps[b.ID]; dup {
			continue
		}
		m.bps[b.ID] = b
		m.bpList = append(m.bpList, b)
	}
	sort.Slice(m.bpList, func(i, j int) bool { return m.bpList[i].Name < m.bpList[j].Name })
	if m.backups != nil {
		m.backups.OnSkipped = func(id string, paths []string) {
			if in, err := m.get(id); err == nil {
				shown := paths
				if len(shown) > 5 {
					shown = shown[:5]
				}
				in.sup.Notice("Backup skipped %d file(s) in use: %s", len(paths), strings.Join(shown, ", "))
			}
		}
	}
	return m
}

// OnDelete registers a hook called after a server is deleted.
func (m *Manager) OnDelete(fn func(id string)) { m.onDelete = append(m.onDelete, fn) }

// Blueprints returns all loaded blueprints sorted by name.
func (m *Manager) Blueprints() []*blueprint.Blueprint { return m.bpList }

// Blueprint returns one blueprint or nil.
func (m *Manager) Blueprint(id string) *blueprint.Blueprint { return m.bps[id] }

// ServerDir returns the absolute root directory of a server.
func (m *Manager) ServerDir(id string) string {
	abs, err := filepath.Abs(filepath.Join(m.cfg.ServersDir(), id))
	if err != nil {
		return filepath.Join(m.cfg.ServersDir(), id)
	}
	return abs
}

// Load reads servers from the database and builds instances. Installs that were
// interrupted by a shutdown are marked failed.
func (m *Manager) Load(ctx context.Context) error {
	recs, err := m.db.ListServers(ctx)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rec := range recs {
		in := m.newInstance(rec)
		if rec.InstallState == db.InstallInstalling {
			rec.InstallState = db.InstallFailed
			_ = m.db.SetInstallState(ctx, rec.ID, db.InstallFailed)
			in.sup.Notice("Install was interrupted (HostDeck stopped). Use Reinstall to try again.")
		}
		if in.bp == nil {
			m.log.Warn("server uses an unknown blueprint", "server", rec.ID, "blueprint", rec.BlueprintID)
		}
		m.insts[rec.ID] = in
	}
	go m.statsLoop()
	return nil
}

// AutoStart starts every installed server with autoStart enabled.
func (m *Manager) AutoStart() {
	for _, in := range m.instances() {
		in.mu.Lock()
		ok := in.rec.AutoStart && in.rec.InstallState == db.InstallOK && in.bp != nil
		id := in.rec.ID
		in.mu.Unlock()
		if !ok {
			continue
		}
		m.log.Info("auto-starting server", "server", id)
		if err := in.sup.Start(); err != nil {
			m.log.Warn("auto-start failed", "server", id, "err", err)
		}
	}
}

// Shutdown cancels installs and stops every running server, waiting up to ctx.
func (m *Manager) Shutdown(ctx context.Context) {
	m.cancel()
	var wg sync.WaitGroup
	for _, in := range m.instances() {
		wg.Add(1)
		go func(in *Instance) {
			defer wg.Done()
			in.sup.Close(ctx)
		}(in)
	}
	wg.Wait()
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

func (m *Manager) instances() []*Instance {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*Instance, 0, len(m.insts))
	for _, in := range m.insts {
		out = append(out, in)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rec.CreatedAt.Before(out[j].rec.CreatedAt) })
	return out
}

func (m *Manager) get(id string) (*Instance, error) {
	m.mu.RLock()
	in, ok := m.insts[id]
	m.mu.RUnlock()
	if !ok {
		return nil, apperr.NotFound("server not found")
	}
	return in, nil
}

func (m *Manager) newInstance(rec *db.Server) *Instance {
	in := &Instance{rec: rec, bp: m.bps[rec.BlueprintID]}
	id := rec.ID
	in.sup = supervisor.New(supervisor.Options{
		ID:      id,
		LogPath: filepath.Join(m.cfg.LogsDir(), id+".log"),
		Resolve: func() (supervisor.Spec, error) { return m.resolveSpec(in) },
		AutoRestart: func() bool {
			in.mu.Lock()
			defer in.mu.Unlock()
			return in.rec.AutoRestart
		},
		OnState: func(supervisor.State) { m.publishStatus(in) },
		OnLine: func(line string) {
			m.hub.Publish(events.Event{Kind: events.KindConsole, ServerID: id, Data: map[string]any{"line": line}})
		},
		Logger: m.log,
	})
	return in
}

// status computes the API status.
func (in *Instance) status() string {
	in.mu.Lock()
	st := in.rec.InstallState
	in.mu.Unlock()
	switch st {
	case db.InstallInstalling:
		return StatusInstalling
	case db.InstallFailed:
		return StatusInstallFailed
	}
	return string(in.sup.State())
}

func (m *Manager) publishStatus(in *Instance) {
	in.mu.Lock()
	id, deleted := in.rec.ID, in.deleted
	in.mu.Unlock()
	if deleted {
		return
	}
	m.hub.Publish(events.Event{Kind: events.KindStatus, ServerID: id, Data: map[string]any{"status": in.status()}})
}

func (m *Manager) view(in *Instance) View {
	in.mu.Lock()
	rec := *in.rec
	vars := make(map[string]string, len(rec.Variables))
	for k, v := range rec.Variables {
		vars[k] = v
	}
	game := rec.BlueprintID
	if in.bp != nil {
		game = in.bp.Name
	}
	in.mu.Unlock()
	ports := rec.Ports
	if ports == nil {
		ports = []db.Allocation{}
	}
	v := View{
		ID: rec.ID, Name: rec.Name, BlueprintID: rec.BlueprintID, Game: game, Status: in.status(),
		Variables: vars, Limits: Limits{MemoryMB: rec.MemoryMB, CPUPercent: rec.CPUPercent, DiskMB: rec.DiskMB},
		Ports: ports, AutoStart: rec.AutoStart, AutoRestart: rec.AutoRestart, SleepWhenEmptyMin: rec.SleepWhenEmptyMin,
		CreatedAt: rec.CreatedAt, Stats: in.sup.Stats(),
	}
	if v.Stats != nil && v.Stats.MaxPlayers == 0 {
		if n, err := strconv.Atoi(vars["max_players"]); err == nil {
			v.Stats.MaxPlayers = n
		}
	}
	return v
}

// List returns all servers.
func (m *Manager) List() []View {
	ins := m.instances()
	out := make([]View, 0, len(ins))
	for _, in := range ins {
		out = append(out, m.view(in))
	}
	return out
}

// Get returns one server.
func (m *Manager) Get(id string) (View, error) {
	in, err := m.get(id)
	if err != nil {
		return View{}, err
	}
	return m.view(in), nil
}

// Status returns the API status of a server.
func (m *Manager) Status(id string) (string, error) {
	in, err := m.get(id)
	if err != nil {
		return "", err
	}
	return in.status(), nil
}

// Stats returns live stats or nil.
func (m *Manager) Stats(id string) *supervisor.Stats {
	in, err := m.get(id)
	if err != nil {
		return nil
	}
	return m.view(in).Stats
}

// Logs returns up to n recent console lines (max 1000).
func (m *Manager) Logs(id string, n int) ([]string, error) {
	in, err := m.get(id)
	if err != nil {
		return nil, err
	}
	return in.sup.Lines(n), nil
}

// ---- create / update / delete ----

func effectiveVars(bp *blueprint.Blueprint, given map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, v := range bp.Variables {
		val := given[v.Key]
		if strings.TrimSpace(val) == "" { // same rule as blueprint.ApplyDefaults
			val = v.Default
		}
		if v.Required && strings.TrimSpace(val) == "" {
			return nil, apperr.Validation("%s is required", labelOr(v.Label, v.Key))
		}
		if val != "" {
			switch v.Type {
			case "number":
				if _, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err != nil {
					return nil, apperr.Validation("%s must be a number", labelOr(v.Label, v.Key))
				}
			case "boolean":
				if val != "true" && val != "false" {
					return nil, apperr.Validation("%s must be true or false", labelOr(v.Label, v.Key))
				}
			case "select":
				if len(v.Options) > 0 && v.OptionsFrom == "" && !slices.Contains(v.Options, val) {
					return nil, apperr.Validation("%s must be one of: %s", labelOr(v.Label, v.Key), strings.Join(v.Options, ", "))
				}
			}
		}
		out[v.Key] = val
	}
	return out, nil
}

func labelOr(label, key string) string {
	if label != "" {
		return label
	}
	return key
}

func (m *Manager) validateLimits(bp *blueprint.Blueprint, l *Limits) error {
	if l.MemoryMB < 0 || l.CPUPercent < 0 || l.DiskMB < 0 {
		return apperr.Validation("limits cannot be negative")
	}
	if l.MemoryMB == 0 {
		l.MemoryMB = bp.Requirements.RecommendedMemoryMB
		if l.MemoryMB == 0 {
			l.MemoryMB = bp.Requirements.MinMemoryMB
		}
		if l.MemoryMB == 0 {
			l.MemoryMB = 2048
		}
	}
	if bp.Requirements.MinMemoryMB > 0 && l.MemoryMB < bp.Requirements.MinMemoryMB {
		return apperr.Validation("%s needs at least %d MB of memory", bp.Name, bp.Requirements.MinMemoryMB)
	}
	if maxCPU := 100 * runtime.NumCPU(); l.CPUPercent > maxCPU {
		return apperr.Validation("cpuPercent cannot exceed %d (%d cores)", maxCPU, runtime.NumCPU())
	}
	return nil
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", apperr.Validation("name is required")
	}
	if len(name) > 64 {
		return "", apperr.Validation("name must be at most 64 characters")
	}
	return name, nil
}

// Create validates the request, allocates ports, stores the server and starts the install.
func (m *Manager) Create(ctx context.Context, req CreateRequest) (View, error) {
	bp := m.bps[req.BlueprintID]
	if bp == nil {
		return View{}, apperr.Validation("unknown blueprint %q", req.BlueprintID)
	}
	if !bp.SupportsOS(runtime.GOOS) {
		return View{}, apperr.Validation("%s does not run on %s", bp.Name, runtime.GOOS)
	}
	name, err := validName(req.Name)
	if err != nil {
		return View{}, err
	}
	vars, err := effectiveVars(bp, req.Variables)
	if err != nil {
		return View{}, err
	}
	agreements := map[string]bool{}
	for _, a := range bp.Agreements {
		ok := req.Agreements[a.ID]
		if a.Required && !ok {
			return View{}, apperr.Validation("you must accept: %s", labelOr(a.Label, a.ID))
		}
		agreements[a.ID] = ok
	}
	// Keys: validate the ones given, then check required ones against given + stored.
	stored, err := m.db.AllKeys(ctx)
	if err != nil {
		return View{}, err
	}
	newKeys := map[string]string{}
	for id, val := range req.Keys {
		val = strings.TrimSpace(val)
		if val == "" {
			continue
		}
		if err := m.ValidateKey(id, val); err != nil {
			return View{}, err
		}
		newKeys[id] = val
	}
	allKeys := map[string]string{}
	for k, v := range stored {
		allKeys[k] = v
	}
	for k, v := range newKeys {
		allKeys[k] = v
	}
	for _, k := range bp.Keys {
		if k.Required && allKeys[k.ID] == "" {
			return View{}, apperr.Validation("%s is required", labelOr(k.Label, k.ID))
		}
	}
	if err := bp.ValidateInput(vars, agreements, allKeys); err != nil {
		if _, ok := apperr.As(err); ok {
			return View{}, err
		}
		ae := apperr.Validation("%v", err)
		var ie *blueprint.InputError
		if errors.As(err, &ie) {
			ae.Fields = ie.Fields
		}
		return View{}, ae
	}
	limits := Limits{}
	if req.Limits != nil {
		limits = *req.Limits
	}
	if err := m.validateLimits(bp, &limits); err != nil {
		return View{}, err
	}

	for id, val := range newKeys {
		if err := m.db.SetKey(ctx, id, val); err != nil {
			return View{}, err
		}
	}

	rec := &db.Server{
		ID: db.NewID(4), Name: name, BlueprintID: bp.ID, Variables: vars, Agreements: agreements,
		MemoryMB: limits.MemoryMB, CPUPercent: limits.CPUPercent, DiskMB: limits.DiskMB,
		AutoStart: false, AutoRestart: true, InstallState: db.InstallInstalling, CreatedAt: time.Now().UTC(),
	}
	if req.AutoStart != nil {
		rec.AutoStart = *req.AutoStart
	}
	if req.AutoRestart != nil {
		rec.AutoRestart = *req.AutoRestart
	}

	m.createMu.Lock()
	for attempt := 0; ; attempt++ {
		taken, err := m.db.AllocatedPorts(ctx)
		if err != nil {
			m.createMu.Unlock()
			return View{}, err
		}
		ports, err := AllocatePorts(bp.Ports, taken, m.probe)
		if err != nil {
			m.createMu.Unlock()
			return View{}, apperr.Conflict("%v", err)
		}
		rec.Ports = ports
		err = m.db.CreateServer(ctx, rec)
		if err == nil {
			break
		}
		if !errors.Is(err, db.ErrPortTaken) || attempt >= 3 {
			m.createMu.Unlock()
			return View{}, err
		}
		rec.ID = db.NewID(4)
	}
	m.createMu.Unlock()

	if err := os.MkdirAll(m.ServerDir(rec.ID), 0o755); err != nil {
		_ = m.db.DeleteServer(ctx, rec.ID)
		return View{}, err
	}
	in := m.newInstance(rec)
	m.mu.Lock()
	m.insts[rec.ID] = in
	m.mu.Unlock()
	m.beginInstall(in)
	return m.view(in), nil
}

// Update applies a PATCH. Changes to variables and limits take effect on the next start.
func (m *Manager) Update(ctx context.Context, id string, req UpdateRequest) (View, error) {
	in, err := m.get(id)
	if err != nil {
		return View{}, err
	}
	in.mu.Lock()
	rec := *in.rec
	bp := in.bp
	in.mu.Unlock()
	if req.Name != nil {
		if rec.Name, err = validName(*req.Name); err != nil {
			return View{}, err
		}
	}
	if req.Variables != nil {
		if bp == nil {
			return View{}, apperr.Conflict("blueprint %s is not available", rec.BlueprintID)
		}
		merged := map[string]string{}
		for k, v := range rec.Variables {
			merged[k] = v
		}
		for k, v := range req.Variables {
			merged[k] = v
		}
		if rec.Variables, err = effectiveVars(bp, merged); err != nil {
			return View{}, err
		}
	}
	if req.Limits != nil {
		l := *req.Limits
		if bp != nil {
			if err := m.validateLimits(bp, &l); err != nil {
				return View{}, err
			}
		}
		rec.MemoryMB, rec.CPUPercent, rec.DiskMB = l.MemoryMB, l.CPUPercent, l.DiskMB
	}
	if req.AutoStart != nil {
		rec.AutoStart = *req.AutoStart
	}
	if req.AutoRestart != nil {
		rec.AutoRestart = *req.AutoRestart
	}
	if req.SleepWhenEmptyMin != nil {
		if *req.SleepWhenEmptyMin < 0 {
			return View{}, apperr.Validation("sleepWhenEmptyMin cannot be negative")
		}
		rec.SleepWhenEmptyMin = *req.SleepWhenEmptyMin
	}
	in.mu.Lock()
	rec.InstallState = in.rec.InstallState // may have changed meanwhile
	if err := m.db.UpdateServer(ctx, &rec); err != nil {
		in.mu.Unlock()
		return View{}, err
	}
	*in.rec = rec
	in.mu.Unlock()
	return m.view(in), nil
}

// Delete stops the server, removes it from the database and deletes its files, backups and logs.
func (m *Manager) Delete(ctx context.Context, id string) error {
	in, err := m.get(id)
	if err != nil {
		return err
	}
	in.mu.Lock()
	if in.deleted {
		in.mu.Unlock()
		return apperr.NotFound("server not found")
	}
	in.deleted = true
	cancel, done := in.installCancel, in.installDone
	in.mu.Unlock()
	if cancel != nil {
		cancel()
		select {
		case <-done:
		case <-time.After(30 * time.Second):
		}
	}
	stopCtx, c := context.WithTimeout(context.Background(), m.stopTimeout(in)+15*time.Second)
	in.sup.Close(stopCtx)
	c()

	m.mu.Lock()
	delete(m.insts, id)
	m.mu.Unlock()
	if err := m.db.DeleteServer(ctx, id); err != nil {
		return err
	}
	for _, fn := range m.onDelete {
		fn(id)
	}
	_ = os.RemoveAll(m.ServerDir(id) + ".hd-preserve") // engine update scratch dir
	if err := removeAllRetry(m.ServerDir(id)); err != nil {
		m.log.Warn("could not delete server files", "server", id, "err", err)
	}
	if m.backups != nil {
		_ = m.backups.RemoveAll(id)
	}
	_ = os.Remove(filepath.Join(m.cfg.LogsDir(), id+".log"))
	_ = os.Remove(filepath.Join(m.cfg.LogsDir(), id+".log.1"))
	return nil
}

// removeAllRetry retries briefly: on Windows a just-exited process may still hold handles.
func removeAllRetry(dir string) error {
	var err error
	for i := 0; i < 10; i++ {
		if err = os.RemoveAll(dir); err == nil {
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return err
}

func (m *Manager) stopTimeout(in *Instance) time.Duration {
	if in.bp != nil && in.bp.Stop.TimeoutSec > 0 {
		return time.Duration(in.bp.Stop.TimeoutSec) * time.Second
	}
	return 30 * time.Second
}

// ---- install ----

// Reinstall re-runs the blueprint install into the existing directory.
func (m *Manager) Reinstall(id string) error {
	in, err := m.get(id)
	if err != nil {
		return err
	}
	if in.bp == nil {
		return apperr.Conflict("blueprint %s is not available", in.rec.BlueprintID)
	}
	st := in.sup.State()
	if st != supervisor.Stopped && st != supervisor.Crashed {
		return apperr.Conflict("stop the server before reinstalling")
	}
	in.mu.Lock()
	busy := in.installing || in.restoring
	in.mu.Unlock()
	if busy || (m.backups != nil && m.backups.Busy(id)) {
		return apperr.Conflict("server is busy (install, backup or restore running)")
	}
	m.beginInstall(in)
	return nil
}

func (m *Manager) beginInstall(in *Instance) {
	ctx, cancel := context.WithCancel(m.ctx)
	in.mu.Lock()
	in.installing = true
	in.installCancel = cancel
	in.installDone = make(chan struct{})
	in.progress = 0
	in.rec.InstallState = db.InstallInstalling
	id := in.rec.ID
	in.mu.Unlock()
	_ = m.db.SetInstallState(context.Background(), id, db.InstallInstalling)
	m.publishStatus(in)
	m.wg.Add(1)
	go m.runInstall(ctx, in)
}

func (m *Manager) installLine(in *Instance, line string) {
	in.sup.Record(line)
	in.mu.Lock()
	id, p := in.rec.ID, in.progress
	in.mu.Unlock()
	data := map[string]any{"line": line}
	if p > 0 {
		data["progress"] = p
	}
	m.hub.Publish(events.Event{Kind: events.KindInstall, ServerID: id, Data: data})
}

func (m *Manager) runInstall(ctx context.Context, in *Instance) {
	defer m.wg.Done()
	in.mu.Lock()
	rec := *in.rec
	bp := in.bp
	done, cancel := in.installDone, in.installCancel
	in.mu.Unlock()
	defer cancel()

	var lastPub time.Time
	var lastP float64
	c, err := m.engineContext(ctx, &rec, bp)
	if err == nil {
		c.Log = func(line string) { m.installLine(in, line) }
		c.Progress = func(f float64) {
			if f < 0 {
				f = 0
			}
			if f > 1 {
				f = 1
			}
			in.mu.Lock()
			in.progress = f
			in.mu.Unlock()
			// Progress-only frames carry an empty line; throttle them.
			if f-lastP >= 0.01 || f == 1 || time.Since(lastPub) > time.Second {
				lastP, lastPub = f, time.Now()
				m.hub.Publish(events.Event{Kind: events.KindInstall, ServerID: rec.ID, Data: map[string]any{"line": "", "progress": f}})
			}
		}
		m.installLine(in, fmt.Sprintf("[HostDeck] Installing %s into %s", bp.Name, c.ServerDir))
		err = runSafely(func() error { return bp.RunInstall(ctx, c) })
	}
	state := db.InstallOK
	if err != nil {
		state = db.InstallFailed
		if ctx.Err() != nil {
			m.installLine(in, "[HostDeck] Install cancelled")
		} else {
			m.installLine(in, "[HostDeck] Install failed: "+err.Error())
		}
		m.log.Warn("install failed", "server", rec.ID, "err", err)
	} else {
		in.mu.Lock()
		in.progress = 1
		in.mu.Unlock()
		m.installLine(in, "[HostDeck] Install complete")
	}
	in.mu.Lock()
	in.installing = false
	in.installCancel = nil
	in.rec.InstallState = state
	deleted := in.deleted
	autoStart := in.rec.AutoStart
	in.mu.Unlock()
	if !deleted {
		_ = m.db.SetInstallState(context.Background(), rec.ID, state)
	}
	close(done)
	m.publishStatus(in)
	if state == db.InstallOK && autoStart && !deleted && m.ctx.Err() == nil {
		_ = in.sup.Start()
	}
}

// runSafely turns an engine panic into an error so one bad blueprint cannot crash HostDeck.
func runSafely(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("internal error: %v", r)
		}
	}()
	return fn()
}

// engineContext builds the blueprint context for a server.
func (m *Manager) engineContext(ctx context.Context, rec *db.Server, bp *blueprint.Blueprint) (blueprint.Context, error) {
	if bp == nil {
		return blueprint.Context{}, fmt.Errorf("blueprint %s is not available", rec.BlueprintID)
	}
	vars, err := effectiveVars(bp, rec.Variables)
	if err != nil {
		// Keep stored values if the blueprint changed incompatibly.
		vars = rec.Variables
	}
	keys, err := m.db.AllKeys(ctx)
	if err != nil {
		return blueprint.Context{}, err
	}
	ports := map[string]int{}
	for _, p := range rec.Ports {
		ports[p.Name] = p.Port
	}
	cache, _ := filepath.Abs(m.cfg.CacheDir())
	agr := map[string]bool{}
	for k, v := range rec.Agreements {
		agr[k] = v
	}
	return blueprint.Context{
		ServerDir: m.ServerDir(rec.ID), CacheDir: cache, Vars: vars, Ports: ports, Keys: keys,
		Agreements: agr, MemoryMB: rec.MemoryMB,
		Log: func(string) {}, Progress: func(float64) {},
	}, nil
}

// resolveSpec turns the blueprint start/stop sections into a supervisor spec.
func (m *Manager) resolveSpec(in *Instance) (supervisor.Spec, error) {
	in.mu.Lock()
	rec := *in.rec
	bp := in.bp
	in.mu.Unlock()
	if bp == nil {
		return supervisor.Spec{}, fmt.Errorf("blueprint %s is not available", rec.BlueprintID)
	}
	if rec.InstallState != db.InstallOK {
		return supervisor.Spec{}, errors.New("server is not installed")
	}
	c, err := m.engineContext(m.ctx, &rec, bp)
	if err != nil {
		return supervisor.Spec{}, err
	}
	var launch blueprint.Launch
	resolve := func() error {
		return runSafely(func() error {
			var e error
			launch, e = bp.ResolveStart(c)
			return e
		})
	}
	err = resolve()
	if errors.Is(err, blueprint.ErrRuntimeMissing) {
		// The runtime cache was cleared: provision it again, then retry.
		in.sup.Notice("Runtime missing, provisioning it again...")
		ec := c
		ec.Log = func(line string) { in.sup.Notice("%s", line) }
		ctx, cancel := context.WithTimeout(m.ctx, 30*time.Minute)
		err = runSafely(func() error { return bp.EnsureRuntimes(ctx, ec) })
		cancel()
		if err == nil {
			err = resolve()
		}
	}
	if err != nil {
		return supervisor.Spec{}, err
	}
	dir := launch.Dir
	if dir == "" {
		dir = c.ServerDir
	} else if !filepath.IsAbs(dir) {
		dir = filepath.Join(c.ServerDir, dir)
	}
	spec := supervisor.Spec{
		Exe: resolveExe(launch.Exe, dir), Args: launch.Args, Env: launch.Env, Dir: dir,
		StopCommand: bp.Stop.Command, StopTimeout: time.Duration(bp.Stop.TimeoutSec) * time.Second,
		ListCommand: bp.Start.ListCommand, MemoryMB: rec.MemoryMB, CPUPercent: rec.CPUPercent,
	}
	if spec.ReadyPattern, err = compileOpt(bp.Start.ReadyPattern); err != nil {
		m.log.Warn("bad readyPattern", "blueprint", bp.ID, "err", err)
	}
	if spec.PlayersPattern, err = compileOpt(bp.Start.PlayersPattern); err != nil {
		m.log.Warn("bad playersPattern", "blueprint", bp.ID, "err", err)
	}
	return spec, nil
}

func compileOpt(p string) (*regexp.Regexp, error) {
	if p == "" {
		return nil, nil
	}
	return regexp.Compile(p)
}

// resolveExe makes relative executables (./run.sh, bin/server) absolute against dir.
// Bare names (java) are left for PATH lookup unless the file exists in dir.
func resolveExe(exe, dir string) string {
	if exe == "" || filepath.IsAbs(exe) {
		return exe
	}
	candidate := filepath.Join(dir, filepath.FromSlash(exe))
	if strings.ContainsAny(exe, `/\`) {
		return candidate
	}
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	if runtime.GOOS == "windows" && filepath.Ext(exe) == "" {
		for _, ext := range []string{".exe", ".cmd", ".bat"} {
			if _, err := os.Stat(candidate + ext); err == nil {
				return candidate + ext
			}
		}
	}
	return exe
}

// ---- power / console ----

// Power performs start | stop | restart | kill.
func (m *Manager) Power(id, action string) error {
	in, err := m.get(id)
	if err != nil {
		return err
	}
	in.mu.Lock()
	installState, restoring := in.rec.InstallState, in.restoring
	in.mu.Unlock()
	switch action {
	case "start", "restart":
		if installState == db.InstallInstalling {
			return apperr.Conflict("server is installing")
		}
		if installState != db.InstallOK {
			return apperr.Conflict("server is not installed; reinstall it first")
		}
		if restoring {
			return apperr.Conflict("a backup is being restored")
		}
	}
	switch action {
	case "start":
		if err := in.sup.Start(); err != nil {
			if errors.Is(err, supervisor.ErrBusy) {
				return apperr.Conflict("server is already running")
			}
			return apperr.Conflict("start failed: %v", err)
		}
	case "stop":
		return in.sup.Stop()
	case "kill":
		return in.sup.Kill()
	case "restart":
		go func() {
			ctx, cancel := context.WithTimeout(m.ctx, m.stopTimeout(in)+15*time.Second)
			defer cancel()
			if err := in.sup.Restart(ctx); err != nil {
				m.log.Warn("restart failed", "server", id, "err", err)
			}
		}()
	default:
		return apperr.Validation("unknown power action %q", action)
	}
	return nil
}

// RestartWait restarts and waits for the stop half (used by schedules).
func (m *Manager) RestartWait(ctx context.Context, id string) error {
	in, err := m.get(id)
	if err != nil {
		return err
	}
	if err := in.sup.StopWait(ctx); err != nil {
		return err
	}
	return m.Power(id, "start")
}

// StopWait stops a server and waits until it is down.
func (m *Manager) StopWait(ctx context.Context, id string) error {
	in, err := m.get(id)
	if err != nil {
		return err
	}
	return in.sup.StopWait(ctx)
}

// Command sends a console command.
func (m *Manager) Command(id, command string) error {
	in, err := m.get(id)
	if err != nil {
		return err
	}
	command = strings.TrimRight(command, "\r\n")
	if strings.ContainsAny(command, "\r\n") {
		return apperr.Validation("command must be a single line")
	}
	if err := in.sup.Command(command); err != nil {
		if errors.Is(err, supervisor.ErrNotRunning) {
			return apperr.Conflict("server is not running")
		}
		return err
	}
	return nil
}

// ---- backups ----

func (m *Manager) backupRules(in *Instance) backup.Rules {
	if in.bp == nil {
		return backup.Rules{}
	}
	return backup.Rules{Include: in.bp.Backup.Include, Exclude: in.bp.Backup.Exclude}
}

// CreateBackup starts a backup; the channel yields its result.
func (m *Manager) CreateBackup(ctx context.Context, id, name string) (*db.Backup, <-chan error, error) {
	in, err := m.get(id)
	if err != nil {
		return nil, nil, err
	}
	in.mu.Lock()
	busy := in.installing || in.restoring
	in.mu.Unlock()
	if busy {
		return nil, nil, apperr.Conflict("server is installing or restoring")
	}
	name = strings.TrimSpace(name)
	if len(name) > 100 {
		return nil, nil, apperr.Validation("name must be at most 100 characters")
	}
	b, done, err := m.backups.Create(ctx, id, m.ServerDir(id), m.backupRules(in), name)
	if err != nil {
		return nil, nil, err
	}
	in.sup.Notice("Backup started: %s", b.Name)
	out := make(chan error, 1)
	go func() {
		err := <-done
		if err != nil {
			in.sup.Notice("Backup failed: %v", err)
		} else {
			in.sup.Notice("Backup ready: %s", b.Name)
		}
		out <- err
	}()
	return b, out, nil
}

// RestoreBackup stops the server and restores the backup in the background.
func (m *Manager) RestoreBackup(ctx context.Context, id, backupID string) error {
	in, err := m.get(id)
	if err != nil {
		return err
	}
	b, err := m.db.GetBackup(ctx, id, backupID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return apperr.NotFound("backup not found")
		}
		return err
	}
	if b.Status != "ready" {
		return apperr.Conflict("backup is not ready")
	}
	in.mu.Lock()
	if in.installing || in.restoring {
		in.mu.Unlock()
		return apperr.Conflict("server is installing or restoring")
	}
	in.restoring = true
	in.mu.Unlock()
	if m.backups.Busy(id) {
		in.mu.Lock()
		in.restoring = false
		in.mu.Unlock()
		return apperr.Conflict("a backup is running for this server")
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer func() {
			in.mu.Lock()
			in.restoring = false
			in.mu.Unlock()
		}()
		st := in.sup.State()
		wasUp := st == supervisor.Running || st == supervisor.Starting
		in.sup.Notice("Restoring backup %s: stopping server", b.Name)
		sctx, cancel := context.WithTimeout(m.ctx, m.stopTimeout(in)+15*time.Second)
		err := in.sup.StopWait(sctx)
		cancel()
		if err != nil {
			_ = in.sup.Kill()
			kctx, kc := context.WithTimeout(m.ctx, 10*time.Second)
			_ = in.sup.WaitStopped(kctx)
			kc()
		}
		if err := m.backups.Restore(m.ctx, id, backupID, m.ServerDir(id), m.backupRules(in)); err != nil {
			in.sup.Notice("Restore failed: %v", err)
			m.log.Error("restore failed", "server", id, "backup", backupID, "err", err)
			return
		}
		in.sup.Notice("Backup %s restored", b.Name)
		in.mu.Lock()
		in.restoring = false
		in.mu.Unlock()
		if wasUp && m.ctx.Err() == nil {
			_ = in.sup.Start()
		}
	}()
	return nil
}

// ---- stats ----

func (m *Manager) statsLoop() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-t.C:
		}
		if m.hub.Subscribers() == 0 {
			continue
		}
		for _, in := range m.instances() {
			if in.sup.PID() == 0 {
				continue
			}
			v := m.view(in)
			if v.Stats == nil {
				continue
			}
			m.hub.Publish(events.Event{Kind: events.KindStats, ServerID: v.ID, Data: map[string]any{"stats": v.Stats}})
		}
	}
}

// VariableOptions resolves a dynamic select (Variable.OptionsFrom), or returns static options.
func (m *Manager) VariableOptions(ctx context.Context, blueprintID, key string) ([]string, error) {
	bp := m.bps[blueprintID]
	if bp == nil {
		return nil, apperr.NotFound("blueprint not found")
	}
	for _, v := range bp.Variables {
		if v.Key != key {
			continue
		}
		if v.OptionsFrom == "" {
			if v.Options == nil {
				return []string{}, nil
			}
			return v.Options, nil
		}
		var out []string
		err := runSafely(func() error {
			var e error
			out, e = blueprint.ResolveOptions(ctx, v.OptionsFrom)
			return e
		})
		if err != nil {
			return nil, apperr.New(502, apperr.CodeInternal, "could not load options: %v", err)
		}
		return out, nil
	}
	return nil, apperr.NotFound("variable not found")
}

// ---- keys ----

// KeyCatalog lists every key any blueprint declares plus the global ones.
func (m *Manager) KeyCatalog() []KeyDef {
	seen := map[string]bool{}
	var out []KeyDef
	for _, b := range m.bpList {
		for _, k := range b.Keys {
			if seen[k.ID] {
				continue
			}
			seen[k.ID] = true
			out = append(out, KeyDef{ID: k.ID, Label: labelOr(k.Label, k.ID), URL: k.URL, Pattern: k.Pattern, Placeholder: k.Placeholder, Description: k.Description})
		}
	}
	for _, k := range globalKeys {
		if !seen[k.ID] {
			seen[k.ID] = true
			out = append(out, k)
		}
	}
	return out
}

var globalKeys = []KeyDef{
	{ID: "curseforge", Label: "CurseForge API key", URL: "https://console.curseforge.com/#/api-keys"},
	{ID: "steam_web", Label: "Steam Web API key", URL: "https://steamcommunity.com/dev/apikey"},
}

// KeyDef returns a catalog entry.
func (m *Manager) KeyDef(id string) (KeyDef, bool) {
	for _, k := range m.KeyCatalog() {
		if k.ID == id {
			return k, true
		}
	}
	return KeyDef{}, false
}

// ValidateKey checks a value against the key's pattern.
func (m *Manager) ValidateKey(id, value string) error {
	def, ok := m.KeyDef(id)
	if !ok {
		return apperr.Validation("unknown key %q", id)
	}
	if strings.TrimSpace(value) == "" {
		return apperr.Validation("%s cannot be empty", def.Label)
	}
	if len(value) > 4096 {
		return apperr.Validation("%s is too long", def.Label)
	}
	if def.Pattern != "" {
		re, err := regexp.Compile(def.Pattern)
		if err == nil && !re.MatchString(value) {
			return apperr.Validation("%s has an invalid format", def.Label)
		}
	}
	return nil
}
