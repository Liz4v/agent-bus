package claudecfg

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Liz4v/agent-bus/internal/platform"
)

// PluginState is what is known about the agent-bus plugin.
type PluginState int

const (
	// PluginNone: installed_plugins.json is missing or lists no agent-bus install that applies here.
	PluginNone PluginState = iota
	// PluginInstalled: at least one applicable install.
	PluginInstalled
	// PluginUnknown: the file exists but its format isn't one we recognise.
	PluginUnknown
)

// Plugin is one applicable install of the agent-bus plugin.
type Plugin struct {
	ID          string
	Scope       string
	InstallPath string
	Version     string
	ProjectPath string
	// Enabled follows enabledPlugins in the settings files (the default is true).
	Enabled bool
}

// PluginInfo is the result of Plugins.
type PluginInfo struct {
	State   PluginState
	Plugins []Plugin
	Detail  string // why the state is unknown
}

type pluginRecord struct {
	Scope       string `json:"scope"`
	InstallPath string `json:"installPath"`
	Version     string `json:"version"`
	ProjectPath string `json:"projectPath"`
}

// parsePluginFile reads installed_plugins.json: the version 2 layout
// {"version":2,"plugins":{id:[record,...]}}, also accepting one record object
// per id. ok is false for any other shape.
func parsePluginFile(data []byte) (map[string][]pluginRecord, bool) {
	var top struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if json.Unmarshal(data, &top) != nil || top.Plugins == nil {
		return nil, false
	}
	out := map[string][]pluginRecord{}
	for id, raw := range top.Plugins {
		var many []pluginRecord
		if json.Unmarshal(raw, &many) == nil {
			out[id] = many
			continue
		}
		var one pluginRecord
		if json.Unmarshal(raw, &one) == nil {
			out[id] = []pluginRecord{one}
			continue
		}
		return nil, false
	}
	return out, true
}

func samePath(a, b string) bool { return platform.SamePath(a, b) }

// Plugins finds the installed agent-bus plugin (an id starting "agent-bus@")
// that applies to cwd: user scope installs, and project or local installs
// whose projectPath is cwd (or the git root above it). settingsPaths, lowest
// priority first (Paths.SettingsPaths), decide whether it is enabled.
func Plugins(pluginsRoot string, settingsPaths []string, cwd string) PluginInfo {
	data, err := os.ReadFile(filepath.Join(pluginsRoot, "installed_plugins.json"))
	if errors.Is(err, os.ErrNotExist) {
		return PluginInfo{State: PluginNone}
	}
	if err != nil {
		return PluginInfo{State: PluginUnknown, Detail: err.Error()}
	}
	byID, ok := parsePluginFile(data)
	if !ok {
		return PluginInfo{State: PluginUnknown, Detail: "installed_plugins.json has a format this version doesn't know"}
	}
	root := GitRoot(cwd)
	var info PluginInfo
	for id, recs := range byID {
		if !strings.HasPrefix(id, "agent-bus@") {
			continue
		}
		for _, r := range recs {
			switch r.Scope {
			case "user", "":
			case "project", "local":
				if !samePath(r.ProjectPath, cwd) && !samePath(r.ProjectPath, root) {
					continue
				}
			default:
				continue
			}
			info.Plugins = append(info.Plugins, Plugin{
				ID: id, Scope: r.Scope, InstallPath: r.InstallPath, Version: r.Version,
				ProjectPath: r.ProjectPath, Enabled: pluginEnabled(settingsPaths, id),
			})
		}
	}
	if len(info.Plugins) > 0 {
		info.State = PluginInstalled
		sortPlugins(info.Plugins)
	}
	return info
}

func sortPlugins(p []Plugin) {
	for i := 1; i < len(p); i++ {
		for j := i; j > 0 && (p[j].ID < p[j-1].ID || (p[j].ID == p[j-1].ID && p[j].Scope < p[j-1].Scope)); j-- {
			p[j], p[j-1] = p[j-1], p[j]
		}
	}
}

func pluginEnabled(settingsPaths []string, id string) bool {
	enabled := true
	for _, p := range settingsPaths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var s struct {
			EnabledPlugins map[string]bool `json:"enabledPlugins"`
		}
		if json.Unmarshal(data, &s) != nil {
			continue
		}
		if v, ok := s.EnabledPlugins[id]; ok {
			enabled = v
		}
	}
	return enabled
}

// SettingsEnv returns env.<key> from the settings files (the later path wins)
// and the file it came from; "" when none sets it.
func SettingsEnv(settingsPaths []string, key string) (value, file string) {
	for _, p := range settingsPaths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var s struct {
			Env map[string]any `json:"env"`
		}
		if json.Unmarshal(data, &s) != nil {
			continue
		}
		if v, ok := s.Env[key].(string); ok && v != "" {
			value, file = v, p
		}
	}
	return value, file
}
