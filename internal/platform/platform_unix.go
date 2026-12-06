//go:build unix

package platform

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// SamePath reports whether a and b name the same path after cleaning.
func SamePath(a, b string) bool {
	return a != "" && b != "" && filepath.Clean(a) == filepath.Clean(b)
}

// LooseMode reports whether group or other has any permission bit on fi.
func LooseMode(fi os.FileInfo) bool { return fi.Mode().Perm()&0o077 != 0 }

// OwnedBy reports whether fi belongs to uid.
func OwnedBy(fi os.FileInfo, uid int) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == uid
}

// ChmodPrivate makes path readable and writable by its owner only.
func ChmodPrivate(path string) error { return os.Chmod(path, 0o600) }

// IsConnRefused reports whether a dial error means nothing listens on a
// socket file (a stale socket).
func IsConnRefused(err error) bool { return errors.Is(err, syscall.ECONNREFUSED) }

// OpenLockFile opens (creating it if needed) a lock file, refusing a symlink.
func OpenLockFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
}

// TryLock takes an exclusive lock on f without blocking. It returns false,
// nil when another process holds the lock. The kernel releases the lock
// when f is closed or the process dies.
func TryLock(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}
