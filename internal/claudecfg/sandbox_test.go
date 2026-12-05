package claudecfg

import (
	"path/filepath"
	"strings"
	"testing"
)

const waitPat = "/opt/ab/agent-bus wait --socket *"

func sandboxFiles(t *testing.T, user string, others ...string) []string {
	t.Helper()
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "user.json")}
	write(t, paths[0], user)
	for i, o := range others {
		p := filepath.Join(dir, "o"+string(rune('a'+i))+".json")
		write(t, p, o)
		paths = append(paths, p)
	}
	return paths
}

func TestSandboxOffAndSkipped(t *testing.T) {
	if st := Sandbox(sandboxFiles(t, `{}`), "linux", "/run/user/1/x", waitPat); st.Enabled || st.Blocked {
		t.Errorf("default is off: %+v", st)
	}
	if st := Sandbox(sandboxFiles(t, `{"sandbox":{"enabled":false}}`), "linux", "/x", waitPat); st.Blocked {
		t.Errorf("explicitly off: %+v", st)
	}
	if st := Sandbox(sandboxFiles(t, `{"sandbox":{"enabled":true}}`), "windows", "/x", waitPat); !st.Skipped || st.Blocked {
		t.Errorf("windows: %+v", st)
	}
	// a later file turns it off again
	if st := Sandbox(sandboxFiles(t, `{"sandbox":{"enabled":true}}`, `{"sandbox":{"enabled":false}}`), "linux", "/x", waitPat); st.Enabled {
		t.Errorf("later file ignored: %+v", st)
	}
}

func TestSandboxBlocked(t *testing.T) {
	files := sandboxFiles(t, `{"sandbox":{"enabled":true}}`)
	lin := Sandbox(files, "linux", "/run/user/1000/agent-bus", waitPat)
	if !lin.Blocked || !strings.Contains(lin.Verdict, "seccomp") || len(lin.Fixes) != 2 {
		t.Fatalf("linux: %+v", lin)
	}
	if !strings.Contains(lin.Fixes[0], `"excludedCommands": ["/opt/ab/agent-bus wait --socket *"]`) {
		t.Errorf("fix 1: %s", lin.Fixes[0])
	}
	if !strings.Contains(lin.Note, files[0]) || strings.Contains(lin.Note, "Nix") {
		t.Errorf("note: %s", lin.Note)
	}
	mac := Sandbox(files, "darwin", "/var/folders/ab/T/agent-bus", waitPat)
	if !mac.Blocked || len(mac.Fixes) != 3 || !strings.Contains(mac.Fixes[1], "allowUnixSockets") {
		t.Fatalf("darwin: %+v", mac)
	}
	nix := Sandbox(files, "linux", "/x", "/nix/store/abc-agent-bus/bin/agent-bus wait --socket *")
	if !strings.Contains(nix.Note, "follow it after an upgrade") {
		t.Errorf("nix note: %s", nix.Note)
	}
}

func TestSandboxAllowed(t *testing.T) {
	on := `"enabled":true`
	cases := []struct {
		name, goos, dir, settings, by string
	}{
		{"all sockets", "linux", "/run/x", `{"sandbox":{` + on + `,"network":{"allowAllUnixSockets":true}}}`, "allowAllUnixSockets"},
		{"parent dir on darwin", "darwin", "/Users/u/tmp/agent-bus", `{"sandbox":{` + on + `,"network":{"allowUnixSockets":["/Users/u/tmp"]}}}`, "allowUnixSockets"},
		{"the dir itself", "darwin", "/Users/u/tmp/agent-bus", `{"sandbox":{` + on + `,"network":{"allowUnixSockets":["/Users/u/tmp/agent-bus"]}}}`, "allowUnixSockets"},
		{"private spelling", "darwin", "/var/folders/ab/T/agent-bus", `{"sandbox":{` + on + `,"network":{"allowUnixSockets":["/private/var/folders/ab/T/agent-bus"]}}}`, "allowUnixSockets"},
		{"excluded exact pattern", "linux", "/run/x", `{"sandbox":{` + on + `,"excludedCommands":["/opt/ab/agent-bus wait --socket *"]}}`, "excludedCommands"},
		{"excluded wider glob", "linux", "/run/x", `{"sandbox":{` + on + `,"excludedCommands":["Bash(/opt/ab/agent-bus *)"]}}`, "excludedCommands"},
	}
	for _, c := range cases {
		st := Sandbox(sandboxFiles(t, c.settings), c.goos, c.dir, waitPat)
		if st.Blocked || st.AllowedBy != c.by {
			t.Errorf("%s: %+v", c.name, st)
		}
	}
}

func TestSandboxNotAllowed(t *testing.T) {
	on := `"enabled":true`
	cases := []struct{ name, goos, dir, settings string }{
		{"sibling prefix", "darwin", "/tmp/ab/agent-bus", `{"sandbox":{` + on + `,"network":{"allowUnixSockets":["/tmp/a"]}}}`},
		{"allowUnixSockets ignored on linux", "linux", "/tmp/agent-bus", `{"sandbox":{` + on + `,"network":{"allowUnixSockets":["/tmp/agent-bus"]}}}`},
		{"other excluded command", "linux", "/x", `{"sandbox":{` + on + `,"excludedCommands":["docker *","/opt/ab/agent-bus status"]}}`},
		{"other binary", "linux", "/x", `{"sandbox":{` + on + `,"excludedCommands":["/usr/bin/agent-bus *"]}}`},
		{"all sockets false", "linux", "/x", `{"sandbox":{` + on + `,"network":{"allowAllUnixSockets":false}}}`},
	}
	for _, c := range cases {
		if st := Sandbox(sandboxFiles(t, c.settings), c.goos, c.dir, waitPat); !st.Blocked {
			t.Errorf("%s: should block: %+v", c.name, st)
		}
	}
}
