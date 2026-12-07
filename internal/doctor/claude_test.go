package doctor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/claudecfg"
	"github.com/Liz4v/agent-bus/skills"
)

// registerMCP writes a user-scope agent-bus server into the fake ~/.claude.json.
func (f *fx) registerMCP(command string, args ...string) {
	f.t.Helper()
	srv := map[string]any{"type": "stdio", "command": command, "args": append([]string{"shim"}, args...)}
	b, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"agent-bus": srv}})
	writeFile(f.t, f.env.Claude.ClaudeJSON(), string(b), 0o600)
}

// setHook puts an exec-form agent-bus Stop hook into the user settings.
func (f *fx) setHook(command string) {
	f.t.Helper()
	out, _, err := claudecfg.ApplyStopHook(nil, command)
	if err != nil {
		f.t.Fatal(err)
	}
	writeFile(f.t, f.env.Claude.UserSettings(), string(out), 0o600)
}

func (f *fx) installSkills(version string, names ...string) {
	f.t.Helper()
	if len(names) == 0 {
		names = []string{"agent-bus"}
	}
	for _, n := range names {
		c, err := skills.Read(n)
		if err != nil {
			f.t.Fatal(err)
		}
		if _, err := claudecfg.InstallSkill(f.env.Claude.Skills(), n, c, version); err != nil {
			f.t.Fatal(err)
		}
	}
}

// unixOnly sets GOOS to linux on a Windows host, for the rows that exist only
// on Linux and macOS: the plugin (it starts sh) and the Bash sandbox.
func (f *fx) unixOnly() {
	if f.env.GOOS == "windows" {
		f.env.GOOS = "linux"
	}
}

// configureClaude is a complete setup: registration, hook, skills.
func (f *fx) configureClaude(url string) {
	f.t.Helper()
	f.registerMCP(f.exe, "--broker", url)
	f.setHook(f.exe)
	f.installSkills(f.env.Version)
	f.onPath["agent-bus"] = f.exe
}

// installPlugin records an install of the agent-bus plugin whose launcher
// exists on disk, and what `sh <launcher> --which` answers.
func (f *fx) installPlugin(which string, whichErr error) string {
	f.t.Helper()
	install := filepath.Join(tempDir(f.t), "agent-bus", "0.1.0")
	launcher := filepath.Join(install, "plugin", "agent-bus-launch")
	writeFile(f.t, launcher, "#!/bin/sh", 0o755)
	writeFile(f.t, filepath.Join(f.env.Claude.PluginsRoot(), "installed_plugins.json"),
		`{"version":2,"plugins":{"agent-bus@agent-bus":[{"scope":"user","installPath":`+jq(install)+`,"version":"0.1.0"}]}}`, 0o600)
	f.cmds["sh"] = which
	f.cmdErr["sh"] = whichErr
	return launcher
}

func TestClaudeSetupOnlyIsAllOK(t *testing.T) {
	f := newFx(t)
	f.unixOnly()
	f.configureClaude("https://one.example:7700")
	f.broker("https://one.example:7700", true, true)
	_, out := f.run("", "")
	for _, area := range []string{"mcp user", "stop hook", "skill agent-bus", "sandbox"} {
		line(t, out, "OK  ", area)
	}
	if strings.Contains(out, "WARN mcp") || strings.Contains(out, "FAIL mcp") {
		t.Errorf("unexpected problem:\n%s", out)
	}
}

func TestClaudeNothingConfigured(t *testing.T) {
	f := newFx(t)
	f.broker("https://one.example:7700", true, true)
	code, out := f.run("", "")
	if code != 1 {
		t.Errorf("exit %d", code)
	}
	line(t, out, "FAIL", "mcp")
	line(t, out, "WARN", "stop hook")
	line(t, out, "WARN", "skill agent-bus")
	if !strings.Contains(out, "agent-bus setup") {
		t.Errorf("fix should name setup:\n%s", out)
	}
}

func TestClaudePluginOnly(t *testing.T) {
	f := newFx(t)
	f.unixOnly()
	f.broker("https://one.example:7700", true, true)
	f.installPlugin("/home/u/.local/bin/agent-bus\n", nil)
	_, out := f.run("", "")
	if l := line(t, out, "OK  ", "plugin"); !strings.Contains(l, "/home/u/.local/bin/agent-bus") || !strings.Contains(l, "as far as the user and project settings show") {
		t.Errorf("plugin: %s", l)
	}
	line(t, out, "OK  ", "mcp")
	line(t, out, "OK  ", "stop hook")
	if l := line(t, out, "OK  ", "skill agent-bus"); !strings.Contains(l, "plugin carries it") {
		t.Errorf("skill: %s", l)
	}
	if got := strings.Join(f.ran, "|"); !strings.Contains(got, "sh ") || !strings.Contains(got, "--which") {
		t.Errorf("launcher not asked: %s", got)
	}
}

// TestClaudePluginCarriesHostmasterSkill: the plugin's root is the
// repository, so it carries both skills. Telling a hostmaster with the plugin
// to run install-skills --hostmaster would add a second copy.
func TestClaudePluginCarriesHostmasterSkill(t *testing.T) {
	url := "https://one.example:7700"
	f := newFx(t)
	f.unixOnly()
	f.broker(url, true, true)
	writeFile(t, hostFile(t, f, url), `{"url":"`+url+`","fingerprint":"SHA256:pinned","credential":"`+secret+`","account":"alice","hostmaster":true}`, 0o600)
	f.installPlugin("/home/u/.local/bin/agent-bus\n", nil)
	_, out := f.run("", "")
	if l := line(t, out, "OK  ", "skill "+skills.Hostmaster); !strings.Contains(l, "plugin carries it") {
		t.Errorf("hostmaster skill with the plugin: %s", l)
	}
}

func TestClaudePluginLauncherFindsNoBinary(t *testing.T) {
	f := newFx(t)
	f.unixOnly()
	f.broker("https://one.example:7700", true, true)
	f.installPlugin("", os.ErrNotExist)
	_, out := f.run("", "")
	if l := line(t, out, "WARN", "plugin"); !strings.Contains(l, "finds no agent-bus binary") {
		t.Errorf("plugin: %s", l)
	}
}

func TestClaudePluginDisabledDoesNotCount(t *testing.T) {
	f := newFx(t)
	f.unixOnly()
	f.broker("https://one.example:7700", true, true)
	f.installPlugin("/x/agent-bus", nil)
	writeFile(t, f.env.Claude.UserSettings(), `{"enabledPlugins":{"agent-bus@agent-bus":false}}`, 0o600)
	_, out := f.run("", "")
	if l := line(t, out, "OK  ", "plugin"); !strings.Contains(l, "disabled") {
		t.Errorf("plugin: %s", l)
	}
	line(t, out, "FAIL", "mcp")
}

func TestClaudeSetupAndPluginTogetherWarnsOfDuplicates(t *testing.T) {
	f := newFx(t)
	f.unixOnly()
	f.configureClaude("https://one.example:7700")
	f.broker("https://one.example:7700", true, true)
	f.installPlugin("/x/agent-bus", nil)
	_, out := f.run("", "")
	if l := line(t, out, "WARN", "mcp"); !strings.Contains(l, "both by setup and by the plugin") {
		t.Errorf("mcp: %s", l)
	}
	if l := line(t, out, "WARN", "stop hook"); !strings.Contains(l, "more than one") {
		t.Errorf("hook: %s", l)
	}
}

func TestClaudePluginOnWindowsWarns(t *testing.T) {
	f := newFx(t)
	f.env.GOOS = "windows"
	f.broker("https://one.example:7700", true, true)
	f.installPlugin("/x/agent-bus", nil)
	_, out := f.run("", "")
	if l := line(t, out, "WARN", "plugin"); !strings.Contains(l, "Linux and macOS only") || !strings.Contains(out, "agent-bus setup") {
		t.Errorf("plugin on windows: %s", l)
	}
	line(t, out, "FAIL", "mcp") // the plugin can't serve it there
}

func TestClaudePluginStateUnknown(t *testing.T) {
	f := newFx(t)
	f.broker("https://one.example:7700", true, true)
	writeFile(t, filepath.Join(f.env.Claude.PluginsRoot(), "installed_plugins.json"), `{"version":9}`, 0o600)
	_, out := f.run("", "")
	line(t, out, "WARN", "plugin")
	if strings.Contains(out, "FAIL mcp") {
		t.Errorf("an unknown plugin state must not fail the mcp row:\n%s", out)
	}
}

func TestClaudeMCPEntries(t *testing.T) {
	url := "https://one.example:7700"
	t.Run("missing command", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		f.registerMCP(filepath.Join(tempDir(t), "gone", "agent-bus"), "--broker", url)
		_, out := f.run("", "")
		if l := line(t, out, "FAIL", "mcp user"); !strings.Contains(l, "does not exist") {
			t.Error(l)
		}
	})
	t.Run("different version", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		other := filepath.Join(tempDir(t), "agent-bus")
		writeFile(t, other, "x", 0o755)
		f.cmds[other] = "agent-bus v0.0.5\n"
		f.registerMCP(other, "--broker", url)
		_, out := f.run("", "")
		if l := line(t, out, "WARN", "mcp user"); !strings.Contains(l, "v0.0.5") || !strings.Contains(l, "v1.0.0") {
			t.Error(l)
		}
	})
	t.Run("url differs", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		f.registerMCP(f.exe, "--broker", "https://elsewhere.example:7700")
		_, out := f.run("", "")
		if l := line(t, out, "WARN", "mcp user"); !strings.Contains(l, "elsewhere.example") || !strings.Contains(l, "one.example") {
			t.Error(l)
		}
	})
	t.Run("http url", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		f.registerMCP(f.exe, "--broker", "http://one.example:7700")
		code, out := f.run("", "")
		if l := line(t, out, "FAIL", "mcp user"); !strings.Contains(l, "http://") || code != 1 {
			t.Error(l)
		}
	})
	t.Run("no url relies on the default", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		f.registerMCP(f.exe)
		_, out := f.run("", "")
		line(t, out, "OK  ", "mcp user")
		if !strings.Contains(out, "single broker file") {
			t.Errorf("no default note:\n%s", out)
		}
	})
	t.Run("two scopes", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		f.registerMCP(f.exe, "--broker", url)
		writeFile(t, filepath.Join(f.cwd, ".mcp.json"), `{"mcpServers":{"agent-bus":{"command":`+jq(f.exe)+`,"args":["shim"]}}}`, 0o600)
		_, out := f.run("", "")
		if l := line(t, out, "WARN", "mcp"); !strings.Contains(l, "more than one scope") {
			t.Error(l)
		}
	})
}

func TestClaudeStopHook(t *testing.T) {
	url := "https://one.example:7700"
	t.Run("stale binary path", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		f.setHook(filepath.Join(tempDir(t), "gone", "agent-bus"))
		code, out := f.run("", "")
		if l := line(t, out, "FAIL", "stop hook"); !strings.Contains(l, "does not exist") || code != 1 {
			t.Error(l)
		}
	})
	t.Run("old shell form that still resolves", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		writeFile(t, f.env.Claude.UserSettings(), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":`+jq(`"`+f.exe+`" hook stop`)+`}]}]}}`, 0o600)
		_, out := f.run("", "")
		line(t, out, "OK  ", "stop hook")
	})
	t.Run("two entries", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		writeFile(t, f.env.Claude.UserSettings(), `{"hooks":{"Stop":[
		  {"hooks":[{"type":"command","command":`+jq(f.exe)+`,"args":["hook","stop"]}]},
		  {"hooks":[{"type":"command","command":`+jq(f.exe+" hook stop")+`}]}]}}`, 0o600)
		_, out := f.run("", "")
		if l := line(t, out, "WARN", "stop hook"); !strings.Contains(l, "more than one") {
			t.Error(l)
		}
	})
	t.Run("invalid settings", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		writeFile(t, f.env.Claude.UserSettings(), `{nope`, 0o600)
		_, out := f.run("", "")
		line(t, out, "WARN", "stop hook")
	})
}

func TestClaudeExecHookNeedsClaudeCode2_1_139(t *testing.T) {
	url := "https://one.example:7700"
	setup := func(version string) (*fx, string) {
		f := newFx(t)
		f.broker(url, true, true)
		f.setHook(f.exe)
		if version != "" {
			name := "claude"
			if f.env.GOOS == "windows" {
				name = "claude.exe" // the only form FindClaude accepts there
			}
			claude := filepath.Join(tempDir(t), name)
			writeFile(t, claude, "x", 0o755)
			f.onPath[name] = claude
			f.cmds[claude] = version + " (Claude Code)\n"
		}
		_, out := f.run("", "")
		return f, out
	}
	_, out := setup("2.1.100")
	if l := line(t, out, "FAIL", "stop hook"); !strings.Contains(l, "2.1.139") || !strings.Contains(l, "2.1.100") {
		t.Errorf("old: %s", l)
	}
	if !strings.Contains(out, "update Claude Code") {
		t.Errorf("no update fix:\n%s", out)
	}
	_, out = setup("2.1.139")
	if strings.Contains(out, "FAIL stop hook") {
		t.Errorf("2.1.139 should pass:\n%s", out)
	}
	_, out = setup("")
	if strings.Contains(out, "FAIL stop hook") || strings.Contains(out, "2.1.139") {
		t.Errorf("no CLI adds nothing:\n%s", out)
	}
}

func TestClaudeSkills(t *testing.T) {
	url := "https://one.example:7700"
	t.Run("stamped by an older build", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		f.installSkills("v0.0.1")
		_, out := f.run("", "")
		if l := line(t, out, "WARN", "skill agent-bus"); !strings.Contains(l, "v0.0.1") || !strings.Contains(out, "install-skills") {
			t.Error(l)
		}
	})
	t.Run("developer link", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		target := filepath.Join(tempDir(t), "skills", "agent-bus")
		writeFile(t, filepath.Join(target, "SKILL.md"), "dev", 0o644)
		if err := os.MkdirAll(f.env.Claude.Skills(), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(f.env.Claude.Skills(), "agent-bus")); err != nil {
			t.Skip("symlinks unavailable:", err)
		}
		_, out := f.run("", "")
		if l := line(t, out, "OK  ", "skill agent-bus"); !strings.Contains(l, "developer link") {
			t.Error(l)
		}
	})
	t.Run("foreign directory", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		writeFile(t, filepath.Join(f.env.Claude.Skills(), "agent-bus", "SKILL.md"), "mine", 0o644)
		_, out := f.run("", "")
		if l := line(t, out, "WARN", "skill agent-bus"); !strings.Contains(l, "not written by agent-bus") {
			t.Error(l)
		}
	})
	t.Run("hostmaster skill is only checked for a hostmaster", func(t *testing.T) {
		f := newFx(t)
		f.broker(url, true, true)
		f.installSkills(f.env.Version)
		_, out := f.run("", "")
		if strings.Contains(out, "skill "+skills.Hostmaster) {
			t.Errorf("hostmaster skill checked for an ordinary account:\n%s", out)
		}
		// mark the file as the hostmaster's
		writeFile(t, hostFile(t, f, url), `{"url":"`+url+`","fingerprint":"SHA256:pinned","credential":"`+secret+`","account":"alice","hostmaster":true}`, 0o600)
		_, out = f.run("", "")
		if l := line(t, out, "WARN", "skill "+skills.Hostmaster); !strings.Contains(l, "hostmaster skill is not installed") {
			t.Error(l)
		}
		f.installSkills(f.env.Version, skills.Hostmaster)
		_, out = f.run("", "")
		line(t, out, "OK  ", "skill "+skills.Hostmaster)
	})
}

func hostFile(t *testing.T, f *fx, url string) string {
	t.Helper()
	rel, err := brokerfile.PathFor(url)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(f.cfgDir, rel)
}

func TestClaudeSandbox(t *testing.T) {
	url := "https://one.example:7700"
	f := newFx(t)
	f.unixOnly()
	f.broker(url, true, true)
	f.configureClaude(url)
	writeFile(t, f.env.Claude.UserSettings(), mustSettings(t, f, `"sandbox":{"enabled":true}`), 0o600)
	_, out := f.run("", "")
	l := line(t, out, "WARN", "sandbox")
	if !strings.Contains(l, "blocks") {
		t.Errorf("sandbox: %s", l)
	}
	// quoted as doctor quotes it (a Windows temp path needs quotes)
	pattern := claudecfg.ShellQuote(f.exe) + " wait --socket *"
	if !strings.Contains(out, "excludedCommands") || !strings.Contains(out, strings.Trim(jq(pattern), `"`)) || !strings.Contains(out, "user settings") {
		t.Errorf("fix text:\n%s", out)
	}

	writeFile(t, f.env.Claude.UserSettings(), mustSettings(t, f, `"sandbox":{"enabled":true,"excludedCommands":[`+jq(pattern)+`]}`), 0o600)
	_, out = f.run("", "")
	if l := line(t, out, "OK  ", "sandbox"); !strings.Contains(l, "excludedCommands") {
		t.Errorf("allowed: %s", l)
	}

	// run from inside the sandbox, its TMPDIR is not the shim's, but the
	// settings-only allowances are still judged
	f.vars["SANDBOX_RUNTIME"] = "1"
	_, out = f.run("", "")
	if l := line(t, out, "OK  ", "sandbox"); !strings.Contains(l, "excludedCommands") {
		t.Errorf("excludedCommands inside the sandbox: %s", l)
	}
	writeFile(t, f.env.Claude.UserSettings(), mustSettings(t, f, `"sandbox":{"enabled":true,"network":{"allowAllUnixSockets":true}}`), 0o600)
	_, out = f.run("", "")
	if l := line(t, out, "OK  ", "sandbox"); !strings.Contains(l, "allowAllUnixSockets") {
		t.Errorf("allowAllUnixSockets inside the sandbox: %s", l)
	}
	writeFile(t, f.env.Claude.UserSettings(), mustSettings(t, f, `"sandbox":{"enabled":true}`), 0o600)
	_, out = f.run("", "")
	if l := line(t, out, "WARN", "sandbox"); !strings.Contains(l, "blocks") || !strings.Contains(out, "excludedCommands") {
		t.Errorf("blocked inside the sandbox: %s\n%s", l, out)
	}
	f.vars["SANDBOX_RUNTIME"] = ""

	f.env.GOOS = "windows"
	_, out = f.run("", "")
	if strings.Contains(out, "sandbox:") {
		t.Errorf("sandbox row on Windows:\n%s", out)
	}
}

// TestClaudeSandboxDarwinInsideTheSandbox: on macOS only the allowUnixSockets
// judgement and fix depend on the wake directory, which the sandbox hides.
func TestClaudeSandboxDarwinInsideTheSandbox(t *testing.T) {
	url := "https://one.example:7700"
	f := newFx(t)
	f.env.GOOS = "darwin"
	f.broker(url, true, true)
	f.configureClaude(url)
	f.env.TempDir = "/tmp/claude"
	f.vars["SANDBOX_RUNTIME"] = "1"

	writeFile(t, f.env.Claude.UserSettings(), mustSettings(t, f, `"sandbox":{"enabled":true}`), 0o600)
	_, out := f.run("", "")
	l := line(t, out, "WARN", "sandbox")
	if !strings.Contains(l, "blocks") || strings.Contains(l, "unless") {
		t.Errorf("blocked: %s", l)
	}
	fixLine := ""
	for _, ln := range strings.Split(out, "\n") {
		if strings.Contains(ln, "allowUnixSockets") {
			fixLine = ln
		}
	}
	if strings.Contains(fixLine, "/tmp/claude") || !strings.Contains(fixLine, "<the shim's wake directory>") || !strings.Contains(fixLine, "in a terminal for the path") {
		t.Errorf("allowUnixSockets fix names the sandbox's TMPDIR:\n%s", out)
	}

	// an entry that covers the guessed directory proves nothing
	writeFile(t, f.env.Claude.UserSettings(), mustSettings(t, f, `"sandbox":{"enabled":true,"network":{"allowUnixSockets":["/tmp"]}}`), 0o600)
	_, out = f.run("", "")
	if l := line(t, out, "WARN", "sandbox"); !strings.Contains(l, "can't be seen") || !strings.Contains(out, "in a terminal") {
		t.Errorf("allowUnixSockets covering the guess: %s", l)
	}

	// an entry that misses the guessed directory may still cover the shim's
	writeFile(t, f.env.Claude.UserSettings(), mustSettings(t, f, `"sandbox":{"enabled":true,"network":{"allowUnixSockets":["/elsewhere"]}}`), 0o600)
	_, out = f.run("", "")
	if l := line(t, out, "WARN", "sandbox"); !strings.Contains(l, "blocks") || !strings.Contains(l, "unless one of the allowUnixSockets entries") {
		t.Errorf("allowUnixSockets missing the guess: %s", l)
	}
}

// jq is s as a JSON string, for paths spliced into JSON (Windows backslashes).
func jq(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// mustSettings builds user settings holding the agent-bus hook plus extra keys.
func mustSettings(t *testing.T, f *fx, extra string) string {
	t.Helper()
	hook, _, err := claudecfg.ApplyStopHook(nil, f.exe)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.TrimSpace(string(hook))
	return strings.TrimSuffix(s, "}") + "," + extra + "}"
}
