// Package doctor is the read-only diagnosis behind `agent-bus doctor`. It
// looks at the binary, the broker file, the live broker, the wake directory
// and Claude Code's configuration, and reports one line per check with a fix
// under every WARN and FAIL. It writes nothing and never prints a credential.
// Everything it touches from the outside (I/O, directories, the process
// environment, other programs, the broker client) is injected through Env, so
// tests don't depend on the machine they run on, or on running inside Claude
// Code's Bash tool.
package doctor

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/claudecfg"
	"github.com/Liz4v/agent-bus/internal/client"
)

// Level is the severity of one check.
type Level int

const (
	OK Level = iota
	Warn
	Fail
)

func (l Level) String() string {
	switch l {
	case Warn:
		return "WARN"
	case Fail:
		return "FAIL"
	}
	return "OK  "
}

// Check is one line of the report.
type Check struct {
	Area  string
	Level Level
	Msg   string
	Fix   string
}

// Env is everything doctor needs from the outside world. The package never
// reads the process environment itself: it arrives through Getenv (CLAUDECODE),
// RuntimeDir (XDG_RUNTIME_DIR) and TempDir (TMPDIR).
type Env struct {
	Stdout io.Writer

	// ConfigDir is the broker file directory (brokerfile.Dir).
	ConfigDir string
	// Claude locates Claude Code's files; Cwd is the session's working directory.
	Claude claudecfg.Paths
	Cwd    string

	GOOS    string
	Version string // this build's version
	// Home is the user's home directory, where claude may be installed.
	Home string

	Executable func() (string, error)
	LookPath   func(string) (string, error)
	Getenv     func(string) string
	RuntimeDir string // $XDG_RUNTIME_DIR, "" when unset
	TempDir    string // the temp directory ($TMPDIR on Unix)
	UID        int

	// Exec starts other programs: `<agent-bus> version`, `claude --version` and
	// the plugin launcher's `--which`. Each call has a 5 s timeout.
	Exec claudecfg.Runner
	// NewClient builds the pinned broker client (client.New).
	NewClient func(client.Config) (*client.Client, error)
}

func (e *Env) getenv(key string) string {
	if e.Getenv == nil {
		return ""
	}
	return e.Getenv(key)
}

func (e *Env) printf(format string, a ...any) { fmt.Fprintf(e.Stdout, format, a...) }

// runCmd runs a program with the 5 s limit.
func (e *Env) runCmd(ctx context.Context, name string, args ...string) (string, error) {
	if e.Exec == nil {
		return "", fmt.Errorf("cannot run %s here", name)
	}
	ctx, cancel := context.WithTimeout(ctx, claudecfg.VersionTimeout)
	defer cancel()
	out, err := e.Exec(ctx, name, args...)
	return strings.TrimSpace(string(out)), err
}

// state is what the checks learn as they go.
type state struct {
	url    string // the resolved, normalised broker URL, "" when unresolved
	source string // where it came from, for the report
	file   brokerfile.File
	usable bool // the file is complete: pinned, with a credential
}

// Run prints the report and returns the exit code: 1 when any check FAILs,
// else 0. flagURL is --broker and envURL the process's AGENT_BUS_URL.
func (e *Env) Run(ctx context.Context, flagURL, envURL string) int {
	var checks []Check
	st := &state{}
	checks = append(checks, e.checkBinary(ctx)...)
	checks = append(checks, e.checkBroker(flagURL, envURL, st)...)
	checks = append(checks, e.checkLive(ctx, st)...)
	checks = append(checks, e.checkWake()...)
	checks = append(checks, e.claudeChecks(ctx, st)...)
	return e.report(checks)
}

func (e *Env) report(checks []Check) int {
	var nOK, nWarn, nFail int
	for _, c := range checks {
		e.printf("%s %s: %s\n", c.Level, c.Area, c.Msg)
		if c.Fix != "" && c.Level != OK {
			lines := strings.Split(c.Fix, "\n")
			e.printf("     fix: %s\n", lines[0])
			for _, l := range lines[1:] {
				e.printf("          %s\n", l)
			}
		}
		switch c.Level {
		case OK:
			nOK++
		case Warn:
			nWarn++
		default:
			nFail++
		}
	}
	e.printf("%d ok, %d warning(s), %d failure(s)\n", nOK, nWarn, nFail)
	if nFail > 0 {
		return 1
	}
	return 0
}
