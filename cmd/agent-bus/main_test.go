package main

import (
	"bytes"
	"context"
	"net"
	"os"
	"path/filepath"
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
	isolate(t)
	t.Setenv("AGENT_BUS_CONFIG_DIR", t.TempDir())
	t.Setenv("AGENT_BUS_URL", "")
	var out, errb bytes.Buffer
	code = run(args, strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

// isolate keeps a test away from the developer's real Claude Code config, home
// directory, PATH binaries and environment: doctor and setup look up `claude`
// and `agent-bus` on PATH and read the Claude config, and this suite is often
// run from Claude Code's own Bash tool (CLAUDECODE is set there).
func isolate(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("CLAUDE_CODE_PLUGIN_CACHE_DIR", filepath.Join(home, "plugins"))
	t.Setenv("CLAUDECODE", "")
	t.Setenv("PATH", t.TempDir())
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
		if name == "no broker" && !strings.Contains(stderr, "no broker is set up here") {
			t.Errorf("no broker: message %q", stderr)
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
		if code != 1 || !strings.Contains(stderr, "human-only") || strings.Contains(stderr, "no broker is set up") {
			t.Errorf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
}

func TestInviteNeedsABrokerAndPrintsTheCommand(t *testing.T) {
	if code, _, stderr := runCLI(t, "invite"); code != 2 || !strings.Contains(stderr, "no broker is set up here") {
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
	for _, want := range []string{"admin ", "invite ", "--fingerprint", "--invite", "doctor ", "setup ", "setup --remove", "install-skills", "[--hostmaster]", "(human only, needs a terminal)", "only broker file"} {
		if !strings.Contains(usage, want) {
			t.Errorf("usage lacks %q", want)
		}
	}
}

// withBrokerFiles sets up isolated dirs and one broker file per url.
func withBrokerFiles(t *testing.T, urls ...string) string {
	t.Helper()
	isolate(t)
	dir := t.TempDir()
	t.Setenv("AGENT_BUS_CONFIG_DIR", dir)
	t.Setenv("AGENT_BUS_URL", "")
	for _, u := range urls {
		if err := brokerfile.Save(dir, brokerfile.File{URL: u, Fingerprint: "SHA256:abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"}); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestDefaultBrokerForStatusAdminAndInvite(t *testing.T) {
	withBrokerFiles(t, "https://h:7700")
	var out, errb bytes.Buffer
	if code := run([]string{"invite", "--name", "bob"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("invite: exit %d, %q", code, errb.String())
	}
	if !strings.Contains(out.String(), "agent-bus register --broker https://h:7700") {
		t.Errorf("invite stdout: %q", out.String())
	}
	if !strings.Contains(errb.String(), "using broker https://h:7700 (the only broker set up here)") {
		t.Errorf("invite stderr lacks the default note: %q", errb.String())
	}
	if strings.Contains(out.String(), "using broker") {
		t.Errorf("the note leaked into stdout: %q", out.String())
	}
	// status reaches the flow (the broker file has no credential)
	out.Reset()
	errb.Reset()
	code := run([]string{"status"}, strings.NewReader(""), &out, &errb)
	if strings.Contains(errb.String(), "no broker is set up") || strings.Contains(errb.String(), "several") {
		t.Errorf("status did not use the default: %d %q", code, errb.String())
	}
	if !strings.Contains(errb.String(), "using broker https://h:7700") {
		t.Errorf("status lacks the note: %q", errb.String())
	}
	// admin reaches the human-only gate
	out.Reset()
	errb.Reset()
	if code := run([]string{"admin", "list"}, strings.NewReader(""), &out, &errb); code != 1 || !strings.Contains(errb.String(), "human-only") {
		t.Errorf("admin list: exit %d, %q", code, errb.String())
	}
}

func TestNoBrokerAndSeveralBrokersExit2(t *testing.T) {
	withBrokerFiles(t)
	for _, args := range [][]string{{"status"}, {"invite"}, {"admin", "list"}} {
		var out, errb bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &errb); code != 2 || !strings.Contains(errb.String(), "no broker is set up here") {
			t.Errorf("%v with none: exit %d, %q", args, code, errb.String())
		}
	}
	withBrokerFiles(t, "https://b:7700", "https://a:7700")
	for _, args := range [][]string{{"status"}, {"invite"}, {"admin", "list"}} {
		var out, errb bytes.Buffer
		code := run(args, strings.NewReader(""), &out, &errb)
		e := errb.String()
		if code != 2 || !strings.Contains(e, "several brokers") || strings.Index(e, "https://a:7700") > strings.Index(e, "https://b:7700") {
			t.Errorf("%v with several: exit %d, %q", args, code, e)
		}
	}
}

func TestEnvBeatsDefaultAndTrustCommandsStillNeedABroker(t *testing.T) {
	withBrokerFiles(t, "https://a:7700", "https://b:7700")
	t.Setenv("AGENT_BUS_URL", "https://b:7700")
	var out, errb bytes.Buffer
	if code := run([]string{"invite"}, strings.NewReader(""), &out, &errb); code != 0 || !strings.Contains(out.String(), "--broker https://b:7700") {
		t.Errorf("env: exit %d, %q %q", code, out.String(), errb.String())
	}
	if strings.Contains(errb.String(), "the only broker") {
		t.Errorf("env was announced as a default: %q", errb.String())
	}
	// register, pin, unpin and claim never default.
	withBrokerFiles(t, "https://a:7700")
	for _, args := range [][]string{{"register", "--name", "bob"}, {"pin"}, {"unpin"}, {"claim", "--name", "bob"}} {
		out.Reset()
		errb.Reset()
		if code := run(args, strings.NewReader(""), &out, &errb); code != 2 || !strings.Contains(errb.String(), "no broker URL") {
			t.Errorf("%v: exit %d, %q", args, code, errb.String())
		}
	}
}

func TestDoctorReportsAnUnreachableBrokerWithoutATerminal(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	t.Setenv("AGENT_BUS_CONFIG_DIR", dir)
	t.Setenv("AGENT_BUS_URL", "")
	// a closed loopback port: nothing answers, and no DNS or network is needed
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	const pin = "SHA256:" + "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	const cred = "CREDENTIAL-MUST-NOT-APPEAR"
	if err := brokerfile.Save(dir, brokerfile.File{URL: "https://" + addr, Fingerprint: pin, Credential: cred, Account: "alice"}); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	code := run([]string{"doctor"}, strings.NewReader(""), &out, &errb)
	if code != 1 {
		t.Fatalf("exit %d, want 1\nstdout:\n%s\nstderr:\n%s", code, out.String(), errb.String())
	}
	got := out.String()
	if !strings.Contains(got, "FAIL live: cannot reach the broker") || !strings.Contains(got, "OK   broker: https://"+addr) {
		t.Errorf("report:\n%s", got)
	}
	if strings.Contains(got, cred) || strings.Contains(errb.String(), cred) {
		t.Error("the credential was printed")
	}
}

func TestDoctorUsageAndResolution(t *testing.T) {
	if code, _, _ := runCLI(t, "doctor", "--nope"); code != 2 {
		t.Errorf("bad flag: exit %d, want 2", code)
	}
	if code, _, stderr := runCLI(t, "doctor", "extra"); code != 2 || !strings.Contains(stderr, "usage: agent-bus doctor") {
		t.Errorf("extra argument: exit %d, %q", code, stderr)
	}
	// no broker file: a FAIL row, not a usage error
	code, stdout, _ := runCLI(t, "doctor")
	if code != 1 || !strings.Contains(stdout, "FAIL broker: no broker is set up") {
		t.Errorf("no broker: exit %d\n%s", code, stdout)
	}
}

func TestInstallSkillsWritesRewritesAndLeavesLinksAlone(t *testing.T) {
	isolate(t)
	cfg := os.Getenv("CLAUDE_CONFIG_DIR")
	var out, errb bytes.Buffer
	if code := run([]string{"install-skills"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "written "+filepath.Join(cfg, "skills", "agent-bus")) {
		t.Errorf("output: %s", out.String())
	}
	if _, err := os.Stat(filepath.Join(cfg, "skills", "agent-bus", "SKILL.md")); err != nil {
		t.Error("SKILL.md not written")
	}
	if _, err := os.Stat(filepath.Join(cfg, "skills", "agent-bus-hostmaster")); err == nil {
		t.Error("the hostmaster skill was written without --hostmaster")
	}
	// a second run changes nothing; a new build version rewrites the stamp
	out.Reset()
	if code := run([]string{"install-skills"}, strings.NewReader(""), &out, &errb); code != 0 || !strings.Contains(out.String(), "unchanged") {
		t.Errorf("second run: exit %d, %q", code, out.String())
	}
	old := version
	version = "v9.9.9"
	t.Cleanup(func() { version = old })
	out.Reset()
	if code := run([]string{"install-skills", "--hostmaster"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "written "+filepath.Join(cfg, "skills", "agent-bus")) || !strings.Contains(out.String(), "agent-bus-hostmaster") {
		t.Errorf("rewrite with --hostmaster: %s", out.String())
	}
	if b, _ := os.ReadFile(filepath.Join(cfg, "skills", "agent-bus", ".agent-bus-skill.json")); !strings.Contains(string(b), "v9.9.9") {
		t.Errorf("stamp: %s", b)
	}
}

func TestInstallSkillsLeavesADeveloperLinkAlone(t *testing.T) {
	isolate(t)
	cfg := os.Getenv("CLAUDE_CONFIG_DIR")
	checkout := filepath.Join(t.TempDir(), "agent-bus")
	if err := os.MkdirAll(checkout, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "SKILL.md"), []byte("dev"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cfg, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(checkout, filepath.Join(cfg, "skills", "agent-bus")); err != nil {
		t.Skip("cannot make symlinks here:", err)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"install-skills"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "left alone") || !strings.Contains(out.String(), "developer link") {
		t.Errorf("output: %s", out.String())
	}
	if b, _ := os.ReadFile(filepath.Join(checkout, "SKILL.md")); string(b) != "dev" {
		t.Error("the link target was overwritten")
	}
	if code, _, _ := runCLI(t, "install-skills", "--nope"); code != 2 {
		t.Errorf("bad flag: exit %d", code)
	}
}

func TestSetupRefusesWithoutATerminal(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	t.Setenv("AGENT_BUS_CONFIG_DIR", dir)
	t.Setenv("AGENT_BUS_URL", "")
	const pin = "SHA256:" + "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"
	if err := brokerfile.Save(dir, brokerfile.File{URL: "https://h:7700", Fingerprint: pin, Credential: "c", Account: "a"}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"setup"}, {"setup", "--remove"}} {
		var out, errb bytes.Buffer
		code := run(args, strings.NewReader("yes\n"), &out, &errb)
		if code != 1 || !strings.Contains(errb.String(), "human-only") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errb.String())
		}
		if strings.Contains(out.String(), "doctor") {
			t.Errorf("%v: doctor ran after a refusal:\n%s", args, out.String())
		}
	}
	if _, err := os.Stat(os.Getenv("CLAUDE_CONFIG_DIR")); err == nil {
		t.Error("a refused setup wrote the Claude config")
	}
}

func TestSetupFlagParsing(t *testing.T) {
	for name, args := range map[string][]string{
		"remove with broker": {"setup", "--remove", "--broker", "https://h:7700"},
		"bad flag":           {"setup", "--nope"},
		"extra argument":     {"setup", "now"},
	} {
		if code, _, _ := runCLI(t, args...); code != 2 {
			t.Errorf("%s: exit %d, want 2", name, code)
		}
	}
}
