package backup

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRules(t *testing.T) {
	r := Rules{Include: []string{"*"}, Exclude: []string{"logs", "cache", "*.log", "world/session.lock"}}
	cases := map[string]bool{
		"server.properties": true, "world/level.dat": true, "logs": false, "logs/latest.txt": false,
		"plugins/x/debug.log": false, "cache/a": false, "world/session.lock": false,
	}
	for p, want := range cases {
		if got := r.Included(p); got != want {
			t.Errorf("Included(%q) = %v", p, got)
		}
	}
	r2 := Rules{Include: []string{"world", "*.json"}}
	if !r2.Included("world/region/r.0.0.mca") || !r2.Included("ops.json") || r2.Included("server.jar") {
		t.Error("include patterns")
	}
}

func TestRoundTripAndRestore(t *testing.T) {
	src := t.TempDir()
	write(t, src, "server.properties", "motd=a")
	write(t, src, "world/level.dat", "LEVEL")
	write(t, src, "logs/latest.log", "LOG")
	rules := Rules{Include: []string{"*"}, Exclude: []string{"logs"}}

	var buf bytes.Buffer
	if _, err := Write(&buf, src, rules); err != nil {
		t.Fatal(err)
	}
	// Change things after the backup.
	write(t, src, "server.properties", "motd=CHANGED")
	write(t, src, "world/newfile", "NEW")
	write(t, src, "logs/latest.log", "LOG2")

	if err := clearIncluded(src, rules); err != nil {
		t.Fatal(err)
	}
	if err := Extract(bytes.NewReader(buf.Bytes()), src); err != nil {
		t.Fatal(err)
	}
	check := map[string]string{"server.properties": "motd=a", "world/level.dat": "LEVEL", "logs/latest.log": "LOG2"}
	for rel, want := range check {
		data, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(rel)))
		if err != nil || string(data) != want {
			t.Errorf("%s = %q %v, want %q", rel, data, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(src, "world", "newfile")); err == nil {
		t.Error("file created after the backup should be gone")
	}
}
