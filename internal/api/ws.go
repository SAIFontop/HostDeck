package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/hostdeck/hostdeck/internal/events"
)

func (a *API) acceptWS(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	opts := &websocket.AcceptOptions{}
	if a.Dev {
		// Vite dev server on another port proxies /api.
		opts.OriginPatterns = []string{"localhost:*", "127.0.0.1:*", "[::1]:*"}
	}
	c, err := websocket.Accept(w, r, opts)
	if err != nil {
		return nil, err
	}
	c.SetReadLimit(64 << 10)
	return c, nil
}

// wsSession keeps a socket authenticated: it re-checks the session periodically
// and closes the socket once the session is revoked or expires.
func (a *API) wsKeepAlive(ctx context.Context, cancel context.CancelFunc, c *websocket.Conn, r *http.Request) {
	token, _ := r.Context().Value(ctxToken).(string)
	m := meta(r)
	ping := time.NewTicker(30 * time.Second)
	check := time.NewTicker(60 * time.Second)
	defer ping.Stop()
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ping.C:
			pctx, pc := context.WithTimeout(ctx, 15*time.Second)
			err := c.Ping(pctx)
			pc()
			if err != nil {
				cancel()
				return
			}
		case <-check.C:
			if _, _, _, err := a.Auth.Authenticate(context.Background(), token, m); err != nil {
				c.Close(websocket.StatusPolicyViolation, "session ended")
				cancel()
				return
			}
		}
	}
}

func writeWS(ctx context.Context, c *websocket.Conn, v any) error {
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return wsjson.Write(wctx, c, v)
}

func frame(typ string, data map[string]any) map[string]any {
	out := make(map[string]any, len(data)+1)
	for k, v := range data {
		out[k] = v
	}
	out["type"] = typ
	return out
}

// serverWS streams one server's console, status, stats and install output.
func (a *API) serverWS(w http.ResponseWriter, r *http.Request) {
	id := sid(r)
	c, err := a.acceptWS(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()

	sub := a.Hub.Subscribe(func(e events.Event) bool { return e.ServerID == id })
	defer sub.Close()

	lines, _ := a.Servers.Logs(id, 200)
	if lines == nil {
		lines = []string{}
	}
	if writeWS(ctx, c, map[string]any{"type": "history", "lines": lines}) != nil {
		return
	}
	st, _ := a.Servers.Status(id)
	if writeWS(ctx, c, map[string]any{"type": "status", "status": st}) != nil {
		return
	}
	if s := a.Servers.Stats(id); s != nil {
		_ = writeWS(ctx, c, map[string]any{"type": "stats", "stats": s})
	}

	go a.wsKeepAlive(ctx, cancel, c, r)
	// Reader: client commands.
	go func() {
		defer cancel()
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				return
			}
			var msg struct {
				Type    string `json:"type"`
				Command string `json:"command"`
				Action  string `json:"action"`
			}
			if json.Unmarshal(data, &msg) != nil {
				continue
			}
			var opErr error
			switch msg.Type {
			case "command":
				opErr = a.Servers.Command(id, msg.Command)
			case "power":
				opErr = a.Servers.Power(id, msg.Action)
				if opErr == nil {
					a.audit_(r, "server.power."+msg.Action, id)
				}
			default:
				continue
			}
			if opErr != nil {
				_ = writeWS(ctx, c, map[string]any{"type": "error", "message": opErr.Error()})
			}
		}
	}()

	for {
		select {
		case <-ctx.Done():
			c.Close(websocket.StatusNormalClosure, "")
			return
		case e, ok := <-sub.C:
			if !ok {
				return
			}
			switch e.Kind {
			case events.KindConsole, events.KindStatus, events.KindStats, events.KindInstall:
				if writeWS(ctx, c, frame(e.Kind, e.Data)) != nil {
					return
				}
			}
		}
	}
}

// dashboardWS streams status/stats of every server plus host info every 5 s.
func (a *API) dashboardWS(w http.ResponseWriter, r *http.Request) {
	c, err := a.acceptWS(w, r)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx, cancel := context.WithCancel(a.ctx)
	defer cancel()

	sub := a.Hub.Subscribe(func(e events.Event) bool {
		return e.ServerID != "" && (e.Kind == events.KindStatus || e.Kind == events.KindStats)
	})
	defer sub.Close()

	if writeWS(ctx, c, map[string]any{"type": "system", "system": a.Metrics.Info()}) != nil {
		return
	}
	for _, v := range a.Servers.List() {
		if writeWS(ctx, c, map[string]any{"type": "server.status", "id": v.ID, "status": v.Status}) != nil {
			return
		}
	}

	go a.wsKeepAlive(ctx, cancel, c, r)
	go func() {
		defer cancel()
		for { // drain client frames; this socket is server -> client only
			if _, _, err := c.Read(ctx); err != nil {
				return
			}
		}
	}()

	sys := time.NewTicker(5 * time.Second)
	defer sys.Stop()
	for {
		select {
		case <-ctx.Done():
			c.Close(websocket.StatusNormalClosure, "")
			return
		case <-sys.C:
			if writeWS(ctx, c, map[string]any{"type": "system", "system": a.Metrics.Info()}) != nil {
				return
			}
		case e, ok := <-sub.C:
			if !ok {
				return
			}
			var msg map[string]any
			switch e.Kind {
			case events.KindStatus:
				msg = map[string]any{"type": "server.status", "id": e.ServerID, "status": e.Data["status"]}
			case events.KindStats:
				msg = map[string]any{"type": "server.stats", "id": e.ServerID, "stats": e.Data["stats"]}
			default:
				continue
			}
			if writeWS(ctx, c, msg) != nil {
				return
			}
		}
	}
}
