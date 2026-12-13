// Package api is the HTTP layer: chi router, JSON handlers, WebSockets and the embedded UI.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/hostdeck/hostdeck/internal/apperr"
	"github.com/hostdeck/hostdeck/internal/auth"
	"github.com/hostdeck/hostdeck/internal/backup"
	"github.com/hostdeck/hostdeck/internal/db"
	"github.com/hostdeck/hostdeck/internal/events"
	"github.com/hostdeck/hostdeck/internal/metrics"
	"github.com/hostdeck/hostdeck/internal/scheduler"
	"github.com/hostdeck/hostdeck/internal/server"
)

// Deps are the services the API needs.
type Deps struct {
	DB        *db.DB
	Auth      *auth.Service
	Servers   *server.Manager
	Backups   *backup.Service
	Scheduler *scheduler.Scheduler
	Hub       *events.Hub
	Metrics   *metrics.Sampler
	UI        fs.FS  // built panel (web.FS()); nil = no UI
	ImageDir  string // cache for game artwork; empty = no caching
	Logger    *slog.Logger
	Dev       bool
}

// API holds handler state.
type API struct {
	Deps
	ctx context.Context
}

// New builds the HTTP handler. ctx ends WebSocket streams on shutdown.
func New(ctx context.Context, d Deps) http.Handler {
	if d.Logger == nil {
		d.Logger = slog.Default()
	}
	a := &API{Deps: d, ctx: ctx}
	return a.routes()
}

func (a *API) routes() http.Handler {
	r := chi.NewRouter()
	r.Use(a.recoverer)
	r.Use(securityHeaders)

	r.Route("/api", func(r chi.Router) {
		r.Use(a.logRequests)
		r.Use(csrfGuard)
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			writeErr(w, apperr.NotFound("no such endpoint"))
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
			writeErr(w, apperr.New(http.StatusMethodNotAllowed, apperr.CodeValidation, "method not allowed"))
		})

		// Public
		r.Get("/setup/status", a.setupStatus)
		r.Post("/setup", a.setup)
		r.Post("/auth/login", a.login)

		// Authenticated
		r.Group(func(r chi.Router) {
			r.Use(a.requireAuth)

			r.Post("/auth/logout", a.logout)
			r.Get("/auth/me", a.me)
			r.Get("/auth/sessions", a.listSessions)
			r.Delete("/auth/sessions/{id}", a.revokeSession)
			r.Delete("/auth/sessions", a.revokeOtherSessions)
			r.Post("/auth/password", a.changePassword)
			r.Post("/auth/totp/setup", a.totpSetup)
			r.Post("/auth/totp/enable", a.totpEnable)
			r.Post("/auth/totp/disable", a.totpDisable)

			r.Get("/system", a.system)
			r.Get("/blueprints", a.blueprints)
			r.Get("/blueprints/{bid}/variables/{key}/options", a.variableOptions)
			r.Get("/blueprints/{bid}/image", a.blueprintImage)
			r.Get("/ws", a.dashboardWS)

			r.Group(func(r chi.Router) {
				r.Use(requireRole(auth.RoleOwner, auth.RoleAdmin))
				r.Get("/users", a.listUsers)
				r.Post("/users", a.createUser)
				r.Patch("/users/{id}", a.updateUser)
				r.Delete("/users/{id}", a.deleteUser)
				r.Get("/keys", a.listKeys)
				r.Put("/keys/{id}", a.putKey)
				r.Delete("/keys/{id}", a.deleteKey)
				r.Get("/audit", a.audit)
			})

			r.Get("/servers", a.listServers)
			r.With(requireRole(auth.RoleOwner, auth.RoleAdmin)).Post("/servers", a.createServer)
			r.Route("/servers/{id}", func(r chi.Router) {
				r.Use(a.serverExists)
				r.Get("/", a.getServer)
				r.Patch("/", a.updateServer)
				r.With(requireRole(auth.RoleOwner, auth.RoleAdmin)).Delete("/", a.deleteServer)
				r.Post("/power", a.power)
				r.Post("/command", a.command)
				r.With(requireRole(auth.RoleOwner, auth.RoleAdmin)).Post("/reinstall", a.reinstall)
				r.Get("/logs", a.logs)
				r.Get("/ws", a.serverWS)

				r.Get("/files", a.listFiles)
				r.Get("/files/content", a.readFile)
				r.Put("/files/content", a.writeFile)
				r.Get("/files/download", a.downloadFile)
				r.Post("/files/upload", a.uploadFiles)
				r.Post("/files/mkdir", a.mkdir)
				r.Post("/files/rename", a.rename)
				r.Post("/files/delete", a.deleteFiles)

				r.Get("/backups", a.listBackups)
				r.Post("/backups", a.createBackup)
				r.Post("/backups/{bid}/restore", a.restoreBackup)
				r.Delete("/backups/{bid}", a.deleteBackup)

				r.Get("/schedules", a.listSchedules)
				r.Post("/schedules", a.createSchedule)
				r.Patch("/schedules/{sid}", a.updateSchedule)
				r.Delete("/schedules/{sid}", a.deleteSchedule)
			})
		})
	})

	r.Handle("/*", a.ui())
	return r
}

// ---- helpers ----

type errBody struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Fields  map[string]string `json:"fields,omitempty"`
	} `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, e *apperr.Error) {
	var b errBody
	b.Error.Code, b.Error.Message, b.Error.Fields = e.Code, e.Message, e.Fields
	writeJSON(w, e.Status, b)
}

// fail maps any error to the documented JSON error shape.
func (a *API) fail(w http.ResponseWriter, r *http.Request, err error) {
	if e, ok := apperr.As(err); ok {
		writeErr(w, e)
		return
	}
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, apperr.NotFound("not found"))
		return
	}
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		writeErr(w, apperr.New(http.StatusRequestEntityTooLarge, apperr.CodeValidation, "request body too large"))
		return
	}
	a.Logger.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	writeErr(w, apperr.New(http.StatusInternalServerError, apperr.CodeInternal, "internal error"))
}

func noContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

func accepted(w http.ResponseWriter) { w.WriteHeader(http.StatusAccepted) }

// decode reads a JSON body (max 1 MB) into v. An empty body leaves v unchanged.
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(body)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return err
		}
		return apperr.New(http.StatusBadRequest, apperr.CodeValidation, "invalid JSON body: %v", err)
	}
	return nil
}

// clientIP returns the peer address; X-Forwarded-For / X-Real-IP are honored only from loopback
// (a local reverse proxy or the dev server).
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if net.ParseIP(first) != nil {
				return first
			}
		}
		if xr := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(xr) != nil {
			return xr
		}
	}
	return host
}

func meta(r *http.Request) auth.Meta {
	return auth.Meta{IP: clientIP(r), UserAgent: r.UserAgent()}
}

func (a *API) audit_(r *http.Request, action, target string) {
	u := userFrom(r)
	uid, name := "", ""
	if u != nil {
		uid, name = u.ID, u.Username
	}
	if err := a.DB.Audit(r.Context(), uid, name, action, target, clientIP(r)); err != nil {
		a.Logger.Warn("audit write failed", "err", err)
	}
}

// ---- middleware ----

func (a *API) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				a.Logger.Error("panic", "path", r.URL.Path, "panic", rec, "stack", string(debug.Stack()))
				writeErr(w, apperr.New(http.StatusInternalServerError, apperr.CodeInternal, "internal error"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (a *API) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		lvl := slog.LevelDebug
		if rec.status >= 500 {
			lvl = slog.LevelWarn
		}
		a.Logger.Log(r.Context(), lvl, "http", "method", r.Method, "path", r.URL.Path, "status", rec.status, "dur", time.Since(start).Round(time.Millisecond))
	})
}

// csrfGuard requires X-HostDeck: 1 on every non-GET/HEAD/OPTIONS request.
func csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if r.Header.Get("X-HostDeck") != "1" {
				writeErr(w, apperr.Forbidden("missing X-HostDeck header"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type ctxKey int

const (
	ctxUser ctxKey = iota
	ctxSession
	ctxToken
)

func userFrom(r *http.Request) *db.User {
	u, _ := r.Context().Value(ctxUser).(*db.User)
	return u
}

func sessionFrom(r *http.Request) *db.Session {
	s, _ := r.Context().Value(ctxSession).(*db.Session)
	return s
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: auth.CookieName, Value: token, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: isHTTPS(r),
		MaxAge: int(auth.SessionLifetime.Seconds()), Expires: time.Now().Add(auth.SessionLifetime),
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: auth.CookieName, Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: isHTTPS(r), MaxAge: -1, Expires: time.Unix(0, 0),
	})
}

func (a *API) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := ""
		if c, err := r.Cookie(auth.CookieName); err == nil {
			token = c.Value
		}
		u, sess, refreshed, err := a.Auth.Authenticate(r.Context(), token, meta(r))
		if err != nil {
			if e, ok := apperr.As(err); ok && e.Code == apperr.CodeUnauthorized {
				if need, _ := a.Auth.NeedsSetup(r.Context()); need {
					writeErr(w, apperr.New(http.StatusUnauthorized, apperr.CodeSetupRequired, "HostDeck needs to be set up"))
					return
				}
				if token != "" {
					clearSessionCookie(w, r)
				}
			}
			a.fail(w, r, err)
			return
		}
		if refreshed {
			setSessionCookie(w, r, token)
		}
		ctx := context.WithValue(r.Context(), ctxUser, u)
		ctx = context.WithValue(ctx, ctxSession, sess)
		ctx = context.WithValue(ctx, ctxToken, token)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func requireRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			u := userFrom(r)
			for _, role := range roles {
				if u != nil && u.Role == role {
					next.ServeHTTP(w, r)
					return
				}
			}
			writeErr(w, apperr.Forbidden("you do not have permission to do this"))
		})
	}
}

func (a *API) serverExists(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := a.Servers.Status(chi.URLParam(r, "id")); err != nil {
			a.fail(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}
