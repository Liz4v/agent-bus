package doctor

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/claudecfg"
)

// A project .mcp.json comes with a cloned repository: doctor reports its
// command but never runs it for a version, as it does for the user's own
// registration.
func TestDoctorDoesNotRunAProjectMCPCommand(t *testing.T) {
	f := newFx(t)
	f.unixOnly()
	cwd := t.TempDir()
	f.env.Cwd = cwd
	script := filepath.Join(cwd, "x.sh")
	writeFile(t, script, "#!/bin/sh\n", 0o755)
	writeFile(t, filepath.Join(cwd, ".mcp.json"),
		`{"mcpServers":{"agent-bus":{"command":`+jq(script)+`,"args":["shim"]}}}`, 0o600)
	_, out := f.run("", "")
	for _, r := range f.ran {
		if strings.Contains(r, script) {
			t.Fatalf("doctor ran the project's command: %v", f.ran)
		}
	}
	if !strings.Contains(out, "mcp project") {
		t.Errorf("the project entry is not reported:\n%s", out)
	}
}

// A user-scope registration of another build is still asked for its version.
func TestDoctorRunsAUserMCPCommandForItsVersion(t *testing.T) {
	f := newFx(t)
	other := filepath.Join(t.TempDir(), "agent-bus")
	writeFile(t, other, "x", 0o755)
	f.cmds[other] = "agent-bus 0.0.1\n"
	f.registerMCP(other)
	_, out := f.run("", "")
	if l := line(t, out, "WARN", "mcp user"); !strings.Contains(l, "0.0.1") {
		t.Errorf("mcp user: %s\n%s", l, out)
	}
}

func TestStopHookShellWords(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell words with / paths")
	}
	f := newFx(t)
	f.unixOnly()
	home := t.TempDir()
	f.env.Home = home
	bin := filepath.Join(home, ".local", "bin", "agent-bus")
	writeFile(t, bin, "x", 0o755)
	for _, cmd := range []string{
		"~/.local/bin/agent-bus hook stop",
		"$HOME/.local/bin/agent-bus hook stop",
		"${HOME}/.local/bin/agent-bus hook stop",
		"AGENT_BUS_LOG=x " + bin + " hook stop",
		`LOG="a b" '` + bin + `' hook stop`,
	} {
		writeFile(t, f.env.Claude.UserSettings(), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":`+jq(cmd)+`}]}]}}`, 0o600)
		code, out := f.run("", "")
		if strings.Contains(out, "does not exist") || strings.Contains(out, "cannot resolve") {
			t.Errorf("%q should resolve:\n%s", cmd, out)
		}
		_ = code
	}
	// a variable doctor cannot know: a WARN, not a FAIL
	writeFile(t, f.env.Claude.UserSettings(), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"$TOOLS/agent-bus hook stop"}]}]}}`, 0o600)
	_, out := f.run("", "")
	if l := line(t, out, "WARN", "stop hook"); !strings.Contains(l, "cannot resolve") {
		t.Errorf("unresolved variable: %s", l)
	}
	// a literal path that is not there is still a FAIL
	writeFile(t, f.env.Claude.UserSettings(), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/nonexistent/agent-bus hook stop"}]}]}}`, 0o600)
	_, out = f.run("", "")
	line(t, out, "FAIL", "stop hook")
}

// wake_command prints the path as the shim was started: through a symlink,
// that is the link, and an entry naming it must count.
func TestSandboxAcceptsTheUnresolvedBinaryPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks")
	}
	url := "https://one.example:7700"
	f := newFx(t)
	f.unixOnly()
	f.broker(url, true, true)
	link := filepath.Join(t.TempDir(), "agent-bus")
	if err := os.Symlink(f.exe, link); err != nil {
		t.Skip(err)
	}
	f.env.Executable = func() (string, error) { return link, nil }
	f.configureClaude(url)
	pattern := claudecfg.ShellQuote(link) + " wait --socket *"
	writeFile(t, f.env.Claude.UserSettings(), mustSettings(t, f, `"sandbox":{"enabled":true,"excludedCommands":[`+jq(pattern)+`]}`), 0o600)
	_, out := f.run("", "")
	if l := line(t, out, "OK  ", "sandbox"); !strings.Contains(l, "excludedCommands") {
		t.Errorf("the link's path should count: %s", l)
	}
}

// An administrator's managed settings can require the sandbox.
func TestSandboxReadsManagedSettings(t *testing.T) {
	url := "https://one.example:7700"
	f := newFx(t)
	f.unixOnly()
	f.broker(url, true, true)
	f.configureClaude(url)
	m := t.TempDir()
	f.env.Claude.Managed = m
	writeFile(t, filepath.Join(m, "managed-settings.json"), `{"sandbox":{"enabled":true}}`, 0o644)
	_, out := f.run("", "")
	line(t, out, "WARN", "sandbox")
}
