package blueprint

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrPathEscape is returned when a blueprint path would leave the server directory.
var ErrPathEscape = errors.New("path escapes the server directory")

// JailPath joins rel onto root and guarantees the result stays inside root,
// also after resolving symlinks of any part of the path that already exists.
// rel uses forward slashes (blueprint style) or OS separators.
func JailPath(root, rel string) (string, error) {
	if root == "" {
		return "", errors.New("empty server directory")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	// Backslashes are separators on every OS, so a Windows-style path can't slip through on Linux.
	rel = strings.ReplaceAll(strings.TrimSpace(rel), `\`, "/")
	if rel == "" || rel == "." || rel == "./" {
		return absRoot, nil
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || filepath.VolumeName(rel) != "" || (len(rel) >= 2 && rel[1] == ':') {
		return "", fmt.Errorf("%w: %q is absolute", ErrPathEscape, rel)
	}
	p := filepath.Join(absRoot, filepath.FromSlash(rel))
	if !within(absRoot, p) {
		return "", fmt.Errorf("%w: %q", ErrPathEscape, rel)
	}
	// Resolve symlinks on the existing part of the path.
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return p, nil // root does not exist yet: nothing can be a symlink
		}
		return "", err
	}
	realP, err := evalExisting(p)
	if err != nil {
		return "", err
	}
	if !within(realRoot, realP) {
		return "", fmt.Errorf("%w: %q (via symlink)", ErrPathEscape, rel)
	}
	return p, nil
}

// within reports whether p is root or inside root (both cleaned, absolute).
func within(root, p string) bool {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	if r == "." {
		return true
	}
	return r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
}

// evalExisting resolves symlinks of the deepest existing ancestor of p and re-appends the rest.
func evalExisting(p string) (string, error) {
	rest := ""
	cur := p
	for {
		if _, err := os.Lstat(cur); err == nil {
			real, err := filepath.EvalSymlinks(cur)
			if err != nil {
				return "", err
			}
			if rest == "" {
				return real, nil
			}
			return filepath.Join(real, rest), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p, nil
		}
		if rest == "" {
			rest = filepath.Base(cur)
		} else {
			rest = filepath.Join(filepath.Base(cur), rest)
		}
		cur = parent
	}
}
