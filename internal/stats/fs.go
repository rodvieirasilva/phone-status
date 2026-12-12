package stats

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// FS is the slice of the filesystem the collectors need. Tests provide a
// fake implementation so stats can be verified without touching the host.
type FS interface {
	ReadFile(name string) ([]byte, error)
	Glob(pattern string) ([]string, error)
	Statfs(path string) (total, free uint64, err error)
	Stat(name string) (exists bool, err error)
}

// OSFS implements FS with the real operating system.
type OSFS struct{}

// ReadFile reads a file from disk.
func (OSFS) ReadFile(name string) ([]byte, error) { return os.ReadFile(name) }

// Glob expands a pattern.
func (OSFS) Glob(pattern string) ([]string, error) { return filepath.Glob(pattern) }

// Statfs returns the total and available bytes of the filesystem at path.
func (OSFS) Statfs(path string) (uint64, uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	return st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize), nil
}

// Stat reports whether path exists.
func (OSFS) Stat(name string) (bool, error) {
	_, err := os.Stat(name)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}
