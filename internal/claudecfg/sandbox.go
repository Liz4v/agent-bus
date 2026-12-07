package claudecfg

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// SandboxState is the verdict on whether Claude Code's Bash sandbox lets
// `agent-bus wait` reach the shim's wake socket (D14).
type SandboxState struct {
	// Skipped is true where there is no Bash sandbox (Windows).
	Skipped bool
	Enabled bool
	// Blocked is true when the sandbox is on and nothing allows the socket.
	Blocked bool
	// AllowedBy names what lets the socket through: "allowAllUnixSockets",
	// "allowUnixSockets" or "excludedCommands"; "" when the sandbox is off or blocks.
	AllowedBy string
	// Verdict is one sentence for the WARN; Fixes are the settings to add, in
	// order of preference; Note says where to put them.
	Verdict string
	Fixes   []string
	Note    string
	// UnixSockets is the merged allowUnixSockets list, for a caller that
	// cannot trust wakeDir (doctor inside the sandbox).
	UnixSockets []string
}

type sandboxSettings struct {
	Sandbox struct {
		Enabled          *bool    `json:"enabled"`
		ExcludedCommands []string `json:"excludedCommands"`
		Network          struct {
			AllowAllUnixSockets *bool    `json:"allowAllUnixSockets"`
			AllowUnixSockets    []string `json:"allowUnixSockets"`
		} `json:"network"`
	} `json:"sandbox"`
}

// Sandbox merges the sandbox settings from settingsPaths (lowest priority
// first; the first is the user settings): booleans take the last value set,
// lists are joined. goos is runtime.GOOS; wakeDir is the directory of the
// wake socket; waitPattern is the excludedCommands entry that would allow the
// wait command, `<exe> wait --socket *`, with <exe> quoted as wake_command
// quotes it. altPatterns are other spellings of that entry (the binary's path
// before its symlinks are resolved, which is what wake_command prints when the
// shim was started through a link): an entry matching any of them counts.
func Sandbox(settingsPaths []string, goos, wakeDir, waitPattern string, altPatterns ...string) SandboxState {
	if goos == "windows" {
		return SandboxState{Skipped: true}
	}
	var enabled, allowAll bool
	var sockets, excluded []string
	for _, p := range settingsPaths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var s sandboxSettings
		if json.Unmarshal(data, &s) != nil {
			continue
		}
		if s.Sandbox.Enabled != nil {
			enabled = *s.Sandbox.Enabled
		}
		if s.Sandbox.Network.AllowAllUnixSockets != nil {
			allowAll = *s.Sandbox.Network.AllowAllUnixSockets
		}
		sockets = append(sockets, s.Sandbox.Network.AllowUnixSockets...)
		excluded = append(excluded, s.Sandbox.ExcludedCommands...)
	}
	st := SandboxState{Enabled: enabled, UnixSockets: sockets}
	if !enabled {
		return st
	}
	switch {
	case allowAll:
		st.AllowedBy = "allowAllUnixSockets"
		return st
	case goos == "darwin" && socketsCover(sockets, wakeDir, goos):
		st.AllowedBy = "allowUnixSockets"
		return st
	case excludedCovers(excluded, wakeDir, append([]string{waitPattern}, altPatterns...)...):
		st.AllowedBy = "excludedCommands"
		return st
	}

	st.Blocked = true
	userFile := ""
	if len(settingsPaths) > 0 {
		userFile = settingsPaths[0]
	}
	if goos == "darwin" {
		st.Verdict = "the Bash sandbox is on, and it blocks every Unix socket that isn't allowed, so `agent-bus wait` can't reach the wake socket"
	} else {
		st.Verdict = "the Bash sandbox is on, and it blocks the wake socket if the seccomp filter is installed (`/sandbox` → Dependencies)"
	}
	st.Fixes = append(st.Fixes, fmt.Sprintf(`"sandbox": {"excludedCommands": [%s]}`, jsonString(waitPattern)))
	if goos == "darwin" {
		st.Fixes = append(st.Fixes, fmt.Sprintf(`"sandbox": {"network": {"allowUnixSockets": [%s]}}`, jsonString(resolved(wakeDir))))
	}
	st.Fixes = append(st.Fixes, `"sandbox": {"network": {"allowAllUnixSockets": true}} (this also opens other sockets)`)
	st.Note = "an excludedCommands entry matches the command text literally, so it must name the path wake_command prints, even when that is a symlink; put the entry in the user settings"
	if userFile != "" {
		st.Note += " (" + userFile + ")"
	}
	st.Note += ": when an administrator requires the sandbox, Claude Code ignores excludedCommands from the project and local files"
	if strings.HasPrefix(strings.Trim(waitPattern, `'"`), "/nix/store/") {
		st.Note += "; this binary lives in the Nix store, so the excludedCommands entry has to follow it after an upgrade"
	}
	return st
}

func jsonString(s string) string {
	b, _ := Marshal(s)
	return string(b)
}

func resolved(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return dir
}

// spellings lists the ways dir may be written: as given, symlink-resolved,
// and on macOS with and without the /private prefix of /var, /tmp and /etc.
// The sandbox exists only on Linux and macOS, so paths are compared with
// forward slashes (package path), whatever the host.
func spellings(dir, goos string) []string {
	out := []string{path.Clean(dir)}
	if r := resolved(dir); r != dir {
		out = append(out, path.Clean(r))
	}
	if goos == "darwin" {
		for _, d := range append([]string(nil), out...) {
			for _, top := range []string{"/var", "/tmp", "/etc"} {
				if d == top || strings.HasPrefix(d, top+"/") {
					out = append(out, "/private"+d)
				}
				if p := "/private" + top; d == p || strings.HasPrefix(d, p+"/") {
					out = append(out, strings.TrimPrefix(d, "/private"))
				}
			}
		}
	}
	return out
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// socketsCover reports whether an allowUnixSockets entry is the wake
// directory or one of its parents, compared by whole path components.
func socketsCover(entries []string, wakeDir, goos string) bool {
	for _, e := range entries {
		e = path.Clean(expandHome(e))
		for _, d := range spellings(wakeDir, goos) {
			if d == e || strings.HasPrefix(d, strings.TrimSuffix(e, "/")+"/") {
				return true
			}
		}
	}
	return false
}

// excludedCovers reports whether an excludedCommands entry matches the wait
// command. Entries follow the Bash(...) rule syntax: with no wildcard the
// entry must equal the whole command, and * matches any text.
func excludedCovers(entries []string, wakeDir string, waitPatterns ...string) bool {
	for _, wp := range waitPatterns {
		if excludedCoversOne(entries, wakeDir, wp) {
			return true
		}
	}
	return false
}

func excludedCoversOne(entries []string, wakeDir, waitPattern string) bool {
	sample := strings.TrimSuffix(waitPattern, " *") + " " + filepath.Join(wakeDir, "agent-bus-0.sock")
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if inner, ok := strings.CutPrefix(e, "Bash("); ok && strings.HasSuffix(inner, ")") {
			e = strings.TrimSuffix(inner, ")")
		}
		if e == "" {
			continue
		}
		parts := strings.Split(e, "*")
		for i := range parts {
			parts[i] = regexp.QuoteMeta(parts[i])
		}
		if regexp.MustCompile("^" + strings.Join(parts, ".*") + "$").MatchString(sample) {
			return true
		}
	}
	return false
}
