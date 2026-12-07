// Package claudecfg is the only code that knows where Claude Code keeps its
// files and how they are shaped: the config directory, user and project
// settings, ~/.claude.json, installed plugins, skills and the claude CLI. It
// parses and edits bytes and offers a few small file writers; `setup`,
// `doctor` and `install-skills` build on it.
package claudecfg

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
)

// ConfigDir is $CLAUDE_CONFIG_DIR, else ~/.claude.
func ConfigDir() (string, error) {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot find the Claude Code configuration directory: %w", err)
	}
	return filepath.Join(home, ".claude"), nil
}

// Paths holds the locations derived from one config directory.
type Paths struct {
	Config string
	// Managed is the directory of the administrator's managed settings
	// ("" when there is none to read, as in tests).
	Managed string
}

// ManagedDir is where an administrator's managed-settings.json lives for goos.
func ManagedDir(goos string) string {
	switch goos {
	case "linux":
		return "/etc/claude-code"
	case "darwin":
		return "/Library/Application Support/ClaudeCode"
	case "windows":
		return `C:\Program Files\ClaudeCode`
	}
	return ""
}

// NewPaths returns the paths for the current environment.
func NewPaths() (Paths, error) {
	d, err := ConfigDir()
	if err != nil {
		return Paths{}, err
	}
	return Paths{Config: d, Managed: ManagedDir(runtime.GOOS)}, nil
}

// UserSettings is <config>/settings.json.
func (p Paths) UserSettings() string { return filepath.Join(p.Config, "settings.json") }

// ClaudeJSON is where user and local scope MCP servers live: with
// CLAUDE_CONFIG_DIR set it is <config>/.claude.json, else ~/.claude.json
// (which sits next to, not inside, ~/.claude).
func (p Paths) ClaudeJSON() string {
	if os.Getenv("CLAUDE_CONFIG_DIR") != "" {
		return filepath.Join(p.Config, ".claude.json")
	}
	return filepath.Join(filepath.Dir(p.Config), ".claude.json")
}

// Skills is <config>/skills.
func (p Paths) Skills() string { return filepath.Join(p.Config, "skills") }

// PluginsRoot is $CLAUDE_CODE_PLUGIN_CACHE_DIR, else <config>/plugins.
func (p Paths) PluginsRoot() string {
	if d := os.Getenv("CLAUDE_CODE_PLUGIN_CACHE_DIR"); d != "" {
		return d
	}
	return filepath.Join(p.Config, "plugins")
}

// ProjectSettings is <cwd>/.claude/settings.json.
func ProjectSettings(cwd string) string { return filepath.Join(cwd, ".claude", "settings.json") }

// LocalSettings is <cwd>/.claude/settings.local.json.
func LocalSettings(cwd string) string { return filepath.Join(cwd, ".claude", "settings.local.json") }

// GitRoot returns the nearest directory at or above cwd that holds a .git
// (a directory, or a file in a worktree), or "" when there is none.
func GitRoot(cwd string) string {
	dir := cwd
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// SettingsPaths lists the settings files that apply for cwd, lowest priority
// first: the user settings, the cwd's project file and local file, the local
// file at the repository root when it differs from cwd (since Claude Code
// 2.1.211; the root's value wins), and the administrator's managed settings
// (managed-settings.json, then the managed-settings.d/*.json drop-ins in
// name order), which win over everything. The project file is read from cwd
// only, never from the repository root.
func (p Paths) SettingsPaths(cwd string) []string {
	out := []string{p.UserSettings(), ProjectSettings(cwd), LocalSettings(cwd)}
	if root := GitRoot(cwd); root != "" && root != cwd {
		out = append(out, LocalSettings(root))
	}
	if p.Managed != "" {
		out = append(out, filepath.Join(p.Managed, "managed-settings.json"))
		drops, _ := filepath.Glob(filepath.Join(p.Managed, "managed-settings.d", "*.json"))
		sort.Strings(drops)
		out = append(out, drops...)
	}
	return out
}
