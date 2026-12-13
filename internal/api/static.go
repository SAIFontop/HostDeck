package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// ui serves the embedded panel with SPA fallback to index.html.
func (a *API) ui() http.Handler {
	if a.UI == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "HostDeck UI is not built", http.StatusNotFound)
		})
	}
	files := http.FileServerFS(a.UI)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if p != "" && p != "index.html" {
			if fi, err := fs.Stat(a.UI, p); err == nil && !fi.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		a.serveIndex(w, r)
	})
}

func (a *API) serveIndex(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(a.UI, "index.html")
	if err != nil {
		http.Error(w, "HostDeck UI is not built", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}
