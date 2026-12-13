package blueprint

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Parallel (segmented) downloads, like a download manager: the file is fetched in chunks over
// several connections at once, and a chunk whose connection crawls next to the others is
// cancelled and fetched again on a fresh connection. Some CDN edges hand out the occasional
// connection that runs at a few KB/s while the next one runs at full line speed; with one
// connection a 8 MB file could take minutes, with this it takes about a second.
const (
	parallelMinSize = 2 << 20 // smaller files: one connection
	parallelChunk   = 1 << 20
	parallelConns   = 4
	chunkMaxTries   = 8
)

// probeRanges asks for the first byte. It returns the full size when the server honours
// Range requests (206 with a Content-Range total), else -1.
func probeRanges(ctx context.Context, url string) int64 {
	req, err := newRequest(ctx, http.MethodGet, url)
	if err != nil {
		return -1
	}
	req.Header.Set("Range", "bytes=0-0")
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return -1
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<10))
	if resp.StatusCode != http.StatusPartialContent {
		return -1
	}
	cr := resp.Header.Get("Content-Range") // bytes 0-0/12345
	i := strings.LastIndexByte(cr, '/')
	if i < 0 {
		return -1
	}
	n, err := strconv.ParseInt(cr[i+1:], 10, 64)
	if err != nil || n <= 0 {
		return -1
	}
	return n
}

type pchunk struct {
	off, end int64 // [off, end)
	tries    int
	done     bool
	running  int                  // fetches in flight (2 during endgame)
	cancels  []context.CancelFunc // of the fetches in flight
	started  time.Time
}

// rateBoard holds each worker's recent bytes/s so a worker can tell it is the slow one.
type rateBoard struct {
	mu    sync.Mutex
	rates [parallelConns]float64
	peak  float64 // best rate any connection reached during this download
}

func (b *rateBoard) set(i int, r float64) {
	b.mu.Lock()
	b.rates[i] = r
	if r > b.peak {
		b.peak = r
	}
	b.mu.Unlock()
}

// reference is the speed a healthy connection should reach: the fastest other worker right
// now, or the download's peak when every connection is slow at the same moment.
func (b *rateBoard) reference(i int) float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.peak
	for j, r := range b.rates {
		if j != i && r > m {
			m = r
		}
	}
	return m
}

// chunkFloor: before any connection has shown its speed, one under this is treated as stuck
// (for the first couple of tries of a chunk only, so a genuinely slow line still finishes).
const chunkFloor = 96 << 10

// downloadParallel writes url (total bytes) into part. On error the caller should discard part.
func downloadParallel(ctx context.Context, url, part string, total int64, o downloadOpts, logf func(string)) error {
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return &permanentError{err}
	}
	defer f.Close()
	if err := f.Truncate(total); err != nil {
		return &permanentError{err}
	}

	var mu sync.Mutex
	var queue, inflight []*pchunk
	for off := int64(0); off < total; off += parallelChunk {
		queue = append(queue, &pchunk{off: off, end: min(off+parallelChunk, total)})
	}
	remaining := len(queue)
	cond := sync.NewCond(&mu)
	var firstErr error
	var slowRetries atomic.Int32

	pw := &progressWriter{total: total, log: logf, progress: o.progress}
	var pmu sync.Mutex
	addProgress := func(n int64) {
		pmu.Lock()
		pw.done += n
		pw.report()
		pmu.Unlock()
	}

	pctx, cancelAll := context.WithCancel(ctx)
	defer cancelAll()
	board := &rateBoard{}

	// take hands out the next chunk. With the queue empty it returns a chunk still in flight
	// for a second, racing fetch (endgame), so one slow connection cannot hold up the end.
	take := func() (c *pchunk, fctx context.Context, primary bool) {
		mu.Lock()
		defer mu.Unlock()
		for {
			if firstErr != nil || pctx.Err() != nil || remaining == 0 {
				return nil, nil, false
			}
			if len(queue) > 0 {
				c = queue[0]
				queue = queue[1:]
				primary = true
				break
			}
			for _, ic := range inflight {
				if !ic.done && ic.running == 1 && time.Since(ic.started) > 500*time.Millisecond {
					c = ic
					break
				}
			}
			if c != nil {
				break
			}
			cond.Wait()
		}
		fc, cancel := context.WithCancel(pctx)
		if c.running == 0 {
			c.started = time.Now()
			inflight = append(inflight, c)
		}
		c.running++
		c.cancels = append(c.cancels, cancel)
		return c, fc, primary
	}
	finish := func(c *pchunk, err error) (won bool) {
		mu.Lock()
		defer mu.Unlock()
		defer cond.Broadcast()
		c.running--
		if c.done {
			return false // the other copy already finished
		}
		if err == nil {
			c.done = true
			remaining--
			for _, cancel := range c.cancels {
				cancel() // stop the racing copy
			}
			c.cancels = nil
			for i, ic := range inflight {
				if ic == c {
					inflight = append(inflight[:i], inflight[i+1:]...)
					break
				}
			}
			return true
		}
		if c.running > 0 {
			return false // the racing copy is still going
		}
		c.cancels = nil
		for i, ic := range inflight {
			if ic == c {
				inflight = append(inflight[:i], inflight[i+1:]...)
				break
			}
		}
		c.tries++
		var perm *permanentError
		if errors.As(err, &perm) || c.tries >= chunkMaxTries {
			if firstErr == nil {
				firstErr = err
				cancelAll()
			}
			return false
		}
		queue = append(queue, c)
		return false
	}
	// wake waiters if the parent context ends
	go func() { <-pctx.Done(); mu.Lock(); cond.Broadcast(); mu.Unlock() }()

	var wg sync.WaitGroup
	for w := 0; w < parallelConns; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for {
				c, fctx, primary := take()
				if c == nil {
					return
				}
				// Only the primary fetch reports live progress; a racing copy that wins adds
				// the whole chunk at the end (and the primary's partial count is taken back).
				prog := addProgress
				if !primary {
					prog = func(int64) {}
				}
				n, err := fetchChunk(fctx, url, f, c, w, board, prog)
				var slow *slowError
				if errors.As(err, &slow) {
					slowRetries.Add(1)
				}
				won := finish(c, err)
				switch {
				case primary && !won && n > 0:
					addProgress(-n)
				case !primary && won:
					addProgress(c.end - c.off)
				}
			}
		}(w)
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s := slowRetries.Load(); s > 0 {
		logf(fmt.Sprintf("Re-fetched %d chunk(s) from slow connections", s))
	}
	pmu.Lock()
	pw.finish()
	pmu.Unlock()
	return nil
}

// fetchChunk downloads one chunk into f at its offset. It returns the bytes written before
// any error. A connection much slower than the best other worker is abandoned (*slowError).
func fetchChunk(ctx context.Context, url string, f *os.File, c *pchunk, w int, board *rateBoard, progress func(int64)) (int64, error) {
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := newRequest(cctx, http.MethodGet, url)
	if err != nil {
		return 0, &permanentError{err}
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", c.off, c.end-1))
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		err := fmt.Errorf("GET %s (range): %s", url, resp.Status)
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
			return 0, &permanentError{err}
		}
		return 0, err
	}

	var got atomic.Int64
	var slow atomic.Pointer[slowError]
	done := make(chan struct{})
	began := time.Now()
	go func() { // watchdog: compare this connection with the fastest other one
		t := time.NewTicker(500 * time.Millisecond)
		defer t.Stop()
		start := time.Now()
		var prev int64
		prevAt := start
		for {
			select {
			case <-done:
				return
			case <-cctx.Done():
				return
			case now := <-t.C:
				n := got.Load()
				if now.Sub(prevAt) >= time.Second {
					rate := float64(n-prev) / now.Sub(prevAt).Seconds()
					board.set(w, rate)
					prev, prevAt = n, now
					ref := board.reference(w)
					left := c.end - c.off - n
					crawling := (ref > 0 && rate < ref/5) || (ref == 0 && c.tries < 2 && rate < chunkFloor)
					if now.Sub(start) >= 1500*time.Millisecond && crawling && left > 128<<10 {
						slow.Store(&slowError{speed: rate})
						cancel()
						return
					}
				}
			}
		}
	}()

	buf := make([]byte, 64<<10)
	off := c.off
	var werr error
	for off < c.end {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if off+int64(n) > c.end {
				n = int(c.end - off)
			}
			if _, err := f.WriteAt(buf[:n], off); err != nil {
				werr = &permanentError{err}
				break
			}
			off += int64(n)
			got.Add(int64(n))
			progress(int64(n))
		}
		if rerr != nil {
			if rerr != io.EOF {
				werr = rerr
			}
			break
		}
	}
	close(done)
	written := off - c.off
	if s := slow.Load(); s != nil {
		return written, s
	}
	if werr != nil {
		return written, werr
	}
	if off != c.end {
		return written, fmt.Errorf("short chunk: got %d of %d bytes", written, c.end-c.off)
	}
	if d := time.Since(began).Seconds(); d > 0 {
		board.set(w, float64(written)/d) // fast chunks end before the watchdog's first sample
	}
	return written, nil
}
