//go:build !windows

package mail

import (
	"os"
	"syscall"
)

// tryLock reports whether path can be locked right now. It briefly takes the
// sync's flock: true means nobody holds it, false means a sync is running.
func tryLock(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return true, err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return false, nil // held by the sync
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	return true, nil
}
