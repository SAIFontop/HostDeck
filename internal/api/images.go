package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

// Official artwork is never shipped inside HostDeck. On first request the panel downloads it
// from the publisher's own host (Steam store CDN or the project's site), keeps a copy in the
// cache folder and serves it from there afterwards, so it also works offline later.

// imageHosts are the only hosts artwork may come from.
var imageHosts = []string{
	"cdn.cloudflare.steamstatic.com", "shared.akamai.steamstatic.com", "steamcdn-a.akamaihd.net",
	"assets.papermc.io", "fabricmc.net", "files.minecraftforge.net", "www.minecraft.net",
	"avatars.githubusercontent.com",
}

var imageTypes = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/svg+xml": ".svg",
}

const maxImageBytes = 4 << 20

var imageLocks sync.Map // blueprint id -> *sync.Mutex

func allowedImageURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" {
		return false
	}
	for _, h := range imageHosts {
		if strings.EqualFold(u.Hostname(), h) {
			return true
		}
	}
	return false
}

func (a *API) blueprintImage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "bid")
	var src string
	for _, b := range a.Servers.Blueprints() {
		if b.ID == id {
			src = b.Image
			break
		}
	}
	if src == "" || !allowedImageURL(src) {
		http.NotFound(w, r)
		return
	}

	mu, _ := imageLocks.LoadOrStore(id, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()

	if p, ok := cachedImage(a.ImageDir, id); ok {
		serveImage(w, r, p)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	p, err := fetchImage(ctx, src, a.ImageDir, id)
	if err != nil {
		a.Logger.Warn("game image unavailable", "blueprint", id, "err", err)
		http.Error(w, "image unavailable", http.StatusBadGateway)
		return
	}
	serveImage(w, r, p)
}

func cachedImage(dir, id string) (string, bool) {
	if dir == "" {
		return "", false
	}
	for _, ext := range imageTypes {
		p := filepath.Join(dir, id+ext)
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			return p, true
		}
	}
	return "", false
}

func fetchImage(ctx context.Context, src, dir, id string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "HostDeck")
	client := &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || !allowedImageURL(r.URL.String()) {
			return errors.New("redirect to a host that is not allowed")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New(resp.Status)
	}
	ct := strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0])
	ext, ok := imageTypes[ct]
	if !ok {
		return "", errors.New("unexpected content type " + ct)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) == 0 || len(data) > maxImageBytes {
		return "", errors.New("bad image size")
	}
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	final := filepath.Join(dir, id+ext)
	tmp := final + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	return final, os.Rename(tmp, final)
}

func serveImage(w http.ResponseWriter, r *http.Request, p string) {
	if strings.HasSuffix(p, ".svg") {
		// SVGs from third parties: never let them run script in our origin.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	}
	w.Header().Set("Cache-Control", "public, max-age=604800")
	http.ServeFile(w, r, p)
}
