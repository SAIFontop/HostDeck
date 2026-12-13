package api

import (
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/hostdeck/hostdeck/internal/apperr"
	"github.com/hostdeck/hostdeck/internal/files"
	"github.com/hostdeck/hostdeck/internal/scheduler"
	"github.com/hostdeck/hostdeck/internal/server"
)

func sid(r *http.Request) string { return chi.URLParam(r, "id") }

func (a *API) listServers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Servers.List())
}

func (a *API) createServer(w http.ResponseWriter, r *http.Request) {
	var in server.CreateRequest
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	v, err := a.Servers.Create(r.Context(), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "server.create", v.ID+" ("+v.Name+")")
	writeJSON(w, http.StatusOK, v)
}

func (a *API) getServer(w http.ResponseWriter, r *http.Request) {
	v, err := a.Servers.Get(sid(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *API) updateServer(w http.ResponseWriter, r *http.Request) {
	var in server.UpdateRequest
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	// Plain users may rename and toggle behaviour but not change resources.
	if u := userFrom(r); u.Role == "user" && in.Limits != nil {
		a.fail(w, r, apperr.Forbidden("only admins can change resource limits"))
		return
	}
	v, err := a.Servers.Update(r.Context(), sid(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "server.update", v.ID)
	writeJSON(w, http.StatusOK, v)
}

func (a *API) deleteServer(w http.ResponseWriter, r *http.Request) {
	id := sid(r)
	if err := a.Servers.Delete(r.Context(), id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "server.delete", id)
	noContent(w)
}

func (a *API) power(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Servers.Power(sid(r), in.Action); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "server.power."+in.Action, sid(r))
	accepted(w)
}

func (a *API) command(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Command string `json:"command"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.Servers.Command(sid(r), in.Command); err != nil {
		a.fail(w, r, err)
		return
	}
	accepted(w)
}

func (a *API) reinstall(w http.ResponseWriter, r *http.Request) {
	if err := a.Servers.Reinstall(sid(r)); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "server.reinstall", sid(r))
	accepted(w)
}

func (a *API) logs(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.URL.Query().Get("lines"))
	if err != nil || n <= 0 {
		n = 500
	}
	lines, err := a.Servers.Logs(sid(r), n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"lines": lines})
}

// ---- files ----

func (a *API) jail(r *http.Request) files.Jail {
	return files.Jail{Root: a.Servers.ServerDir(sid(r))}
}

func qpath(r *http.Request) string {
	p := r.URL.Query().Get("path")
	if p == "" {
		p = "/"
	}
	return p
}

func (a *API) listFiles(w http.ResponseWriter, r *http.Request) {
	list, err := a.jail(r).List(qpath(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) readFile(w http.ResponseWriter, r *http.Request) {
	data, err := a.jail(r).ReadText(qpath(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (a *API) writeFile(w http.ResponseWriter, r *http.Request) {
	body := http.MaxBytesReader(w, r.Body, files.MaxEditSize+1)
	if err := a.jail(r).WriteText(qpath(r), body); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "file.write", sid(r)+":"+qpath(r))
	noContent(w)
}

func (a *API) downloadFile(w http.ResponseWriter, r *http.Request) {
	f, fi, err := a.jail(r).Open(qpath(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	defer f.Close()
	name := path.Base(strings.ReplaceAll(qpath(r), "\\", "/"))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, fi.ModTime(), f)
}

func (a *API) uploadFiles(w http.ResponseWriter, r *http.Request) {
	mr, err := r.MultipartReader()
	if err != nil {
		a.fail(w, r, apperr.Validation("expected multipart/form-data"))
		return
	}
	n, err := a.jail(r).Upload(qpath(r), mr)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "file.upload", sid(r)+":"+qpath(r)+" ("+strconv.Itoa(n)+" files)")
	noContent(w)
}

func (a *API) mkdir(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if strings.Trim(in.Path, "/\\ ") == "" {
		a.fail(w, r, apperr.Validation("path is required"))
		return
	}
	if err := a.jail(r).Mkdir(in.Path); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "file.mkdir", sid(r)+":"+in.Path)
	noContent(w)
}

func (a *API) rename(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.jail(r).Rename(in.From, in.To); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "file.rename", sid(r)+":"+in.From+" -> "+in.To)
	noContent(w)
}

func (a *API) deleteFiles(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paths []string `json:"paths"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	if len(in.Paths) == 0 {
		a.fail(w, r, apperr.Validation("paths is required"))
		return
	}
	if err := a.jail(r).Delete(in.Paths); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "file.delete", sid(r)+":"+strings.Join(in.Paths, ", "))
	noContent(w)
}

// ---- backups ----

func (a *API) listBackups(w http.ResponseWriter, r *http.Request) {
	list, err := a.Backups.List(r.Context(), sid(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) createBackup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	b, _, err := a.Servers.CreateBackup(r.Context(), sid(r), in.Name)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "backup.create", sid(r)+":"+b.Name)
	writeJSON(w, http.StatusOK, b)
}

func (a *API) restoreBackup(w http.ResponseWriter, r *http.Request) {
	bid := chi.URLParam(r, "bid")
	if err := a.Servers.RestoreBackup(r.Context(), sid(r), bid); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "backup.restore", sid(r)+":"+bid)
	accepted(w)
}

func (a *API) deleteBackup(w http.ResponseWriter, r *http.Request) {
	bid := chi.URLParam(r, "bid")
	if err := a.Backups.Delete(r.Context(), sid(r), bid); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "backup.delete", sid(r)+":"+bid)
	noContent(w)
}

// ---- schedules ----

func (a *API) listSchedules(w http.ResponseWriter, r *http.Request) {
	list, err := a.Scheduler.List(r.Context(), sid(r))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *API) createSchedule(w http.ResponseWriter, r *http.Request) {
	var in scheduler.Input
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	sc, err := a.Scheduler.Create(r.Context(), sid(r), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "schedule.create", sid(r)+":"+sc.Name)
	writeJSON(w, http.StatusOK, sc)
}

func (a *API) updateSchedule(w http.ResponseWriter, r *http.Request) {
	var in scheduler.Input
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	sc, err := a.Scheduler.Update(r.Context(), sid(r), chi.URLParam(r, "sid"), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "schedule.update", sid(r)+":"+sc.Name)
	writeJSON(w, http.StatusOK, sc)
}

func (a *API) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	if err := a.Scheduler.Delete(r.Context(), sid(r), chi.URLParam(r, "sid")); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "schedule.delete", sid(r)+":"+chi.URLParam(r, "sid"))
	noContent(w)
}
