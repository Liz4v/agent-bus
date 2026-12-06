package doctor

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/claudecfg"
	"github.com/Liz4v/agent-bus/internal/client"
)

const secret = "SECRET-CREDENTIAL-VALUE-123"

// fx is a doctor Env over temp directories and fakes: no real environment,
// no real claude CLI, no network.
type fx struct {
	t       *testing.T
	out     *bytes.Buffer
	env     *Env
	cfgDir  string // broker files
	claude  string // Claude Code config dir
	cwd     string
	exe     string
	vars    map[string]string // the injected process environment
	onPath  map[string]string // LookPath answers
	cmds    map[string]string // program -> output of the injected runner
	cmdErr  map[string]error
	ran     []string
	brokers []string
}

func newFx(t *testing.T) *fx {
	t.Helper()
	base := tempDir(t)
	f := &fx{t: t, out: &bytes.Buffer{}, vars: map[string]string{"CLAUDECODE": ""}, onPath: map[string]string{}, cmds: map[string]string{}, cmdErr: map[string]error{}}
	f.cfgDir = filepath.Join(base, "agent-bus")
	f.claude = filepath.Join(base, "claude")
	f.cwd = filepath.Join(base, "project")
	if err := os.MkdirAll(f.cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", f.claude)
	t.Setenv("CLAUDE_CODE_PLUGIN_CACHE_DIR", "")
	tmp := shortTemp(t)
	f.exe = filepath.Join(base, "bin", "agent-bus")
	writeFile(t, f.exe, "binary", 0o755)
	paths, err := claudecfg.NewPaths()
	if err != nil {
		t.Fatal(err)
	}
	f.env = &Env{
		Stdout: f.out, ConfigDir: f.cfgDir, Claude: paths, Cwd: f.cwd,
		GOOS: runtime.GOOS, Version: "v1.0.0",
		Executable: func() (string, error) { return f.exe, nil },
		LookPath: func(name string) (string, error) {
			if p, ok := f.onPath[name]; ok {
				return p, nil
			}
			return "", errors.New("not found")
		},
		// no test reaches a network by accident: live tests install client.New
		NewClient: func(client.Config) (*client.Client, error) { return nil, errors.New("no network in this test") },
		Getenv:    func(k string) string { return f.vars[k] },
		TempDir:   tmp,
		UID:       os.Getuid(),
		Exec: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("runner called without a timeout")
			}
			f.ran = append(f.ran, name+" "+strings.Join(args, " "))
			return []byte(f.cmds[name]), f.cmdErr[name]
		},
	}
	return f
}

func writeFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// broker saves a broker file.
func (f *fx) broker(url string, fp, cred bool) {
	f.t.Helper()
	bf := brokerfile.File{URL: url, Account: "alice"}
	if fp {
		bf.Fingerprint = "SHA256:pinned"
	}
	if cred {
		bf.Credential = secret
	}
	if err := brokerfile.Save(f.cfgDir, bf); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fx) run(flagURL, envURL string) (int, string) {
	f.t.Helper()
	f.out.Reset()
	code := f.env.Run(context.Background(), flagURL, envURL)
	return code, f.out.String()
}

// line returns the report line that starts with "<LEVEL> <area>:".
func line(t *testing.T, report, level, area string) string {
	t.Helper()
	for _, l := range strings.Split(report, "\n") {
		if strings.HasPrefix(l, level) && strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(l, level)), area+":") {
			return l
		}
	}
	t.Fatalf("no %q line for %q in:\n%s", level, area, report)
	return ""
}

func TestBinaryOnPathIsOK(t *testing.T) {
	f := newFx(t)
	f.onPath["agent-bus"] = f.exe
	_, out := f.run("", "")
	if l := line(t, out, "OK  ", "binary"); !strings.Contains(l, "v1.0.0") || !strings.Contains(l, f.exe) {
		t.Errorf("line: %s", l)
	}
}

func TestBinaryOnPathBySymlinkIsTheSameFile(t *testing.T) {
	f := newFx(t)
	link := filepath.Join(tempDir(t), "agent-bus")
	if err := os.Symlink(f.exe, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	f.onPath["agent-bus"] = link
	_, out := f.run("", "")
	line(t, out, "OK  ", "binary")
}

func TestBinaryNotOnPathWarns(t *testing.T) {
	f := newFx(t)
	_, out := f.run("", "")
	line(t, out, "WARN", "binary")
	if !strings.Contains(out, "fix: add "+filepath.Dir(f.exe)) {
		t.Errorf("no PATH fix:\n%s", out)
	}
}

func TestBinaryDifferentOneFirstOnPathWarnsWithBothVersions(t *testing.T) {
	f := newFx(t)
	other := filepath.Join(tempDir(t), "agent-bus")
	writeFile(t, other, "other", 0o755)
	f.onPath["agent-bus"] = other
	f.cmds[other] = "agent-bus v0.0.9\n"
	_, out := f.run("", "")
	l := line(t, out, "WARN", "binary")
	if !strings.Contains(l, "v0.0.9") || !strings.Contains(l, "v1.0.0") || !strings.Contains(l, other) {
		t.Errorf("line: %s", l)
	}
	if len(f.ran) != 1 || f.ran[0] != other+" version" {
		t.Errorf("ran %v", f.ran)
	}
}

func TestResolutionSources(t *testing.T) {
	f := newFx(t)
	f.broker("https://one.example:7700", true, true)
	_, out := f.run("", "")
	if l := line(t, out, "OK  ", "broker"); !strings.Contains(l, "https://one.example:7700") || !strings.Contains(l, "only broker file") {
		t.Errorf("default: %s", l)
	}
	f.broker("https://two.example:7700", true, true)
	code, out := f.run("", "")
	if code != 1 {
		t.Errorf("several: exit %d", code)
	}
	if l := line(t, out, "FAIL", "broker"); !strings.Contains(l, "one.example") || !strings.Contains(l, "two.example") {
		t.Errorf("several: %s", l)
	}
	_, out = f.run("https://one.example:7700", "https://two.example:7700")
	if l := line(t, out, "OK  ", "broker"); !strings.Contains(l, "one.example") || !strings.Contains(l, "--broker") {
		t.Errorf("flag should win: %s", l)
	}
	_, out = f.run("", "https://two.example:7700")
	if l := line(t, out, "OK  ", "broker"); !strings.Contains(l, "two.example") || !strings.Contains(l, "AGENT_BUS_URL") {
		t.Errorf("env: %s", l)
	}
}

func TestResolutionFromTheClaudeSettingsEnv(t *testing.T) {
	f := newFx(t)
	f.broker("https://one.example:7700", true, true)
	f.broker("https://two.example:7700", true, true)
	settings := f.env.Claude.UserSettings()
	writeFile(t, settings, `{"env":{"AGENT_BUS_URL":"https://two.example:7700"}}`, 0o600)
	_, out := f.run("", "")
	if l := line(t, out, "OK  ", "broker"); !strings.Contains(l, "two.example") || !strings.Contains(l, "Claude Code settings env") || !strings.Contains(l, settings) {
		t.Errorf("settings env: %s", l)
	}
	// the process environment beats the settings env
	_, out = f.run("", "https://one.example:7700")
	if l := line(t, out, "OK  ", "broker"); !strings.Contains(l, "one.example") || strings.Contains(l, "Claude Code settings") {
		t.Errorf("process env should win: %s", l)
	}
}

func TestResolutionNoBrokerAndBadURLAndBrokenFile(t *testing.T) {
	f := newFx(t)
	code, out := f.run("", "")
	if code != 1 || !strings.Contains(line(t, out, "FAIL", "broker"), "no broker is set up") || !strings.Contains(out, "invite") {
		t.Errorf("none: %d\n%s", code, out)
	}
	_, out = f.run("http://insecure.example", "")
	if l := line(t, out, "FAIL", "broker"); !strings.Contains(l, "https") {
		t.Errorf("http: %s", l)
	}
	writeFile(t, filepath.Join(f.cfgDir, "brokers", "stray.json"), `{"url":"https://x.example:7700"}`, 0o600)
	_, out = f.run("", "")
	if l := line(t, out, "FAIL", "broker"); !strings.Contains(l, "stray.json") {
		t.Errorf("misnamed file should name its path: %s", l)
	}
}

func TestBrokerFileRows(t *testing.T) {
	f := newFx(t)
	url := "https://one.example:7700"

	_, out := f.run(url, "")
	if l := line(t, out, "FAIL", "broker file"); !strings.Contains(l, "does not exist") {
		t.Errorf("missing: %s", l)
	}

	f.broker(url, false, false)
	code, out := f.run(url, "")
	line(t, out, "OK  ", "broker file")
	line(t, out, "FAIL", "pin")
	if code != 1 || !strings.Contains(out, "agent-bus pin --broker "+url) {
		t.Errorf("no pin: %d\n%s", code, out)
	}

	f.broker(url, true, false)
	_, out = f.run(url, "")
	line(t, out, "OK  ", "pin")
	if l := line(t, out, "FAIL", "account"); !strings.Contains(l, "no credential") {
		t.Errorf("no credential: %s", l)
	}

	f.broker(url, true, true)
	_, out = f.run(url, "")
	if l := line(t, out, "OK  ", "pin"); !strings.Contains(l, "SHA256:pinned") {
		t.Errorf("pin line: %s", l)
	}
	if l := line(t, out, "OK  ", "account"); !strings.Contains(l, "alice") || !strings.Contains(l, "credential present") {
		t.Errorf("account line: %s", l)
	}
	if strings.Contains(out, secret) {
		t.Fatalf("the credential was printed:\n%s", out)
	}
}

func TestBrokerFileLooseModeFailsOnUnix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("modes are not checked on Windows")
	}
	f := newFx(t)
	url := "https://one.example:7700"
	f.broker(url, true, true)
	rel, _ := brokerfile.PathFor(url)
	if err := os.Chmod(filepath.Join(f.cfgDir, rel), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := f.run(url, "")
	if l := line(t, out, "FAIL", "broker file"); !strings.Contains(l, "mode 644") || code != 1 {
		t.Errorf("loose mode: %d %s", code, l)
	}
	if !strings.Contains(out, "chmod 600") || strings.Contains(out, secret) {
		t.Errorf("output:\n%s", out)
	}
}

func TestBrokerFileUnparseable(t *testing.T) {
	f := newFx(t)
	url := "https://one.example:7700"
	rel, _ := brokerfile.PathFor(url)
	writeFile(t, filepath.Join(f.cfgDir, rel), `{not json`, 0o600)
	_, out := f.run(url, "")
	if l := line(t, out, "FAIL", "broker file"); !strings.Contains(l, "not valid") {
		t.Errorf("unparseable: %s", l)
	}
}

func TestReportShapeAndExitCode(t *testing.T) {
	f := newFx(t)
	code, out := f.run("", "")
	if code != 1 || !strings.Contains(out, "     fix: ") {
		t.Errorf("a FAIL gives exit 1 and a fix line: %d\n%s", code, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, "ok,") || !strings.Contains(last, "failure(s)") {
		t.Errorf("summary line: %q", last)
	}
	// only WARNs: exit 0 (a complete file would go live; here the file is
	// absent for an explicit URL, so use the binary row alone)
	if got := f.env.report([]Check{{Area: "x", Level: Warn, Msg: "m", Fix: "do it\nand this"}, {Area: "y", Level: OK, Msg: "fine", Fix: "ignored"}}); got != 0 {
		t.Errorf("warnings only: exit %d", got)
	}
	if !strings.Contains(f.out.String(), "     fix: do it\n          and this\n") || strings.Contains(f.out.String(), "ignored") {
		t.Errorf("fix layout:\n%s", f.out.String())
	}
}

// D15: no direct os.Getenv in this package, so a test run from Claude Code's
// Bash tool (CLAUDECODE=1 inherited) behaves like any other.
func TestNoDirectEnvironmentAccess(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"os.Getenv", "os.LookupEnv", "os.Environ"} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s uses %s; go through Env", name, bad)
			}
		}
	}
}

// tempDir is tempDir(t) with symlinks and Windows 8.3 short names resolved,
// the way the code under test reports paths (macOS /var is /private/var,
// Windows runners have RUNNER~1 for runneradmin).
func tempDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// shortTemp is a short, resolved directory (mode 0700): a wake socket path must
// fit in about 100 bytes, and macOS's default temp directory alone takes 50.
func shortTemp(t *testing.T) string {
	t.Helper()
	parent := ""
	if _, err := os.Stat("/tmp"); err == nil {
		parent = "/tmp"
	}
	d, err := os.MkdirTemp(parent, "ab")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	if err := os.Chmod(d, 0o700); err != nil {
		t.Fatal(err)
	}
	if r, err := filepath.EvalSymlinks(d); err == nil {
		d = r
	}
	return d
}
