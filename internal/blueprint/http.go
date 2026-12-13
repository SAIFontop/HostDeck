package blueprint

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// UserAgent is sent with every request (PaperMC and others ask for an identifying UA).
var UserAgent = "HostDeck/1.0 (+https://github.com/SAIFontop/HostDeck)"

const browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36 HostDeck/1.0"

// HTTPClient is used for all engine requests. No overall timeout (downloads can be large);
// connection and header timeouts guard against dead servers. Cancellation is via context.
var HTTPClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   20 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConnsPerHost:   4,
	},
}

func newRequest(ctx context.Context, method, url string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	// minecraft.net (Bedrock server downloads) silently drops non-browser clients.
	if h := req.URL.Hostname(); h == "minecraft.net" || strings.HasSuffix(h, ".minecraft.net") {
		req.Header.Set("User-Agent", browserUserAgent)
		req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}
	return req, nil
}

// getJSON fetches url and decodes the JSON body into v.
func getJSON(ctx context.Context, url string, v any) error {
	req, err := newRequest(ctx, http.MethodGet, url)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(v); err != nil {
		return fmt.Errorf("GET %s: bad JSON: %w", url, err)
	}
	return nil
}

// checksum describes an expected digest; empty means "not checked".
type checksum struct {
	algo string // sha256 | sha1 | sha512
	hex  string
}

func (c checksum) empty() bool { return c.hex == "" }

func (c checksum) newHash() hash.Hash {
	switch c.algo {
	case "sha1":
		return sha1.New()
	case "sha512":
		return sha512.New()
	default:
		return sha256.New()
	}
}

func fileMatches(path string, c checksum) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := c.newHash()
	if _, err := io.Copy(h, f); err != nil {
		return false, err
	}
	return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), strings.TrimSpace(c.hex)), nil
}

type downloadOpts struct {
	sum      checksum
	log      func(string)
	progress func(float64)
}

// download fetches url into dest atomically: data goes to dest+".part" (resumed with a Range
// request if a previous attempt left one), is checksum-verified, then renamed over dest.
// Network failures are retried a few times, resuming where they stopped.
func download(ctx context.Context, url, dest string, o downloadOpts) error {
	logf := o.log
	if logf == nil {
		logf = func(string) {}
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	part := dest + ".part"
	var lastErr error
	watch := &speedWatch{enabled: true}
	reconnect := false
	parallelDone := false
	if st, err := os.Stat(part); err != nil || st.Size() == 0 {
		if total := probeRanges(ctx, url); total >= parallelMinSize {
			err := downloadParallel(ctx, url, part, total, o, logf)
			switch {
			case err == nil:
				parallelDone = true
			case ctx.Err() != nil:
				return ctx.Err()
			default:
				logf(fmt.Sprintf("Parallel download failed (%v), using one connection", err))
				os.Remove(part)
			}
		}
	}
	for attempt := 1; attempt <= 4 && !parallelDone; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if attempt > 1 && !reconnect {
			logf(fmt.Sprintf("Retrying download (attempt %d/4): %v", attempt, lastErr))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt*attempt) * time.Second):
			}
		}
		reconnect = false
		err := downloadOnce(ctx, url, part, o, logf, watch)
		if err == nil {
			break
		}
		var slow *slowError
		if errors.As(err, &slow) && ctx.Err() == nil {
			watch.reconnects++
			if watch.reconnects >= maxSlowReconnects {
				watch.enabled = false // this host is just slow from here: stop switching connections
			}
			logf(fmt.Sprintf("Slow connection (%s/s), reconnecting and resuming...", humanBytes(int64(slow.speed))))
			reconnect = true
			attempt-- // a speed reconnect is not a failed attempt
			continue
		}
		lastErr = err
		var perm *permanentError
		if errors.As(err, &perm) || ctx.Err() != nil {
			return err
		}
		if attempt == 4 {
			return err
		}
	}
	if !o.sum.empty() {
		ok, err := fileMatches(part, o.sum)
		if err != nil {
			return err
		}
		if !ok {
			os.Remove(part)
			return fmt.Errorf("download %s: %s checksum mismatch", url, o.sum.algo)
		}
		logf("Checksum OK (" + o.sum.algo + ")")
	}
	if err := os.Rename(part, dest); err != nil {
		return err
	}
	if o.progress != nil {
		o.progress(1)
	}
	return nil
}

type permanentError struct{ err error }

func (p *permanentError) Error() string { return p.err.Error() }
func (p *permanentError) Unwrap() error { return p.err }

// slowError ends a download attempt whose connection crawled; download resumes on a new one.
type slowError struct{ speed float64 }

func (e *slowError) Error() string { return fmt.Sprintf("connection too slow (%.0f B/s)", e.speed) }

const (
	maxSlowReconnects = 8
	slowFloor         = 256 << 10 // bytes/s: below this a connection is "slow" before we know better
	speedWindow       = 3 * time.Second
)

// speedWatch carries what one download learned across its connections. Some CDN edges hand
// out the occasional connection that crawls at a few KB/s while the next one runs at full
// speed; the watchdog drops such a connection and resumes on a fresh one.
type speedWatch struct {
	enabled    bool
	reconnects int
	best       float64 // best bytes/s seen over a window, across attempts
}

// watchSpeed samples got every second. When the speed over the last window falls well
// below what this download has shown it can do (or below slowFloor before that), it
// stores a *slowError in *slow and calls cancel. It returns when ctx ends.
func (w *speedWatch) watchSpeed(ctx context.Context, got *atomic.Int64, remaining int64, slow **slowError, cancel func()) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	samples := []int64{got.Load()}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		n := got.Load()
		samples = append(samples, n)
		k := int(speedWindow / time.Second)
		if len(samples) <= k {
			continue
		}
		speed := float64(n-samples[len(samples)-1-k]) / speedWindow.Seconds()
		if speed > w.best {
			w.best = speed
		}
		left := remaining - n
		if remaining >= 0 && (left < 1<<20 || (speed > 0 && float64(left)/speed < 5)) {
			continue // nearly done: not worth a new connection
		}
		limit := float64(slowFloor)
		if w.best/6 > limit {
			limit = w.best / 6
		}
		if speed < limit {
			*slow = &slowError{speed: speed}
			cancel()
			return
		}
	}
}

type countWriter struct{ n *atomic.Int64 }

func (c countWriter) Write(b []byte) (int, error) { c.n.Add(int64(len(b))); return len(b), nil }

func downloadOnce(ctx context.Context, url, part string, o downloadOpts, logf func(string), watch *speedWatch) error {
	var have int64
	if st, err := os.Stat(part); err == nil {
		have = st.Size()
	}
	actx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := newRequest(actx, http.MethodGet, url)
	if err != nil {
		return &permanentError{err}
	}
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	flags := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusOK:
		flags |= os.O_TRUNC
		have = 0
	case http.StatusPartialContent:
		flags |= os.O_APPEND
		logf(fmt.Sprintf("Resuming download at %s", humanBytes(have)))
	case http.StatusRequestedRangeNotSatisfiable:
		// The .part file is already complete (or bogus): verification decides.
		if have > 0 {
			return nil
		}
		return &permanentError{fmt.Errorf("GET %s: %s", url, resp.Status)}
	default:
		err := fmt.Errorf("GET %s: %s", url, resp.Status)
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return &permanentError{err}
		}
		return err
	}
	total := int64(-1)
	if resp.ContentLength >= 0 {
		total = have + resp.ContentLength
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return &permanentError{err}
	}
	pw := &progressWriter{done: have, total: total, log: logf, progress: o.progress}
	var got atomic.Int64
	var slow *slowError
	var wg sync.WaitGroup
	resumable := resp.StatusCode == http.StatusPartialContent || strings.EqualFold(resp.Header.Get("Accept-Ranges"), "bytes")
	if watch != nil && watch.enabled && resumable {
		remaining := int64(-1)
		if total >= 0 {
			remaining = total - have
		}
		wg.Add(1)
		go func() { defer wg.Done(); watch.watchSpeed(actx, &got, remaining, &slow, cancel) }()
	}
	_, err = io.Copy(io.MultiWriter(f, pw, countWriter{&got}), resp.Body)
	cancel()
	wg.Wait()
	cerr := f.Close()
	if err != nil {
		if slow != nil && ctx.Err() == nil {
			return slow
		}
		return err
	}
	if cerr != nil {
		return cerr
	}
	if total >= 0 && pw.done != total {
		return fmt.Errorf("short download: got %d of %d bytes", pw.done, total)
	}
	pw.finish()
	return nil
}

type progressWriter struct {
	done, total int64
	lastPct     int
	lastLog     time.Time
	log         func(string)
	progress    func(float64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	p.report()
	return len(b), nil
}

// report publishes progress and logs a line at most every 10% (or every 5s when slow).
func (p *progressWriter) report() {
	if p.total > 0 {
		frac := float64(p.done) / float64(p.total)
		if p.progress != nil {
			p.progress(frac * 0.999)
		}
		pct := int(frac * 100)
		if pct/10 > p.lastPct/10 || (time.Since(p.lastLog) > 5*time.Second && pct != p.lastPct) {
			p.lastPct = pct
			p.lastLog = time.Now()
			p.log(fmt.Sprintf("Downloaded %s / %s (%d%%)", humanBytes(p.done), humanBytes(p.total), pct))
		}
	} else if time.Since(p.lastLog) > 5*time.Second {
		p.lastLog = time.Now()
		p.log(fmt.Sprintf("Downloaded %s", humanBytes(p.done)))
	}
}

func (p *progressWriter) finish() {
	if p.total <= 0 || p.lastPct < 100 {
		p.log(fmt.Sprintf("Downloaded %s", humanBytes(p.done)))
	}
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}
