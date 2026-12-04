// Package hook implements `agent-bus hook stop`, the Claude Code Stop hook.
// It finds this session's shim, asks it for the unread state and, if anything
// needs the agent's attention, prints additional context. It fails open: on any
// error it prints nothing and exits 0.
package hook

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Liz4v/agent-bus/internal/platform"
	"github.com/Liz4v/agent-bus/internal/protocol"
)

// Input is the part of the Stop hook JSON that this hook uses.
type Input struct {
	StopHookActive  bool             `json:"stop_hook_active"`
	BackgroundTasks []BackgroundTask `json:"background_tasks"`
}

// BackgroundTask is one entry of background_tasks. Command is present only for
// shell tasks.
type BackgroundTask struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Command string `json:"command"`
}

func (b BackgroundTask) running() bool {
	if b.Type != "" && b.Type != "shell" {
		return false
	}
	return b.Status == "" || strings.EqualFold(b.Status, "running")
}

// Env holds everything the hook touches outside its own logic, so tests can
// replace it.
type Env struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer

	Getpid     func() int
	ParentOf   func(pid int) (int, error) // /proc on Linux, sysctl on macOS, a process snapshot on Windows
	RuntimeDir string                     // $XDG_RUNTIME_DIR
	TempDir    string
	UID        int
	Timeout    time.Duration // overall STATUS deadline (default 3 s)
}

// DefaultEnv returns the real environment.
func DefaultEnv() Env {
	return Env{
		Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
		Getpid:     os.Getpid,
		ParentOf:   parentPID,
		RuntimeDir: os.Getenv("XDG_RUNTIME_DIR"),
		TempDir:    os.TempDir(),
		UID:        os.Getuid(),
	}
}

// procParent reads the parent PID from /proc/<pid>/stat. The command name is in
// parentheses and may contain spaces, so parse from the last ')'.
func procParent(pid int) (int, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, err
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0, fmt.Errorf("malformed /proc/%d/stat", pid)
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 2 {
		return 0, fmt.Errorf("malformed /proc/%d/stat", pid)
	}
	return strconv.Atoi(f[1])
}

// taskSocketRE finds where the socket argument of an `agent-bus wait --socket`
// command starts; taskSocket reads the argument itself.
var taskSocketRE = regexp.MustCompile(`agent-bus\S*\s+wait\s+--socket(?:=|\s+)`)

// taskSockets returns the candidate socket paths of a background task running
// `agent-bus wait --socket <path>`. The path is read as one shell word, so a
// quoted path with spaces (C:\Users\Jane Doe\..., or any path the
// wake_command tool quoted) comes back whole. The task may have run in a
// POSIX shell or in PowerShell, which escape a quote inside a single-quoted
// path differently, so the word is read both ways; the caller keeps the one
// that is a live socket.
func taskSockets(cmd string) []string {
	loc := taskSocketRE.FindStringIndex(cmd)
	if loc == nil {
		return nil
	}
	var out []string
	for _, w := range []string{shellWord(cmd[loc[1]:]), psWord(cmd[loc[1]:])} {
		if w != "" && (len(out) == 0 || out[0] != w) {
			out = append(out, w)
		}
	}
	return out
}

// shellWord reads the shell word at the start of s, up to unquoted whitespace
// or a shell operator. It joins unquoted text, '...' parts (literal) and
// "..." parts (where a backslash escapes only $ ` " and \), so the shim's
// quoting, 'it'\”s', comes back as it's. Outside quotes a backslash escapes
// only whitespace or a quote and is otherwise kept, so a Windows path typed
// without quotes keeps its separators.
func shellWord(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return b.String() + s[i+1:]
			}
			b.WriteString(s[i+1 : i+1+j])
			i += 1 + j
		case c == '"':
			for i++; i < len(s) && s[i] != '"'; i++ {
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("$`\"\\", s[i+1]) >= 0 {
					i++
				}
				b.WriteByte(s[i])
			}
		case c == '\\' && i+1 < len(s) && strings.IndexByte(" \t'\"", s[i+1]) >= 0:
			i++
			b.WriteByte(s[i])
		case strings.IndexByte(" \t\r\n;&|<>()", c) >= 0:
			return b.String()
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// psWord reads the PowerShell word at the start of s, up to unquoted
// whitespace or an operator. In '...' (any of PowerShell's single quotes, see
// protocol.IsPSSingleQuote) a doubled quote is one literal quote; in "..." a
// backtick escapes the next character and "" is one literal quote. Outside
// quotes a backtick escapes the next character, and a backslash is an
// ordinary character, as in every Windows path.
func psWord(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case protocol.IsPSSingleQuote(c):
			for i++; i < len(rs); i++ {
				if protocol.IsPSSingleQuote(rs[i]) {
					if i+1 < len(rs) && protocol.IsPSSingleQuote(rs[i+1]) {
						i++
					} else {
						break
					}
				}
				b.WriteRune(rs[i])
			}
		case c == '"':
			for i++; i < len(rs); i++ {
				if rs[i] == '`' && i+1 < len(rs) {
					i++
				} else if rs[i] == '"' {
					if i+1 < len(rs) && rs[i+1] == '"' {
						i++
					} else {
						break
					}
				}
				b.WriteRune(rs[i])
			}
		case c == '`' && i+1 < len(rs):
			i++
			b.WriteRune(rs[i])
		case strings.ContainsRune(" \t\r\n;&|<>()", c):
			return b.String()
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// Run executes the hook and returns the process exit code, which is always 0.
func Run(env Env) int {
	if err := run(env); err != nil {
		fmt.Fprintf(env.Stderr, "agent-bus hook: %v\n", err)
	}
	return 0
}

func run(env Env) error {
	var in Input
	data, err := io.ReadAll(io.LimitReader(env.Stdin, 8<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(data))) > 0 {
		if err := json.Unmarshal(data, &in); err != nil {
			return fmt.Errorf("bad hook input: %w", err)
		}
	}
	if in.StopHookActive {
		return nil
	}
	timeout := env.Timeout
	if timeout == 0 {
		timeout = 3 * time.Second
	}
	deadline := time.Now().Add(timeout)

	sock, taskRunning := locate(env, in)
	if sock == "" {
		return nil
	}
	st, err := queryStatus(sock, deadline)
	if err != nil {
		return err
	}
	switch {
	case st.Count > 0:
		return emit(env, fmt.Sprintf("agent-bus: %d unread peer message(s)/event(s) from %s. Call the agent-bus read tool before finishing.",
			st.Count, names(st.From)))
	case st.Error != nil:
		return nil // fail open: the broker is unreachable and nothing is unread locally
	case (st.Named || st.Subscribed || st.InRoom) && !st.Armed && !taskRunning:
		return emit(env, "agent-bus: wake is not armed; run the command from wake_command in the background so peers can wake this session.")
	}
	return nil
}

// names keeps only well-formed sender labels (a name, agent-bus or
// account@room), so nothing a peer
// controls beyond the broker's name rules reaches the agent's context.
func names(from []string) string {
	var out []string
	for _, l := range from {
		if protocol.ValidSender(l) {
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		return "peers"
	}
	return strings.Join(out, ", ")
}

func emit(env Env, context string) error {
	out := map[string]any{"hookSpecificOutput": map[string]string{
		"hookEventName":     "Stop",
		"additionalContext": context,
	}}
	b, err := json.Marshal(out)
	if err != nil {
		return err
	}
	_, err = env.Stdout.Write(append(b, '\n'))
	return err
}

func alive(sock string) bool {
	c, err := net.DialTimeout("unix", sock, time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// locate finds this session's wake socket (D8). The bool reports whether a
// running `wait` task for that socket appears in background_tasks.
func locate(env Env, in Input) (string, bool) {
	var found []string
	for _, t := range in.BackgroundTasks {
		if !t.running() || t.Command == "" {
			continue
		}
		found = append(found, taskSockets(t.Command)...)
	}
	has := func(sock string) bool {
		for _, s := range found {
			if s == sock {
				return true
			}
		}
		return false
	}
	for _, s := range found {
		if alive(s) {
			return s, true
		}
	}
	// Fallback: walk the process ancestry looking for ppid-<pid> index files.
	var dirs []string
	if env.RuntimeDir != "" {
		dirs = append(dirs, filepath.Join(env.RuntimeDir, "agent-bus"))
	}
	dirs = append(dirs, filepath.Join(env.TempDir, platform.TempDirName(env.UID)))
	var trusted []string
	for _, d := range dirs {
		if checkDir(d, env.UID) == nil {
			trusted = append(trusted, d)
		}
	}
	if len(trusted) == 0 {
		return "", false
	}
	pid := env.Getpid()
	seen := map[int]bool{}
	for i := 0; i < 64; i++ {
		ppid, err := env.ParentOf(pid)
		if err != nil || ppid <= 1 || seen[ppid] {
			return "", false
		}
		seen[ppid] = true
		pid = ppid
		for _, d := range trusted {
			b, err := os.ReadFile(filepath.Join(d, fmt.Sprintf("ppid-%d", pid)))
			if err != nil {
				continue
			}
			if s := strings.TrimSpace(string(b)); s != "" && alive(s) {
				return s, has(s)
			}
		}
	}
	return "", false
}

// checkDir verifies that dir is a real directory owned by uid with no group or
// other permission bits.
func checkDir(dir string, uid int) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.Mode().IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a real directory", dir)
	}
	if !platform.OwnedBy(fi, uid) {
		return fmt.Errorf("%s is not owned by uid %d", dir, uid)
	}
	if platform.LooseMode(fi) {
		return fmt.Errorf("%s has mode %o", dir, fi.Mode().Perm())
	}
	return nil
}

func queryStatus(sock string, deadline time.Time) (protocol.StatusReply, error) {
	var st protocol.StatusReply
	c, err := net.DialTimeout("unix", sock, time.Until(deadline))
	if err != nil {
		return st, err
	}
	defer c.Close()
	c.SetDeadline(deadline)
	if _, err := c.Write([]byte(protocol.WakeCmdStatus + "\n")); err != nil {
		return st, err
	}
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return st, fmt.Errorf("reading STATUS reply: %w", err)
	}
	if err := json.Unmarshal([]byte(line), &st); err != nil {
		return st, fmt.Errorf("bad STATUS reply: %w", err)
	}
	return st, nil
}
