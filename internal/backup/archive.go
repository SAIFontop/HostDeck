// Package backup creates and restores tar+zstd snapshots of server directories.
package backup

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// Rules decide which paths (slash-separated, relative to the server root) belong in a backup.
//   - Include patterns are matched against the top-level entry name ("*" = everything).
//   - Exclude patterns are matched against the base name and the full relative path at every depth;
//     an excluded directory is skipped entirely.
type Rules struct {
	Include []string
	Exclude []string
}

func matchAny(patterns []string, s string) bool {
	for _, p := range patterns {
		p = strings.Trim(strings.ReplaceAll(p, "\\", "/"), "/")
		if p == "" {
			continue
		}
		if ok, _ := path.Match(p, s); ok {
			return true
		}
	}
	return false
}

// Included reports whether rel (slash path) is part of the backup.
func (r Rules) Included(rel string) bool {
	if rel == "" || rel == "." {
		return true
	}
	top := strings.SplitN(rel, "/", 2)[0]
	inc := r.Include
	if len(inc) == 0 {
		inc = []string{"*"}
	}
	if !matchAny(inc, top) && !matchAny(inc, rel) {
		return false
	}
	return !r.Excluded(rel)
}

// Excluded reports whether rel or any of its parents is excluded.
func (r Rules) Excluded(rel string) bool {
	parts := strings.Split(rel, "/")
	for i := range parts {
		sub := strings.Join(parts[:i+1], "/")
		if matchAny(r.Exclude, parts[i]) || matchAny(r.Exclude, sub) {
			return true
		}
	}
	return false
}

// smallFile is the size up to which files are read fully before being archived, so a file
// that is locked (Windows byte-range locks, e.g. Minecraft's session.lock) or vanishes can be
// skipped instead of failing the whole backup.
const smallFile = 16 << 20

// Write archives root into w as tar+zstd following rules. Symlinks are stored as links.
// It returns the relative paths that were skipped because they could not be read.
func Write(w io.Writer, root string, rules Rules) (skipped []string, err error) {
	zw, err := zstd.NewWriter(w, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		return nil, err
	}
	tw := tar.NewWriter(zw)
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if strings.HasPrefix(path.Base(rel), ".hd-") { // our temp files
			return nil
		}
		if !rules.Included(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil // vanished while walking
			}
			return err
		}
		if fi.Mode()&fs.ModeIrregular != 0 {
			return nil
		}
		link := ""
		if fi.Mode()&fs.ModeSymlink != 0 {
			if link, err = os.Readlink(p); err != nil {
				return nil
			}
		}
		var data []byte
		var f *os.File
		if fi.Mode().IsRegular() {
			if f, err = os.Open(p); err != nil {
				skipped = append(skipped, rel)
				return nil
			}
			defer f.Close()
			if fi.Size() <= smallFile {
				data, err = io.ReadAll(io.LimitReader(f, smallFile+1))
				if err != nil {
					skipped = append(skipped, rel)
					return nil
				}
				if int64(len(data)) > smallFile { // grew past the limit while reading
					data = data[:smallFile]
				}
			}
		}
		hdr, err := tar.FileInfoHeader(fi, link)
		if err != nil {
			return err
		}
		if data != nil {
			hdr.Size = int64(len(data))
		}
		hdr.Name = rel
		if fi.IsDir() {
			hdr.Name += "/"
		}
		hdr.Uname, hdr.Gname = "", ""
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		switch {
		case data != nil:
			if _, err := tw.Write(data); err != nil {
				return err
			}
		case f != nil:
			if _, err := io.CopyN(tw, f, fi.Size()); err != nil {
				return fmt.Errorf("%s: %w", rel, err)
			}
		}
		return nil
	})
	if err != nil {
		tw.Close()
		zw.Close()
		return skipped, err
	}
	if err := tw.Close(); err != nil {
		zw.Close()
		return skipped, err
	}
	return skipped, zw.Close()
}

// ErrUnsafeEntry is returned for archive entries that would escape the destination.
var ErrUnsafeEntry = errors.New("unsafe path in archive")

// Extract unpacks a tar+zstd stream into dst, rejecting entries that escape it.
func Extract(r io.Reader, dst string) error {
	zr, err := zstd.NewReader(r)
	if err != nil {
		return err
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.ReplaceAll(hdr.Name, "\\", "/")
		clean := path.Clean("/" + name)
		for _, seg := range strings.Split(name, "/") {
			if seg == ".." || strings.ContainsRune(seg, ':') {
				return ErrUnsafeEntry
			}
		}
		rel := strings.TrimPrefix(clean, "/")
		if rel == "" {
			continue
		}
		target := filepath.Join(dst, filepath.FromSlash(rel))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fs.FileMode(hdr.Mode).Perm()|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			f.Close()
			if err != nil {
				return err
			}
			_ = os.Chtimes(target, hdr.ModTime, hdr.ModTime)
		case tar.TypeSymlink:
			// Only relative links that stay inside dst.
			ln := strings.ReplaceAll(hdr.Linkname, "\\", "/")
			if path.IsAbs(ln) || filepath.IsAbs(hdr.Linkname) {
				continue
			}
			resolved := path.Clean(path.Join(path.Dir(rel), ln))
			if resolved == ".." || strings.HasPrefix(resolved, "../") {
				continue
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			_ = os.Symlink(hdr.Linkname, target) // may fail on Windows without privilege; skip
		}
	}
}
