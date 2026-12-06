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

const installerPS = "../../install.ps1"

// buildFakeExe builds a tiny Windows program that prints "agent-bus v9.9.9",
// the stand-in for a release asset.
func buildFakeExe(t *testing.T, version string) []byte {
	t.Helper()
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte("package main\nimport \"fmt\"\nfunc main() { fmt.Println(\"agent-bus "+version+"\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte("module fake\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(src, "fake.exe")
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Dir = src
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func runInstallPS(t *testing.T, rel *release, dir string, extra ...string) (code int, out string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("install.ps1 is tested on Windows")
	}
	ps, err := exec.LookPath("powershell.exe")
	if err != nil {
		t.Skip("no powershell.exe")
	}
	cmd := exec.Command(ps, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", installerPS)
	// The script targets Windows PowerShell 5.1 (powershell.exe), so give it a
	// clean module path: when `go test` itself was started from a PowerShell 7
	// shell, the inherited PSModulePath lists 7's modules first and 5.1 would
	// load 7's Microsoft.PowerShell.Utility, which lacks Get-FileHash. pwsh
	// fixes this up when it starts powershell.exe; Go does not.
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(kv), "PSMODULEPATH=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "AGENT_BUS_DOWNLOAD_BASE="+rel.srv.URL, "AGENT_BUS_INSTALL_DIR="+dir, "AGENT_BUS_VERSION=")
	cmd.Env = append(cmd.Env, extra...)
	var b bytes.Buffer
	cmd.Stdout, cmd.Stderr = &b, &b
	err = cmd.Run()
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return code, b.String()
}

func windowsAsset() string {
	if runtime.GOARCH == "arm64" {
		return "agent-bus-windows-arm64.exe"
	}
	return "agent-bus-windows-amd64.exe"
}

func TestInstallPSInstallsAndPrintsTheVersion(t *testing.T) {
	rel := newRelease(t)
	rel.publish("/latest/download", windowsAsset(), buildFakeExe(t, "v9.9.9"))
	dir := filepath.Join(t.TempDir(), "bin")
	code, out := runInstallPS(t, rel, dir)
	if code != 0 || !strings.Contains(out, "agent-bus v9.9.9") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "agent-bus.exe")); err != nil {
		t.Error(err)
	}
	for _, want := range []string{"agent-bus setup", "agent-bus register", "is not on your PATH"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "agent-bus.exe.new")); err == nil {
		t.Error("a .new file was left behind")
	}
}

func TestInstallPSUpgradeRenamesTheOldExe(t *testing.T) {
	rel := newRelease(t)
	rel.publish("/latest/download", windowsAsset(), buildFakeExe(t, "v9.9.9"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agent-bus.exe"), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out := runInstallPS(t, rel, dir); code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	olds, _ := filepath.Glob(filepath.Join(dir, "agent-bus.exe.old*"))
	if len(olds) != 1 {
		t.Fatalf("want one .old file, got %v", olds)
	}
	if b, _ := os.ReadFile(olds[0]); string(b) != "old" {
		t.Errorf("the old exe was not kept as .old: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "agent-bus.exe")); string(b) == "old" || len(b) == 0 {
		t.Error("the new exe is not in place")
	}
}

func TestInstallPSSecondUpgradeWithStaleOldStillRunning(t *testing.T) {
	rel := newRelease(t)
	rel.publish("/latest/download", windowsAsset(), buildFakeExe(t, "v9.9.9"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agent-bus.exe"), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A previous upgrade's .old that a running shim keeps open: it cannot be deleted.
	stale := filepath.Join(dir, "agent-bus.exe.old")
	f, err := os.OpenFile(stale, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if code, out := runInstallPS(t, rel, dir); code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "agent-bus.exe")); string(b) == "old" || len(b) == 0 {
		t.Error("the new exe is not in place")
	}
}

func TestInstallPSChecksumMismatchInstallsNothing(t *testing.T) {
	rel := newRelease(t)
	rel.publish("/latest/download", windowsAsset(), buildFakeExe(t, "v9.9.9"))
	rel.set("/latest/download/"+windowsAsset(), []byte("tampered"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agent-bus.exe"), []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	code, out := runInstallPS(t, rel, dir)
	if code == 0 || !strings.Contains(out, "checksum") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "agent-bus.exe")); string(b) != "old" {
		t.Errorf("the old exe changed: %q", b)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("leftovers: %v", entries)
	}
}

func TestInstallPSNoPathNoteWhenTheDirectoryIsOnPath(t *testing.T) {
	rel := newRelease(t)
	rel.publish("/latest/download", windowsAsset(), buildFakeExe(t, "v9.9.9"))
	dir := t.TempDir()
	code, out := runInstallPS(t, rel, dir, "Path="+dir+";"+os.Getenv("Path"))
	if code != 0 || strings.Contains(out, "is not on your PATH") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestInstallPSMentionsTLSAndProgressSettings(t *testing.T) {
	// Not Windows-specific: the two settings the design requires must stay in the script.
	b, err := os.ReadFile(installerPS)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{"Tls12", "$ProgressPreference = 'SilentlyContinue'", "Get-FileHash -Algorithm SHA256", "agent-bus.exe.old"} {
		if !strings.Contains(s, want) {
			t.Errorf("install.ps1 lacks %q", want)
		}
	}
}
