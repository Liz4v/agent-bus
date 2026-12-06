package claudecfg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

// ExecHooksMin is the first Claude Code version that honours a hook's `args`
// (exec form). Older versions would run the bare command and fail with exit 2,
// which blocks every stop (D6).
const ExecHooksMin = "2.1.139"

// VersionTimeout bounds `claude --version`.
const VersionTimeout = 5 * time.Second

// Runner runs a program and returns its combined output. Tests inject one.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// ExecRunner is the Runner that really starts the program.
func ExecRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

// FindClaude locates the claude CLI: lookPath("claude"), then
// ~/.local/bin/claude and ~/.claude/local/claude. On Windows only a real
// claude.exe counts; a claude.cmd (an npm install) would run through cmd.exe,
// whose parsing mangles the JSON argument of `mcp add-json`, so it is treated
// as not found (D9). isFile says whether a path is a regular file.
func FindClaude(goos, home string, lookPath func(string) (string, error), isFile func(string) bool) (string, bool) {
	name := "claude"
	if goos == "windows" {
		name = "claude.exe"
	}
	if p, err := lookPath(name); err == nil && p != "" {
		ext := strings.ToLower(filepath.Ext(p))
		if goos != "windows" || ext == ".exe" {
			return p, true
		}
	}
	if home != "" {
		for _, p := range []string{
			filepath.Join(home, ".local", "bin", name),
			filepath.Join(home, ".claude", "local", name),
		} {
			if isFile(p) {
				return p, true
			}
		}
	}
	return "", false
}

// OSFindClaude is FindClaude against the real system.
func OSFindClaude(goos string) (string, bool) {
	home, _ := os.UserHomeDir()
	return FindClaude(goos, home, exec.LookPath, func(p string) bool {
		fi, err := os.Stat(p)
		return err == nil && fi.Mode().IsRegular()
	})
}

// MCPAddJSON is the argument list of `claude mcp add-json --scope S NAME JSON`.
func MCPAddJSON(scope, name, serverJSON string) []string {
	return []string{"mcp", "add-json", "--scope", scope, name, serverJSON}
}

// MCPRemove is the argument list of `claude mcp remove NAME --scope S`.
func MCPRemove(scope, name string) []string {
	return []string{"mcp", "remove", name, "--scope", scope}
}

var versionRe = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// ParseVersion pulls the first X.Y.Z out of `claude --version` output.
func ParseVersion(out string) (string, bool) {
	m := versionRe.FindString(out)
	return m, m != ""
}

// ClaudeVersion runs `claude --version` (5 s timeout) and returns X.Y.Z, or
// ok false when it can't run or the output has no version.
func ClaudeVersion(ctx context.Context, run Runner, claude string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, VersionTimeout)
	defer cancel()
	out, err := run(ctx, claude, "--version")
	if err != nil {
		return "", false
	}
	return ParseVersion(string(out))
}

// VersionAtLeast compares dotted numeric versions; ok is false when either
// does not parse.
func VersionAtLeast(have, want string) (atLeast, ok bool) {
	h, ok1 := splitVersion(have)
	w, ok2 := splitVersion(want)
	if !ok1 || !ok2 {
		return false, false
	}
	for i := range h {
		if h[i] != w[i] {
			return h[i] > w[i], true
		}
	}
	return true, true
}

func splitVersion(v string) ([3]int, bool) {
	var out [3]int
	m := versionRe.FindStringSubmatch(v)
	if m == nil {
		return out, false
	}
	for i := range out {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// ManualAddCommand is the command to print when the claude CLI can't be used.
// It has no JSON argument: Windows PowerShell 5.1 and cmd.exe mangle quotes
// inside one. POSIX quoting on Linux and macOS, PowerShell quoting on Windows
// (a path needs no & here, it is an argument).
func ManualAddCommand(goos, exe, url string) string {
	q := posixQuote
	if goos == "windows" {
		q = psQuote
	}
	return "claude mcp add --scope user agent-bus -- " + q(exe) + " shim --broker " + q(url)
}

func posixQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-+=:@%", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func psQuote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		if protocol.IsPSSingleQuote(r) {
			b.WriteRune(r)
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}

// ShellQuote quotes s for a POSIX shell the way the shim's wake_command does.
func ShellQuote(s string) string { return posixQuote(s) }
