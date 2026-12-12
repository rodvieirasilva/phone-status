//go:build windows

package stats

import "errors"

// Statfs is not available on Windows; disk stats are simply left empty.
func (OSFS) Statfs(string) (uint64, uint64, error) {
	return 0, 0, errors.New("disk stats are not supported on windows")
}
