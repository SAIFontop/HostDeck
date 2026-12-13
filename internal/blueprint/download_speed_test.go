package blueprint

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The first connection crawls; later ones are fast. download must drop the slow one and
// resume (Range) on a new connection instead of waiting it out.
func TestDownloadReconnectsSlowConnection(t *testing.T) {
	data := make([]byte, 4<<20)
	rand.Read(data)
	var conns atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") == "bytes=0-0" { // size probe: answer like a server without ranges
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			w.Write(data)
			return
		}
		n := conns.Add(1)
		start := 0
		if rg := r.Header.Get("Range"); rg != "" {
			fmt.Sscanf(strings.TrimPrefix(rg, "bytes="), "%d-", &start)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", fmt.Sprint(len(data)-start))
		if start > 0 {
			w.WriteHeader(http.StatusPartialContent)
		}
		body := data[start:]
		if n == 1 { // crawl: 16 KB/s
			for i := 0; i < len(body); i += 4 << 10 {
				end := min(i+4<<10, len(body))
				if _, err := w.Write(body[i:end]); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					return
				case <-time.After(250 * time.Millisecond):
				}
			}
			return
		}
		w.Write(body)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "f.bin")
	var logs []string
	start := time.Now()
	err := download(context.Background(), srv.URL+"/f.bin", dest, downloadOpts{log: func(s string) { logs = append(logs, s) }})
	if err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, data) {
		t.Fatalf("content mismatch: got %d bytes", len(got))
	}
	if conns.Load() < 2 {
		t.Fatalf("expected a reconnect, got %d connection(s)", conns.Load())
	}
	if took > 15*time.Second {
		t.Fatalf("took %v: the slow connection was not dropped", took)
	}
	if !strings.Contains(strings.Join(logs, "\n"), "Slow connection") {
		t.Fatalf("no reconnect log line; logs: %q", logs)
	}
}

// Range-capable server: chunks come over 4 connections; one request crawls. The file must be
// exact and the crawling request must be re-fetched rather than waited out.
func TestDownloadParallelSkipsSlowConnection(t *testing.T) {
	data := make([]byte, 6<<20)
	rand.Read(data)
	var reqs atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var a, b int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &a, &b); err != nil {
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			w.Write(data)
			return
		}
		b = min(b, len(data)-1)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", a, b, len(data)))
		w.Header().Set("Content-Length", fmt.Sprint(b-a+1))
		w.WriteHeader(http.StatusPartialContent)
		body := data[a : b+1]
		if a > 0 && reqs.Add(1) == 2 { // the second real chunk request crawls
			for i := 0; i < len(body); i += 2 << 10 {
				if _, err := w.Write(body[i:min(i+2<<10, len(body))]); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				select {
				case <-r.Context().Done():
					return
				case <-time.After(200 * time.Millisecond):
				}
			}
			return
		}
		// fast connections, paced a little so rates are measurable
		for i := 0; i < len(body); i += 256 << 10 {
			if _, err := w.Write(body[i:min(i+256<<10, len(body))]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(50 * time.Millisecond)
		}
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "f.bin")
	var logs []string
	start := time.Now()
	if err := download(context.Background(), srv.URL+"/f.bin", dest, downloadOpts{log: func(s string) { logs = append(logs, s) }}); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, data) {
		t.Fatalf("content mismatch (%d bytes)", len(got))
	}
	if took > 10*time.Second {
		t.Fatalf("took %v; logs %q", took, logs)
	}
	if !strings.Contains(strings.Join(logs, "\n"), "Re-fetched") {
		t.Fatalf("slow chunk was not re-fetched; logs %q", logs)
	}
	t.Logf("took %v", took)
}
