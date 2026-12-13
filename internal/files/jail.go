// Package files implements the server file manager, jailed to one root directory.
package files

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/hostdeck/hostdeck/internal/apperr"
)

// MaxEditSize is the largest file served/accepted by the text editor endpoints.
const MaxEditSize = 5 << 20

// Jail confines file operations to Root.
type Jail struct {
	Root string
}

// ErrEscape is returned for paths that would leave the root.
var ErrEscape = apperr.Validation("path escapes the server directory")

// Clean normalizes an API path ("/a/b", "a\\b") to a slash path relative to root ("a/b", "" = root).
// It rejects ".." segments, NUL bytes and (on Windows) drive letters / alternate data streams.
func Clean(p string) (string, error) {
	if strings.ContainsRune(p, 0) {
		return "", ErrEscape
	}
	p = strings.ReplaceAll(p, "\\", "/")
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", ErrEscape
		}
		if runtime.GOOS == "windows" && strings.ContainsRune(seg, ':') {
			return "", ErrEscape
		}
	}
	c := path.Clean("/" + p)
	c = strings.TrimPrefix(c, "/")
	return c, nil
}

// Resolve maps an API path to an absolute filesystem path inside the jail, refusing
// any path whose existing parts resolve (through symlinks/junctions) outside the root.
func (j Jail) Resolve(p string) (string, error) {
	rel, err := Clean(p)
	if err != nil {
		return "", err
	}
	root, err := filepath.Abs(j.Root)
	if err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("server directory: %w", err)
	}
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := checkInside(realRoot, root, rel); err != nil {
		return "", err
	}
	return abs, nil
}

// checkInside walks each existing component of rel below root, rejecting
// reparse points that are not symlinks (e.g. junctions) and symlinks that resolve outside realRoot.
func checkInside(realRoot, root, rel string) error {
	if rel == "" {
		return nil
	}
	cur := root
	for _, seg := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, seg)
		fi, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // the rest does not exist yet; nothing to follow
		}
		if err != nil {
			return err
		}
		mode := fi.Mode()
		if mode&fs.ModeIrregular != 0 {
			return ErrEscape
		}
		if mode&fs.ModeSymlink != 0 {
			real, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return ErrEscape
			}
			if !within(realRoot, real) {
				return ErrEscape
			}
		}
	}
	return nil
}

func within(root, p string) bool {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	if runtime.GOOS == "windows" {
		r = strings.ToLower(r)
	}
	return r == "." || (r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)))
}

// Entry is the API FileEntry.
type Entry struct {
	Name    string    `json:"name"`
	IsDir   bool      `json:"isDir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// List returns directory entries, dirs first then by name.
func (j Jail) List(p string) ([]Entry, error) {
	abs, err := j.Resolve(p)
	if err != nil {
		return nil, err
	}
	des, err := os.ReadDir(abs)
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		fi, err := de.Info()
		if err != nil {
			continue
		}
		isDir := fi.IsDir()
		if fi.Mode()&fs.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(abs, de.Name())); err == nil {
				isDir = st.IsDir()
			}
		}
		e := Entry{Name: de.Name(), IsDir: isDir, ModTime: fi.ModTime().UTC()}
		if !isDir {
			e.Size = fi.Size()
		}
		out = append(out, e)
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].IsDir != out[b].IsDir {
			return out[a].IsDir
		}
		return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name)
	})
	return out, nil
}

// ReadText returns the content of a file up to MaxEditSize.
func (j Jail) ReadText(p string) ([]byte, error) {
	abs, err := j.Resolve(p)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return nil, mapErr(err)
	}
	if fi.IsDir() {
		return nil, apperr.Validation("path is a directory")
	}
	if fi.Size() > MaxEditSize {
		return nil, apperr.Validation("file is larger than 5 MB; download it instead")
	}
	return os.ReadFile(abs)
}

// WriteText replaces a file's content (creating parents), from r up to MaxEditSize.
func (j Jail) WriteText(p string, r io.Reader) error {
	abs, err := j.Resolve(p)
	if err != nil {
		return err
	}
	if rel, _ := Clean(p); rel == "" {
		return apperr.Validation("path is a directory")
	}
	if fi, err := os.Stat(abs); err == nil && fi.IsDir() {
		return apperr.Validation("path is a directory")
	}
	data, err := io.ReadAll(io.LimitReader(r, MaxEditSize+1))
	if err != nil {
		return err
	}
	if len(data) > MaxEditSize {
		return apperr.Validation("content is larger than 5 MB")
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return mapErr(err)
	}
	return writeAtomic(abs, data)
}

func writeAtomic(abs string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(abs), ".hd-tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if fi, err := os.Stat(abs); err == nil {
		_ = os.Chmod(tmp.Name(), fi.Mode().Perm())
	}
	if err := os.Rename(tmp.Name(), abs); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// Open opens a regular file for download.
func (j Jail) Open(p string) (*os.File, fs.FileInfo, error) {
	abs, err := j.Resolve(p)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, nil, mapErr(err)
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	if fi.IsDir() {
		f.Close()
		return nil, nil, apperr.Validation("path is a directory")
	}
	return f, fi, nil
}

// Upload stores every multipart part named "file" into dir.
func (j Jail) Upload(dir string, mr *multipart.Reader) (int, error) {
	absDir, err := j.Resolve(dir)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return 0, mapErr(err)
	}
	relDir, _ := Clean(dir)
	n := 0
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return n, apperr.Validation("bad upload: %v", err)
		}
		if part.FormName() != "file" || part.FileName() == "" {
			part.Close()
			continue
		}
		name := filepath.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
		if name == "." || name == "/" || name == ".." || name == "" {
			part.Close()
			return n, apperr.Validation("bad file name")
		}
		target, err := j.Resolve(path.Join(relDir, name))
		if err != nil {
			part.Close()
			return n, err
		}
		if fi, err := os.Stat(target); err == nil && fi.IsDir() {
			part.Close()
			return n, apperr.Conflict("%s is a directory", name)
		}
		tmp, err := os.CreateTemp(absDir, ".hd-upload-*")
		if err != nil {
			part.Close()
			return n, err
		}
		_, cerr := io.Copy(tmp, part)
		part.Close()
		if err := tmp.Close(); cerr == nil {
			cerr = err
		}
		if cerr != nil {
			os.Remove(tmp.Name())
			return n, cerr
		}
		if err := os.Rename(tmp.Name(), target); err != nil {
			os.Remove(tmp.Name())
			return n, err
		}
		n++
	}
	return n, nil
}

// Mkdir creates a directory (and parents).
func (j Jail) Mkdir(p string) error {
	abs, err := j.Resolve(p)
	if err != nil {
		return err
	}
	if fi, err := os.Stat(abs); err == nil && !fi.IsDir() {
		return apperr.Conflict("a file with that name exists")
	}
	return mapErr(os.MkdirAll(abs, 0o755))
}

// Rename moves from -> to inside the jail. The target must not exist.
func (j Jail) Rename(from, to string) error {
	rf, err := Clean(from)
	if err != nil {
		return err
	}
	rt, err := Clean(to)
	if err != nil {
		return err
	}
	if rf == "" || rt == "" {
		return apperr.Validation("cannot rename the root directory")
	}
	af, err := j.Resolve(from)
	if err != nil {
		return err
	}
	at, err := j.Resolve(to)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(af); err != nil {
		return mapErr(err)
	}
	if strings.HasPrefix(rt+"/", rf+"/") {
		return apperr.Validation("cannot move a directory into itself")
	}
	if _, err := os.Lstat(at); err == nil && !strings.EqualFold(af, at) {
		return apperr.Conflict("target already exists")
	}
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		return mapErr(err)
	}
	return mapErr(os.Rename(af, at))
}

// Delete removes files or directories (recursively). Symlinks are removed, not followed.
func (j Jail) Delete(paths []string) error {
	for _, p := range paths {
		rel, err := Clean(p)
		if err != nil {
			return err
		}
		if rel == "" {
			return apperr.Validation("cannot delete the root directory")
		}
		// Resolve the parent only: the last element itself may be a symlink we remove.
		parent, err := j.Resolve(path.Dir(rel))
		if err != nil {
			return err
		}
		abs := filepath.Join(parent, path.Base(rel))
		if _, err := os.Lstat(abs); err != nil {
			return mapErr(err)
		}
		if err := os.RemoveAll(abs); err != nil {
			return err
		}
	}
	return nil
}

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return apperr.NotFound("file not found")
	case errors.Is(err, fs.ErrExist):
		return apperr.Conflict("already exists")
	case errors.Is(err, fs.ErrPermission):
		return apperr.Forbidden("permission denied")
	}
	return err
}
