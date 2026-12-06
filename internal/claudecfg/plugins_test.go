package claudecfg

import (
	"os"
	"path/filepath"
	"testing"
)

type pluginEnv struct {
	paths Paths
	cwd   string
	root  string
}

func newPluginEnv(t *testing.T) pluginEnv {
	t.Helper()
	base := t.TempDir()
	t.Setenv("CLAUDE_CODE_PLUGIN_CACHE_DIR", "")
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(base, "cfg"))
	p, err := NewPaths()
	if err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(base, "repo")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	return pluginEnv{paths: p, cwd: cwd, root: cwd}
}

func (e pluginEnv) installed(t *testing.T, content string) {
	t.Helper()
	write(t, filepath.Join(e.paths.PluginsRoot(), "installed_plugins.json"), content)
}

func TestPluginsV2UserInstall(t *testing.T) {
	e := newPluginEnv(t)
	e.installed(t, `{"version":2,"plugins":{
	  "agent-bus@agent-bus":[{"scope":"user","installPath":"/c/agent-bus/0.1.0","version":"0.1.0","installedAt":"x"}],
	  "other@mkt":[{"scope":"user","installPath":"/c/o","version":"1"}]}}`)
	info := Plugins(e.paths.PluginsRoot(), e.paths.SettingsPaths(e.cwd), e.cwd)
	if info.State != PluginInstalled || len(info.Plugins) != 1 {
		t.Fatalf("%+v", info)
	}
	p := info.Plugins[0]
	if p.ID != "agent-bus@agent-bus" || p.Scope != "user" || p.InstallPath != "/c/agent-bus/0.1.0" || p.Version != "0.1.0" || !p.Enabled {
		t.Errorf("%+v", p)
	}
}

func TestPluginsOnlyTheApplicableRecordCounts(t *testing.T) {
	e := newPluginEnv(t)
	e.installed(t, `{"version":2,"plugins":{"agent-bus@agent-bus":[
	  {"scope":"project","projectPath":"/somewhere/else","installPath":"/c/p","version":"0.0.9"},
	  {"scope":"user","installPath":"/c/u","version":"0.1.0"}]}}`)
	info := Plugins(e.paths.PluginsRoot(), e.paths.SettingsPaths(e.cwd), e.cwd)
	if len(info.Plugins) != 1 || info.Plugins[0].Scope != "user" {
		t.Fatalf("%+v", info)
	}
	// a project install for another cwd alone gives none
	e.installed(t, `{"version":2,"plugins":{"agent-bus@agent-bus":[{"scope":"project","projectPath":"/somewhere/else","installPath":"/c/p"}]}}`)
	if info := Plugins(e.paths.PluginsRoot(), e.paths.SettingsPaths(e.cwd), e.cwd); info.State != PluginNone {
		t.Errorf("%+v", info)
	}
	// ... and one for this cwd counts
	e.installed(t, `{"version":2,"plugins":{"agent-bus@agent-bus":[{"scope":"local","projectPath":`+jsonString(e.cwd)+`,"installPath":"/c/p"}]}}`)
	if info := Plugins(e.paths.PluginsRoot(), e.paths.SettingsPaths(e.cwd), e.cwd); info.State != PluginInstalled {
		t.Errorf("%+v", info)
	}
}

func TestPluginsSingleObjectRecord(t *testing.T) {
	e := newPluginEnv(t)
	e.installed(t, `{"plugins":{"agent-bus@agent-bus":{"scope":"user","installPath":"/c/u","version":"0.1.0"}}}`)
	info := Plugins(e.paths.PluginsRoot(), e.paths.SettingsPaths(e.cwd), e.cwd)
	if info.State != PluginInstalled || info.Plugins[0].InstallPath != "/c/u" {
		t.Fatalf("%+v", info)
	}
}

func TestPluginsDisabled(t *testing.T) {
	e := newPluginEnv(t)
	e.installed(t, `{"version":2,"plugins":{"agent-bus@agent-bus":[{"scope":"user","installPath":"/c/u"}]}}`)
	write(t, e.paths.UserSettings(), `{"enabledPlugins":{"agent-bus@agent-bus":false}}`)
	info := Plugins(e.paths.PluginsRoot(), e.paths.SettingsPaths(e.cwd), e.cwd)
	if info.Plugins[0].Enabled {
		t.Error("user settings disable ignored")
	}
	// re-enabled in the project file, later file wins
	write(t, ProjectSettings(e.cwd), `{"enabledPlugins":{"agent-bus@agent-bus":true}}`)
	if info := Plugins(e.paths.PluginsRoot(), e.paths.SettingsPaths(e.cwd), e.cwd); !info.Plugins[0].Enabled {
		t.Error("project re-enable ignored")
	}
}

func TestPluginsDisabledInGitRootLocalFromSubdirectory(t *testing.T) {
	e := newPluginEnv(t)
	write(t, filepath.Join(e.root, ".git"), "gitdir: elsewhere") // a worktree marker
	sub := filepath.Join(e.root, "pkg", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	e.installed(t, `{"version":2,"plugins":{"agent-bus@agent-bus":[{"scope":"user","installPath":"/c/u"}]}}`)
	write(t, LocalSettings(e.root), `{"enabledPlugins":{"agent-bus@agent-bus":false}}`)
	info := Plugins(e.paths.PluginsRoot(), e.paths.SettingsPaths(sub), sub)
	if info.State != PluginInstalled || info.Plugins[0].Enabled {
		t.Fatalf("%+v", info)
	}
}

func TestPluginsUnknownAndMissing(t *testing.T) {
	e := newPluginEnv(t)
	if info := Plugins(e.paths.PluginsRoot(), nil, e.cwd); info.State != PluginNone {
		t.Errorf("missing file: %+v", info)
	}
	for _, bad := range []string{`not json`, `{"version":3}`, `{"plugins":{"agent-bus@agent-bus":"x"}}`, `[]`} {
		e.installed(t, bad)
		info := Plugins(e.paths.PluginsRoot(), nil, e.cwd)
		if info.State != PluginUnknown || info.Detail == "" {
			t.Errorf("%q: %+v", bad, info)
		}
	}
}

func TestSettingsEnv(t *testing.T) {
	e := newPluginEnv(t)
	write(t, e.paths.UserSettings(), `{"env":{"AGENT_BUS_URL":"https://user.example","N":3}}`)
	v, f := SettingsEnv(e.paths.SettingsPaths(e.cwd), "AGENT_BUS_URL")
	if v != "https://user.example" || f != e.paths.UserSettings() {
		t.Fatalf("%q %q", v, f)
	}
	write(t, LocalSettings(e.cwd), `{"env":{"AGENT_BUS_URL":"https://local.example"}}`)
	v, f = SettingsEnv(e.paths.SettingsPaths(e.cwd), "AGENT_BUS_URL")
	if v != "https://local.example" || f != LocalSettings(e.cwd) {
		t.Fatalf("local should win: %q %q", v, f)
	}
	if v, _ := SettingsEnv(e.paths.SettingsPaths(e.cwd), "N"); v != "" {
		t.Error("non-string value returned")
	}
	if v, _ := SettingsEnv(e.paths.SettingsPaths(e.cwd), "MISSING"); v != "" {
		t.Error("missing key returned a value")
	}
}
