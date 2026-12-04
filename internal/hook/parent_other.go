//go:build !darwin && !windows

package hook

// parentPID returns pid's parent from /proc (Linux).
func parentPID(pid int) (int, error) { return procParent(pid) }
