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
}

// NewPaths returns the paths for the current environment.
func NewPaths() (Paths, error) {
	d, err := ConfigDir()
	if err != nil {
		return Paths{}, err
	}
	return Paths{Config: d}, nil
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
// first: the user settings, the cwd's project file and local file, and, when
// the git root differs from cwd, the root's project file and local file (since
// Claude Code 2.1.211 the local file lives at the repository root; the root's
// value wins).
func (p Paths) SettingsPaths(cwd string) []string {
	out := []string{p.UserSettings(), ProjectSettings(cwd), LocalSettings(cwd)}
	if root := GitRoot(cwd); root != "" && root != cwd {
		out = append(out, ProjectSettings(root), LocalSettings(root))
	}
	return out
}
