package server

import (
	"bytes"
	"encoding/json"
	"strconv"
	"time"

	"github.com/hostdeck/hostdeck/internal/db"
	"github.com/hostdeck/hostdeck/internal/supervisor"
)

// Status values (API ServerStatus).
const (
	StatusInstalling    = "installing"
	StatusInstallFailed = "install_failed"
)

// Limits is the API Limits type.
type Limits struct {
	MemoryMB   int `json:"memoryMB"`
	CPUPercent int `json:"cpuPercent"`
	DiskMB     int `json:"diskMB"`
}

// View is the API Server type.
type View struct {
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	BlueprintID       string            `json:"blueprintId"`
	Game              string            `json:"game"`
	Status            string            `json:"status"`
	Variables         map[string]string `json:"variables"`
	Limits            Limits            `json:"limits"`
	Ports             []db.Allocation   `json:"ports"`
	AutoStart         bool              `json:"autoStart"`
	AutoRestart       bool              `json:"autoRestart"`
	SleepWhenEmptyMin int               `json:"sleepWhenEmptyMin"`
	CreatedAt         time.Time         `json:"createdAt"`
	Stats             *supervisor.Stats `json:"stats"`
}

// StringMap accepts JSON objects whose values are strings, numbers or booleans.
type StringMap map[string]string

func (m *StringMap) UnmarshalJSON(b []byte) error {
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		*m = nil
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	out := make(StringMap, len(raw))
	for k, v := range raw {
		var s string
		if err := json.Unmarshal(v, &s); err == nil {
			out[k] = s
			continue
		}
		var f float64
		if err := json.Unmarshal(v, &f); err == nil {
			out[k] = strconv.FormatFloat(f, 'f', -1, 64)
			continue
		}
		var bl bool
		if err := json.Unmarshal(v, &bl); err == nil {
			out[k] = strconv.FormatBool(bl)
			continue
		}
		out[k] = ""
	}
	*m = out
	return nil
}

// CreateRequest is the POST /api/servers body.
type CreateRequest struct {
	Name        string          `json:"name"`
	BlueprintID string          `json:"blueprintId"`
	Variables   StringMap       `json:"variables"`
	Agreements  map[string]bool `json:"agreements"`
	Keys        StringMap       `json:"keys"`
	Limits      *Limits         `json:"limits"`
	AutoStart   *bool           `json:"autoStart"`
	AutoRestart *bool           `json:"autoRestart"`
}

// UpdateRequest is the PATCH /api/servers/{id} body. Nil fields are unchanged.
type UpdateRequest struct {
	Name              *string   `json:"name"`
	Variables         StringMap `json:"variables"`
	Limits            *Limits   `json:"limits"`
	AutoStart         *bool     `json:"autoStart"`
	AutoRestart       *bool     `json:"autoRestart"`
	SleepWhenEmptyMin *int      `json:"sleepWhenEmptyMin"`
}

// KeyDef describes a key slot shown in Settings → Keys.
type KeyDef struct {
	ID          string
	Label       string
	URL         string
	Pattern     string
	Placeholder string
	Description string
}
