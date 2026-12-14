//go:build windows

package mail

// tryLock has no flock on windows; the mail backup runs on the phone, so
// the sync state is simply reported as not running elsewhere.
func tryLock(string) (bool, error) { return true, nil }
