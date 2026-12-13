package supervisor

import (
	"os"
	"path/filepath"
	"sync"
)

// Ring keeps the last N console lines.
type Ring struct {
	mu    sync.Mutex
	lines []string
	start int
	n     int
}

func NewRing(size int) *Ring { return &Ring{lines: make([]string, size)} }

func (r *Ring) Append(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	size := len(r.lines)
	if r.n < size {
		r.lines[(r.start+r.n)%size] = line
		r.n++
		return
	}
	r.lines[r.start] = line
	r.start = (r.start + 1) % size
}

// Last returns up to n most recent lines, oldest first.
func (r *Ring) Last(n int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n <= 0 || n > r.n {
		n = r.n
	}
	out := make([]string, n)
	size := len(r.lines)
	for i := 0; i < n; i++ {
		out[i] = r.lines[(r.start+r.n-n+i)%size]
	}
	return out
}

// logFile appends lines to a file, rotating once it exceeds maxSize.
type logFile struct {
	mu      sync.Mutex
	path    string
	f       *os.File
	size    int64
	maxSize int64
}

func newLogFile(path string, maxSize int64) *logFile {
	return &logFile{path: path, maxSize: maxSize}
}

func (l *logFile) Write(line string) {
	if l == nil || l.path == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		if err := os.MkdirAll(filepath.Dir(l.path), 0o750); err != nil {
			return
		}
		f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
		if err != nil {
			return
		}
		if st, err := f.Stat(); err == nil {
			l.size = st.Size()
		}
		l.f = f
	}
	n, _ := l.f.WriteString(line + "\n")
	l.size += int64(n)
	if l.maxSize > 0 && l.size > l.maxSize {
		l.f.Close()
		l.f = nil
		_ = os.Rename(l.path, l.path+".1")
		l.size = 0
	}
}

func (l *logFile) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		l.f.Close()
		l.f = nil
	}
}
