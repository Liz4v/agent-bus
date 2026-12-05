package claudecfg

import (
	"os"
	"path/filepath"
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
	want := []string{p.UserSettings(), ProjectSettings(sub), LocalSettings(sub), ProjectSettings(root), LocalSettings(root)}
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
