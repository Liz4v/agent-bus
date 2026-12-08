package enroll

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/claudecfg"
	"github.com/Liz4v/agent-bus/skills"
)

const (
	setupURL    = "https://one.example:7700"
	setupSecret = "SETUP-CREDENTIAL-SECRET"
	envSecret   = "ENV-VALUE-MUST-NOT-APPEAR"
)

// setupFx is an Env over temp directories with a fake claude CLI that edits
// the fake .claude.json the way the real one does.
type setupFx struct {
	t       *testing.T
	env     *Env
	out     *bytes.Buffer
	errOut  *bytes.Buffer
	cfgDir  string // broker files
	claude  string // Claude Code config dir
	cwd     string
	exe     string
	calls   []string // claude invocations, space-joined
	version string   // what `claude --version` prints ("" = the CLI is missing)
	failAdd error
}

func newSetupFx(t *testing.T, input string) *setupFx {
	t.Helper()
	base := tempDir(t)
	f := &setupFx{t: t, out: &bytes.Buffer{}, errOut: &bytes.Buffer{}, version: "2.1.200"}
	f.cfgDir = filepath.Join(base, "agent-bus")
	f.claude = filepath.Join(base, "claude")
	f.cwd = filepath.Join(base, "project")
	if err := os.MkdirAll(f.cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", f.claude)
	t.Setenv("CLAUDE_CODE_PLUGIN_CACHE_DIR", "")
	f.exe = filepath.Join(base, "bin", "agent-bus")
	mustWrite(t, f.exe, "binary", 0o755)
	claudeName := "claude"
	if runtime.GOOS == "windows" {
		claudeName = "claude.exe" // the only form FindClaude accepts there
	}
	claudeBin := filepath.Join(base, "bin", claudeName)
	mustWrite(t, claudeBin, "cli", 0o755)
	paths, err := claudecfg.NewPaths()
	if err != nil {
		t.Fatal(err)
	}
	f.env = &Env{
		Stdin: strings.NewReader(input), Stdout: f.out, Stderr: f.errOut,
		IsTTY: func() bool { return true }, ConfigDir: f.cfgDir, Version: "v1.0.0",
		Claude: paths, Cwd: f.cwd, Home: base, GOOS: runtime.GOOS,
		Executable: func() (string, error) { return f.exe, nil },
		LookPath: func(name string) (string, error) {
			switch name {
			case claudeName:
				if f.version != "" {
					return claudeBin, nil
				}
			case "agent-bus":
				return f.exe, nil
			}
			return "", errors.New("not found")
		},
		Now:  func() time.Time { return time.Date(2026, 12, 4, 9, 8, 7, 0, time.UTC) },
		Exec: f.fakeClaude,
	}
	return f
}

// written is f.exe as setup writes it into the settings: with forward slashes
// on Windows.
func (f *setupFx) written() string {
	if f.env.GOOS == "windows" {
		return filepath.ToSlash(f.exe)
	}
	return f.exe
}

func mustWrite(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// fakeClaude stands in for the claude CLI: --version, mcp remove, mcp add-json.
func (f *setupFx) fakeClaude(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	cj := f.env.Claude.ClaudeJSON()
	read := func() map[string]any {
		m := map[string]any{}
		if b, err := os.ReadFile(cj); err == nil {
			_ = json.Unmarshal(b, &m)
		}
		if _, ok := m["mcpServers"].(map[string]any); !ok {
			m["mcpServers"] = map[string]any{}
		}
		return m
	}
	write := func(m map[string]any) {
		b, _ := json.Marshal(m)
		mustWrite(f.t, cj, string(b), 0o600)
	}
	switch {
	case len(args) == 1 && args[0] == "--version":
		return []byte(f.version + " (Claude Code)\n"), nil
	case len(args) >= 2 && args[0] == "mcp" && args[1] == "remove":
		m := read()
		delete(m["mcpServers"].(map[string]any), args[2])
		write(m)
		return nil, nil
	case len(args) >= 2 && args[0] == "mcp" && args[1] == "add-json":
		if f.failAdd != nil {
			return []byte("add failed"), f.failAdd
		}
		var srv map[string]any
		if err := json.Unmarshal([]byte(args[5]), &srv); err != nil {
			return []byte("bad json"), err
		}
		m := read()
		m["mcpServers"].(map[string]any)[args[4]] = srv
		write(m)
		return nil, nil
	}
	return nil, errors.New("unexpected claude call: " + strings.Join(args, " "))
}

func (f *setupFx) mcpCalls() []string {
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, "mcp ") {
			out = append(out, c)
		}
	}
	return out
}

func (f *setupFx) broker(url string, pin, cred, hostmaster bool) {
	f.t.Helper()
	bf := brokerfile.File{URL: url, Account: "alice", Hostmaster: hostmaster}
	if pin {
		bf.Fingerprint = "SHA256:pinned"
	}
	if cred {
		bf.Credential = setupSecret
	}
	if err := brokerfile.Save(f.cfgDir, bf); err != nil {
		f.t.Fatal(err)
	}
}

// stdin replaces the scripted input (the Env keeps its reader between prompts).
func (f *setupFx) stdin(input string) {
	f.env.Stdin = strings.NewReader(input)
	f.env.br = nil
}

func (f *setupFx) setup() error { return f.env.Setup(context.Background(), "", "") }

func (f *setupFx) allOutput() string { return f.out.String() + f.errOut.String() }

func (f *setupFx) settings() string {
	b, _ := os.ReadFile(f.env.Claude.UserSettings())
	return string(b)
}

func (f *setupFx) registered() claudecfg.Server {
	f.t.Helper()
	regs, err := claudecfg.Registrations(f.env.Claude.ClaudeJSON(), f.cwd)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, r := range regs {
		if r.Scope == claudecfg.ScopeUser && r.Name == "agent-bus" {
			return r.Server
		}
	}
	f.t.Fatal("no user-scope agent-bus entry")
	return claudecfg.Server{}
}

func (f *setupFx) claudeJSON(content string) {
	f.t.Helper()
	mustWrite(f.t, f.env.Claude.ClaudeJSON(), content, 0o600)
}

func TestSetupNeedsATerminal(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.broker(setupURL, true, true, false)
	f.env.IsTTY = func() bool { return false }
	if err := f.setup(); err == nil || !strings.Contains(err.Error(), "human-only") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(f.claude); err == nil {
		t.Error("a refused setup wrote files")
	}
	if len(f.calls) != 0 {
		t.Errorf("claude was called: %v", f.calls)
	}
}

func TestSetupRefusalsNameTheNextCommand(t *testing.T) {
	cases := []struct {
		name  string
		setup func(f *setupFx)
		want  []string
	}{
		{"no broker file", func(f *setupFx) {}, []string{"no broker is set up", "invite"}},
		{"several", func(f *setupFx) {
			f.broker(setupURL, true, true, false)
			f.broker("https://two.example:7700", true, true, false)
		}, []string{"one.example", "two.example", "--broker"}},
		{"unpinned", func(f *setupFx) { f.broker(setupURL, false, false, false) }, []string{"not pinned", "agent-bus pin --broker " + setupURL}},
		{"no credential", func(f *setupFx) { f.broker(setupURL, true, false, false) }, []string{"no account", "agent-bus register --broker " + setupURL}},
	}
	for _, c := range cases {
		f := newSetupFx(t, "yes\n")
		c.setup(f)
		err := f.setup()
		if err == nil {
			t.Errorf("%s: no refusal", c.name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q lacks %q", c.name, err, w)
			}
		}
		var pe *PartialError
		if errors.As(err, &pe) || errors.Is(err, ErrDeclined) {
			t.Errorf("%s: a refusal must not be partial or declined: %v", c.name, err)
		}
		if _, statErr := os.Stat(f.claude); statErr == nil || len(f.calls) != 0 {
			t.Errorf("%s: changed something", c.name)
		}
	}
}

func TestSetupDeclineChangesNothing(t *testing.T) {
	f := newSetupFx(t, "no\n")
	f.broker(setupURL, true, true, false)
	if err := f.setup(); !errors.Is(err, ErrDeclined) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(f.env.Claude.UserSettings()); err == nil {
		t.Error("settings written")
	}
	if _, err := os.Stat(filepath.Join(f.claude, "skills")); err == nil {
		t.Error("skills written")
	}
	if len(f.mcpCalls()) != 0 {
		t.Errorf("claude mcp called: %v", f.calls)
	}
	if !strings.Contains(f.out.String(), "Type yes to continue") {
		t.Error("no confirmation was asked")
	}
}

func TestSetupSucceedsAndIsIdempotent(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.broker(setupURL, true, true, false)
	f.stdin("yes\n")
	if err := f.setup(); err != nil {
		t.Fatalf("setup: %v\n%s", err, f.allOutput())
	}
	srv := f.registered()
	if srv.Command != f.written() || strings.Join(srv.Args, " ") != "shim --broker "+setupURL {
		t.Errorf("registered %+v", srv)
	}
	calls := f.mcpCalls()
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "mcp add-json --scope user agent-bus {") {
		t.Errorf("claude mcp calls: %v", calls)
	}
	hooks, err := claudecfg.FindStopHooks([]byte(f.settings()))
	if err != nil || len(hooks) != 1 || hooks[0].Command != f.written() || !hooks[0].Exec {
		t.Errorf("hooks %+v %v\n%s", hooks, err, f.settings())
	}
	for _, n := range []string{"agent-bus"} {
		if info := claudecfg.InspectSkill(f.env.Claude.Skills(), n); info.Status != claudecfg.SkillOurs || info.Version != "v1.0.0" {
			t.Errorf("skill %s: %+v", n, info)
		}
	}
	if _, err := os.Stat(filepath.Join(f.env.Claude.Skills(), skills.Hostmaster)); err == nil {
		t.Error("the hostmaster skill was written for an ordinary account")
	}
	if strings.Contains(f.allOutput(), setupSecret) {
		t.Fatal("credential printed")
	}

	// a second run: nothing to change, no prompt, no backup, no mcp calls
	f.calls = nil
	f.out.Reset()
	f.stdin("") // any prompt would fail
	if err := f.setup(); err != nil {
		t.Fatalf("second run: %v\n%s", err, f.allOutput())
	}
	if len(f.mcpCalls()) != 0 {
		t.Errorf("second run called claude mcp: %v", f.calls)
	}
	if !strings.Contains(f.out.String(), "already set up") {
		t.Errorf("output: %s", f.out.String())
	}
	matches, _ := filepath.Glob(f.env.Claude.UserSettings() + ".agent-bus-backup-*")
	if len(matches) != 0 {
		t.Errorf("backups: %v", matches)
	}
}

func TestSetupDefaultBrokerNoteGoesToStderr(t *testing.T) {
	f := newSetupFx(t, "no\n")
	f.broker(setupURL, true, true, false)
	_ = f.setup()
	if !strings.Contains(f.errOut.String(), "using broker "+setupURL) {
		t.Errorf("stderr: %q", f.errOut.String())
	}
	f2 := newSetupFx(t, "no\n")
	f2.broker(setupURL, true, true, false)
	f2.broker("https://two.example:7700", true, true, false)
	_ = f2.env.Setup(context.Background(), setupURL, "")
	if strings.Contains(f2.errOut.String(), "using broker") {
		t.Errorf("an explicit --broker needs no note: %q", f2.errOut.String())
	}
}

// An old entry with env values is not handed to the claude CLI: add-json takes
// the whole entry as an argument, which other local users can read in the
// process list. Setup leaves it alone and prints the commands.
func TestSetupDoesNotPutEnvValuesInTheCLIArguments(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.broker(setupURL, true, true, false)
	f.claudeJSON(`{"mcpServers":{"agent-bus":{"type":"stdio","command":"/old/agent-bus","args":["shim","--broker","https://old.example:7700"],"env":{"AGENT_BUS_URL":"https://old.example:7700","EXTRA_TOKEN":"` + envSecret + `"}}}}`)
	err := f.setup()
	var pe *PartialError
	if !errors.As(err, &pe) || len(pe.Failures) != 1 || pe.Failures[0].Step != "MCP server" {
		t.Fatalf("err = %v\n%s", err, f.allOutput())
	}
	if calls := f.mcpCalls(); len(calls) != 0 {
		t.Errorf("the claude CLI was run: %v", calls)
	}
	if srv := f.registered(); srv.Command != "/old/agent-bus" {
		t.Errorf("the old entry was changed: %+v", srv)
	}
	out := f.allOutput()
	if strings.Contains(out, envSecret) {
		t.Fatalf("an env value was printed:\n%s", out)
	}
	if !strings.Contains(out, "EXTRA_TOKEN") || !strings.Contains(out, "/old/agent-bus") || !strings.Contains(out, "claude mcp remove agent-bus --scope user") {
		t.Errorf("the plan and the manual commands should name the env and the old command:\n%s", out)
	}
}

func TestSetupWithoutTheCLIPreviewsManualRegistration(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "add"
		if existing {
			name = "replace"
		}
		t.Run(name, func(t *testing.T) {
			f := newSetupFx(t, "no\n")
			f.version = "" // no claude on PATH
			f.broker(setupURL, true, true, false)
			if existing {
				f.claudeJSON(`{"mcpServers":{"agent-bus":{"command":"/old/agent-bus","args":["shim"]}}}`)
			}
			if err := f.setup(); !errors.Is(err, ErrDeclined) {
				t.Fatalf("err = %v\n%s", err, f.allOutput())
			}
			plan, _, prompted := strings.Cut(f.out.String(), "Apply these changes?")
			if !prompted {
				t.Fatalf("no confirmation prompt:\n%s", f.out.String())
			}
			const want = "MCP server:  claude was not found; setup will print what to run manually"
			if !strings.Contains(plan, want) {
				t.Errorf("expected %q before confirmation:\n%s", want, plan)
			}
		})
	}
}

func TestSetupWithoutTheCLIPrintsTheManualCommand(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.version = "" // no claude on PATH
	f.broker(setupURL, true, true, false)
	f.claudeJSON(`{"mcpServers":{"agent-bus":{"command":"/old/agent-bus","args":["shim"],"env":{"EXTRA_TOKEN":"` + envSecret + `"}}}}`)
	err := f.setup()
	var pe *PartialError
	if !errors.As(err, &pe) || len(pe.Failures) != 1 || pe.Failures[0].Step != "MCP server" {
		t.Fatalf("err = %v", err)
	}
	out := f.allOutput()
	// The whole line, quoted for the OS: the plan no longer shows the command.
	if manual := claudecfg.ManualAddCommand(f.env.GOOS, f.written(), setupURL); !strings.Contains(out, manual) {
		t.Errorf("no manual command %q:\n%s", manual, out)
	}
	if strings.Contains(pe.Failures[0].Fix, "{") {
		t.Errorf("JSON in the manual command: %s", pe.Failures[0].Fix)
	}
	if !strings.Contains(out, "claude mcp remove agent-bus --scope user") || !strings.Contains(out, "EXTRA_TOKEN") {
		t.Errorf("the replace and the env names are missing:\n%s", out)
	}
	if strings.Contains(out, envSecret) {
		t.Fatalf("an env value was printed:\n%s", out)
	}
	// the other steps were done, and the hook carries the version note
	if hooks, _ := claudecfg.FindStopHooks([]byte(f.settings())); len(hooks) != 1 {
		t.Errorf("hook not written: %s", f.settings())
	}
	if claudecfg.InspectSkill(f.env.Claude.Skills(), "agent-bus").Status != claudecfg.SkillOurs {
		t.Error("skill not written")
	}
	// the version is unknown: the shell form, which every version runs
	hooks, _ := claudecfg.FindStopHooks([]byte(f.settings()))
	if len(hooks) != 1 || hooks[0].Exec || !strings.Contains(f.settings(), "hook stop") || strings.Contains(f.settings(), `"args"`) {
		t.Errorf("an unknown Claude Code version should get the shell form: %s", f.settings())
	}
	if !strings.Contains(out, "shell form") {
		t.Errorf("the plan should say why:\n%s", out)
	}
}

// With no readable version an existing handler stays as it is, exec form too.
func TestSetupKeepsAnExistingHookWhenTheVersionIsUnknown(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.version = ""
	f.broker(setupURL, true, true, false)
	existing := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"agent-bus hook stop"}]}]}}`
	mustWrite(t, f.env.Claude.UserSettings(), existing, 0o600)
	_ = f.setup()
	if f.settings() != existing {
		t.Errorf("the existing hook was rewritten: %s", f.settings())
	}
}

func TestSetupRefusesTheExecHookOnAnOldClaudeCode(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.version = "2.1.100"
	f.broker(setupURL, true, true, false)
	existing := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"agent-bus hook stop"}]}]}}`
	mustWrite(t, f.env.Claude.UserSettings(), existing, 0o600)
	err := f.setup()
	var pe *PartialError
	if !errors.As(err, &pe) || len(pe.Failures) != 1 || pe.Failures[0].Step != "Stop hook" {
		t.Fatalf("err = %v\n%s", err, f.allOutput())
	}
	if !strings.Contains(pe.Failures[0].Fix, "update Claude Code to "+claudecfg.ExecHooksMin) {
		t.Errorf("fix: %s", pe.Failures[0].Fix)
	}
	if out := f.allOutput(); !strings.Contains(out, "Stop hook:   not changed") || strings.Contains(out, "Stop hook:   updated") {
		t.Errorf("the plan promised a change that does not run:\n%s", out)
	}
	if f.settings() != existing {
		t.Errorf("the existing hook was touched: %s", f.settings())
	}
	if matches, _ := filepath.Glob(f.env.Claude.UserSettings() + ".agent-bus-backup-*"); len(matches) != 0 {
		t.Error("a backup was made for an untouched file")
	}
	if f.registered().Command != f.written() || claudecfg.InspectSkill(f.env.Claude.Skills(), "agent-bus").Status != claudecfg.SkillOurs {
		t.Error("the MCP and skills steps should still be done")
	}
}

func TestSetupLeavesInvalidSettingsAlone(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.broker(setupURL, true, true, false)
	mustWrite(t, f.env.Claude.UserSettings(), `{"hooks": nope`, 0o600)
	err := f.setup()
	var pe *PartialError
	if !errors.As(err, &pe) || pe.Failures[0].Step != "Stop hook" {
		t.Fatalf("err = %v", err)
	}
	if f.settings() != `{"hooks": nope` {
		t.Error("the broken settings file was changed")
	}
	if !strings.Contains(f.allOutput(), `"args": ["hook", "stop"]`) {
		t.Errorf("no snippet printed:\n%s", f.allOutput())
	}
	if f.registered().Command != f.written() {
		t.Error("the MCP step should still run")
	}
}

func TestSetupReportsAFailedMCPAdd(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.broker(setupURL, true, true, false)
	f.failAdd = errors.New("exit status 1")
	err := f.setup()
	var pe *PartialError
	if !errors.As(err, &pe) || pe.Failures[0].Step != "MCP server" || !strings.Contains(pe.Failures[0].Fix, "claude mcp add --scope user agent-bus") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(pe.Failures[0].Err.Error(), "add failed") {
		t.Errorf("the CLI's message is lost: %v", pe.Failures[0].Err)
	}
}

// A failed add after a successful remove: the old entry is gone, and the fix
// must not start with a remove that now fails.
func TestSetupFixAfterRemoveNamesNoRemove(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.broker(setupURL, true, true, false)
	f.claudeJSON(`{"mcpServers":{"agent-bus":{"type":"stdio","command":"/old/agent-bus","args":["shim"]}}}`)
	f.failAdd = errors.New("exit status 1")
	err := f.setup()
	var pe *PartialError
	if !errors.As(err, &pe) || len(pe.Failures) != 1 {
		t.Fatalf("err = %v", err)
	}
	fix := pe.Failures[0].Fix
	if strings.Contains(fix, "mcp remove") || !strings.Contains(fix, "already removed") || !strings.Contains(fix, "claude mcp add --scope user agent-bus") {
		t.Errorf("fix: %s", fix)
	}
}

func TestSetupPluginClash(t *testing.T) {
	install := func(f *setupFx, content string) {
		mustWrite(t, filepath.Join(f.env.Claude.PluginsRoot(), "installed_plugins.json"), content, 0o600)
	}
	// installed, declined
	f := newSetupFx(t, "no\n")
	f.broker(setupURL, true, true, false)
	install(f, `{"version":2,"plugins":{"agent-bus@agent-bus":[{"scope":"user","installPath":"/x","version":"0.1.0"}]}}`)
	if err := f.setup(); !errors.Is(err, ErrDeclined) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(f.out.String(), "/plugin uninstall agent-bus@agent-bus") || !strings.Contains(f.out.String(), "two shims") {
		t.Errorf("output:\n%s", f.out.String())
	}
	if len(f.mcpCalls()) != 0 || f.settings() != "" {
		t.Error("something changed after a decline")
	}
	// installed, accepted: two prompts
	f = newSetupFx(t, "yes\nyes\n")
	f.broker(setupURL, true, true, false)
	install(f, `{"version":2,"plugins":{"agent-bus@agent-bus":[{"scope":"user","installPath":"/x","version":"0.1.0"}]}}`)
	if err := f.setup(); err != nil {
		t.Fatalf("%v\n%s", err, f.allOutput())
	}
	// state unknown asks the same question
	f = newSetupFx(t, "no\n")
	f.broker(setupURL, true, true, false)
	install(f, `{"version":9}`)
	if err := f.setup(); !errors.Is(err, ErrDeclined) {
		t.Fatalf("unknown: %v", err)
	}
	if !strings.Contains(f.out.String(), "Could not tell whether the agent-bus plugin is installed") || !strings.Contains(f.out.String(), "Continue anyway?") {
		t.Errorf("output:\n%s", f.out.String())
	}
}

func TestSetupHostmasterFileAddsTheHostmasterSkill(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.broker(setupURL, true, true, true)
	if err := f.setup(); err != nil {
		t.Fatalf("%v\n%s", err, f.allOutput())
	}
	if claudecfg.InspectSkill(f.env.Claude.Skills(), skills.Hostmaster).Status != claudecfg.SkillOurs {
		t.Error("the hostmaster skill was not written")
	}
}

func TestSetupReportsOtherScopesAndLeavesSkillLinksAlone(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.broker(setupURL, true, true, false)
	mustWrite(t, filepath.Join(f.cwd, ".mcp.json"), `{"mcpServers":{"agent-bus":{"command":"agent-bus","args":["shim"]}}}`, 0o600)
	checkout := filepath.Join(tempDir(t), "agent-bus")
	mustWrite(t, filepath.Join(checkout, "SKILL.md"), "dev", 0o644)
	if err := os.MkdirAll(f.env.Claude.Skills(), 0o755); err != nil {
		t.Fatal(err)
	}
	linked := os.Symlink(checkout, filepath.Join(f.env.Claude.Skills(), "agent-bus")) == nil
	if err := f.setup(); err != nil {
		t.Fatalf("%v\n%s", err, f.allOutput())
	}
	out := f.out.String()
	if !strings.Contains(out, "project-scope agent-bus entry") || !strings.Contains(out, "not changed by setup") {
		t.Errorf("other scope not reported:\n%s", out)
	}
	if b, _ := os.ReadFile(filepath.Join(f.cwd, ".mcp.json")); !strings.Contains(string(b), `"command":"agent-bus"`) {
		t.Error(".mcp.json was changed")
	}
	if linked {
		if !strings.Contains(out, "developer link") {
			t.Errorf("link not reported:\n%s", out)
		}
		if b, _ := os.ReadFile(filepath.Join(checkout, "SKILL.md")); string(b) != "dev" {
			t.Error("the developer's checkout was overwritten")
		}
	}
}

func TestSetupWritesThePATHEntryForTheBinary(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.broker(setupURL, true, true, false)
	real := filepath.Join(tempDir(t), "store", "agent-bus-1.0", "agent-bus")
	mustWrite(t, real, "binary", 0o755)
	link := filepath.Join(tempDir(t), "profile", "agent-bus")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	f.env.Executable = func() (string, error) { return real, nil }
	base := f.env.LookPath
	f.env.LookPath = func(n string) (string, error) {
		if n == "agent-bus" {
			return link, nil
		}
		return base(n)
	}
	if err := f.setup(); err != nil {
		t.Fatal(err)
	}
	want := link
	if f.env.GOOS == "windows" {
		want = filepath.ToSlash(link) // setup writes forward slashes there
	}
	if got := f.registered().Command; got != want {
		t.Errorf("command = %q, want the PATH entry %q", got, want)
	}
}

func TestSetupRemoveNothingToRemove(t *testing.T) {
	f := newSetupFx(t, "")
	if err := f.env.SetupRemove(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.out.String(), "Nothing to remove") {
		t.Errorf("output: %s", f.out.String())
	}
	if len(f.calls) != 0 {
		t.Errorf("claude called: %v", f.calls)
	}
}

func TestSetupRemoveNeedsATerminal(t *testing.T) {
	f := newSetupFx(t, "yes\n")
	f.env.IsTTY = func() bool { return false }
	if err := f.env.SetupRemove(context.Background()); err == nil || !strings.Contains(err.Error(), "human-only") {
		t.Fatalf("err = %v", err)
	}
}

// installEverything runs a successful setup and gives the fixture a foreign
// skill, another hook and another MCP server to be left alone.
func (f *setupFx) installEverything() {
	f.t.Helper()
	f.broker(setupURL, true, true, true)
	f.stdin("yes\n")
	if err := f.setup(); err != nil {
		f.t.Fatalf("setup: %v\n%s", err, f.allOutput())
	}
	f.out.Reset()
	f.calls = nil
}

func TestSetupRemoveRemovesOnlyWhatSetupWrote(t *testing.T) {
	f := newSetupFx(t, "")
	f.installEverything()
	// something of the user's, next to ours
	settings := f.settings()
	settings = strings.TrimSuffix(strings.TrimSpace(settings), "}") + `, "model": "x"}`
	mustWrite(t, f.env.Claude.UserSettings(), settings, 0o600)
	mustWrite(t, filepath.Join(f.env.Claude.Skills(), "mine", "SKILL.md"), "keep", 0o644)
	var cj map[string]any
	b, _ := os.ReadFile(f.env.Claude.ClaudeJSON())
	_ = json.Unmarshal(b, &cj)
	cj["mcpServers"].(map[string]any)["other"] = map[string]any{"command": "other"}
	nb, _ := json.Marshal(cj)
	mustWrite(t, f.env.Claude.ClaudeJSON(), string(nb), 0o600)

	f.stdin("yes\n")
	if err := f.env.SetupRemove(context.Background()); err != nil {
		t.Fatalf("%v\n%s", err, f.allOutput())
	}
	if calls := f.mcpCalls(); len(calls) != 1 || calls[0] != "mcp remove agent-bus --scope user" {
		t.Errorf("calls: %v", calls)
	}
	regs, _ := claudecfg.Registrations(f.env.Claude.ClaudeJSON(), f.cwd)
	if len(regs) != 0 {
		t.Errorf("agent-bus still registered: %+v", regs)
	}
	if b, _ := os.ReadFile(f.env.Claude.ClaudeJSON()); !strings.Contains(string(b), `"other"`) {
		t.Error("another MCP server was removed")
	}
	if hooks, _ := claudecfg.FindStopHooks([]byte(f.settings())); len(hooks) != 0 {
		t.Errorf("hook left: %s", f.settings())
	}
	if !strings.Contains(f.settings(), `"model": "x"`) {
		t.Errorf("a user setting was lost: %s", f.settings())
	}
	if matches, _ := filepath.Glob(f.env.Claude.UserSettings() + ".agent-bus-backup-*"); len(matches) != 1 {
		t.Errorf("backups: %v", matches)
	}
	for _, n := range skills.Names() {
		if claudecfg.InspectSkill(f.env.Claude.Skills(), n).Status != claudecfg.SkillMissing {
			t.Errorf("skill %s left", n)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(f.env.Claude.Skills(), "mine", "SKILL.md")); string(b) != "keep" {
		t.Error("a foreign skill was removed")
	}
}

func TestSetupRemoveDeclineAndPluginNote(t *testing.T) {
	f := newSetupFx(t, "")
	f.installEverything()
	mustWrite(t, filepath.Join(f.env.Claude.PluginsRoot(), "installed_plugins.json"),
		`{"version":2,"plugins":{"agent-bus@agent-bus":[{"scope":"user","installPath":"/x","version":"0.1.0"}]}}`, 0o600)
	f.stdin("no\n")
	if err := f.env.SetupRemove(context.Background()); !errors.Is(err, ErrDeclined) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(f.out.String(), "managed with /plugin") {
		t.Errorf("no plugin note:\n%s", f.out.String())
	}
	if len(f.mcpCalls()) != 0 {
		t.Errorf("claude called after a decline: %v", f.calls)
	}
	if claudecfg.InspectSkill(f.env.Claude.Skills(), "agent-bus").Status != claudecfg.SkillOurs {
		t.Error("a declined removal removed a skill")
	}
}

func TestSetupRemoveWithoutTheCLIIsPartial(t *testing.T) {
	f := newSetupFx(t, "")
	f.installEverything()
	f.version = "" // the claude CLI disappears
	f.stdin("yes\n")
	err := f.env.SetupRemove(context.Background())
	var pe *PartialError
	if !errors.As(err, &pe) || len(pe.Failures) != 1 || pe.Failures[0].Step != "MCP server" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(f.out.String(), "claude mcp remove agent-bus --scope user") {
		t.Errorf("no manual command:\n%s", f.out.String())
	}
	if claudecfg.InspectSkill(f.env.Claude.Skills(), "agent-bus").Status != claudecfg.SkillMissing {
		t.Error("the skills step should still run")
	}
}

// tempDir is tempDir(t) with symlinks and Windows 8.3 short names resolved,
// the way the code under test reports paths.
func tempDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}
