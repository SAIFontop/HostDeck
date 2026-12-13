package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

// --- keys (values encrypted at rest) ---

// GetKey returns the decrypted value, or ErrNotFound.
func (d *DB) GetKey(ctx context.Context, id string) (string, error) {
	var enc []byte
	if err := d.QueryRowContext(ctx, `SELECT value FROM keys WHERE id=?`, id).Scan(&enc); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	plain, err := d.cipher.Decrypt(enc)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// AllKeys returns every stored key, decrypted.
func (d *DB) AllKeys(ctx context.Context) (map[string]string, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, value FROM keys`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id string
		var enc []byte
		if err := rows.Scan(&id, &enc); err != nil {
			return nil, err
		}
		if plain, err := d.cipher.Decrypt(enc); err == nil {
			out[id] = string(plain)
		}
	}
	return out, rows.Err()
}

func (d *DB) SetKey(ctx context.Context, id, value string) error {
	enc, err := d.cipher.Encrypt([]byte(value))
	if err != nil {
		return err
	}
	_, err = d.ExecContext(ctx, `INSERT INTO keys(id, value, updated_at) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		id, enc, FormatTime(time.Now()))
	return err
}

func (d *DB) DeleteKey(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM keys WHERE id=?`, id)
	return err
}

// --- backups ---

type Backup struct {
	ID        string    `json:"id"`
	ServerID  string    `json:"-"`
	Name      string    `json:"name"`
	File      string    `json:"-"`
	Size      int64     `json:"size"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

const backupCols = `id, server_id, name, file, size, status, created_at`

func scanBackup(sc interface{ Scan(...any) error }) (*Backup, error) {
	var b Backup
	var c string
	if err := sc.Scan(&b.ID, &b.ServerID, &b.Name, &b.File, &b.Size, &b.Status, &c); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	b.CreatedAt = ParseTime(c)
	return &b, nil
}

func (d *DB) CreateBackup(ctx context.Context, b *Backup) error {
	_, err := d.ExecContext(ctx, `INSERT INTO backups(`+backupCols+`) VALUES(?,?,?,?,?,?,?)`,
		b.ID, b.ServerID, b.Name, b.File, b.Size, b.Status, FormatTime(b.CreatedAt))
	return err
}

func (d *DB) UpdateBackup(ctx context.Context, b *Backup) error {
	_, err := d.ExecContext(ctx, `UPDATE backups SET size=?, status=? WHERE id=?`, b.Size, b.Status, b.ID)
	return err
}

func (d *DB) GetBackup(ctx context.Context, serverID, id string) (*Backup, error) {
	return scanBackup(d.QueryRowContext(ctx, `SELECT `+backupCols+` FROM backups WHERE id=? AND server_id=?`, id, serverID))
}

// ListBackups returns newest first.
func (d *DB) ListBackups(ctx context.Context, serverID string) ([]*Backup, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+backupCols+` FROM backups WHERE server_id=? ORDER BY created_at DESC`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Backup{}
	for rows.Next() {
		b, err := scanBackup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (d *DB) DeleteBackup(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM backups WHERE id=?`, id)
	return err
}

// MarkStaleBackupsFailed flips backups left in "creating" (e.g. after a crash) to "failed".
func (d *DB) MarkStaleBackupsFailed(ctx context.Context) error {
	_, err := d.ExecContext(ctx, `UPDATE backups SET status='failed' WHERE status='creating'`)
	return err
}

// --- schedules ---

type ScheduleAction struct {
	Type    string `json:"type"`
	Payload string `json:"payload,omitempty"`
}

type Schedule struct {
	ID        string           `json:"id"`
	ServerID  string           `json:"-"`
	Name      string           `json:"name"`
	Cron      string           `json:"cron"`
	Actions   []ScheduleAction `json:"actions"`
	Enabled   bool             `json:"enabled"`
	LastRunAt *time.Time       `json:"lastRunAt"`
	NextRunAt *time.Time       `json:"nextRunAt"`
	CreatedAt time.Time        `json:"-"`
}

const scheduleCols = `id, server_id, name, cron, actions, enabled, last_run_at, created_at`

func scanSchedule(sc interface{ Scan(...any) error }) (*Schedule, error) {
	var s Schedule
	var actions, created string
	var enabled int
	var last sql.NullString
	if err := sc.Scan(&s.ID, &s.ServerID, &s.Name, &s.Cron, &actions, &enabled, &last, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.Enabled = enabled == 1
	s.LastRunAt = parseNullTime(last)
	s.CreatedAt = ParseTime(created)
	_ = json.Unmarshal([]byte(actions), &s.Actions)
	if s.Actions == nil {
		s.Actions = []ScheduleAction{}
	}
	return &s, nil
}

func (d *DB) CreateSchedule(ctx context.Context, s *Schedule) error {
	a, _ := json.Marshal(s.Actions)
	_, err := d.ExecContext(ctx, `INSERT INTO schedules(`+scheduleCols+`) VALUES(?,?,?,?,?,?,?,?)`,
		s.ID, s.ServerID, s.Name, s.Cron, string(a), b2i(s.Enabled), nil, FormatTime(s.CreatedAt))
	return err
}

func (d *DB) UpdateSchedule(ctx context.Context, s *Schedule) error {
	a, _ := json.Marshal(s.Actions)
	_, err := d.ExecContext(ctx, `UPDATE schedules SET name=?, cron=?, actions=?, enabled=? WHERE id=?`, s.Name, s.Cron, string(a), b2i(s.Enabled), s.ID)
	return err
}

func (d *DB) SetScheduleLastRun(ctx context.Context, id string, t time.Time) error {
	_, err := d.ExecContext(ctx, `UPDATE schedules SET last_run_at=? WHERE id=?`, FormatTime(t), id)
	return err
}

func (d *DB) GetSchedule(ctx context.Context, serverID, id string) (*Schedule, error) {
	return scanSchedule(d.QueryRowContext(ctx, `SELECT `+scheduleCols+` FROM schedules WHERE id=? AND server_id=?`, id, serverID))
}

// ListSchedules lists one server's schedules, or all when serverID is "".
func (d *DB) ListSchedules(ctx context.Context, serverID string) ([]*Schedule, error) {
	q := `SELECT ` + scheduleCols + ` FROM schedules`
	var args []any
	if serverID != "" {
		q += ` WHERE server_id=?`
		args = append(args, serverID)
	}
	rows, err := d.QueryContext(ctx, q+` ORDER BY created_at`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Schedule{}
	for rows.Next() {
		s, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) DeleteSchedule(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM schedules WHERE id=?`, id)
	return err
}

// --- audit log ---

type AuditEntry struct {
	ID     string    `json:"id"`
	User   string    `json:"user"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	IP     string    `json:"ip"`
	At     time.Time `json:"at"`
}

func (d *DB) Audit(ctx context.Context, userID, username, action, target, ip string) error {
	_, err := d.ExecContext(ctx, `INSERT INTO audit_log(user_id, username, action, target, ip, at) VALUES(?,?,?,?,?,?)`,
		userID, username, action, target, ip, FormatTime(time.Now()))
	return err
}

func (d *DB) ListAudit(ctx context.Context, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := d.QueryContext(ctx, `SELECT id, username, action, target, ip, at FROM audit_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var id int64
		var at string
		if err := rows.Scan(&id, &e.User, &e.Action, &e.Target, &e.IP, &at); err != nil {
			return nil, err
		}
		e.ID = strconv.FormatInt(id, 10)
		e.At = ParseTime(at)
		out = append(out, e)
	}
	return out, rows.Err()
}
