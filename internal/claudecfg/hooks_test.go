package claudecfg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const exe = "/home/u/.local/bin/agent-bus"

func stopHandlers(t *testing.T, settings []byte) []StopHook {
	t.Helper()
	h, err := FindStopHooks(settings)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestApplyAddsToMissingAndEmpty(t *testing.T) {
	for _, in := range []string{"", "{}", `{"model":"x"}`} {
		out, change, err := ApplyStopHook([]byte(in), exe)
		if err != nil || change != ChangeAdded {
			t.Fatalf("%q: %v %s", in, err, change)
		}
		h := stopHandlers(t, out)
		if len(h) != 1 || !h[0].Exec || h[0].Command != exe {
			t.Fatalf("%q: %+v", in, h)
		}
		if !strings.Contains(string(out), `"timeout": 10`) {
			t.Errorf("no timeout:\n%s", out)
		}
	}
	out, _, _ := ApplyStopHook([]byte(`{"model":"x"}`), exe)
	if !strings.Contains(string(out), `"model": "x"`) {
		t.Errorf("lost key:\n%s", out)
	}
}

func TestApplyUpdatesInPlace(t *testing.T) {
	cases := map[string]string{
		"old exec path": `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/old/agent-bus","args":["hook","stop"],"timeout":10}]}]}}`,
		"shell form":    `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"agent-bus hook stop"}]}]}}`,
		"shell quoted":  `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"\"C:\\Program Files\\x\\agent-bus.exe\" hook stop"}]}]}}`,
		"windows exec":  `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"C:\\x\\agent-bus.exe","args":["hook","stop"]}]}]}}`,
	}
	for name, in := range cases {
		out, change, err := ApplyStopHook([]byte(in), exe)
		if err != nil || change != ChangeUpdated {
			t.Fatalf("%s: %v %s", name, err, change)
		}
		h := stopHandlers(t, out)
		if len(h) != 1 || h[0].Command != exe || !h[0].Exec {
			t.Errorf("%s: %+v", name, h)
		}
	}
}

func TestApplyIsIdempotentAndKeepsBytes(t *testing.T) {
	out, _, _ := ApplyStopHook([]byte(`{}`), exe)
	again, change, err := ApplyStopHook(out, exe)
	if err != nil || change != ChangeNone || string(again) != string(out) {
		t.Fatalf("second run: %v %s", err, change)
	}
	// a hand-formatted file that already holds the handler is returned as it is
	odd := []byte("{\n\t\"hooks\": {\"Stop\": [{\"hooks\": [{\"type\":\"command\",\"command\":\"" + exe + "\",\"args\":[\"hook\",\"stop\"],\"timeout\":10}]}]}\n}")
	again, change, _ = ApplyStopHook(odd, exe)
	if change != ChangeNone || string(again) != string(odd) {
		t.Errorf("odd formatting changed: %s", change)
	}
}

func TestApplyCollapsesDuplicatesAndKeepsOthers(t *testing.T) {
	in := `{"hooks":{
	  "Stop":[
	    {"matcher":"a","hooks":[{"type":"command","command":"other-tool"},{"type":"command","command":"agent-bus hook stop"}]},
	    {"hooks":[{"type":"command","command":"/x/agent-bus","args":["hook","stop"]}]},
	    {"hooks":[{"type":"command","command":"keep-me"}]}
	  ],
	  "PreToolUse":[{"hooks":[{"type":"command","command":"agent-bus hook stop"}]}]
	}}`
	out, change, err := ApplyStopHook([]byte(in), exe)
	if err != nil || change != ChangeUpdated {
		t.Fatal(err, change)
	}
	h := stopHandlers(t, out)
	if len(h) != 1 {
		t.Fatalf("handlers: %+v", h)
	}
	s := string(out)
	for _, want := range []string{"other-tool", "keep-me", `"matcher": "a"`, "PreToolUse"} {
		if !strings.Contains(s, want) {
			t.Errorf("lost %q:\n%s", want, s)
		}
	}
	var v struct {
		Hooks struct{ Stop []json.RawMessage }
	}
	if err := json.Unmarshal(out, &v); err != nil || len(v.Hooks.Stop) != 2 {
		t.Errorf("empty group not dropped: %d groups, %v", len(v.Hooks.Stop), err)
	}
}

func TestRemove(t *testing.T) {
	in := `{"a":1,"hooks":{"Stop":[{"hooks":[{"type":"command","command":"agent-bus hook stop"},{"type":"command","command":"other"}]},{"hooks":[{"type":"command","command":"/x/agent-bus","args":["hook","stop"]}]}],"SessionStart":[{"hooks":[]}]}}`
	out, n, err := RemoveStopHooks([]byte(in))
	if err != nil || n != 2 {
		t.Fatal(err, n)
	}
	s := string(out)
	if !strings.Contains(s, "other") || !strings.Contains(s, "SessionStart") || strings.Contains(s, "agent-bus") {
		t.Errorf("remove:\n%s", s)
	}
	// only our handler: the whole hooks key goes
	out, n, _ = RemoveStopHooks([]byte(`{"a":1,"hooks":{"Stop":[{"hooks":[{"type":"command","command":"agent-bus hook stop"}]}]}}`))
	if n != 1 || strings.Contains(string(out), "hooks") || !strings.Contains(string(out), `"a": 1`) {
		t.Errorf("hooks key left:\n%s", out)
	}
	// nothing to remove returns the input
	same, n, _ := RemoveStopHooks([]byte(`{"hooks":{"Stop":[]}}`))
	if n != 0 || string(same) != `{"hooks":{"Stop":[]}}` {
		t.Errorf("no-op changed bytes")
	}
}

func TestInvalidSettingsAreRefused(t *testing.T) {
	for _, bad := range []string{`{"hooks":`, `[]`, `{"hooks":[]}`, `{"hooks":{"Stop":{}}}`} {
		if _, _, err := ApplyStopHook([]byte(bad), exe); err == nil {
			t.Errorf("apply accepted %q", bad)
		}
		if _, err := FindStopHooks([]byte(bad)); err == nil {
			t.Errorf("find accepted %q", bad)
		}
		if _, _, err := RemoveStopHooks([]byte(bad)); err == nil {
			t.Errorf("remove accepted %q", bad)
		}
	}
}

func TestRecognitionIgnoresLookalikes(t *testing.T) {
	in := `{"hooks":{"Stop":[{"hooks":[
	  {"type":"command","command":"sh \"/p/plugin/agent-bus-launch\" hook stop"},
	  {"type":"command","command":"not-agent-bus hook stop"},
	  {"type":"command","command":"/x/agent-bus","args":["hook","start"]},
	  {"type":"http","command":"agent-bus hook stop"}]}]}}`
	if h := stopHandlers(t, []byte(in)); len(h) != 0 {
		t.Errorf("matched lookalikes: %+v", h)
	}
}

func TestWriteSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "settings.json")
	now := time.Date(2026, 12, 4, 10, 11, 12, 0, time.UTC)

	// a missing file is created with 0600, no backup
	res, err := WriteSettings(path, []byte("{}\n"), now)
	if err != nil || !res.Changed || res.Backup != "" {
		t.Fatalf("create: %+v %v", res, err)
	}
	checkMode(t, path, 0o600, "created")
	// equal bytes: nothing happens
	res, err = WriteSettings(path, []byte("{}\n"), now)
	if err != nil || res.Changed || res.Backup != "" {
		t.Fatalf("noop: %+v %v", res, err)
	}
	// a change makes a backup of the old content, keeps the mode
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	res, err = WriteSettings(path, []byte(`{"a":1}`), now)
	if err != nil || !res.Changed {
		t.Fatal(res, err)
	}
	if !strings.HasSuffix(res.Backup, ".agent-bus-backup-20261204-101112") {
		t.Errorf("backup name %s", res.Backup)
	}
	if b, _ := os.ReadFile(res.Backup); string(b) != "{}\n" {
		t.Errorf("backup content %q", b)
	}
	checkMode(t, res.Backup, 0o600, "backup")
	checkMode(t, path, 0o640, "mode not kept")
	// the same second again: the first backup is never overwritten
	res2, err := WriteSettings(path, []byte(`{"a":2}`), now)
	if err != nil || res2.Backup == res.Backup {
		t.Fatalf("backup reused: %+v %v", res2, err)
	}
	if b, _ := os.ReadFile(res.Backup); string(b) != "{}\n" {
		t.Errorf("first backup overwritten")
	}
}

// checkMode checks p's permission bits. Not on Windows, where Go reports
// 0666 or 0444 whatever the ACL says.
func checkMode(t *testing.T, p string, want os.FileMode, what string) {
	t.Helper()
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != want {
		t.Errorf("%s: mode %v, want %v", what, fi.Mode().Perm(), want)
	}
}

func TestWriteSettingsFollowsSymlink(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir()) // the backup path is reported resolved
	if err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(dir, "dotfiles", "settings.json")
	if err := os.MkdirAll(filepath.Dir(real), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "settings.json")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	res, err := WriteSettings(link, []byte(`{"x":1}`), time.Now())
	if err != nil || !res.Changed {
		t.Fatal(res, err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("symlink replaced by a file")
	}
	if b, _ := os.ReadFile(real); string(b) != `{"x":1}` {
		t.Errorf("target not written: %q", b)
	}
	if !strings.HasPrefix(res.Backup, filepath.Dir(real)) {
		t.Errorf("backup %s not beside the target", res.Backup)
	}
}

// With the Claude Code version unknown a new handler is the shell form, which
// every version runs, and an existing one is kept as it is.
func TestApplyStopHookShell(t *testing.T) {
	out, change, err := ApplyStopHookShell([]byte(`{}`), exe)
	if err != nil || change != ChangeAdded {
		t.Fatalf("%v %s", err, change)
	}
	h := stopHandlers(t, out)
	if len(h) != 1 || h[0].Exec || h[0].Command != ShellHookCommand(exe) || strings.Contains(string(out), `"args"`) {
		t.Fatalf("%+v\n%s", h, out)
	}
	for _, in := range []string{string(out), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"agent-bus hook stop"}]}]}}`} {
		again, change, err := ApplyStopHookShell([]byte(in), exe)
		if err != nil || change != ChangeNone || string(again) != in {
			t.Errorf("an existing handler should be kept: %v %s\n%s", err, change, again)
		}
	}
	// the exec form that is there stays too, and a duplicate still goes
	two := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"agent-bus","args":["hook","stop"]},{"type":"command","command":"agent-bus hook stop"}]}]}}`
	got, change, err := ApplyStopHookShell([]byte(two), exe)
	if err != nil || change != ChangeUpdated {
		t.Fatalf("%v %s", err, change)
	}
	if h := stopHandlers(t, got); len(h) != 1 || !h[0].Exec {
		t.Errorf("%+v", h)
	}
}
