package enroll

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/claudecfg"
	"github.com/Liz4v/agent-bus/skills"
)

// mcpName is the name of the MCP server setup registers.
const mcpName = "agent-bus"

// cliTimeout bounds one call of the claude CLI.
const cliTimeout = 60 * time.Second

// StepFailure is one setup step that did not complete, with what a person can
// do about it.
type StepFailure struct {
	Step string
	Err  error
	Fix  string
}

// PartialError says that some steps of setup (or setup --remove) failed while
// the others were applied.
type PartialError struct{ Failures []StepFailure }

func (p *PartialError) Error() string {
	var parts []string
	for _, f := range p.Failures {
		parts = append(parts, f.Step+": "+f.Err.Error())
	}
	return "some steps did not complete: " + strings.Join(parts, "; ")
}

func (e *Env) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Env) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	r := e.Exec
	if r == nil {
		r = claudecfg.ExecRunner
	}
	return r(ctx, name, args...)
}

func (e *Env) lookPath(name string) (string, error) {
	if e.LookPath == nil {
		return "", errors.New("no PATH lookup")
	}
	return e.LookPath(name)
}

func (e *Env) claudeCLI() (string, bool) {
	return claudecfg.FindClaude(e.GOOS, e.Home, e.lookPath, func(p string) bool {
		fi, err := os.Stat(p)
		return err == nil && fi.Mode().IsRegular()
	})
}

// binaryPath is the path setup writes for this binary (D10): os.Executable
// with symlinks resolved, or, when the agent-bus on PATH is the same file, the
// PATH entry (which survives upgrades that move the real file). Windows gets
// forward slashes.
func (e *Env) binaryPath() (string, error) {
	if e.Executable == nil {
		return "", errors.New("cannot find this binary's own path")
	}
	exe, err := e.Executable()
	if err != nil {
		return "", fmt.Errorf("cannot find this binary's own path: %w", err)
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	if p, err := e.lookPath("agent-bus"); err == nil && p != "" {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		fa, e1 := os.Stat(exe)
		fb, e2 := os.Stat(p)
		if e1 == nil && e2 == nil && os.SameFile(fa, fb) {
			exe = p
		}
	}
	if e.GOOS == "windows" {
		exe = filepath.ToSlash(exe)
	}
	return exe, nil
}

// resolveRefusal words a brokerfile.Resolve error for setup.
func resolveRefusal(err error) error {
	var none *brokerfile.NoBrokerError
	var several *brokerfile.SeveralBrokersError
	switch {
	case errors.As(err, &none):
		return errors.New("no broker is set up on this computer yet. Run the hostmaster's invite command (agent-bus register --broker URL --invite CODE ...), or agent-bus register --broker URL --name NAME, then run setup again")
	case errors.As(err, &several):
		return fmt.Errorf("several brokers are set up here (%s); say which one with --broker URL", strings.Join(several.URLs, ", "))
	}
	return err
}

// skillPlan is what setup does for one skill.
type skillPlan struct {
	name    string
	content []byte
	info    claudecfg.SkillInfo
	current bool // already installed with this content and stamp
}

type setupPlan struct {
	url  string
	file brokerfile.File
	exe  string

	wantedJSON string // the server entry for `claude mcp add-json`
	wanted     claudecfg.Server
	old        *claudecfg.Registration // the user-scope entry named agent-bus
	others     []claudecfg.Registration
	mcpCurrent bool
	regErr     error

	settings     string
	hookOut      []byte
	hookChange   string
	hookErr      error // settings that can't be edited
	hookSnippet  string
	settingsData []byte

	skills []skillPlan

	claude      string
	claudeOK    bool
	claudeVer   string
	verKnown    bool
	hookTooOld  bool
	verUnknown  bool
	extraEnvKey []string
}

// Setup configures Claude Code for this computer's broker: it writes the
// skills, the Stop hook and the user-scope MCP server (D16). Human-only: it
// needs a terminal and a typed yes. flagURL and envURL are --broker and
// AGENT_BUS_URL. It returns nil, ErrDeclined, a refusal (nothing changed), or
// a *PartialError when some steps failed.
func (e *Env) Setup(ctx context.Context, flagURL, envURL string) error {
	if err := e.requireTTY("setup"); err != nil {
		return err
	}
	res, err := brokerfile.Resolve(e.ConfigDir, flagURL, envURL)
	if err != nil {
		return resolveRefusal(err)
	}
	if res.Source == brokerfile.SourceDefault {
		fmt.Fprintf(e.Stderr, "agent-bus: using broker %s (the only broker set up here)\n", res.URL)
	}
	url, err := brokerfile.NormalizeURL(res.URL)
	if err != nil {
		return err
	}
	f, err := brokerfile.Load(e.ConfigDir, url)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("no broker file for %s: run the hostmaster's invite command, or agent-bus register --broker %s --name NAME, then run setup again", url, url)
	case err != nil:
		return fmt.Errorf("the broker file for %s cannot be used: %w", url, err)
	case f.Fingerprint == "":
		return fmt.Errorf("the broker %s is not pinned: run agent-bus pin --broker %s in a terminal, then run setup again", url, url)
	case f.Credential == "":
		return fmt.Errorf("there is no account on %s yet: run agent-bus register --broker %s --name NAME in a terminal, then run setup again", url, url)
	}

	plan, err := e.buildPlan(ctx, url, f)
	if err != nil {
		return err
	}

	// A plugin that is installed (or might be) would start a second shim.
	switch info := claudecfg.Plugins(e.Claude.PluginsRoot(), e.Claude.SettingsPaths(e.Cwd), e.Cwd); info.State {
	case claudecfg.PluginInstalled:
		e.printf("The agent-bus plugin is installed (%s). setup registers its own MCP server and Stop hook, so every session would start two shims and run two hooks.\n", pluginSummary(info))
		if ok, err := e.confirm("Continue anyway?"); err != nil || !ok {
			e.printf("To remove the plugin first, run in Claude Code: /plugin uninstall agent-bus@agent-bus (or: claude plugin uninstall agent-bus@agent-bus)\n")
			return declinedOr(err)
		}
	case claudecfg.PluginUnknown:
		e.printf("Could not tell whether the agent-bus plugin is installed (%s). If it is, setup would give every session two shims and two hooks.\n", info.Detail)
		if ok, err := e.confirm("Continue anyway?"); err != nil || !ok {
			e.printf("To check, run in Claude Code: /plugin\n")
			return declinedOr(err)
		}
	}

	if !e.printPlan(plan) {
		e.printf("Everything is already set up for %s.\n", url)
		return nil
	}
	if ok, err := e.confirm("Apply these changes?"); err != nil || !ok {
		return declinedOr(err)
	}
	return e.applyPlan(ctx, plan)
}

func declinedOr(err error) error {
	if err != nil {
		return err
	}
	return ErrDeclined
}

func pluginSummary(info claudecfg.PluginInfo) string {
	var parts []string
	for _, p := range info.Plugins {
		s := p.ID + ", " + p.Scope + " scope"
		if !p.Enabled {
			s += ", disabled"
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "; ")
}

func (e *Env) buildPlan(ctx context.Context, url string, f brokerfile.File) (*setupPlan, error) {
	p := &setupPlan{url: url, file: f}
	exe, err := e.binaryPath()
	if err != nil {
		return nil, err
	}
	p.exe = exe

	// The MCP server: what exists, and what we want.
	regs, rerr := claudecfg.Registrations(e.Claude.ClaudeJSON(), e.Cwd)
	p.regErr = rerr
	for i := range regs {
		r := regs[i]
		if r.Scope == claudecfg.ScopeUser && r.Name == mcpName && p.old == nil {
			p.old = &r
			continue
		}
		p.others = append(p.others, r)
	}
	p.wanted = claudecfg.Server{Type: "stdio", Command: exe, Args: []string{"shim", "--broker", url}}
	if p.old != nil {
		for k, v := range p.old.Server.Env {
			if k == "AGENT_BUS_URL" {
				continue
			}
			if p.wanted.Env == nil {
				p.wanted.Env = map[string]string{}
			}
			p.wanted.Env[k] = v
			p.extraEnvKey = append(p.extraEnvKey, k)
		}
		sort.Strings(p.extraEnvKey)
		p.mcpCurrent = sameServer(p.old.Server, p.wanted)
	}
	raw, err := claudecfg.Marshal(p.wanted)
	if err != nil {
		return nil, err
	}
	p.wantedJSON = string(raw)

	// The Claude Code version gates the exec-form hook (D6): only a version
	// known to be at least ExecHooksMin gets it; with an unknown version the
	// shell form, which every version runs, is written (or the handler already
	// there is kept).
	p.claude, p.claudeOK = e.claudeCLI()
	execOK := false
	if p.claudeOK {
		if v, ok := claudecfg.ClaudeVersion(ctx, e.run, p.claude); ok {
			p.claudeVer, p.verKnown = v, true
			if atLeast, ok := claudecfg.VersionAtLeast(v, claudecfg.ExecHooksMin); ok {
				execOK, p.hookTooOld = atLeast, !atLeast
			}
		}
	}
	p.verUnknown = !execOK && !p.hookTooOld

	// The Stop hook.
	p.settings = e.Claude.UserSettings()
	data, err := os.ReadFile(p.settings)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		p.hookErr = err
	} else {
		p.settingsData = data
		if p.verUnknown {
			p.hookOut, p.hookChange, p.hookErr = claudecfg.ApplyStopHookShell(data, exe)
		} else {
			p.hookOut, p.hookChange, p.hookErr = claudecfg.ApplyStopHook(data, exe)
		}
	}
	if p.verUnknown {
		p.hookSnippet = fmt.Sprintf(`{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": %s, "timeout": %d}]}]}}`, jsonQuote(claudecfg.ShellHookCommand(exe)), claudecfg.StopHookTimeout)
	} else {
		p.hookSnippet = fmt.Sprintf(`{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": %s, "args": ["hook", "stop"], "timeout": %d}]}]}}`, jsonQuote(exe), claudecfg.StopHookTimeout)
	}

	// The skills.
	for _, name := range skills.Names() {
		if name == skills.Hostmaster && !f.Hostmaster {
			continue
		}
		c, err := skills.Read(name)
		if err != nil {
			return nil, err
		}
		sp := skillPlan{name: name, content: c, info: claudecfg.InspectSkill(e.Claude.Skills(), name)}
		if sp.info.Status == claudecfg.SkillOurs && sp.info.Version == e.Version {
			if cur, err := os.ReadFile(filepath.Join(e.Claude.Skills(), name, "SKILL.md")); err == nil && string(cur) == string(c) {
				sp.current = true
			}
		}
		p.skills = append(p.skills, sp)
	}
	return p, nil
}

func jsonQuote(s string) string {
	b, _ := claudecfg.Marshal(s)
	return string(b)
}

func sameServer(a, b claudecfg.Server) bool {
	if (a.Type != "" && a.Type != "stdio") || a.Command != b.Command || len(a.Args) != len(b.Args) || len(a.Env) != len(b.Env) {
		return false
	}
	for i := range a.Args {
		if a.Args[i] != b.Args[i] {
			return false
		}
	}
	for k, v := range a.Env {
		if bv, ok := b.Env[k]; !ok || bv != v {
			return false
		}
	}
	return true
}

// printPlan shows what setup would do and reports whether there is anything
// to change.
func (e *Env) printPlan(p *setupPlan) (changes bool) {
	e.printf("\nsetup for the broker %s:\n", p.url)
	switch {
	case p.mcpCurrent:
		e.printf("  MCP server:  already up to date\n")
	case !p.claudeOK:
		e.printf("  MCP server:  claude was not found; setup will print what to run manually\n")
		changes = true
	case p.old == nil:
		e.printf("  MCP server:  add %q at user scope: %s shim --broker %s\n", mcpName, p.exe, p.url)
		changes = true
	default:
		e.printf("  MCP server:  replace the user-scope %q (it runs %s) with %s shim --broker %s\n", mcpName, p.old.Server.Command, p.exe, p.url)
		changes = true
	}
	if len(p.extraEnvKey) > 0 {
		e.printf("               its env entries (%s) would show in the process list while the claude command runs, so setup will print the commands instead of running them; values are not shown\n", strings.Join(p.extraEnvKey, ", "))
	}
	for _, o := range p.others {
		e.printf("  Also found:  %s-scope agent-bus entry %q in %s (not changed by setup)\n", o.Scope, o.Name, o.File)
	}
	if p.regErr != nil {
		e.printf("  Note:        could not read every MCP configuration file: %v\n", p.regErr)
	}
	switch {
	case p.hookErr != nil:
		e.printf("  Stop hook:   cannot edit %s (%v); setup will print what to add by hand\n", p.settings, p.hookErr)
		changes = true
	case p.hookChange == claudecfg.ChangeNone:
		e.printf("  Stop hook:   already up to date in %s\n", p.settings)
	case p.hookTooOld:
		e.printf("  Stop hook:   not changed: Claude Code %s is older than %s, which first ran hooks in exec form (setup will say what to do)\n", p.claudeVer, claudecfg.ExecHooksMin)
		changes = true
	case p.verUnknown:
		e.printf("  Stop hook:   %s in %s in the shell form, because setup could not read the Claude Code version (a timestamped backup is written first)\n", p.hookChange, p.settings)
		changes = true
	default:
		e.printf("  Stop hook:   %s in %s (a timestamped backup is written first)\n", p.hookChange, p.settings)
		changes = true
	}
	for _, s := range p.skills {
		path := filepath.Join(e.Claude.Skills(), s.name)
		switch {
		case s.info.Status == claudecfg.SkillDevLink:
			e.printf("  Skill:       leave %s alone (a developer link to %s)\n", path, s.info.Target)
		case s.info.Status == claudecfg.SkillForeign:
			e.printf("  Skill:       leave %s alone (not written by agent-bus)\n", path)
		case s.current:
			e.printf("  Skill:       %s is already up to date\n", path)
		default:
			e.printf("  Skill:       write %s\n", path)
			changes = true
		}
	}
	e.printf("\n")
	return changes
}

func (e *Env) applyPlan(ctx context.Context, p *setupPlan) error {
	var fails []StepFailure

	// 1. skills
	for _, s := range p.skills {
		res, err := claudecfg.InstallSkill(e.Claude.Skills(), s.name, s.content, e.Version)
		switch {
		case err != nil:
			fails = append(fails, StepFailure{Step: "skill " + s.name, Err: err, Fix: "run agent-bus install-skills after fixing the problem"})
		case res.Action == claudecfg.SkillWritten:
			e.printf("wrote the skill %s\n", filepath.Join(e.Claude.Skills(), s.name))
		}
	}

	// 2. the Stop hook
	if f := e.applyHook(p); f != nil {
		fails = append(fails, *f)
	}

	// 3. the MCP server
	if f := e.applyMCP(ctx, p); f != nil {
		fails = append(fails, *f)
	}

	if len(fails) == 0 {
		return nil
	}
	e.printf("\nSome steps did not complete:\n")
	for _, f := range fails {
		e.printf("  %s: %v\n    fix: %s\n", f.Step, f.Err, f.Fix)
	}
	return &PartialError{Failures: fails}
}

func (e *Env) applyHook(p *setupPlan) *StepFailure {
	const step = "Stop hook"
	if p.hookErr != nil {
		return &StepFailure{Step: step, Err: fmt.Errorf("%s was left alone: %w", p.settings, p.hookErr),
			Fix: "repair the file, or add this under your settings by hand:\n" + p.hookSnippet}
	}
	if p.hookChange == claudecfg.ChangeNone {
		return nil
	}
	if p.hookTooOld {
		return &StepFailure{Step: step,
			Err: fmt.Errorf("Claude Code %s is older than %s, which first ran hooks in exec form; an older one would run the hook without arguments and block every stop", p.claudeVer, claudecfg.ExecHooksMin),
			Fix: "update Claude Code to " + claudecfg.ExecHooksMin + " or later, then run agent-bus setup again"}
	}
	res, err := claudecfg.WriteSettings(p.settings, p.hookOut, e.now())
	if err != nil {
		return &StepFailure{Step: step, Err: err, Fix: "add this under your settings by hand:\n" + p.hookSnippet}
	}
	if res.Backup != "" {
		e.printf("backed up %s to %s\n", res.Path, res.Backup)
	}
	e.printf("%s the Stop hook in %s\n", capitalise(p.hookChange), res.Path)
	return nil
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (e *Env) applyMCP(ctx context.Context, p *setupPlan) *StepFailure {
	const step = "MCP server"
	if p.mcpCurrent {
		return nil
	}
	manual := claudecfg.ManualAddCommand(e.GOOS, p.exe, p.url)
	if p.old != nil {
		manual = "claude mcp remove agent-bus --scope user\n" + manual
	}
	if len(p.extraEnvKey) > 0 {
		manual += "\nthe old entry also had env entries (" + strings.Join(p.extraEnvKey, ", ") + "); add each back with -e NAME=VALUE before the -- (the values are in " + p.old.File + ")"
	}
	if !p.claudeOK {
		return &StepFailure{Step: step, Err: errors.New("the claude command was not found, so Claude Code's own CLI could not register the server"),
			Fix: "run this yourself:\n" + manual}
	}
	if len(p.extraEnvKey) > 0 {
		// add-json takes the entry, env values included, as an argument that
		// other local users can read in the process list: not run here.
		return &StepFailure{Step: step, Err: errors.New("the old entry has env values, which would show in the process list while the claude command runs, so setup did not run it and left the entry as it is"),
			Fix: "run this yourself:\n" + manual}
	}
	if p.old != nil {
		if err := e.runCLI(ctx, p.claude, claudecfg.MCPRemove(claudecfg.ScopeUser, mcpName), true); err != nil {
			return &StepFailure{Step: step, Err: err, Fix: "run this yourself:\n" + manual}
		}
	}
	if err := e.runCLI(ctx, p.claude, claudecfg.MCPAddJSON(claudecfg.ScopeUser, mcpName, p.wantedJSON), true); err != nil {
		fix := "run this yourself:\n" + manual
		if p.old != nil { // the remove has run
			fix = "the old entry is already removed; run this yourself:\n" + claudecfg.ManualAddCommand(e.GOOS, p.exe, p.url)
		}
		return &StepFailure{Step: step, Err: err, Fix: fix}
	}
	e.printf("registered the MCP server %q at user scope\n", mcpName)
	return nil
}

// runCLI runs the claude CLI. Its output joins the error only when nothing
// secret could be in it: an entry with env values is echoed by some failures.
func (e *Env) runCLI(ctx context.Context, claude string, args []string, showOutput bool) error {
	ctx, cancel := context.WithTimeout(ctx, cliTimeout)
	defer cancel()
	out, err := e.run(ctx, claude, args...)
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" && showOutput {
			return fmt.Errorf("claude %s: %w: %s", args[0]+" "+args[1], err, msg)
		}
		return fmt.Errorf("claude %s: %w", args[0]+" "+args[1], err)
	}
	return nil
}

// SetupRemove undoes setup (D17): the user-scope agent-bus MCP server, the
// agent-bus Stop handlers in the user settings (with a backup) and the skill
// directories agent-bus wrote. It resolves no broker and asks for a typed yes.
// Foreign skills, other scopes and the plugin are left alone.
func (e *Env) SetupRemove(ctx context.Context) error {
	if err := e.requireTTY("setup --remove"); err != nil {
		return err
	}
	var (
		mcpOld   *claudecfg.Registration
		others   []claudecfg.Registration
		hookNum  int
		hookOut  []byte
		hookErr  error
		settings = e.Claude.UserSettings()
		ours     []string
	)
	regs, regErr := claudecfg.Registrations(e.Claude.ClaudeJSON(), e.Cwd)
	for i := range regs {
		r := regs[i]
		if r.Scope == claudecfg.ScopeUser && r.Name == mcpName && mcpOld == nil {
			mcpOld = &r
			continue
		}
		others = append(others, r)
	}
	switch data, err := os.ReadFile(settings); {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		hookErr = err
	default:
		hookOut, hookNum, hookErr = claudecfg.RemoveStopHooks(data)
	}
	for _, name := range skills.Names() {
		if claudecfg.InspectSkill(e.Claude.Skills(), name).Status == claudecfg.SkillOurs {
			ours = append(ours, name)
		}
	}

	pluginNote := ""
	if info := claudecfg.Plugins(e.Claude.PluginsRoot(), e.Claude.SettingsPaths(e.Cwd), e.Cwd); info.State == claudecfg.PluginInstalled {
		pluginNote = "The agent-bus plugin is installed (" + pluginSummary(info) + "). It is managed with /plugin, so setup --remove leaves it alone."
	}

	if mcpOld == nil && hookNum == 0 && hookErr == nil && len(ours) == 0 {
		e.printf("Nothing to remove: setup has not configured this Claude Code.\n")
		if pluginNote != "" {
			e.printf("%s\n", pluginNote)
		}
		return nil
	}

	e.printf("\nsetup --remove will:\n")
	if mcpOld != nil {
		e.printf("  MCP server:  remove the user-scope %q (it runs %s)\n", mcpName, mcpOld.Server.Command)
	}
	if hookErr != nil {
		e.printf("  Stop hook:   cannot read %s (%v); setup --remove will leave it\n", settings, hookErr)
	} else if hookNum > 0 {
		e.printf("  Stop hook:   remove %d agent-bus handler(s) from %s (a timestamped backup is written first)\n", hookNum, settings)
	}
	for _, n := range ours {
		e.printf("  Skill:       remove %s\n", filepath.Join(e.Claude.Skills(), n))
	}
	for _, o := range others {
		e.printf("  Also found:  %s-scope agent-bus entry %q in %s (not changed)\n", o.Scope, o.Name, o.File)
	}
	if regErr != nil {
		e.printf("  Note:        could not read every MCP configuration file: %v\n", regErr)
	}
	if pluginNote != "" {
		e.printf("  Note:        %s\n", pluginNote)
	}
	e.printf("\n")
	if ok, err := e.confirm("Remove these?"); err != nil || !ok {
		return declinedOr(err)
	}

	var fails []StepFailure
	for _, n := range ours {
		removed, _, err := claudecfg.RemoveSkill(e.Claude.Skills(), n)
		switch {
		case err != nil:
			fails = append(fails, StepFailure{Step: "skill " + n, Err: err, Fix: "delete " + filepath.Join(e.Claude.Skills(), n) + " yourself"})
		case removed:
			e.printf("removed the skill %s\n", filepath.Join(e.Claude.Skills(), n))
		}
	}
	switch {
	case hookErr != nil:
		fails = append(fails, StepFailure{Step: "Stop hook", Err: hookErr, Fix: "remove the agent-bus handler from " + settings + " yourself"})
	case hookNum > 0:
		res, err := claudecfg.WriteSettings(settings, hookOut, e.now())
		if err != nil {
			fails = append(fails, StepFailure{Step: "Stop hook", Err: err, Fix: "remove the agent-bus handler from " + settings + " yourself"})
			break
		}
		if res.Backup != "" {
			e.printf("backed up %s to %s\n", res.Path, res.Backup)
		}
		e.printf("removed the Stop hook from %s\n", res.Path)
	}
	if mcpOld != nil {
		manual := "claude mcp remove agent-bus --scope user"
		claude, ok := e.claudeCLI()
		if !ok {
			fails = append(fails, StepFailure{Step: "MCP server", Err: errors.New("the claude command was not found"), Fix: "run this yourself:\n" + manual})
		} else if err := e.runCLI(ctx, claude, claudecfg.MCPRemove(claudecfg.ScopeUser, mcpName), len(mcpOld.EnvKeys) == 0); err != nil {
			fails = append(fails, StepFailure{Step: "MCP server", Err: err, Fix: "run this yourself:\n" + manual})
		} else {
			e.printf("removed the MCP server %q at user scope\n", mcpName)
		}
	}
	if len(fails) == 0 {
		return nil
	}
	e.printf("\nSome steps did not complete:\n")
	for _, f := range fails {
		e.printf("  %s: %v\n    fix: %s\n", f.Step, f.Err, f.Fix)
	}
	return &PartialError{Failures: fails}
}
