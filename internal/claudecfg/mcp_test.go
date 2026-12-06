package claudecfg

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRegistrationsAcrossScopes(t *testing.T) {
	dir := t.TempDir()
	cwd := filepath.Join(dir, "proj")
	cj := filepath.Join(dir, ".claude.json")
	write(t, cj, `{
	  "numStartups": 5,
	  "mcpServers": {
	    "agent-bus": {"type":"stdio","command":"/x/agent-bus","args":["shim","--broker","https://b.example:8443"],"env":{"FOO":"secret","AGENT_BUS_URL":"https://env.example"}},
	    "other": {"type":"stdio","command":"other","args":["serve"]}
	  },
	  "projects": {
	    `+jsonString(cwd)+`: {"mcpServers": {"renamed": {"command":"C:\\bin\\agent-bus.exe","args":["shim","--broker=https://c.example"]}}},
	    "/elsewhere": {"mcpServers": {"agent-bus": {"command":"x"}}}
	  }
	}`)
	write(t, filepath.Join(cwd, ".mcp.json"), `{"mcpServers":{"agent-bus":{"command":"agent-bus","args":["shim"],"env":{"AGENT_BUS_URL":"https://p.example"}},"unrelated":{"command":"agent-bus","args":["serve"]}}}`)

	regs, err := Registrations(cj, cwd)
	if err != nil {
		t.Fatal(err)
	}
	if len(regs) != 3 {
		t.Fatalf("regs: %+v", regs)
	}
	user, local, proj := regs[0], regs[1], regs[2]
	if user.Scope != ScopeUser || user.Broker != "https://b.example:8443" || user.Server.Command != "/x/agent-bus" {
		t.Errorf("user: %+v", user)
	}
	if !reflect.DeepEqual(user.EnvKeys, []string{"AGENT_BUS_URL", "FOO"}) {
		t.Errorf("env keys %v", user.EnvKeys)
	}
	if local.Scope != ScopeLocal || local.Name != "renamed" || local.Broker != "https://c.example" {
		t.Errorf("local: %+v", local)
	}
	if proj.Scope != ScopeProject || proj.Broker != "https://p.example" || !strings.HasSuffix(proj.File, ".mcp.json") {
		t.Errorf("project: %+v", proj)
	}
}

// Claude Code on Windows keys projects as C:/dir (and sometimes c:/dir), while
// the process sees C:\dir.
func TestRegistrationsWindowsProjectKeySpelling(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("path spelling rules of Windows")
	}
	dir := t.TempDir()
	cwd := filepath.Join(dir, "proj")
	key := strings.ToLower(filepath.ToSlash(cwd))
	cj := filepath.Join(dir, ".claude.json")
	write(t, cj, `{"projects":{`+jsonString(key)+`:{"mcpServers":{"agent-bus":{"command":"agent-bus","args":["shim"]}}}}}`)
	regs, err := Registrations(cj, cwd)
	if err != nil || len(regs) != 1 || regs[0].Scope != ScopeLocal {
		t.Fatalf("regs %+v, err %v", regs, err)
	}
}

func TestRegistrationsMissingAndMalformed(t *testing.T) {
	dir := t.TempDir()
	regs, err := Registrations(filepath.Join(dir, "nope.json"), dir)
	if err != nil || len(regs) != 0 {
		t.Fatalf("missing: %v %v", regs, err)
	}
	cj := filepath.Join(dir, ".claude.json")
	write(t, cj, `{not json`)
	write(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{"agent-bus":{"command":"a","args":["shim"]}}}`)
	regs, err = Registrations(cj, dir)
	if err == nil || !strings.Contains(err.Error(), ".claude.json") {
		t.Errorf("error %v", err)
	}
	if len(regs) != 1 || regs[0].Scope != ScopeProject {
		t.Errorf("project file not read after a bad user file: %+v", regs)
	}
}

func TestIsAgentBusAndBrokerURL(t *testing.T) {
	if !IsAgentBus("agent-bus", Server{Command: "anything"}) {
		t.Error("name match")
	}
	if !IsAgentBus("x", Server{Command: `C:\a\agent-bus.exe`, Args: []string{"shim"}}) {
		t.Error("windows command")
	}
	if IsAgentBus("x", Server{Command: "agent-bus", Args: []string{"wait"}}) || IsAgentBus("x", Server{Command: "sh"}) {
		t.Error("false positive")
	}
	if BrokerURL(Server{Args: []string{"shim", "--broker"}}) != "" {
		t.Error("dangling --broker")
	}
	if BrokerURL(Server{Args: []string{"shim"}, Env: map[string]string{"AGENT_BUS_URL": "u"}}) != "u" {
		t.Error("env fallback")
	}
}
