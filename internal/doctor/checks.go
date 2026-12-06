package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/claudecfg"
	"github.com/Liz4v/agent-bus/internal/platform"
)

func (e *Env) version() string {
	if e.Version == "" {
		return "dev"
	}
	return e.Version
}

// checkBinary reports this binary's path and version and whether it is the
// agent-bus on PATH.
func (e *Env) checkBinary(ctx context.Context) []Check {
	exe, err := e.Executable()
	if err != nil {
		return []Check{{Area: "binary", Level: Warn, Msg: "cannot find this binary's own path: " + err.Error()}}
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	self := fmt.Sprintf("%s (agent-bus %s)", exe, e.version())
	onPath, err := e.LookPath("agent-bus")
	if err != nil || onPath == "" {
		dir := filepath.Dir(exe)
		fix := fmt.Sprintf(`add %s to PATH, for example: export PATH="%s:$PATH"`, dir, dir)
		if e.GOOS == "windows" {
			fix = fmt.Sprintf("add %s to your user PATH (Settings, Environment Variables)", dir)
		}
		return []Check{{Area: "binary", Level: Warn, Msg: self + "; no agent-bus on PATH", Fix: fix}}
	}
	if sameFile(exe, onPath) {
		return []Check{{Area: "binary", Level: OK, Msg: self + ", the one on PATH"}}
	}
	other := "unknown version"
	if out, err := e.runCmd(ctx, onPath, "version"); err == nil && out != "" {
		other = strings.TrimPrefix(out, "agent-bus ")
	}
	return []Check{{
		Area: "binary", Level: Warn,
		Msg: fmt.Sprintf("a different agent-bus comes first on PATH: %s (%s); this one is %s", onPath, other, self),
		Fix: "remove or update the one on PATH so every session starts the same build, or run agent-bus setup again to write this binary's path",
	}}
}

func sameFile(a, b string) bool {
	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// checkBroker resolves the broker (flag, process env, the Claude Code
// settings env, then the single broker file) and checks its file. It fills st.
func (e *Env) checkBroker(flagURL, envURL string, st *state) []Check {
	source := ""
	if strings.TrimSpace(flagURL) == "" && strings.TrimSpace(envURL) == "" {
		paths := e.Claude.SettingsPaths(e.Cwd)
		if v, file := claudecfg.SettingsEnv(paths, "AGENT_BUS_URL"); v != "" {
			envURL = v
			source = "Claude Code settings env (" + file + ")"
		}
	}
	res, err := brokerfile.Resolve(e.ConfigDir, flagURL, envURL)
	if err != nil {
		return []Check{resolveFailure(err)}
	}
	switch {
	case res.Source == brokerfile.SourceFlag:
		source = "--broker"
	case source != "":
	case res.Source == brokerfile.SourceEnv:
		source = "AGENT_BUS_URL"
	default:
		source = "the only broker file here"
	}
	url, err := brokerfile.NormalizeURL(res.URL)
	if err != nil {
		return []Check{{Area: "broker", Level: Fail, Msg: fmt.Sprintf("%q (%s) is not usable: %v", res.URL, source, err),
			Fix: "give an https:// URL, as in agent-bus doctor --broker https://broker-host:7700"}}
	}
	st.url, st.source = url, source
	out := []Check{{Area: "broker", Level: OK, Msg: url + " (from " + source + ")"}}
	return append(out, e.checkBrokerFile(url, st)...)
}

func resolveFailure(err error) Check {
	var none *brokerfile.NoBrokerError
	var several *brokerfile.SeveralBrokersError
	switch {
	case errors.As(err, &none):
		return Check{Area: "broker", Level: Fail, Msg: "no broker is set up on this computer",
			Fix: "a person runs the hostmaster's invite command, or agent-bus register --broker URL --name NAME, in a terminal"}
	case errors.As(err, &several):
		return Check{Area: "broker", Level: Fail,
			Msg: "several brokers are set up here: " + strings.Join(several.URLs, ", "),
			Fix: "say which one: agent-bus doctor --broker URL, or set AGENT_BUS_URL (in the shell, or in the env block of the Claude Code settings)"}
	}
	return Check{Area: "broker", Level: Fail, Msg: err.Error(), Fix: "fix or remove that broker file"}
}

// checkBrokerFile checks the broker file for url: it exists, its mode is safe
// (not on Windows), it is pinned and holds a credential. The credential is
// never shown. st.file and st.usable are set for the live check.
func (e *Env) checkBrokerFile(url string, st *state) []Check {
	rel, err := brokerfile.PathFor(url)
	if err != nil {
		return []Check{{Area: "broker file", Level: Fail, Msg: err.Error()}}
	}
	path := filepath.Join(e.ConfigDir, rel)
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return []Check{{Area: "broker file", Level: Fail, Msg: path + " does not exist",
			Fix: fmt.Sprintf("a person runs agent-bus register --broker %s --name NAME (or the hostmaster's invite command) in a terminal", url)}}
	}
	if err != nil {
		return []Check{{Area: "broker file", Level: Fail, Msg: err.Error()}}
	}
	if platform.LooseMode(fi) {
		return []Check{{Area: "broker file", Level: Fail,
			Msg: fmt.Sprintf("%s has mode %o; it holds a credential and must not be readable by group or others", path, fi.Mode().Perm()),
			Fix: "chmod 600 " + path}}
	}
	f, err := brokerfile.Load(e.ConfigDir, url)
	if err != nil {
		return []Check{{Area: "broker file", Level: Fail, Msg: err.Error(), Fix: "fix the file, or remove it and register again"}}
	}
	out := []Check{{Area: "broker file", Level: OK, Msg: path}}
	if f.Fingerprint == "" {
		return append(out, Check{Area: "pin", Level: Fail, Msg: "the broker's key is not pinned",
			Fix: "a person runs agent-bus pin --broker " + url + " in a terminal"})
	}
	out = append(out, Check{Area: "pin", Level: OK, Msg: f.Fingerprint})
	if f.Credential == "" {
		return append(out, Check{Area: "account", Level: Fail, Msg: "the broker file holds no credential (no account yet)",
			Fix: "a person runs agent-bus register --broker " + url + " --name NAME in a terminal"})
	}
	acct := "credential present"
	if f.Account != "" {
		acct = fmt.Sprintf("account %q, credential present", f.Account)
	}
	st.file, st.usable = f, true
	return append(out, Check{Area: "account", Level: OK, Msg: acct})
}
