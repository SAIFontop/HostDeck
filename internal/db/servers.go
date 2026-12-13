package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// Install states stored per server.
const (
	InstallInstalling = "installing"
	InstallFailed     = "failed"
	InstallOK         = "ok"
)

// Server is the persisted server record.
type Server struct {
	ID                string
	Name              string
	BlueprintID       string
	Variables         map[string]string
	Agreements        map[string]bool
	MemoryMB          int
	CPUPercent        int
	DiskMB            int
	AutoStart         bool
	AutoRestart       bool
	SleepWhenEmptyMin int
	InstallState      string
	CreatedAt         time.Time
	Ports             []Allocation
}

// Allocation is one assigned port.
type Allocation struct {
	Name     string `json:"name"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
}

const serverCols = `id, name, blueprint_id, variables, agreements, memory_mb, cpu_percent, disk_mb, auto_start, auto_restart, sleep_when_empty_min, install_state, created_at`

func scanServer(sc interface{ Scan(...any) error }) (*Server, error) {
	var s Server
	var vars, agr, created string
	var as, ar int
	if err := sc.Scan(&s.ID, &s.Name, &s.BlueprintID, &vars, &agr, &s.MemoryMB, &s.CPUPercent, &s.DiskMB, &as, &ar, &s.SleepWhenEmptyMin, &s.InstallState, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	s.AutoStart, s.AutoRestart = as == 1, ar == 1
	s.CreatedAt = ParseTime(created)
	s.Variables = map[string]string{}
	s.Agreements = map[string]bool{}
	_ = json.Unmarshal([]byte(vars), &s.Variables)
	_ = json.Unmarshal([]byte(agr), &s.Agreements)
	return &s, nil
}

// CreateServer inserts the server and its port allocations in one transaction.
// Returns ErrPortTaken if any port is already allocated.
func (d *DB) CreateServer(ctx context.Context, s *Server) error {
	vars, _ := json.Marshal(s.Variables)
	agr, _ := json.Marshal(s.Agreements)
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO servers(`+serverCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		s.ID, s.Name, s.BlueprintID, string(vars), string(agr), s.MemoryMB, s.CPUPercent, s.DiskMB,
		b2i(s.AutoStart), b2i(s.AutoRestart), s.SleepWhenEmptyMin, s.InstallState, FormatTime(s.CreatedAt)); err != nil {
		return err
	}
	for _, p := range s.Ports {
		if _, err := tx.ExecContext(ctx, `INSERT INTO allocations(server_id, name, port, protocol) VALUES(?,?,?,?)`, s.ID, p.Name, p.Port, p.Protocol); err != nil {
			return ErrPortTaken
		}
	}
	return tx.Commit()
}

// ErrPortTaken is returned when an allocation collides.
var ErrPortTaken = errors.New("port already allocated")

func (d *DB) UpdateServer(ctx context.Context, s *Server) error {
	vars, _ := json.Marshal(s.Variables)
	agr, _ := json.Marshal(s.Agreements)
	_, err := d.ExecContext(ctx, `UPDATE servers SET name=?, variables=?, agreements=?, memory_mb=?, cpu_percent=?, disk_mb=?, auto_start=?, auto_restart=?, sleep_when_empty_min=?, install_state=? WHERE id=?`,
		s.Name, string(vars), string(agr), s.MemoryMB, s.CPUPercent, s.DiskMB, b2i(s.AutoStart), b2i(s.AutoRestart), s.SleepWhenEmptyMin, s.InstallState, s.ID)
	return err
}

func (d *DB) SetInstallState(ctx context.Context, id, state string) error {
	_, err := d.ExecContext(ctx, `UPDATE servers SET install_state=? WHERE id=?`, state, id)
	return err
}

func (d *DB) DeleteServer(ctx context.Context, id string) error {
	_, err := d.ExecContext(ctx, `DELETE FROM servers WHERE id=?`, id)
	return err
}

func (d *DB) ListServers(ctx context.Context) ([]*Server, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+serverCols+` FROM servers ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	var out []*Server
	for rows.Next() {
		s, err := scanServer(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, s := range out {
		if s.Ports, err = d.ServerAllocations(ctx, s.ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (d *DB) ServerAllocations(ctx context.Context, serverID string) ([]Allocation, error) {
	rows, err := d.QueryContext(ctx, `SELECT name, port, protocol FROM allocations WHERE server_id=? ORDER BY rowid`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Allocation{}
	for rows.Next() {
		var a Allocation
		if err := rows.Scan(&a.Name, &a.Port, &a.Protocol); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AllocatedPorts returns every port number currently allocated to any server.
func (d *DB) AllocatedPorts(ctx context.Context) (map[int]bool, error) {
	rows, err := d.QueryContext(ctx, `SELECT port FROM allocations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]bool{}
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out[p] = true
	}
	return out, rows.Err()
}
