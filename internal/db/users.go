package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// User is a panel account. JSON shape matches the API contract.
type User struct {
	ID            string    `json:"id"`
	Username      string    `json:"username"`
	Role          string    `json:"role"`
	TOTPEnabled   bool      `json:"totpEnabled"`
	CreatedAt     time.Time `json:"createdAt"`
	PasswordHash  string    `json:"-"`
	TOTPSecret    []byte    `json:"-"` // encrypted
	RecoveryCodes []string  `json:"-"` // sha256 hex of unused codes
}

const userCols = `id, username, password_hash, role, totp_secret, totp_enabled, recovery_codes, created_at`

func scanUser(sc interface{ Scan(...any) error }) (*User, error) {
	var u User
	var created, rc string
	var enabled int
	var secret []byte
	if err := sc.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &secret, &enabled, &rc, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	u.TOTPSecret = secret
	u.TOTPEnabled = enabled == 1
	u.CreatedAt = ParseTime(created)
	_ = json.Unmarshal([]byte(rc), &u.RecoveryCodes)
	return &u, nil
}

func (d *DB) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := d.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (d *DB) CreateUser(ctx context.Context, u *User) error {
	if u.ID == "" {
		u.ID = NewID(8)
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now().UTC()
	}
	rc, _ := json.Marshal(nonNil(u.RecoveryCodes))
	_, err := d.ExecContext(ctx, `INSERT INTO users(`+userCols+`) VALUES(?,?,?,?,?,?,?,?)`,
		u.ID, u.Username, u.PasswordHash, u.Role, u.TOTPSecret, b2i(u.TOTPEnabled), string(rc), FormatTime(u.CreatedAt))
	return err
}

func (d *DB) UpdateUser(ctx context.Context, u *User) error {
	rc, _ := json.Marshal(nonNil(u.RecoveryCodes))
	res, err := d.ExecContext(ctx, `UPDATE users SET username=?, password_hash=?, role=?, totp_secret=?, totp_enabled=?, recovery_codes=? WHERE id=?`,
		u.Username, u.PasswordHash, u.Role, u.TOTPSecret, b2i(u.TOTPEnabled), string(rc), u.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (d *DB) GetUser(ctx context.Context, id string) (*User, error) {
	return scanUser(d.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id=?`, id))
}

func (d *DB) GetUserByName(ctx context.Context, username string) (*User, error) {
	return scanUser(d.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username=?`, username))
}

func (d *DB) ListUsers(ctx context.Context) ([]*User, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (d *DB) DeleteUser(ctx context.Context, id string) error {
	res, err := d.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- sessions ---

// Session is a server-side login session.
type Session struct {
	ID         string
	UserID     string
	TokenHash  string
	UserAgent  string
	IP         string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

const sessionCols = `id, user_id, token_hash, user_agent, ip, created_at, last_seen_at, expires_at`

func scanSession(sc interface{ Scan(...any) error }) (*Session, error) {
	var s Session
	var c, l, e string
	if err := sc.Scan(&s.ID, &s.UserID, &s.TokenHash, &s.UserAgent, &s.IP, &c, &l, &e); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.CreatedAt, s.LastSeenAt, s.ExpiresAt = ParseTime(c), ParseTime(l), ParseTime(e)
	return &s, nil
}

func (d *DB) CreateSession(ctx context.Context, s *Session) error {
	_, err := d.ExecContext(ctx, `INSERT INTO sessions(`+sessionCols+`) VALUES(?,?,?,?,?,?,?,?)`,
		s.ID, s.UserID, s.TokenHash, s.UserAgent, s.IP, FormatTime(s.CreatedAt), FormatTime(s.LastSeenAt), FormatTime(s.ExpiresAt))
	return err
}

func (d *DB) GetSessionByTokenHash(ctx context.Context, h string) (*Session, error) {
	return scanSession(d.QueryRowContext(ctx, `SELECT `+sessionCols+` FROM sessions WHERE token_hash=?`, h))
}

func (d *DB) TouchSession(ctx context.Context, id, ip, ua string, seen, expires time.Time) error {
	_, err := d.ExecContext(ctx, `UPDATE sessions SET last_seen_at=?, expires_at=?, ip=?, user_agent=? WHERE id=?`,
		FormatTime(seen), FormatTime(expires), ip, ua, id)
	return err
}

func (d *DB) ListSessions(ctx context.Context, userID string) ([]*Session, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+sessionCols+` FROM sessions WHERE user_id=? AND expires_at>? ORDER BY last_seen_at DESC`,
		userID, FormatTime(time.Now()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Session{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// DeleteSession removes one session belonging to userID.
func (d *DB) DeleteSession(ctx context.Context, userID, id string) error {
	res, err := d.ExecContext(ctx, `DELETE FROM sessions WHERE id=? AND user_id=?`, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteSessionsExcept removes all sessions of userID other than keepID ("" removes all).
func (d *DB) DeleteSessionsExcept(ctx context.Context, userID, keepID string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=? AND id<>?`, userID, keepID)
	return err
}

func (d *DB) PurgeExpiredSessions(ctx context.Context) error {
	_, err := d.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at<=?`, FormatTime(time.Now()))
	return err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
