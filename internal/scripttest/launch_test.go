package scripttest

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const launcher = "../../plugin/agent-bus-launch"

// fakeBinary is a stand-in agent-bus that shows its arguments and stdin using
// only shell builtins (the tests run with a PATH that holds nothing else).
const fakeBinary = `#!/bin/sh
printf 'args:%s\n' "$*"
while IFS= read -r line; do printf 'in:%s\n' "$line"; done
`

type launchEnv struct {
	t    *testing.T
	home string
	path string // the only PATH directory
	env  map[string]string
}

func newLaunchEnv(t *testing.T) *launchEnv {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the launcher is for Linux and macOS")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	return &launchEnv{t: t, home: t.TempDir(), path: t.TempDir(), env: map[string]string{}}
}

func (l *launchEnv) install(dir string) string {
	l.t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		l.t.Fatal(err)
	}
	p := filepath.Join(dir, "agent-bus")
	if err := os.WriteFile(p, []byte(fakeBinary), 0o755); err != nil {
		l.t.Fatal(err)
	}
	return p
}

// run starts `sh launcher args...` with HOME and PATH confined to the test.
func (l *launchEnv) run(stdin string, args ...string) (code int, stdout, stderr string) {
	l.t.Helper()
	sh, _ := exec.LookPath("sh")
	cmd := exec.Command(sh, append([]string{launcher}, args...)...)
	cmd.Env = []string{"HOME=" + l.home, "PATH=" + l.path}
	for k, v := range l.env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdin = strings.NewReader(stdin)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		l.t.Fatal(err)
	}
	return code, out.String(), errb.String()
}

// skipIfSystemInstall skips a "nothing is installed" test on a machine that
// has agent-bus in one of the absolute fallback locations.
func skipIfSystemInstall(t *testing.T) {
	t.Helper()
	for _, p := range []string{"/opt/homebrew/bin/agent-bus", "/usr/local/bin/agent-bus", "/usr/bin/agent-bus"} {
		if _, err := os.Stat(p); err == nil {
			t.Skip(p + " exists on this machine")
		}
	}
}

func TestLauncherFindsTheBinaryOnPATH(t *testing.T) {
	l := newLaunchEnv(t)
	l.install(l.path)
	code, out, _ := l.run("", "shim", "--broker", "https://h:7700")
	if code != 0 || !strings.Contains(out, "args:shim --broker https://h:7700") {
		t.Errorf("exit %d, out %q", code, out)
	}
}

func TestLauncherFindsTheInstallScriptsDirectory(t *testing.T) {
	l := newLaunchEnv(t)
	want := l.install(filepath.Join(l.home, ".local", "bin"))
	code, out, _ := l.run("", "--which")
	if code != 0 || strings.TrimSpace(out) != want {
		t.Errorf("--which: exit %d, %q, want %q", code, out, want)
	}
	if code, out, _ := l.run("", "shim"); code != 0 || !strings.Contains(out, "args:shim") {
		t.Errorf("run: exit %d, %q", code, out)
	}
}

func TestLauncherSearchOrder(t *testing.T) {
	l := newLaunchEnv(t)
	local := l.install(filepath.Join(l.home, ".local", "bin"))
	l.install(filepath.Join(l.home, "bin"))
	if _, out, _ := l.run("", "--which"); strings.TrimSpace(out) != local {
		t.Errorf("~/.local/bin should come first: %q", out)
	}
	onPath := l.install(l.path)
	if _, out, _ := l.run("", "--which"); strings.TrimSpace(out) != onPath {
		t.Errorf("PATH should beat ~/.local/bin: %q", out)
	}
	override := l.install(filepath.Join(t.TempDir(), "elsewhere"))
	l.env["AGENT_BUS_BIN"] = override
	if _, out, _ := l.run("", "--which"); strings.TrimSpace(out) != override {
		t.Errorf("AGENT_BUS_BIN should win: %q", out)
	}
	// an override that isn't executable is ignored, not an error
	l.env["AGENT_BUS_BIN"] = filepath.Join(t.TempDir(), "missing")
	if _, out, _ := l.run("", "--which"); strings.TrimSpace(out) != onPath {
		t.Errorf("a bad override should fall through: %q", out)
	}
}

func TestLauncherPassesArgumentsAndStdinThrough(t *testing.T) {
	l := newLaunchEnv(t)
	l.install(l.path)
	code, out, _ := l.run("one\ntwo\n", "hook", "stop")
	if code != 0 || !strings.Contains(out, "args:hook stop") || !strings.Contains(out, "in:one") || !strings.Contains(out, "in:two") {
		t.Errorf("exit %d, out %q", code, out)
	}
}

func TestLauncherIgnoresNonExecutableFiles(t *testing.T) {
	skipIfSystemInstall(t)
	l := newLaunchEnv(t)
	p := filepath.Join(l.path, "agent-bus")
	if err := os.WriteFile(p, []byte(fakeBinary), 0o644); err != nil { // no exec bit
		t.Fatal(err)
	}
	if code, _, _ := l.run("", "--which"); code != 1 {
		t.Errorf("a non-executable file counted: exit %d", code)
	}
}

func TestLauncherHookWithoutABinaryIsSilent(t *testing.T) {
	skipIfSystemInstall(t)
	l := newLaunchEnv(t)
	code, out, errOut := l.run("{}", "hook", "stop")
	if code != 0 || out != "" || errOut != "" {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestLauncherShimWithoutABinaryExplainsHowToInstall(t *testing.T) {
	skipIfSystemInstall(t)
	l := newLaunchEnv(t)
	code, out, errOut := l.run("", "shim")
	if code != 1 || out != "" {
		t.Errorf("exit %d, stdout %q", code, out)
	}
	if !strings.Contains(errOut, "install.sh") || !strings.Contains(errOut, "agent-bus register") {
		t.Errorf("stderr: %q", errOut)
	}
	if code, out, _ := l.run("", "--which"); code != 1 || out != "" {
		t.Errorf("--which with no binary: exit %d, %q", code, out)
	}
}

func TestLauncherSyntax(t *testing.T) {
	l := newLaunchEnv(t)
	sh, _ := exec.LookPath("sh")
	if out, err := exec.Command(sh, "-n", launcher).CombinedOutput(); err != nil {
		t.Errorf("sh -n: %v\n%s", err, out)
	}
	_ = l
}
