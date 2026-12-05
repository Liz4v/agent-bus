package skills

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func TestEmbeddedSetMatchesDisk(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var onDisk []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(e.Name(), "SKILL.md")); err == nil {
			onDisk = append(onDisk, e.Name())
		}
	}
	sort.Strings(onDisk)
	names := Names()
	if len(names) != len(onDisk) {
		t.Fatalf("embedded %v, on disk %v", names, onDisk)
	}
	for i, n := range names {
		if n != onDisk[i] {
			t.Fatalf("embedded %v, on disk %v", names, onDisk)
		}
		want, err := os.ReadFile(filepath.Join(n, "SKILL.md"))
		if err != nil {
			t.Fatal(err)
		}
		got, err := Read(n)
		if err != nil || !bytes.Equal(got, want) {
			t.Errorf("skill %s differs from disk (err %v)", n, err)
		}
	}
	if _, err := Read(Hostmaster); err != nil {
		t.Errorf("hostmaster skill: %v", err)
	}
	if _, err := Read("nope"); err == nil {
		t.Error("Read of an unknown skill succeeded")
	}
}

// The plugin is the repository root, listed once in .claude-plugin/marketplace.json
// (D3, D20). These tests keep that file, the launcher and the root layout in
// the shape Claude Code needs, and the plugin's skills are the very files this
// package embeds (the test above).

const repoRoot = ".."

type marketplace struct {
	Name    string `json:"name"`
	Plugins []map[string]json.RawMessage
}

func readMarketplace(t *testing.T) marketplace {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot, ".claude-plugin", "marketplace.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m marketplace
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("marketplace.json: %v", err)
	}
	return m
}

func str(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("not a string: %s", raw)
	}
	return s
}

func TestMarketplaceHasOneUnixOnlyEntry(t *testing.T) {
	m := readMarketplace(t)
	if m.Name != "agent-bus" || len(m.Plugins) != 1 {
		t.Fatalf("name %q, %d plugins", m.Name, len(m.Plugins))
	}
	e := m.Plugins[0]
	if str(t, e["name"]) != "agent-bus" || str(t, e["source"]) != "./" {
		t.Errorf("entry name/source: %s %s", e["name"], e["source"])
	}
	for _, forbidden := range []string{"skills", "commands", "agents", "engines"} {
		if _, ok := e[forbidden]; ok {
			t.Errorf("the entry has %q (an override, or a key Claude Code 2.0.15 to 2.1.75 rejects)", forbidden)
		}
	}

	// the MCP server: sh, the launcher, shim
	var servers map[string]struct {
		Command string   `json:"command"`
		Args    []string `json:"args"`
	}
	if err := json.Unmarshal(e["mcpServers"], &servers); err != nil || len(servers) != 1 {
		t.Fatalf("mcpServers: %v %s", err, e["mcpServers"])
	}
	srv, ok := servers["agent-bus"]
	if !ok || srv.Command != "sh" || len(srv.Args) != 2 || srv.Args[0] != "${CLAUDE_PLUGIN_ROOT}/plugin/agent-bus-launch" || srv.Args[1] != "shim" {
		t.Errorf("mcp server: %+v", srv)
	}

	// the Stop hook: an inline object, one handler, shell form with no args
	var hooks map[string][]struct {
		Hooks []map[string]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(e["hooks"], &hooks); err != nil {
		t.Fatalf("hooks must be an inline object of event arrays: %v", err)
	}
	groups, ok := hooks["Stop"]
	if len(hooks) != 1 || !ok || len(groups) != 1 || len(groups[0].Hooks) != 1 {
		t.Fatalf("hooks: %s", e["hooks"])
	}
	h := groups[0].Hooks[0]
	if _, has := h["args"]; has {
		t.Error("the hook has args: an older Claude Code would run a bare sh that reads the hook input as a script (B1)")
	}
	if str(t, h["type"]) != "command" || str(t, h["command"]) != `sh "${CLAUDE_PLUGIN_ROOT}/plugin/agent-bus-launch" hook stop` || string(h["timeout"]) != "10" {
		t.Errorf("hook handler: %v", h)
	}

	// the launcher the entry points at exists
	if _, err := os.Stat(filepath.Join(repoRoot, "plugin", "agent-bus-launch")); err != nil {
		t.Errorf("launcher: %v", err)
	}
}

func TestPluginRootHoldsNoOtherComponents(t *testing.T) {
	for _, p := range []string{
		".mcp.json", ".lsp.json", "SKILL.md",
		filepath.Join("hooks", "hooks.json"), filepath.Join(".claude-plugin", "plugin.json"),
		"bin", "agents", "commands", "output-styles", "themes", "workflows", "monitors",
	} {
		if _, err := os.Lstat(filepath.Join(repoRoot, p)); err == nil {
			t.Errorf("%s exists at the repository root, so Claude Code would load it as part of the plugin", p)
		}
	}
	for _, name := range Names() {
		if _, err := os.Stat(filepath.Join(repoRoot, "skills", name, "SKILL.md")); err != nil {
			t.Errorf("skill %s: %v", name, err)
		}
	}
}

var semverRe = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func parseSemver(t *testing.T, s string) [3]int {
	t.Helper()
	m := semverRe.FindStringSubmatch(s)
	if m == nil {
		t.Fatalf("%q is not X.Y.Z", s)
	}
	var out [3]int
	for i := range out {
		out[i], _ = strconv.Atoi(m[i+1])
	}
	return out
}

// D11: tools/release sets the entry's version in the release commit; on main
// it stays at the last release, never ahead of VERSION.
func TestPluginVersionFollowsVERSION(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot, "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	version := strings.TrimSpace(string(raw))
	base, dev := strings.CutSuffix(version, "+dev")
	for _, e := range readMarketplace(t).Plugins {
		v := str(t, e["version"])
		if !dev {
			if v != base {
				t.Errorf("entry version %s, VERSION %s: a release commit must carry the same version", v, version)
			}
			continue
		}
		got, want := parseSemver(t, v), parseSemver(t, base)
		for i := range got {
			if got[i] != want[i] {
				if got[i] > want[i] {
					t.Errorf("entry version %s is ahead of VERSION %s", v, version)
				}
				break
			}
		}
	}
}
