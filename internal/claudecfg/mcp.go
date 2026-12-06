package claudecfg

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Liz4v/agent-bus/internal/platform"
)

// Scopes of an MCP registration, as Claude Code names them.
const (
	ScopeUser    = "user"
	ScopeLocal   = "local"
	ScopeProject = "project"
)

// Server is one MCP server entry as Claude Code stores it.
type Server struct {
	Type    string            `json:"type,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// Registration is an agent-bus MCP server found at one scope.
type Registration struct {
	Scope   string
	Name    string
	File    string // the file it was read from
	Server  Server
	Broker  string // the --broker URL or env AGENT_BUS_URL, "" when neither is set
	EnvKeys []string
}

// IsAgentBus reports whether a server entry is an agent-bus shim: it is
// named agent-bus, or its command's base name is agent-bus(.exe) and its first
// argument is "shim".
func IsAgentBus(name string, s Server) bool {
	if name == "agent-bus" {
		return true
	}
	base := s.Command
	if i := strings.LastIndexAny(base, `/\`); i >= 0 {
		base = base[i+1:]
	}
	return (base == "agent-bus" || base == "agent-bus.exe") && len(s.Args) > 0 && s.Args[0] == "shim"
}

// BrokerURL is the broker URL a server entry carries: `--broker X` or
// `--broker=X` in its args, else env.AGENT_BUS_URL, else "".
func BrokerURL(s Server) string {
	for i, a := range s.Args {
		if a == "--broker" && i+1 < len(s.Args) {
			return s.Args[i+1]
		}
		if v, ok := strings.CutPrefix(a, "--broker="); ok {
			return v
		}
	}
	return s.Env["AGENT_BUS_URL"]
}

func toRegistration(scope, name, file string, s Server) Registration {
	keys := make([]string, 0, len(s.Env))
	for k := range s.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return Registration{Scope: scope, Name: name, File: file, Server: s, Broker: BrokerURL(s), EnvKeys: keys}
}

// parseServers reads a "mcpServers" object into entries; entries that aren't
// objects of the expected shape are skipped.
func parseServers(raw json.RawMessage) map[string]Server {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	out := map[string]Server{}
	for name, r := range m {
		var s Server
		if json.Unmarshal(r, &s) == nil {
			out[name] = s
		}
	}
	return out
}

func agentBusIn(scope, file string, servers map[string]Server) []Registration {
	names := make([]string, 0, len(servers))
	for n := range servers {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []Registration
	for _, n := range names {
		if IsAgentBus(n, servers[n]) {
			out = append(out, toRegistration(scope, n, file, servers[n]))
		}
	}
	return out
}

// projectEntry finds cwd's entry in the projects map of ~/.claude.json. An
// exact key wins; otherwise the first key (in sorted order, so the choice is
// stable) that names the same path, since on Windows Claude Code writes
// C:/dir, and sometimes c:/dir as well.
func projectEntry(projects map[string]json.RawMessage, cwd string) (json.RawMessage, bool) {
	for _, key := range []string{cwd, filepath.Clean(cwd), filepath.ToSlash(filepath.Clean(cwd))} {
		if p, ok := projects[key]; ok {
			return p, true
		}
	}
	keys := make([]string, 0, len(projects))
	for k := range projects {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if platform.SamePath(k, cwd) {
			return projects[k], true
		}
	}
	return nil, false
}

// Registrations returns the agent-bus MCP servers registered at user and
// local scope in claudeJSONPath (local means projects[cwd]) and at project
// scope in <cwd>/.mcp.json. A missing file is no registrations. A file that
// can't be parsed is reported in the error, and the other files are still read.
func Registrations(claudeJSONPath, cwd string) ([]Registration, error) {
	var out []Registration
	var errs []error

	data, err := os.ReadFile(claudeJSONPath)
	switch {
	case err == nil:
		var top struct {
			MCPServers json.RawMessage            `json:"mcpServers"`
			Projects   map[string]json.RawMessage `json:"projects"`
		}
		if err := json.Unmarshal(data, &top); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", claudeJSONPath, err))
			break
		}
		out = append(out, agentBusIn(ScopeUser, claudeJSONPath, parseServers(top.MCPServers))...)
		if p, ok := projectEntry(top.Projects, cwd); ok {
			var proj struct {
				MCPServers json.RawMessage `json:"mcpServers"`
			}
			if json.Unmarshal(p, &proj) == nil {
				out = append(out, agentBusIn(ScopeLocal, claudeJSONPath, parseServers(proj.MCPServers))...)
			}
		}
	case !errors.Is(err, os.ErrNotExist):
		errs = append(errs, err)
	}

	mcpPath := filepath.Join(cwd, ".mcp.json")
	data, err = os.ReadFile(mcpPath)
	switch {
	case err == nil:
		var top struct {
			MCPServers json.RawMessage `json:"mcpServers"`
		}
		if err := json.Unmarshal(data, &top); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", mcpPath, err))
			break
		}
		out = append(out, agentBusIn(ScopeProject, mcpPath, parseServers(top.MCPServers))...)
	case !errors.Is(err, os.ErrNotExist):
		errs = append(errs, err)
	}
	return out, errors.Join(errs...)
}
