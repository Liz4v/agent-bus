// Package platform holds the few file-system and process checks that differ
// between Unix (Linux, macOS) and Windows.
//
// On Unix the private files and directories agent-bus uses (broker file, wake
// directory, webhook secret) are protected by owner and mode bits, which the
// callers check. On Windows Go reports every writable file as mode 0666 and
// has no owner UID, so those checks are skipped there: the files live in the
// user's profile (home, %TEMP%), whose ACLs already keep other users out.
package platform

import "fmt"

// TempDirName is the name of agent-bus's private directory under the temp
// directory when $XDG_RUNTIME_DIR is unset: agent-bus-<uid>, or plain
// agent-bus on Windows, where there is no UID (os.Getuid returns -1) and
// %TEMP% is already per user. The shim and the Stop hook must agree on it.
func TempDirName(uid int) string {
	if uid < 0 {
		return "agent-bus"
	}
	return fmt.Sprintf("agent-bus-%d", uid)
}
