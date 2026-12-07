package claudecfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPathsFromEnv(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	t.Setenv("CLAUDE_CODE_PLUGIN_CACHE_DIR", "")
	p, err := NewPaths()
	if err != nil {
		t.Fatal(err)
	}
	if p.Config != cfg || p.UserSettings() != filepath.Join(cfg, "settings.json") ||
		p.ClaudeJSON() != filepath.Join(cfg, ".claude.json") || p.Skills() != filepath.Join(cfg, "skills") ||
		p.PluginsRoot() != filepath.Join(cfg, "plugins") {
		t.Fatalf("paths: %+v", p)
	}
	plug := t.TempDir()
	t.Setenv("CLAUDE_CODE_PLUGIN_CACHE_DIR", plug)
	if p.PluginsRoot() != plug {
		t.Errorf("PluginsRoot = %q", p.PluginsRoot())
	}
}

func TestDefaultsUnderHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	p, err := NewPaths()
	if err != nil {
		t.Fatal(err)
	}
	if p.Config != filepath.Join(home, ".claude") || p.ClaudeJSON() != filepath.Join(home, ".claude.json") {
		t.Fatalf("defaults: %+v, %s", p, p.ClaudeJSON())
	}
}

func TestSettingsPathsIncludeTheGitRoot(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// .git as a file, as in a worktree
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if GitRoot(sub) != root {
		t.Fatalf("GitRoot = %q", GitRoot(sub))
	}
	p := Paths{Config: filepath.Join(t.TempDir(), "c")}
	got := p.SettingsPaths(sub)
	want := []string{p.UserSettings(), ProjectSettings(sub), LocalSettings(sub), LocalSettings(root)}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] %s != %s", i, got[i], want[i])
		}
	}
	if n := len(p.SettingsPaths(root)); n != 3 {
		t.Errorf("at the root: %d paths", n)
	}
}

// TestSettingsPathsManaged: the administrator's file and its drop-ins come
// last, in name order, so they win.
func TestSettingsPathsManaged(t *testing.T) {
	m := t.TempDir()
	d := filepath.Join(m, "managed-settings.d")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"20-b.json", "10-a.json", "note.txt"} {
		if err := os.WriteFile(filepath.Join(d, n), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cwd := t.TempDir()
	p := Paths{Config: filepath.Join(t.TempDir(), "c"), Managed: m}
	got := p.SettingsPaths(cwd)
	want := []string{p.UserSettings(), ProjectSettings(cwd), LocalSettings(cwd),
		filepath.Join(m, "managed-settings.json"), filepath.Join(d, "10-a.json"), filepath.Join(d, "20-b.json")}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if ManagedDir("linux") != "/etc/claude-code" || ManagedDir("plan9") != "" {
		t.Error("ManagedDir")
	}
}
