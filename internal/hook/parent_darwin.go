//go:build darwin

package hook

import "golang.org/x/sys/unix"

// parentPID returns pid's parent. macOS has no /proc, so ask the kernel
// through sysctl kern.proc.pid.
func parentPID(pid int) (int, error) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return 0, err
	}
	return int(kp.Eproc.Ppid), nil
}
