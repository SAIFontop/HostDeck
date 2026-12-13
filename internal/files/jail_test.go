package files

import (
	"bytes"
	"mime/multipart"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/hostdeck/hostdeck/internal/apperr"
)

func isCode(err error, code string) bool {
	e, ok := apperr.As(err)
	return ok && e.Code == code
}

func TestClean(t *testing.T) {
	ok := map[string]string{
		"/": "", "": "", "/a/b": "a/b", "a/./b/": "a/b", "a\\b": "a/b", "//x//y": "x/y",
	}
	for in, want := range ok {
		got, err := Clean(in)
		if err != nil || got != want {
			t.Errorf("Clean(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"..", "/../x", "a/../../b", "a\\..\\..\\b", "a/..", "x\x00y"} {
		if _, err := Clean(bad); err == nil {
			t.Errorf("Clean(%q) should fail", bad)
		}
	}
	if runtime.GOOS == "windows" {
		for _, bad := range []string{"C:/Windows", "file.txt:stream", "/c:/x"} {
			if _, err := Clean(bad); err == nil {
				t.Errorf("Clean(%q) should fail on windows", bad)
			}
		}
	}
}

func newJail(t *testing.T) (Jail, string) {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "server")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return Jail{Root: root}, base
}

func TestJailOperations(t *testing.T) {
	j, _ := newJail(t)
	if err := j.Mkdir("/plugins/sub"); err != nil {
		t.Fatal(err)
	}
	if err := j.WriteText("/server.properties", strings.NewReader("motd=hi\n")); err != nil {
		t.Fatal(err)
	}
	if err := j.WriteText("/plugins/sub/a.yml", strings.NewReader("x: 1")); err != nil {
		t.Fatal(err)
	}
	data, err := j.ReadText("server.properties")
	if err != nil || string(data) != "motd=hi\n" {
		t.Fatalf("read: %q %v", data, err)
	}
	list, err := j.List("/")
	if err != nil || len(list) != 2 || !list[0].IsDir || list[0].Name != "plugins" || list[1].Size != 8 {
		t.Fatalf("list: %+v %v", list, err)
	}
	if err := j.Rename("/server.properties", "/plugins/server.properties"); err != nil {
		t.Fatal(err)
	}
	if err := j.Rename("/plugins/sub/a.yml", "/plugins/server.properties"); !isCode(err, apperr.CodeConflict) {
		t.Fatalf("rename onto existing: %v", err)
	}
	if err := j.Rename("/plugins", "/plugins/sub/inner"); !isCode(err, apperr.CodeValidation) {
		t.Fatalf("rename into self: %v", err)
	}
	if _, err := j.ReadText("/missing.txt"); !isCode(err, apperr.CodeNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if _, err := j.ReadText("/plugins"); !isCode(err, apperr.CodeValidation) {
		t.Fatalf("read dir: %v", err)
	}
	if err := j.Delete([]string{"/"}); err == nil {
		t.Fatal("deleting root must fail")
	}
	if err := j.Delete([]string{"/plugins"}); err != nil {
		t.Fatal(err)
	}
	if list, _ := j.List("/"); len(list) != 0 {
		t.Fatalf("expected empty root, got %+v", list)
	}
	// Large files are refused by the editor.
	big := bytes.Repeat([]byte("a"), MaxEditSize+1)
	if err := j.WriteText("/big.txt", bytes.NewReader(big)); !isCode(err, apperr.CodeValidation) {
		t.Fatalf("big write: %v", err)
	}
}

func TestJailRejectsEscapes(t *testing.T) {
	j, base := newJail(t)
	secret := filepath.Join(base, "secret.txt")
	if err := os.WriteFile(secret, []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"../secret.txt", "/../secret.txt", "a/../../secret.txt", "..\\secret.txt"} {
		if _, err := j.ReadText(p); err == nil {
			t.Errorf("ReadText(%q) escaped", p)
		}
		if err := j.WriteText(p, strings.NewReader("x")); err == nil {
			t.Errorf("WriteText(%q) escaped", p)
		}
		if err := j.Delete([]string{p}); err == nil {
			t.Errorf("Delete(%q) escaped", p)
		}
		if err := j.Rename("/x", p); err == nil {
			t.Errorf("Rename to %q escaped", p)
		}
	}
	if data, _ := os.ReadFile(secret); string(data) != "top secret" {
		t.Fatal("secret was modified")
	}
}

func TestJailSymlinkEscape(t *testing.T) {
	j, base := newJail(t)
	outside := filepath.Join(base, "outside")
	os.MkdirAll(outside, 0o755)
	os.WriteFile(filepath.Join(outside, "passwd"), []byte("root"), 0o600)
	link := filepath.Join(j.Root, "evil")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks not available: %v", err)
	}
	if _, err := j.ReadText("/evil/passwd"); err == nil {
		t.Fatal("read through symlink escaped the jail")
	}
	if err := j.WriteText("/evil/new.txt", strings.NewReader("x")); err == nil {
		t.Fatal("write through symlink escaped the jail")
	}
	if _, err := j.List("/evil"); err == nil {
		t.Fatal("list through symlink escaped the jail")
	}
	if _, err := os.Stat(filepath.Join(outside, "new.txt")); err == nil {
		t.Fatal("file created outside")
	}
	// Deleting the link itself is fine and must not touch the target.
	if err := j.Delete([]string{"/evil"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(outside, "passwd")); err != nil {
		t.Fatal("symlink target was deleted")
	}
	// A symlink that stays inside is allowed.
	os.MkdirAll(filepath.Join(j.Root, "real"), 0o755)
	os.WriteFile(filepath.Join(j.Root, "real", "f.txt"), []byte("ok"), 0o644)
	if err := os.Symlink(filepath.Join(j.Root, "real"), filepath.Join(j.Root, "alias")); err == nil {
		if data, err := j.ReadText("/alias/f.txt"); err != nil || string(data) != "ok" {
			t.Fatalf("inside symlink: %q %v", data, err)
		}
	}
}

func TestUpload(t *testing.T) {
	j, _ := newJail(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for name, content := range map[string]string{"a.txt": "AAA", "../../evil.txt": "EVIL", "dir\\b.txt": "BBB"} {
		fw, _ := mw.CreateFormFile("file", name)
		fw.Write([]byte(content))
	}
	mw.Close()
	mr := multipart.NewReader(&buf, mw.Boundary())
	n, err := j.Upload("/uploads", mr)
	if err != nil || n != 3 {
		t.Fatalf("upload: n=%d err=%v", n, err)
	}
	for name, want := range map[string]string{"a.txt": "AAA", "evil.txt": "EVIL", "b.txt": "BBB"} {
		data, err := os.ReadFile(filepath.Join(j.Root, "uploads", name))
		if err != nil || string(data) != want {
			t.Errorf("%s: %q %v", name, data, err)
		}
	}
}
