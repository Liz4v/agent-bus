package scripttest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

const installer = "../../install.sh"

// fakeAgentBus is what the "release asset" contains: it answers `version`.
const fakeAgentBus = "#!/bin/sh\necho agent-bus v9.9.9\n"

// release serves a fake GitHub release over httptest and records the paths
// that were requested.
type release struct {
	srv   *httptest.Server
	mu    sync.Mutex
	paths []string
	files map[string][]byte // served by URL path
}

func newRelease(t *testing.T) *release {
	t.Helper()
	r := &release{files: map[string][]byte{}}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.paths = append(r.paths, req.URL.Path)
		b, ok := r.files[req.URL.Path]
		r.mu.Unlock()
		if !ok {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

// publish serves asset and a SHA256SUMS that lists it, under prefix
// ("/latest/download" or "/download/v1.2.3").
func (r *release) publish(prefix, asset string, content []byte) {
	sum := sha256.Sum256(content)
	r.set(prefix+"/"+asset, content)
	r.set(prefix+"/SHA256SUMS", []byte(hex.EncodeToString(sum[:])+"  "+asset+"\n"))
}

// set serves content at a URL path. The server runs in other goroutines, and
// a subprocess's HTTP request is no synchronisation the race detector sees.
func (r *release) set(path string, content []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.files[path] = content
}

func (r *release) requested() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.paths, " ")
}

type installEnv struct {
	t    *testing.T
	fake string // directory with fake uname, getconf and sysctl
	dir  string // install directory
	env  map[string]string
}

func newInstallEnv(t *testing.T) *installEnv {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is for Linux and macOS")
	}
	for _, tool := range []string{"sh", "awk", "mktemp", "sha256sum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("needs " + tool)
		}
	}
	if _, err := exec.LookPath("curl"); err != nil {
		if _, err := exec.LookPath("wget"); err != nil {
			t.Skip("needs curl or wget")
		}
	}
	e := &installEnv{t: t, fake: t.TempDir(), dir: filepath.Join(t.TempDir(), "bin"), env: map[string]string{
		"FAKE_S": "Linux", "FAKE_M": "x86_64", "FAKE_LONG_BIT": "64", "FAKE_TRANSLATED": "0",
	}}
	script := func(name, body string) {
		if err := os.WriteFile(filepath.Join(e.fake, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script("uname", `case "$1" in -s) echo "$FAKE_S";; -m) echo "$FAKE_M";; esac`)
	script("getconf", `[ "$1" = LONG_BIT ] && echo "$FAKE_LONG_BIT"`)
	script("sysctl", `[ "$2" = sysctl.proc_translated ] && echo "$FAKE_TRANSLATED" || exit 1`)
	return e
}

func (e *installEnv) run(rel *release, args ...string) (code int, stdout, stderr string) {
	e.t.Helper()
	sh, _ := exec.LookPath("sh")
	cmd := exec.Command(sh, append([]string{installer, "--dir", e.dir}, args...)...)
	env := []string{"HOME=" + e.t.TempDir(), "PATH=" + e.fake + string(os.PathListSeparator) + os.Getenv("PATH")}
	if rel != nil {
		env = append(env, "AGENT_BUS_DOWNLOAD_BASE="+rel.srv.URL)
	}
	for k, v := range e.env {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		e.t.Fatal(err)
	}
	return code, out.String(), errb.String()
}

func (e *installEnv) installed() string { return filepath.Join(e.dir, "agent-bus") }

func TestInstallToDirAndPrintVersion(t *testing.T) {
	e := newInstallEnv(t)
	rel := newRelease(t)
	rel.publish("/latest/download", "agent-bus-linux-amd64", []byte(fakeAgentBus))
	code, out, errOut := e.run(rel)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if !strings.Contains(out, "agent-bus v9.9.9") || !strings.Contains(out, "Installed "+e.installed()) {
		t.Errorf("output:\n%s", out)
	}
	if fi, err := os.Stat(e.installed()); err != nil || fi.Mode().Perm() != 0o755 {
		t.Errorf("installed binary: %v %v", fi, err)
	}
	if !strings.Contains(out, rel.srv.URL) {
		t.Errorf("the download base should be printed when it is overridden:\n%s", out)
	}
	for _, want := range []string{"agent-bus register", "agent-bus setup", "agent-bus doctor", "Restart Claude Code"} {
		if !strings.Contains(out, want) {
			t.Errorf("next steps lack %q:\n%s", want, out)
		}
	}
	if entries, _ := os.ReadDir(e.dir); len(entries) != 1 {
		t.Errorf("leftovers in the install directory: %v", entries)
	}
}

func TestUpgradeReplacesByRenameAndKeepsTheRunningFileReadable(t *testing.T) {
	e := newInstallEnv(t)
	rel := newRelease(t)
	rel.publish("/latest/download", "agent-bus-linux-amd64", []byte(fakeAgentBus))
	if err := os.MkdirAll(e.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	old := []byte("#!/bin/sh\necho old build\n")
	if err := os.WriteFile(e.installed(), old, 0o755); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(e.installed())
	open, err := os.Open(e.installed()) // a "running" process holds the old file
	if err != nil {
		t.Fatal(err)
	}
	defer open.Close()

	if code, out, errOut := e.run(rel); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	after, _ := os.Stat(e.installed())
	if os.SameFile(before, after) {
		t.Error("the file was overwritten in place (same inode), which fails with ETXTBSY on a running binary")
	}
	got := make([]byte, len(old))
	if _, err := open.ReadAt(got, 0); err != nil || !bytes.Equal(got, old) {
		t.Errorf("the open old file changed: %q %v", got, err)
	}
	if b, _ := os.ReadFile(e.installed()); string(b) != fakeAgentBus {
		t.Errorf("new content: %q", b)
	}
}

func TestChecksumMismatchInstallsNothing(t *testing.T) {
	e := newInstallEnv(t)
	rel := newRelease(t)
	rel.publish("/latest/download", "agent-bus-linux-amd64", []byte(fakeAgentBus))
	rel.set("/latest/download/agent-bus-linux-amd64", []byte("#!/bin/sh\necho tampered\n"))
	if err := os.MkdirAll(e.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.installed(), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := e.run(rel)
	if code == 0 || !strings.Contains(errOut, "checksum") || !strings.Contains(errOut, "nothing was installed") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	if b, _ := os.ReadFile(e.installed()); string(b) != "old" {
		t.Errorf("the old binary changed: %q", b)
	}
	if entries, _ := os.ReadDir(e.dir); len(entries) != 1 {
		t.Errorf("leftovers: %v", entries)
	}
}

func TestMissingChecksumLineInstallsNothing(t *testing.T) {
	e := newInstallEnv(t)
	rel := newRelease(t)
	rel.publish("/latest/download", "agent-bus-linux-amd64", []byte(fakeAgentBus))
	rel.set("/latest/download/SHA256SUMS", []byte("abc  agent-bus-other\n"))
	code, _, errOut := e.run(rel)
	if code == 0 || !strings.Contains(errOut, "no line for agent-bus-linux-amd64") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	if _, err := os.Stat(e.installed()); err == nil {
		t.Error("something was installed")
	}
}

func TestUnsupportedPlatformListsTheSupportedOnes(t *testing.T) {
	e := newInstallEnv(t)
	for name, env := range map[string]map[string]string{
		"os":        {"FAKE_S": "FreeBSD"},
		"processor": {"FAKE_M": "riscv64"},
	} {
		for k, v := range env {
			e.env[k] = v
		}
		code, _, errOut := e.run(newRelease(t))
		if code == 0 || !strings.Contains(errOut, "unsupported") || !strings.Contains(errOut, "linux-amd64") || !strings.Contains(errOut, "darwin-arm64") {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut)
		}
		e.env["FAKE_S"], e.env["FAKE_M"] = "Linux", "x86_64"
	}
}

func TestVersionPicksTheTaggedPath(t *testing.T) {
	e := newInstallEnv(t)
	rel := newRelease(t)
	rel.publish("/download/v1.2.3", "agent-bus-linux-amd64", []byte(fakeAgentBus))
	for _, v := range []string{"v1.2.3", "1.2.3"} {
		if code, out, errOut := e.run(rel, "--version", v); code != 0 {
			t.Fatalf("%s: exit %d\n%s\n%s", v, code, out, errOut)
		}
	}
	if got := rel.requested(); !strings.Contains(got, "/download/v1.2.3/agent-bus-linux-amd64") || strings.Contains(got, "/latest/") {
		t.Errorf("requested: %s", got)
	}
	if code, _, errOut := e.run(rel, "--version", "latest"); code != 2 || !strings.Contains(errOut, "v1.2.3") {
		t.Errorf("bad version: exit %d, %q", code, errOut)
	}
}

func TestPlatformMapping(t *testing.T) {
	cases := []struct {
		name  string
		env   map[string]string
		asset string
	}{
		{"linux amd64", map[string]string{"FAKE_S": "Linux", "FAKE_M": "x86_64"}, "agent-bus-linux-amd64"},
		{"linux arm64", map[string]string{"FAKE_S": "Linux", "FAKE_M": "aarch64", "FAKE_LONG_BIT": "64"}, "agent-bus-linux-arm64"},
		{"armv7 on a 32-bit userland of a 64-bit kernel", map[string]string{"FAKE_S": "Linux", "FAKE_M": "aarch64", "FAKE_LONG_BIT": "32"}, "agent-bus-linux-armv7"},
		{"armv7l", map[string]string{"FAKE_S": "Linux", "FAKE_M": "armv7l"}, "agent-bus-linux-armv7"},
		{"armv8l", map[string]string{"FAKE_S": "Linux", "FAKE_M": "armv8l"}, "agent-bus-linux-armv7"},
		{"mac intel", map[string]string{"FAKE_S": "Darwin", "FAKE_M": "x86_64", "FAKE_TRANSLATED": "0"}, "agent-bus-darwin-amd64"},
		{"mac under rosetta", map[string]string{"FAKE_S": "Darwin", "FAKE_M": "x86_64", "FAKE_TRANSLATED": "1"}, "agent-bus-darwin-arm64"},
		{"mac apple silicon", map[string]string{"FAKE_S": "Darwin", "FAKE_M": "arm64"}, "agent-bus-darwin-arm64"},
	}
	for _, c := range cases {
		e := newInstallEnv(t)
		for k, v := range c.env {
			e.env[k] = v
		}
		rel := newRelease(t)
		rel.publish("/latest/download", c.asset, []byte(fakeAgentBus))
		code, out, errOut := e.run(rel)
		if code != 0 || !strings.Contains(rel.requested(), "/"+c.asset) {
			t.Errorf("%s: exit %d, requested %s\n%s", c.name, code, rel.requested(), errOut)
		}
		if strings.HasPrefix(c.asset, "agent-bus-darwin") != strings.Contains(out, "Dock") {
			t.Errorf("%s: the macOS note should appear on macOS only:\n%s", c.name, out)
		}
		// zsh, the macOS default shell, does not read ~/.profile.
		if strings.HasPrefix(c.asset, "agent-bus-darwin") != strings.Contains(out, "~/.zprofile") {
			t.Errorf("%s: the PATH advice should name ~/.zprofile on macOS only:\n%s", c.name, out)
		}
	}
}

func TestPathNote(t *testing.T) {
	e := newInstallEnv(t)
	rel := newRelease(t)
	rel.publish("/latest/download", "agent-bus-linux-amd64", []byte(fakeAgentBus))
	_, out, _ := e.run(rel)
	if !strings.Contains(out, "is not on your PATH") || !strings.Contains(out, `export PATH="`+e.dir) {
		t.Errorf("no PATH note:\n%s", out)
	}
	// the directory is on PATH: no note
	e2 := newInstallEnv(t)
	sh, _ := exec.LookPath("sh")
	cmd := exec.Command(sh, installer, "--dir", e2.dir)
	cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=" + e2.dir + string(os.PathListSeparator) + e2.fake + string(os.PathListSeparator) + os.Getenv("PATH"),
		"AGENT_BUS_DOWNLOAD_BASE=" + rel.srv.URL, "FAKE_S=Linux", "FAKE_M=x86_64"}
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	if strings.Contains(string(b), "is not on your PATH") {
		t.Errorf("PATH note although the directory is on PATH:\n%s", b)
	}
}

func TestInstallScriptSyntax(t *testing.T) {
	e := newInstallEnv(t)
	sh, _ := exec.LookPath("sh")
	if out, err := exec.Command(sh, "-n", installer).CombinedOutput(); err != nil {
		t.Errorf("sh -n: %v\n%s", err, out)
	}
	_ = e
}

// A trap replaces a signal's default action: after Ctrl-C the script must end
// (with the conventional 128+signal status), not carry on to a confusing
// "could not download" error.
func TestInterruptEndsTheScript(t *testing.T) {
	e := newInstallEnv(t)
	// a curl that interrupts its parent, the script, as Ctrl-C would
	if err := os.WriteFile(filepath.Join(e.fake, "curl"), []byte("#!/bin/sh\nkill -INT $PPID\nsleep 1\nexit 22\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := e.run(nil)
	if code != 130 {
		t.Errorf("exit code = %d, want 130\n%s", code, stderr)
	}
	if strings.Contains(stderr, "could not download") {
		t.Errorf("the script went on after the interrupt:\n%s", stderr)
	}
}
