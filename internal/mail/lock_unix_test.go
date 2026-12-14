//go:build !windows

package mail

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestLockAndRunning(t *testing.T) {
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "state"), 0o755); err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(base, "state", "mail-sync.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if Running(base) {
		t.Fatal("an unlocked file is not running")
	}
	f, err := os.OpenFile(lock, os.O_RDONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	if !Running(base) {
		t.Fatal("a held lock must report running")
	}
	if free, _ := tryLock(lock); free {
		t.Fatal("tryLock must see the held lock")
	}
	if Running("") {
		t.Fatal("empty base is never running")
	}
	if _, err := tryLock(filepath.Join(t.TempDir(), "missing.lock")); err == nil {
		t.Fatal("a missing lock file is an error")
	}
	r := New(base, time.Hour)
	if r.running() != true {
		t.Fatal("Status reader must share the lock check")
	}
}
