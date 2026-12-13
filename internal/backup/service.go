package backup

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/hostdeck/hostdeck/internal/apperr"
	"github.com/hostdeck/hostdeck/internal/db"
)

// RetentionSetting is the settings key for how many ready backups to keep per server.
const RetentionSetting = "backup.retention"

// DefaultRetention applies when the setting is unset.
const DefaultRetention = 10

// Service stores backups under Root/<serverID>/<backupID>.tar.zst.
type Service struct {
	// OnSkipped is told about files left out of a backup (locked or vanished).
	OnSkipped func(serverID string, paths []string)

	db      *db.DB
	root    string
	log     *slog.Logger
	mu      sync.Mutex
	running map[string]bool
}

func NewService(d *db.DB, root string, log *slog.Logger) *Service {
	return &Service{db: d, root: root, log: log, running: map[string]bool{}}
}

func (s *Service) acquire(serverID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running[serverID] {
		return false
	}
	s.running[serverID] = true
	return true
}

func (s *Service) release(serverID string) {
	s.mu.Lock()
	delete(s.running, serverID)
	s.mu.Unlock()
}

// Busy reports whether a backup or restore is running for serverID.
func (s *Service) Busy(serverID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[serverID]
}

// Create starts a backup of srcDir in the background. The returned channel yields the result.
func (s *Service) Create(ctx context.Context, serverID, srcDir string, rules Rules, name string) (*db.Backup, <-chan error, error) {
	if !s.acquire(serverID) {
		return nil, nil, apperr.Conflict("a backup or restore is already running for this server")
	}
	now := time.Now().UTC()
	if name == "" {
		name = "Backup " + now.Local().Format("2006-01-02 15:04")
	}
	b := &db.Backup{ID: db.NewID(8), ServerID: serverID, Name: name, Status: "creating", CreatedAt: now}
	dir := filepath.Join(s.root, serverID)
	b.File = filepath.Join(dir, b.ID+".tar.zst")
	if err := s.db.CreateBackup(ctx, b); err != nil {
		s.release(serverID)
		return nil, nil, err
	}
	done := make(chan error, 1)
	go func() {
		defer s.release(serverID)
		err := s.write(b, srcDir, rules)
		bg := context.Background()
		if err != nil {
			s.log.Error("backup failed", "server", serverID, "backup", b.ID, "err", err)
			b.Status = "failed"
			_ = os.Remove(b.File)
		} else {
			b.Status = "ready"
		}
		_ = s.db.UpdateBackup(bg, b)
		if err == nil {
			s.applyRetention(bg, serverID)
		}
		done <- err
	}()
	return b, done, nil
}

func (s *Service) write(b *db.Backup, srcDir string, rules Rules) error {
	if err := os.MkdirAll(filepath.Dir(b.File), 0o750); err != nil {
		return err
	}
	tmp := b.File + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	skipped, err := Write(f, srcDir, rules)
	if len(skipped) > 0 {
		s.log.Warn("backup skipped unreadable files", "backup", b.ID, "files", skipped)
		if s.OnSkipped != nil {
			s.OnSkipped(b.ServerID, skipped)
		}
	}
	if err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	st, _ := f.Stat()
	f.Close()
	if err := os.Rename(tmp, b.File); err != nil {
		os.Remove(tmp)
		return err
	}
	if st != nil {
		b.Size = st.Size()
	}
	return nil
}

func (s *Service) retention(ctx context.Context) int {
	n, err := strconv.Atoi(s.db.GetSetting(ctx, RetentionSetting, ""))
	if err != nil || n <= 0 {
		return DefaultRetention
	}
	return n
}

func (s *Service) applyRetention(ctx context.Context, serverID string) {
	keep := s.retention(ctx)
	list, err := s.db.ListBackups(ctx, serverID) // newest first
	if err != nil {
		return
	}
	ready := 0
	for _, b := range list {
		if b.Status != "ready" {
			continue
		}
		ready++
		if ready > keep {
			_ = os.Remove(b.File)
			_ = s.db.DeleteBackup(ctx, b.ID)
			s.log.Info("backup pruned by retention", "server", serverID, "backup", b.ID)
		}
	}
}

// Restore replaces the backed-up content of dstDir with the snapshot. The server must be stopped.
func (s *Service) Restore(ctx context.Context, serverID, backupID, dstDir string, rules Rules) error {
	b, err := s.db.GetBackup(ctx, serverID, backupID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return apperr.NotFound("backup not found")
		}
		return err
	}
	if b.Status != "ready" {
		return apperr.Conflict("backup is not ready")
	}
	if !s.acquire(serverID) {
		return apperr.Conflict("a backup or restore is already running for this server")
	}
	defer s.release(serverID)
	f, err := os.Open(b.File)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := clearIncluded(dstDir, rules); err != nil {
		return err
	}
	return Extract(f, dstDir)
}

// clearIncluded removes files covered by rules so the restore does not leave stale content.
func clearIncluded(root string, rules Rules) error {
	var files, dirs []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if !rules.Included(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, p)
		} else {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	for _, d := range dirs {
		_ = os.Remove(d) // only removes if now empty (excluded content stays)
	}
	return nil
}

// Delete removes one backup.
func (s *Service) Delete(ctx context.Context, serverID, backupID string) error {
	b, err := s.db.GetBackup(ctx, serverID, backupID)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return apperr.NotFound("backup not found")
		}
		return err
	}
	if b.Status == "creating" {
		return apperr.Conflict("backup is still being created")
	}
	if err := os.Remove(b.File); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return s.db.DeleteBackup(ctx, b.ID)
}

// List returns a server's backups, newest first.
func (s *Service) List(ctx context.Context, serverID string) ([]*db.Backup, error) {
	return s.db.ListBackups(ctx, serverID)
}

// RemoveAll deletes every backup file of a server (rows go with the server row).
func (s *Service) RemoveAll(serverID string) error {
	return os.RemoveAll(filepath.Join(s.root, serverID))
}
