package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/hostdeck/hostdeck/internal/apperr"
	"github.com/hostdeck/hostdeck/internal/blueprint"
	"github.com/hostdeck/hostdeck/internal/db"
)

func (a *API) system(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Metrics.Info())
}

type bpPort struct {
	Name     string `json:"name"`
	Default  int    `json:"default"`
	Protocol string `json:"protocol"`
}

type bpReq struct {
	MinMemoryMB         int `json:"minMemoryMB"`
	RecommendedMemoryMB int `json:"recommendedMemoryMB"`
}

// bpView is the API Blueprint type (no install/start internals, never-null arrays).
type bpView struct {
	ID           string                `json:"id"`
	Name         string                `json:"name"`
	Category     string                `json:"category"`
	Description  string                `json:"description"`
	Icon         string                `json:"icon"`
	Image        string                `json:"image,omitempty"`    // same-origin URL, served by blueprintImage
	ImageFit     string                `json:"imageFit,omitempty"` // cover | contain
	OS           []string              `json:"os"`
	Variables    []blueprint.Variable  `json:"variables"`
	Agreements   []blueprint.Agreement `json:"agreements"`
	Keys         []blueprint.Key       `json:"keys"`
	Ports        []bpPort              `json:"ports"`
	Requirements bpReq                 `json:"requirements"`
}

func toBPView(b *blueprint.Blueprint) bpView {
	v := bpView{
		ID: b.ID, Name: b.Name, Category: b.Category, Description: b.Description, Icon: b.Icon,
		OS: b.OS, Variables: b.Variables, Agreements: b.Agreements, Keys: b.Keys, Ports: []bpPort{},
		Requirements: bpReq{MinMemoryMB: b.Requirements.MinMemoryMB, RecommendedMemoryMB: b.Requirements.RecommendedMemoryMB},
	}
	if b.Image != "" {
		v.Image = "/api/blueprints/" + b.ID + "/image"
		v.ImageFit = b.ImageFit
		if v.ImageFit == "" {
			v.ImageFit = "cover"
		}
	}
	if v.OS == nil {
		v.OS = []string{"linux", "windows"}
	}
	if v.Variables == nil {
		v.Variables = []blueprint.Variable{}
	}
	if v.Agreements == nil {
		v.Agreements = []blueprint.Agreement{}
	}
	if v.Keys == nil {
		v.Keys = []blueprint.Key{}
	}
	for _, p := range b.Ports {
		proto := p.Protocol
		if proto == "" {
			proto = "tcp"
		}
		v.Ports = append(v.Ports, bpPort{Name: p.Name, Default: p.Default, Protocol: proto})
	}
	return v
}

func (a *API) blueprints(w http.ResponseWriter, r *http.Request) {
	list := a.Servers.Blueprints()
	out := make([]bpView, 0, len(list))
	for _, b := range list {
		out = append(out, toBPView(b))
	}
	writeJSON(w, http.StatusOK, out)
}

// variableOptions is an addition to the contract: GET /api/blueprints/{bid}/variables/{key}/options -> string[].
func (a *API) variableOptions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	opts, err := a.Servers.VariableOptions(ctx, chi.URLParam(r, "bid"), chi.URLParam(r, "key"))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, opts)
}

// ---- keys ----

type storedKey struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	URL    string `json:"url"`
	Set    bool   `json:"set"`
	Masked string `json:"masked"`
}

// mask keeps a short prefix (up to the first "_" within 6 chars) and the last 4 characters.
func mask(v string) string {
	if v == "" {
		return ""
	}
	n := utf8.RuneCountInString(v)
	if n <= 8 {
		return "••••"
	}
	runes := []rune(v)
	prefix := ""
	if i := strings.IndexRune(v, '_'); i > 0 && i < 6 {
		prefix = string([]rune(v[:i+1]))
	} else {
		prefix = string(runes[:2])
	}
	return prefix + "••••" + string(runes[n-4:])
}

func (a *API) listKeys(w http.ResponseWriter, r *http.Request) {
	stored, err := a.DB.AllKeys(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out := []storedKey{}
	for _, k := range a.Servers.KeyCatalog() {
		v := stored[k.ID]
		out = append(out, storedKey{ID: k.ID, Label: k.Label, URL: k.URL, Set: v != "", Masked: mask(v)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) putKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	def, ok := a.Servers.KeyDef(id)
	if !ok {
		a.fail(w, r, apperr.NotFound("unknown key"))
		return
	}
	var in struct {
		Value string `json:"value"`
	}
	if err := decode(w, r, &in); err != nil {
		a.fail(w, r, err)
		return
	}
	in.Value = strings.TrimSpace(in.Value)
	if err := a.Servers.ValidateKey(id, in.Value); err != nil {
		a.fail(w, r, err)
		return
	}
	if err := a.DB.SetKey(r.Context(), id, in.Value); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "key.set", id)
	writeJSON(w, http.StatusOK, storedKey{ID: id, Label: def.Label, URL: def.URL, Set: true, Masked: mask(in.Value)})
}

func (a *API) deleteKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, ok := a.Servers.KeyDef(id); !ok {
		if _, err := a.DB.GetKey(r.Context(), id); err == db.ErrNotFound {
			a.fail(w, r, apperr.NotFound("unknown key"))
			return
		}
	}
	if err := a.DB.DeleteKey(r.Context(), id); err != nil {
		a.fail(w, r, err)
		return
	}
	a.audit_(r, "key.delete", id)
	noContent(w)
}

func (a *API) audit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := a.DB.ListAudit(r.Context(), limit)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
