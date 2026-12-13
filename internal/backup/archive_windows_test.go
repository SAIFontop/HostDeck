//go:build windows

package backup

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

// A byte-range-locked file (like Minecraft's session.lock) is skipped, not fatal.
func TestWriteSkipsLockedFile(t *testing.T) {
	src := t.TempDir()
	write(t, src, "ok.txt", "fine")
	write(t, src, "world/session.lock", "LOCK")
	f, err := os.OpenFile(filepath.Join(src, "world", "session.lock"), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1<<20, 0, ol); err != nil {
		t.Skipf("LockFileEx: %v", err)
	}
	defer windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1<<20, 0, ol)

	var buf bytes.Buffer
	skipped, err := Write(&buf, src, Rules{})
	if err != nil {
		t.Fatalf("backup failed: %v", err)
	}
	if len(skipped) != 1 || skipped[0] != "world/session.lock" {
		t.Fatalf("skipped %v", skipped)
	}
	dst := t.TempDir()
	if err := Extract(bytes.NewReader(buf.Bytes()), dst); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "ok.txt")); string(data) != "fine" {
		t.Fatal("ok.txt missing from backup")
	}
}
