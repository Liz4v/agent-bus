package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
)

func TestBrokerRefusesBadMaxAttachment(t *testing.T) {
	for _, v := range []string{"0", "-5"} {
		var buf bytes.Buffer
		if code := runBroker(context.Background(), []string{"--max-attachment", v}, &buf); code != 2 {
			t.Errorf("--max-attachment %s: exit %d, want 2", v, code)
		}
		if !strings.Contains(buf.String(), "max-attachment") {
			t.Errorf("--max-attachment %s: message %q", v, buf.String())
		}
	}
}

func TestNewLoggerLevels(t *testing.T) {
	for _, c := range []struct {
		env          string
		debug, info  bool
		warnsAboutIt bool
	}{
		{"", false, true, false},
		{"info", false, true, false},
		{"debug", true, true, false},
		{"DEBUG", true, true, false},
		{"warn", false, false, false},
		{"error", false, false, false},
		{"verbose", false, true, true},
	} {
		var buf bytes.Buffer
		log := newLogger(&buf, c.env)
		warned := strings.Contains(buf.String(), "ignoring AGENT_BUS_LOG")
		buf.Reset()
		log.Debug("d")
		log.Info("i")
		out := buf.String()
		if got := strings.Contains(out, "msg=d"); got != c.debug {
			t.Errorf("AGENT_BUS_LOG=%q: debug logged = %v", c.env, got)
		}
		if got := strings.Contains(out, "msg=i"); got != c.info {
			t.Errorf("AGENT_BUS_LOG=%q: info logged = %v", c.env, got)
		}
		if warned != c.warnsAboutIt {
			t.Errorf("AGENT_BUS_LOG=%q: warned = %v", c.env, warned)
		}
	}
}

func TestBuildVersionFallsBackToDev(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	for in, want := range map[string]string{
		"v0.1.0":                   "v0.1.0",
		"v0.1.0+dev.abc1234.dirty": "v0.1.0+dev.abc1234.dirty",
		"":                         "dev",
		"has space":                "dev",
		strings.Repeat("x", 65):    "dev",
		"tab\there":                "dev",
	} {
		version = in
		if got := buildVersion(); got != want {
			t.Errorf("buildVersion(%q) = %q, want %q", in, got, want)
		}
	}
	version = "has space"
	var out bytes.Buffer
	if code := run([]string{"version"}, strings.NewReader(""), &out, &out); code != 0 || out.String() != "agent-bus dev\n" {
		t.Errorf("version printed %q (exit %d)", out.String(), code)
	}
}

// runCLI runs the command line with a non-terminal stdin and an empty config
// directory, so a human-only command stops at its terminal check.
func runCLI(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Setenv("AGENT_BUS_CONFIG_DIR", t.TempDir())
	t.Setenv("AGENT_BUS_URL", "")
	var out, errb bytes.Buffer
	code = run(args, strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

func TestAdminUsageErrorsExit2(t *testing.T) {
	for name, args := range map[string][]string{
		"no action":        {"admin"},
		"unknown action":   {"admin", "frobnicate", "--broker", "https://h:7700"},
		"missing NAME":     {"admin", "approve", "--broker", "https://h:7700"},
		"non-integer N":    {"admin", "max", "many", "--broker", "https://h:7700"},
		"missing N":        {"admin", "max", "--broker", "https://h:7700"},
		"extra positional": {"admin", "approve", "bob", "alice", "--broker", "https://h:7700"},
		"list with NAME":   {"admin", "list", "bob", "--broker", "https://h:7700"},
		"no broker":        {"admin", "list"},
		"bad flag":         {"admin", "list", "--nope"},
	} {
		code, _, stderr := runCLI(t, args...)
		if code != 2 {
			t.Errorf("%s: exit %d, want 2 (%s)", name, code, stderr)
		}
		if name != "no broker" && name != "bad flag" && !strings.Contains(stderr, "usage: agent-bus admin") {
			t.Errorf("%s: no usage in %q", name, stderr)
		}
	}
}

func TestAdminFlagsBeforeOrAfterThePositional(t *testing.T) {
	for _, args := range [][]string{
		{"admin", "approve", "bob", "--broker", "https://h:7700"},
		{"admin", "approve", "--broker", "https://h:7700", "bob"},
		{"admin", "max", "3", "--broker", "https://h:7700"},
		{"admin", "reject", "--broker=https://h:7700", "bob"},
		{"admin", "list", "--broker", "https://h:7700"},
		{"admin", "invite", "bob", "--broker", "https://h:7700"},
		// A NAME starting with '-' is a name, not a flag (review of PR 3).
		{"admin", "reject", "-h", "--broker", "https://h:7700"},
		{"admin", "remove", "-x", "--broker", "https://h:7700"},
		{"admin", "approve", "--broker", "https://h:7700", "--", "-h"},
	} {
		code, _, stderr := runCLI(t, args...)
		// It reached the flow: stdin is not a terminal, a human-only refusal.
		if code != 1 || !strings.Contains(stderr, "human-only") || strings.Contains(stderr, "no broker URL") {
			t.Errorf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
}

func TestInviteNeedsABrokerAndPrintsTheCommand(t *testing.T) {
	if code, _, stderr := runCLI(t, "invite"); code != 2 || !strings.Contains(stderr, "no broker URL") {
		t.Errorf("invite without --broker: exit %d, %q", code, stderr)
	}
	// Not pinned here: an error, not a usage error.
	if code, _, stderr := runCLI(t, "invite", "--broker", "https://h:7700", "--name", "bob"); code != 1 || !strings.Contains(stderr, "not pinned") {
		t.Errorf("invite unpinned: exit %d, %q", code, stderr)
	}
}

func TestInviteBadFlagAndPrintsCommandWhenPinned(t *testing.T) {
	if code, _, _ := runCLI(t, "invite", "--nope"); code != 2 {
		t.Errorf("invite --nope: exit %d, want 2", code)
	}
	dir := t.TempDir()
	t.Setenv("AGENT_BUS_CONFIG_DIR", dir)
	t.Setenv("AGENT_BUS_URL", "")
	const pin = "SHA256:" + "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	if err := brokerfile.Save(dir, brokerfile.File{URL: "https://h:7700", Fingerprint: pin}); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := runInvite([]string{"--broker", "https://h:7700", "--name", "bob"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errb.String())
	}
	want := "agent-bus register --broker https://h:7700 --fingerprint " + pin + " --name bob"
	if !strings.Contains(out.String(), want) {
		t.Errorf("stdout lacks %q:\n%s", want, out.String())
	}
}

func TestInviteReportsNoConfigDir(t *testing.T) {
	t.Setenv("AGENT_BUS_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if _, err := os.UserHomeDir(); err == nil {
		t.Skip("a home directory is still found")
	}
	var out, errb bytes.Buffer
	if code := runInvite([]string{"--broker", "https://h:7700"}, strings.NewReader(""), &out, &errb); code != 1 || !strings.Contains(errb.String(), "configuration directory") {
		t.Errorf("exit %d, stderr %q", code, errb.String())
	}
}

func TestRegisterAndPinTakeFingerprintAndInvite(t *testing.T) {
	for _, args := range [][]string{
		{"register", "--broker", "https://h:7700", "--name", "bob", "--fingerprint", "SHA256:x", "--invite", "code"},
		{"pin", "--broker", "https://h:7700", "--fingerprint", "SHA256:x"},
	} {
		code, _, stderr := runCLI(t, args...)
		if code != 1 || !strings.Contains(stderr, "human-only") {
			t.Errorf("%v: exit %d, %q", args, code, stderr)
		}
	}
	// claim takes neither flag.
	if code, _, _ := runCLI(t, "claim", "--broker", "https://h:7700", "--name", "bob", "--fingerprint", "SHA256:x"); code != 2 {
		t.Errorf("claim --fingerprint: exit %d, want 2", code)
	}
	if code, _, _ := runCLI(t, "pin", "--broker", "https://h:7700", "--invite", "x"); code != 2 {
		t.Errorf("pin --invite: exit %d, want 2", code)
	}
}

func TestUsageListsAdminAndInvite(t *testing.T) {
	for _, want := range []string{"admin ", "invite ", "--fingerprint", "--invite"} {
		if !strings.Contains(usage, want) {
			t.Errorf("usage lacks %q", want)
		}
	}
}
