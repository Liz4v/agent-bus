//go:build windows

package platform

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// SamePath reports whether a and b name the same path, the way Windows
// compares them: either slash, any letter case. Claude Code writes its
// project keys as C:/dir and sometimes c:/dir.
func SamePath(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// LooseMode is always false on Windows: Go reports writable files as 0666
// whatever their ACL says, and the files agent-bus checks live in the user's
// profile, which other users cannot read.
func LooseMode(os.FileInfo) bool { return false }

// OwnedBy is always true on Windows, which has no owner UID; see LooseMode.
func OwnedBy(os.FileInfo, int) bool { return true }

// ChmodPrivate does nothing on Windows, where mode bits only toggle the
// read-only attribute (and an AF_UNIX socket file is a reparse point).
func ChmodPrivate(string) error { return nil }

// IsConnRefused reports whether a dial error means nothing listens on a
// socket file (a stale socket).
func IsConnRefused(err error) bool { return errors.Is(err, windows.WSAECONNREFUSED) }

// OpenLockFile opens (creating it if needed) a lock file.
func OpenLockFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}

// TryLock takes an exclusive lock on f without blocking. It returns false,
// nil when another process holds the lock. Windows releases the lock when
// f is closed or the process dies.
func TryLock(f *os.File) (bool, error) {
	ol := new(windows.Overlapped)
	err := windows.LockFileEx(windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}
