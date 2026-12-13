package blueprint

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	kgzip "github.com/klauspost/compress/gzip"
	"github.com/ulikunitz/xz"
)

// extractArchive unpacks archive (zip, tar, tar.gz/tgz, tar.xz) into dest, dropping the first
// strip path components. Every entry is jailed to root (dest must be inside root).
func extractArchive(ctx context.Context, archive, dest, root string, strip int, logf func(string)) error {
	if logf == nil {
		logf = func(string) {}
	}
	var err error
	if dest, err = filepath.Abs(dest); err != nil {
		return err
	}
	if root, err = filepath.Abs(root); err != nil {
		return err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	kind, err := sniffArchive(archive)
	if err != nil {
		return err
	}
	var n int
	switch kind {
	case "zip":
		n, err = extractZip(ctx, archive, dest, root, strip)
	default:
		n, err = extractTar(ctx, archive, kind, dest, root, strip, logf)
	}
	if err != nil {
		return fmt.Errorf("extract %s: %w", filepath.Base(archive), err)
	}
	logf(fmt.Sprintf("Extracted %d files", n))
	return nil
}

// sniffArchive detects the format from magic bytes (falls back to the extension).
func sniffArchive(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 262)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	switch {
	case n >= 4 && string(head[:4]) == "PK\x03\x04", n >= 4 && string(head[:4]) == "PK\x05\x06":
		return "zip", nil
	case n >= 2 && head[0] == 0x1f && head[1] == 0x8b:
		return "tar.gz", nil
	case n >= 6 && string(head[:6]) == "\xfd7zXZ\x00":
		return "tar.xz", nil
	case n >= 262 && string(head[257:262]) == "ustar":
		return "tar", nil
	}
	low := strings.ToLower(p)
	switch {
	case strings.HasSuffix(low, ".zip"):
		return "zip", nil
	case strings.HasSuffix(low, ".tar.gz"), strings.HasSuffix(low, ".tgz"):
		return "tar.gz", nil
	case strings.HasSuffix(low, ".tar.xz"), strings.HasSuffix(low, ".txz"):
		return "tar.xz", nil
	case strings.HasSuffix(low, ".tar"):
		return "tar", nil
	}
	return "", fmt.Errorf("%s: unknown archive format", filepath.Base(p))
}

// stripPath removes n leading components of a slash path; ok=false if nothing remains.
func stripPath(name string, n int) (string, bool) {
	name = strings.TrimLeft(strings.ReplaceAll(name, `\`, "/"), "/")
	name = path.Clean(name)
	if name == "." {
		return "", false
	}
	parts := strings.Split(name, "/")
	if len(parts) <= n {
		return "", false
	}
	return strings.Join(parts[n:], "/"), true
}

// target maps an archive entry name to an on-disk path inside dest, jailed to root.
func target(dest, root, name string, strip int) (string, bool, error) {
	rel, ok := stripPath(name, strip)
	if !ok {
		return "", false, nil
	}
	relToRoot, err := filepath.Rel(root, filepath.Join(dest, filepath.FromSlash(rel)))
	if err != nil {
		return "", false, err
	}
	p, err := JailPath(root, filepath.ToSlash(relToRoot))
	if err != nil {
		return "", false, err
	}
	return p, true, nil
}

func extractZip(ctx context.Context, archive, dest, root string, strip int) (int, error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	n := 0
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		p, ok, err := target(dest, root, f.Name, strip)
		if err != nil {
			return n, err
		}
		if !ok {
			continue
		}
		mode := f.Mode()
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			if err := os.MkdirAll(p, 0o755); err != nil {
				return n, err
			}
			continue
		}
		if mode&os.ModeSymlink != 0 {
			continue // zips from our sources carry no meaningful symlinks
		}
		rc, err := f.Open()
		if err != nil {
			return n, err
		}
		err = writeFile(p, rc, mode.Perm())
		rc.Close()
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func extractTar(ctx context.Context, archive, kind, dest, root string, strip int, logf func(string)) (int, error) {
	f, err := os.Open(archive)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	var r io.Reader = bufio.NewReaderSize(f, 1<<20)
	switch kind {
	case "tar.gz":
		gz, err := kgzip.NewReader(r)
		if err != nil {
			return 0, err
		}
		defer gz.Close()
		r = gz
	case "tar.xz":
		xr, err := xz.NewReader(r)
		if err != nil {
			return 0, err
		}
		r = xr
	}
	tr := tar.NewReader(r)
	n := 0
	type link struct{ path, target string }
	var hardlinks []link
	skippedLinks := 0
	for {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return n, err
		}
		p, ok, err := target(dest, root, h.Name, strip)
		if err != nil {
			return n, err
		}
		if !ok {
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				return n, err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := writeFile(p, tr, os.FileMode(h.Mode).Perm()); err != nil {
				return n, err
			}
			n++
		case tar.TypeSymlink:
			if runtime.GOOS == "windows" {
				skippedLinks++
				continue
			}
			// Only allow links whose target stays inside the jail.
			resolved := h.Linkname
			if !filepath.IsAbs(resolved) {
				resolved = filepath.Join(filepath.Dir(p), resolved)
			}
			if filepath.IsAbs(h.Linkname) || !within(root, filepath.Clean(resolved)) {
				skippedLinks++ // never create links that point outside the jail
				continue
			}
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return n, err
			}
			os.Remove(p)
			if err := os.Symlink(h.Linkname, p); err != nil {
				return n, err
			}
			n++
		case tar.TypeLink:
			t, ok, err := target(dest, root, h.Linkname, strip)
			if err != nil {
				return n, err
			}
			if ok {
				hardlinks = append(hardlinks, link{p, t})
			}
		default:
			// devices, fifos etc. are never needed by game servers
		}
	}
	for _, l := range hardlinks {
		if err := copyFile(l.target, l.path); err != nil {
			return n, err
		}
		n++
	}
	if skippedLinks > 0 {
		logf(fmt.Sprintf("Skipped %d symlinks (unsupported on Windows or pointing outside the folder)", skippedLinks))
	}
	return n, nil
}

func writeFile(p string, r io.Reader, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if perm == 0 {
		perm = 0o644
	}
	perm |= 0o600 // we must be able to rewrite it later (updates)
	// Replace whatever is there (a symlink must not redirect the write).
	if st, err := os.Lstat(p); err == nil && !st.Mode().IsRegular() {
		if st.IsDir() {
			return fmt.Errorf("%s: is a directory", p)
		}
		os.Remove(p)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		// Read-only files from a previous install.
		if errors.Is(err, os.ErrPermission) {
			os.Chmod(p, 0o644)
			f, err = os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		}
		if err != nil {
			return err
		}
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		return os.Chmod(p, perm)
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	return writeFile(dst, in, st.Mode().Perm())
}
