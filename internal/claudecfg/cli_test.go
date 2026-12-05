package claudecfg

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestFindClaude(t *testing.T) {
	home := t.TempDir()
	none := func(string) (string, error) { return "", errors.New("not found") }
	isFile := func(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Mode().IsRegular() }

	if _, ok := FindClaude("linux", home, none, isFile); ok {
		t.Error("found nothing, reported something")
	}
	if p, ok := FindClaude("linux", home, func(string) (string, error) { return "/usr/bin/claude", nil }, isFile); !ok || p != "/usr/bin/claude" {
		t.Errorf("PATH: %q %v", p, ok)
	}
	fallback := filepath.Join(home, ".claude", "local", "claude")
	write(t, fallback, "#!/bin/sh")
	if p, ok := FindClaude("linux", home, none, isFile); !ok || p != fallback {
		t.Errorf("fallback: %q %v", p, ok)
	}
	local := filepath.Join(home, ".local", "bin", "claude")
	write(t, local, "#!/bin/sh")
	if p, _ := FindClaude("linux", home, none, isFile); p != local {
		t.Errorf("~/.local/bin should come first: %q", p)
	}
}

func TestFindClaudeWindowsNeedsAnExe(t *testing.T) {
	home := t.TempDir()
	isFile := func(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Mode().IsRegular() }
	cmd := func(string) (string, error) { return `C:\npm\claude.cmd`, nil }
	if p, ok := FindClaude("windows", home, cmd, isFile); ok {
		t.Errorf("a .cmd-only install counted: %q", p)
	}
	exe := func(string) (string, error) { return `C:\bin\claude.exe`, nil }
	if p, ok := FindClaude("windows", home, exe, isFile); !ok || p != `C:\bin\claude.exe` {
		t.Errorf("exe: %q %v", p, ok)
	}
	f := filepath.Join(home, ".local", "bin", "claude.exe")
	write(t, f, "MZ")
	if p, ok := FindClaude("windows", home, cmd, isFile); !ok || p != f {
		t.Errorf("fallback exe: %q %v", p, ok)
	}
}

func TestMCPArgv(t *testing.T) {
	if got := MCPAddJSON("user", "agent-bus", `{"a":1}`); !reflect.DeepEqual(got, []string{"mcp", "add-json", "--scope", "user", "agent-bus", `{"a":1}`}) {
		t.Errorf("add-json: %v", got)
	}
	if got := MCPRemove("user", "agent-bus"); !reflect.DeepEqual(got, []string{"mcp", "remove", "agent-bus", "--scope", "user"}) {
		t.Errorf("remove: %v", got)
	}
}

func TestClaudeVersion(t *testing.T) {
	run := func(out string, err error) Runner {
		return func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("no timeout set")
			}
			if len(args) != 1 || args[0] != "--version" {
				t.Errorf("args %v", args)
			}
			return []byte(out), err
		}
	}
	for out, want := range map[string]string{"2.1.337 (Claude Code)\n": "2.1.337", "1.0.9": "1.0.9"} {
		if v, ok := ClaudeVersion(context.Background(), run(out, nil), "claude"); !ok || v != want {
			t.Errorf("%q: %q %v", out, v, ok)
		}
	}
	for _, bad := range []string{"garbage", ""} {
		if _, ok := ClaudeVersion(context.Background(), run(bad, nil), "claude"); ok {
			t.Errorf("%q parsed", bad)
		}
	}
	if _, ok := ClaudeVersion(context.Background(), run("2.1.337", errors.New("boom")), "claude"); ok {
		t.Error("a failed run parsed")
	}
}

func TestVersionAtLeast(t *testing.T) {
	cases := []struct {
		have string
		want bool
	}{{"2.1.139", true}, {"2.1.337", true}, {"2.2.0", true}, {"3.0.0", true}, {"2.1.138", false}, {"2.0.999", false}, {"1.9.9", false}}
	for _, c := range cases {
		if got, ok := VersionAtLeast(c.have, ExecHooksMin); !ok || got != c.want {
			t.Errorf("%s: %v %v", c.have, got, ok)
		}
	}
	if _, ok := VersionAtLeast("x", ExecHooksMin); ok {
		t.Error("garbage parsed")
	}
}

func TestManualAddCommand(t *testing.T) {
	linux := ManualAddCommand("linux", "/home/u/my bin/it's/agent-bus", "https://b.example:8443")
	want := `claude mcp add --scope user agent-bus -- '/home/u/my bin/it'\''s/agent-bus' shim --broker https://b.example:8443`
	if linux != want {
		t.Errorf("linux:\n%s\nwant\n%s", linux, want)
	}
	win := ManualAddCommand("windows", `C:/Program Files/it's/agent-bus.exe`, "https://b.example")
	wantWin := `claude mcp add --scope user agent-bus -- 'C:/Program Files/it''s/agent-bus.exe' shim --broker 'https://b.example'`
	if win != wantWin {
		t.Errorf("windows:\n%s\nwant\n%s", win, wantWin)
	}
	for _, c := range []string{linux, win} {
		if strings.Contains(c, "{") {
			t.Errorf("JSON in the manual command: %s", c)
		}
	}
}
