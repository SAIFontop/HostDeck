// Package scheduler runs per-server cron schedules (command / restart / backup / start / stop).
package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/hostdeck/hostdeck/internal/apperr"
	"github.com/hostdeck/hostdeck/internal/db"
)

// Target is what schedules act on (implemented by *server.Manager).
type Target interface {
	Power(id, action string) error
	Command(id, command string) error
	RestartWait(ctx context.Context, id string) error
	StopWait(ctx context.Context, id string) error
	CreateBackup(ctx context.Context, id, name string) (*db.Backup, <-chan error, error)
}

var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// Scheduler keeps cron entries in sync with the schedules table.
type Scheduler struct {
	db     *db.DB
	target Target
	log    *slog.Logger
	cron   *cron.Cron

	mu      sync.Mutex
	entries map[string]cron.EntryID // schedule id -> entry
	running map[string]bool
}

func New(d *db.DB, t Target, log *slog.Logger) *Scheduler {
	return &Scheduler{
		db: d, target: t, log: log,
		cron:    cron.New(cron.WithParser(parser), cron.WithLocation(time.Local)),
		entries: map[string]cron.EntryID{},
		running: map[string]bool{},
	}
}

// Start loads all enabled schedules and starts the cron loop.
func (s *Scheduler) Start(ctx context.Context) error {
	list, err := s.db.ListSchedules(ctx, "")
	if err != nil {
		return err
	}
	for _, sc := range list {
		s.sync(sc)
	}
	s.cron.Start()
	return nil
}

// Stop halts the cron loop and waits for running jobs up to ctx.
func (s *Scheduler) Stop(ctx context.Context) {
	done := s.cron.Stop().Done()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// sync adds, replaces or removes the cron entry for sc.
func (s *Scheduler) sync(sc *db.Schedule) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.entries[sc.ID]; ok {
		s.cron.Remove(id)
		delete(s.entries, sc.ID)
	}
	if !sc.Enabled {
		return
	}
	sched, err := parser.Parse(sc.Cron)
	if err != nil {
		s.log.Warn("invalid cron expression", "schedule", sc.ID, "cron", sc.Cron, "err", err)
		return
	}
	scheduleID, serverID := sc.ID, sc.ServerID
	s.entries[sc.ID] = s.cron.Schedule(sched, cron.FuncJob(func() { s.run(serverID, scheduleID) }))
}

func (s *Scheduler) remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.entries[id]; ok {
		s.cron.Remove(e)
		delete(s.entries, id)
	}
}

// RemoveServer drops every entry of a deleted server.
func (s *Scheduler) RemoveServer(serverID string) {
	list, err := s.db.ListSchedules(context.Background(), serverID)
	if err == nil {
		for _, sc := range list {
			s.remove(sc.ID)
		}
	}
	// Rows may already be gone (cascade); drop entries whose schedule no longer exists.
	s.mu.Lock()
	ids := make([]string, 0, len(s.entries))
	for id := range s.entries {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		var n int
		if err := s.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM schedules WHERE id=?`, id).Scan(&n); err == nil && n == 0 {
			s.remove(id)
		}
	}
}

// next returns the next run time of a schedule, or nil.
func (s *Scheduler) next(id string) *time.Time {
	s.mu.Lock()
	e, ok := s.entries[id]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	n := s.cron.Entry(e).Next
	if n.IsZero() {
		return nil
	}
	n = n.UTC()
	return &n
}

func (s *Scheduler) decorate(sc *db.Schedule) *db.Schedule {
	sc.NextRunAt = s.next(sc.ID)
	if sc.NextRunAt == nil && sc.Enabled {
		if p, err := parser.Parse(sc.Cron); err == nil {
			n := p.Next(time.Now()).UTC()
			sc.NextRunAt = &n
		}
	}
	return sc
}

// run executes a schedule's actions in order; one run at a time per schedule.
func (s *Scheduler) run(serverID, scheduleID string) {
	s.mu.Lock()
	if s.running[scheduleID] {
		s.mu.Unlock()
		return
	}
	s.running[scheduleID] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.running, scheduleID)
		s.mu.Unlock()
	}()
	ctx := context.Background()
	sc, err := s.db.GetSchedule(ctx, serverID, scheduleID)
	if err != nil {
		return
	}
	_ = s.db.SetScheduleLastRun(ctx, scheduleID, time.Now())
	_ = s.db.Audit(ctx, "", "scheduler", "schedule.run", serverID+"/"+sc.Name, "")
	for i, a := range sc.Actions {
		if err := s.runAction(ctx, serverID, sc.Name, a); err != nil {
			s.log.Warn("schedule action failed", "server", serverID, "schedule", sc.Name, "action", i, "type", a.Type, "err", err)
		}
	}
}

// RunNow executes a schedule immediately (in the background).
func (s *Scheduler) RunNow(serverID, scheduleID string) { go s.run(serverID, scheduleID) }

func (s *Scheduler) runAction(ctx context.Context, serverID, name string, a db.ScheduleAction) error {
	actx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	switch a.Type {
	case "command":
		return s.target.Command(serverID, a.Payload)
	case "start":
		return s.target.Power(serverID, "start")
	case "stop":
		return s.target.StopWait(actx, serverID)
	case "restart":
		return s.target.RestartWait(actx, serverID)
	case "backup":
		bname := a.Payload
		if bname == "" {
			bname = name + " " + time.Now().Format("2006-01-02 15:04")
		}
		_, done, err := s.target.CreateBackup(actx, serverID, bname)
		if err != nil {
			return err
		}
		select {
		case err := <-done:
			return err
		case <-actx.Done():
			return actx.Err()
		}
	}
	return errors.New("unknown action " + a.Type)
}

// ---- CRUD used by the API ----

// Input is a create/patch body.
type Input struct {
	Name    *string              `json:"name"`
	Cron    *string              `json:"cron"`
	Actions *[]db.ScheduleAction `json:"actions"`
	Enabled *bool                `json:"enabled"`
}

var actionTypes = map[string]bool{"command": true, "restart": true, "backup": true, "start": true, "stop": true}

func validate(sc *db.Schedule) error {
	sc.Name = strings.TrimSpace(sc.Name)
	if sc.Name == "" || len(sc.Name) > 64 {
		return apperr.Validation("name is required (max 64 characters)")
	}
	sc.Cron = strings.TrimSpace(sc.Cron)
	if _, err := parser.Parse(sc.Cron); err != nil {
		return apperr.Validation("invalid cron expression: %v", err)
	}
	if len(sc.Actions) == 0 {
		return apperr.Validation("at least one action is required")
	}
	if len(sc.Actions) > 20 {
		return apperr.Validation("at most 20 actions")
	}
	for _, a := range sc.Actions {
		if !actionTypes[a.Type] {
			return apperr.Validation("unknown action type %q", a.Type)
		}
		if a.Type == "command" && strings.TrimSpace(a.Payload) == "" {
			return apperr.Validation("command action needs a payload")
		}
	}
	return nil
}

func (s *Scheduler) List(ctx context.Context, serverID string) ([]*db.Schedule, error) {
	list, err := s.db.ListSchedules(ctx, serverID)
	if err != nil {
		return nil, err
	}
	for _, sc := range list {
		s.decorate(sc)
	}
	return list, nil
}

func (s *Scheduler) Create(ctx context.Context, serverID string, in Input) (*db.Schedule, error) {
	sc := &db.Schedule{ID: db.NewID(8), ServerID: serverID, Enabled: true, CreatedAt: time.Now().UTC(), Actions: []db.ScheduleAction{}}
	apply(sc, in)
	if err := validate(sc); err != nil {
		return nil, err
	}
	if err := s.db.CreateSchedule(ctx, sc); err != nil {
		return nil, err
	}
	s.sync(sc)
	return s.decorate(sc), nil
}

func (s *Scheduler) Update(ctx context.Context, serverID, id string, in Input) (*db.Schedule, error) {
	sc, err := s.db.GetSchedule(ctx, serverID, id)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return nil, apperr.NotFound("schedule not found")
		}
		return nil, err
	}
	apply(sc, in)
	if err := validate(sc); err != nil {
		return nil, err
	}
	if err := s.db.UpdateSchedule(ctx, sc); err != nil {
		return nil, err
	}
	s.sync(sc)
	return s.decorate(sc), nil
}

func (s *Scheduler) Delete(ctx context.Context, serverID, id string) error {
	if _, err := s.db.GetSchedule(ctx, serverID, id); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return apperr.NotFound("schedule not found")
		}
		return err
	}
	s.remove(id)
	return s.db.DeleteSchedule(ctx, id)
}

func apply(sc *db.Schedule, in Input) {
	if in.Name != nil {
		sc.Name = *in.Name
	}
	if in.Cron != nil {
		sc.Cron = *in.Cron
	}
	if in.Actions != nil {
		sc.Actions = *in.Actions
		if sc.Actions == nil {
			sc.Actions = []db.ScheduleAction{}
		}
	}
	if in.Enabled != nil {
		sc.Enabled = *in.Enabled
	}
}
