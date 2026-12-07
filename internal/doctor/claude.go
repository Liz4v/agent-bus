package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/claudecfg"
	"github.com/Liz4v/agent-bus/internal/shim"
	"github.com/Liz4v/agent-bus/skills"
)

const setupFix = "a person runs agent-bus setup in a terminal (or installs the plugin: /plugin install agent-bus@agent-bus, Linux and macOS only)"

// claudeState is what the Claude Code checks share.
type claudeState struct {
	plugins       claudecfg.PluginInfo
	pluginActive  bool // installed, enabled and not on Windows
	settingsPaths []string
}

func (e *Env) claudeChecks(ctx context.Context, st *state) []Check {
	cs := &claudeState{settingsPaths: e.Claude.SettingsPaths(e.Cwd)}
	cs.plugins = claudecfg.Plugins(e.Claude.PluginsRoot(), cs.settingsPaths, e.Cwd)
	if cs.plugins.State == claudecfg.PluginInstalled && e.GOOS != "windows" {
		for _, p := range cs.plugins.Plugins {
			if p.Enabled {
				cs.pluginActive = true
			}
		}
	}
	var out []Check
	out = append(out, e.checkMCP(ctx, st, cs)...)
	out = append(out, e.checkStopHook(ctx, cs)...)
	out = append(out, e.checkPlugin(ctx, cs)...)
	out = append(out, e.checkSkills(st, cs)...)
	out = append(out, e.checkSandbox()...)
	return out
}

// commandExists says whether an MCP or hook command can be started: a path
// must be a file, a bare name must be on PATH.
func (e *Env) commandExists(cmd string) bool {
	if cmd == "" {
		return false
	}
	if strings.ContainsAny(cmd, `/\`) {
		fi, err := os.Stat(cmd)
		return err == nil && !fi.IsDir()
	}
	_, err := e.LookPath(cmd)
	return err == nil
}

// binaryVersion asks another agent-bus for its version ("" when it can't say).
func (e *Env) binaryVersion(ctx context.Context, path string) string {
	out, err := e.runCmd(ctx, path, "version")
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(out), "agent-bus ")
}

func (e *Env) isThisBinary(path string) bool {
	exe, err := e.Executable()
	if err != nil {
		return false
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return sameFile(exe, path)
}

func (e *Env) checkMCP(ctx context.Context, st *state, cs *claudeState) []Check {
	regs, err := claudecfg.Registrations(e.Claude.ClaudeJSON(), e.Cwd)
	var out []Check
	if err != nil {
		out = append(out, Check{Area: "mcp", Level: Warn, Msg: "cannot read every MCP configuration file: " + err.Error(),
			Fix: "if Claude Code works, this is harmless; otherwise repair the file named above"})
	}
	if len(regs) == 0 {
		switch {
		case cs.pluginActive:
			out = append(out, Check{Area: "mcp", Level: OK, Msg: "no agent-bus server registered by setup; the plugin provides it"})
		case cs.plugins.State == claudecfg.PluginUnknown:
			out = append(out, Check{Area: "mcp", Level: Warn, Msg: "no agent-bus MCP server is registered, and the plugin state can't be read", Fix: setupFix})
		default:
			out = append(out, Check{Area: "mcp", Level: Fail, Msg: "no agent-bus MCP server is registered in Claude Code, so a session has no agent-bus tools", Fix: setupFix})
		}
		return out
	}
	for _, r := range regs {
		out = append(out, e.checkRegistration(ctx, st, r)...)
	}
	if cs.pluginActive {
		out = append(out, Check{Area: "mcp", Level: Warn,
			Msg: "agent-bus is registered both by setup and by the plugin, so a session starts two shims",
			Fix: "keep one: agent-bus setup --remove (a person, in a terminal), or /plugin uninstall agent-bus@agent-bus"})
	}
	if len(regs) > 1 {
		var where []string
		for _, r := range regs {
			where = append(where, r.Scope+" ("+r.File+")")
		}
		out = append(out, Check{Area: "mcp", Level: Warn,
			Msg: "agent-bus is registered at more than one scope: " + strings.Join(where, ", "),
			Fix: "remove the extra entries with claude mcp remove agent-bus --scope SCOPE, so one shim starts per session"})
	}
	return out
}

func (e *Env) checkRegistration(ctx context.Context, st *state, r claudecfg.Registration) []Check {
	area := "mcp " + r.Scope
	cmd := r.Server.Command
	if !e.commandExists(cmd) {
		return []Check{{Area: area, Level: Fail, Msg: fmt.Sprintf("the registered command %q does not exist", cmd),
			Fix: "a person runs agent-bus setup again in a terminal, which writes this binary's path"}}
	}
	var out []Check
	msg := fmt.Sprintf("%s (%s)", cmd, r.File)
	level := OK
	fix := ""
	if !strings.ContainsAny(cmd, `/\`) {
		if p, err := e.LookPath(cmd); err == nil {
			cmd = p
		}
	}
	// Only a registration the user's own Claude Code configuration holds is
	// run for its version: a project .mcp.json comes with a cloned
	// repository, and Claude Code asks before starting its servers.
	if r.Scope != claudecfg.ScopeProject && !e.isThisBinary(cmd) {
		if v := e.binaryVersion(ctx, cmd); v != "" && v != e.version() {
			level = Warn
			msg += fmt.Sprintf("; it is agent-bus %s, this binary is %s", v, e.version())
			fix = "a person runs agent-bus setup again so the registration points at the binary you update"
		}
	}
	out = append(out, Check{Area: area, Level: level, Msg: msg, Fix: fix})

	if r.Broker == "" {
		return append(out, Check{Area: area, Level: OK, Msg: "no broker URL in the entry: the shim uses the single broker file here"})
	}
	url, err := brokerfile.NormalizeURL(r.Broker)
	switch {
	case errors.Is(err, brokerfile.ErrInsecureURL):
		return append(out, Check{Area: area, Level: Fail, Msg: fmt.Sprintf("the broker URL %q uses http://", r.Broker),
			Fix: "a person runs agent-bus setup again; the broker URL must be https://"})
	case err != nil:
		return append(out, Check{Area: area, Level: Fail, Msg: fmt.Sprintf("the broker URL %q is not usable: %v", r.Broker, err),
			Fix: "a person runs agent-bus setup again in a terminal"})
	case st.url != "" && url != st.url:
		return append(out, Check{Area: area, Level: Warn,
			Msg: fmt.Sprintf("the entry talks to %s, but doctor resolved %s", url, st.url),
			Fix: "pass --broker to doctor to check the other broker, or run agent-bus setup --broker URL to change the entry"})
	}
	return append(out, Check{Area: area, Level: OK, Msg: "broker " + url})
}

// shellCmdRe takes the program of a shell command: it skips leading NAME=value
// assignments, then reads a quoted or a bare word.
var shellCmdRe = regexp.MustCompile(`^\s*(?:[A-Za-z_][A-Za-z0-9_]*=(?:"[^"]*"|'[^']*'|\S*)\s+)*(?:"([^"]*)"|'([^']*)'|(\S+))`)

// hookCommand extracts the program a hook handler starts and expands what the
// shell would: a leading ~ and $HOME or ${HOME}. unresolved is true when the
// word still holds a variable or a command substitution that doctor cannot
// work out, so a missing file is not proof that the hook fails.
func (e *Env) hookCommand(h claudecfg.StopHook) (cmd string, unresolved bool) {
	if h.Exec {
		return h.Command, false
	}
	m := shellCmdRe.FindStringSubmatch(h.Command)
	for _, g := range m[1:] {
		if g != "" {
			cmd = g
			break
		}
	}
	if e.Home != "" {
		switch {
		case cmd == "~" || strings.HasPrefix(cmd, "~/"):
			cmd = e.Home + cmd[1:]
		}
		cmd = strings.NewReplacer("${HOME}", e.Home, "$HOME", e.Home).Replace(cmd)
	}
	return cmd, strings.ContainsAny(cmd, "$`") || strings.HasPrefix(cmd, "~")
}

func (e *Env) checkStopHook(ctx context.Context, cs *claudeState) []Check {
	settings := e.Claude.UserSettings()
	data, err := os.ReadFile(settings)
	var hooks []claudecfg.StopHook
	var out []Check
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		out = append(out, Check{Area: "stop hook", Level: Warn, Msg: "cannot read " + settings + ": " + err.Error()})
	default:
		if hooks, err = claudecfg.FindStopHooks(data); err != nil {
			out = append(out, Check{Area: "stop hook", Level: Warn, Msg: settings + " is not usable: " + err.Error(),
				Fix: "repair the file; agent-bus setup refuses to edit it until it is valid JSON"})
		}
	}
	n := len(hooks)
	if cs.pluginActive {
		n++
	}
	if n == 0 {
		return append(out, Check{Area: "stop hook", Level: Warn,
			Msg: "no agent-bus Stop hook: an idle session is not reminded of unread messages or of an unarmed wake",
			Fix: setupFix})
	}
	if n > 1 {
		out = append(out, Check{Area: "stop hook", Level: Warn,
			Msg: "more than one agent-bus Stop hook (settings and plugin, or twice in settings)",
			Fix: "keep one: a person runs agent-bus setup (it collapses duplicates in settings), or removes the plugin"})
	}
	var execForm bool
	for _, h := range hooks {
		cmd, unresolved := e.hookCommand(h)
		if !e.commandExists(cmd) && unresolved {
			out = append(out, Check{Area: "stop hook", Level: Warn,
				Msg: fmt.Sprintf("the Stop hook in %s starts %q, which doctor cannot resolve without a shell", settings, cmd),
				Fix: "check that the program exists, or a person runs agent-bus setup again in a terminal"})
			continue
		}
		if !e.commandExists(cmd) {
			out = append(out, Check{Area: "stop hook", Level: Fail,
				Msg: fmt.Sprintf("the Stop hook in %s starts %q, which does not exist", settings, cmd),
				Fix: "a person runs agent-bus setup again in a terminal"})
			continue
		}
		execForm = execForm || h.Exec
		out = append(out, Check{Area: "stop hook", Level: OK, Msg: fmt.Sprintf("%s starts %s", settings, cmd)})
	}
	if cs.pluginActive {
		out = append(out, Check{Area: "stop hook", Level: OK, Msg: "the plugin provides one"})
	}
	if execForm {
		if claude, ok := e.findClaude(); ok {
			if v, ok := claudecfg.ClaudeVersion(ctx, e.Exec, claude); ok {
				if atLeast, known := claudecfg.VersionAtLeast(v, claudecfg.ExecHooksMin); known && !atLeast {
					out = append(out, Check{Area: "stop hook", Level: Fail,
						Msg: fmt.Sprintf("the Stop hook uses the exec form, which needs Claude Code %s or later; this is %s, which would run it with no arguments and block every stop", claudecfg.ExecHooksMin, v),
						Fix: "update Claude Code to " + claudecfg.ExecHooksMin + " or later, then run agent-bus setup again"})
				}
			}
		}
	}
	return out
}

func (e *Env) findClaude() (string, bool) {
	return claudecfg.FindClaude(e.GOOS, e.Home, e.LookPath, func(p string) bool {
		fi, err := os.Stat(p)
		return err == nil && fi.Mode().IsRegular()
	})
}

func (e *Env) checkPlugin(ctx context.Context, cs *claudeState) []Check {
	switch cs.plugins.State {
	case claudecfg.PluginNone:
		return nil
	case claudecfg.PluginUnknown:
		return []Check{{Area: "plugin", Level: Warn,
			Msg: "cannot tell whether the agent-bus plugin is installed: " + cs.plugins.Detail,
			Fix: "agent-bus setup asks before it continues in this case; otherwise check /plugin in Claude Code"}}
	}
	where := "as far as the user and project settings show (looked in " + strings.Join(e.settingsDirs(cs), ", ") + ")"
	var out []Check
	for _, p := range cs.plugins.Plugins {
		desc := fmt.Sprintf("%s, %s scope, version %s", p.ID, p.Scope, p.Version)
		if e.GOOS == "windows" {
			out = append(out, Check{Area: "plugin", Level: Warn,
				Msg: desc + " is installed, but the plugin works on Linux and macOS only (it starts sh)",
				Fix: "uninstall it (/plugin) and run agent-bus setup in a terminal instead"})
			continue
		}
		if !p.Enabled {
			out = append(out, Check{Area: "plugin", Level: OK, Msg: desc + " is installed but disabled " + where})
			continue
		}
		launcher := filepath.Join(p.InstallPath, "plugin", "agent-bus-launch")
		if _, err := os.Stat(launcher); err != nil {
			out = append(out, Check{Area: "plugin", Level: Warn, Msg: fmt.Sprintf("%s is enabled, but its launcher %s is missing", desc, launcher),
				Fix: "reinstall it: /plugin uninstall agent-bus@agent-bus, then /plugin install agent-bus@agent-bus"})
			continue
		}
		bin, err := e.runCmd(ctx, "sh", launcher, "--which")
		if err != nil || bin == "" {
			out = append(out, Check{Area: "plugin", Level: Warn,
				Msg: desc + " is enabled " + where + ", but its launcher finds no agent-bus binary, so its shim can't start",
				Fix: "install the binary where the launcher looks: PATH, ~/.local/bin, ~/bin, ~/go/bin or /usr/local/bin (install.sh does it)"})
			continue
		}
		out = append(out, Check{Area: "plugin", Level: OK, Msg: fmt.Sprintf("%s is enabled %s; the launcher starts %s", desc, where, bin)})
	}
	return out
}

func (e *Env) settingsDirs(cs *claudeState) []string {
	seen := map[string]bool{}
	var dirs []string
	for _, p := range cs.settingsPaths {
		d := filepath.Dir(p)
		if !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	return dirs
}

func (e *Env) checkSkills(st *state, cs *claudeState) []Check {
	dir := e.Claude.Skills()
	names := []string{}
	for _, n := range skills.Names() {
		if n == skills.Hostmaster && !st.file.Hostmaster {
			continue
		}
		names = append(names, n)
	}
	var out []Check
	for _, n := range names {
		info := claudecfg.InspectSkill(dir, n)
		area := "skill " + n
		switch info.Status {
		case claudecfg.SkillOurs:
			if info.Version == e.version() {
				out = append(out, Check{Area: area, Level: OK, Msg: "installed, stamped " + info.Version})
			} else {
				out = append(out, Check{Area: area, Level: Warn,
					Msg: fmt.Sprintf("installed, but stamped %q and this binary is %q", info.Version, e.version()),
					Fix: "agent-bus install-skills (or agent-bus setup) rewrites it"})
			}
		case claudecfg.SkillDevLink:
			out = append(out, Check{Area: area, Level: OK, Msg: "a developer link to " + info.Target})
		case claudecfg.SkillForeign:
			out = append(out, Check{Area: area, Level: Warn,
				Msg: filepath.Join(dir, n) + " exists but was not written by agent-bus, so it is left alone",
				Fix: "if it is out of date, move it away and run agent-bus install-skills"})
		default:
			switch {
			case cs.pluginActive: // the plugin carries both skills, the hostmaster's too
				out = append(out, Check{Area: area, Level: OK, Msg: "not installed as a user skill; the plugin carries it"})
			case n == skills.Hostmaster:
				out = append(out, Check{Area: area, Level: Warn, Msg: "this account is the hostmaster, but the hostmaster skill is not installed",
					Fix: "agent-bus install-skills --hostmaster"})
			default:
				out = append(out, Check{Area: area, Level: Warn, Msg: "not installed, so a session doesn't know the agent-bus workflow",
					Fix: "agent-bus install-skills (or agent-bus setup)"})
			}
		}
	}
	return out
}

func (e *Env) checkSandbox() []Check {
	if e.GOOS == "windows" {
		return nil
	}
	exe, err := e.Executable()
	if err != nil {
		return nil
	}
	raw := exe
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	wakeDir, _ := shim.CheckWakeDir(shim.WakeOptions{RuntimeDir: e.RuntimeDir, TempDir: e.TempDir, UID: e.UID})
	pattern := claudecfg.ShellQuote(exe) + " wait --socket *"
	var alt []string
	if raw != exe { // wake_command prints the path as the shim was started
		alt = append(alt, claudecfg.ShellQuote(raw)+" wait --socket *")
	}
	sb := claudecfg.Sandbox(e.Claude.SettingsPaths(e.Cwd), e.GOOS, wakeDir, pattern, alt...)
	// Inside the sandbox its own TMPDIR stands in for the shim's, so the wake
	// directory here is a guess: only the allowUnixSockets judgement and fix
	// depend on it. excludedCommands and allowAllUnixSockets are settings-only.
	blind := e.inSandbox() && e.RuntimeDir == ""
	switch {
	case blind && sb.AllowedBy == "allowUnixSockets":
		return []Check{{Area: "sandbox", Level: Warn,
			Msg: "the Bash sandbox is on, and whether an allowUnixSockets entry covers the shim's wake directory can't be seen from inside the Bash sandbox (its TMPDIR is not the shim's)",
			Fix: "run agent-bus doctor in a terminal for this row"}}
	case sb.Skipped:
		return nil
	case !sb.Enabled:
		return []Check{{Area: "sandbox", Level: OK, Msg: "the Bash sandbox is off, so agent-bus wait can reach the wake socket"}}
	case !sb.Blocked:
		return []Check{{Area: "sandbox", Level: OK, Msg: "the Bash sandbox is on, and " + sb.AllowedBy + " lets agent-bus wait through"}}
	}
	fixes := append([]string(nil), sb.Fixes...)
	verdict := sb.Verdict
	switch {
	case blind && e.GOOS == "darwin":
		if len(sb.UnixSockets) > 0 {
			verdict += ", unless one of the allowUnixSockets entries covers the shim's wake directory, which can't be seen from inside the Bash sandbox"
		}
		for i, f := range fixes {
			if strings.Contains(f, "allowUnixSockets") {
				fixes[i] = `"sandbox": {"network": {"allowUnixSockets": [<the shim's wake directory>]}} (this process runs in the Bash sandbox, whose TMPDIR is not the shim's: run agent-bus doctor in a terminal for the path)`
			}
		}
	case e.getenv("CLAUDECODE") != "" && e.RuntimeDir == "" && e.GOOS == "darwin":
		for i, f := range fixes {
			if strings.Contains(f, "allowUnixSockets") {
				fixes[i] += " (this process's TMPDIR may differ from the shim's: run agent-bus doctor in a terminal to be sure)"
			}
		}
	}
	fix := "add one of these under sandbox in the Claude Code settings, in order of preference:"
	for i, f := range fixes {
		fix += fmt.Sprintf("\n%d. %s", i+1, f)
	}
	fix += "\n" + sb.Note
	return []Check{{Area: "sandbox", Level: Warn, Msg: verdict, Fix: fix}}
}
