package brokerfile

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNormalizeURL(t *testing.T) {
	ok := map[string]string{
		"broker-host":                 "https://broker-host:7700",
		"broker-host:7700":            "https://broker-host:7700",
		"https://broker-host":         "https://broker-host:7700",
		"https://Broker-Host:9000/x":  "https://broker-host:9000",
		"HTTPS://broker-host/a?b=c":   "https://broker-host:7700",
		"https://[::1]:8443":          "https://[::1]:8443",
		"[2001:db8::1]":               "https://[2001:db8::1]:7700",
		"  https://broker-host:7700 ": "https://broker-host:7700",
	}
	for in, want := range ok {
		got, err := NormalizeURL(in)
		if err != nil || got != want {
			t.Errorf("NormalizeURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := NormalizeURL("http://broker-host:7700"); !errors.Is(err, ErrInsecureURL) {
		t.Errorf("http:// error = %v, want ErrInsecureURL", err)
	}
	for _, bad := range []string{"", "ftp://x", "https://"} {
		if _, err := NormalizeURL(bad); err == nil {
			t.Errorf("NormalizeURL(%q) succeeded", bad)
		}
	}
}

func TestMixedCaseHostSharesPath(t *testing.T) {
	a, _ := PathFor("https://Broker-Host:7700")
	b, _ := PathFor("broker-host")
	if a != b || a != filepath.Join("brokers", "broker-host_7700.json") {
		t.Fatalf("paths %q and %q", a, b)
	}
	v6, _ := PathFor("https://[::1]:7700")
	if strings.ContainsAny(v6, ":[]") {
		t.Fatalf("unsafe IPv6 path %q", v6)
	}
}

func TestDirPrecedence(t *testing.T) {
	t.Setenv("AGENT_BUS_CONFIG_DIR", "/a")
	t.Setenv("XDG_CONFIG_HOME", "/b")
	if d, _ := Dir(); d != "/a" {
		t.Errorf("Dir = %q, want /a", d)
	}
	t.Setenv("AGENT_BUS_CONFIG_DIR", "")
	if d, _ := Dir(); d != filepath.Join("/b", "agent-bus") {
		t.Errorf("Dir = %q, want %q", d, filepath.Join("/b", "agent-bus"))
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/home/u")
	t.Setenv("USERPROFILE", "/home/u") // os.UserHomeDir on Windows
	if d, _ := Dir(); d != filepath.Join("/home/u", ".config", "agent-bus") {
		t.Errorf("Dir = %q", d)
	}
}

func TestRoundTripAndModes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	in := File{URL: "https://Broker-Host", Fingerprint: "SHA256:abc", Account: "alice", Credential: "secret", Hostmaster: true}
	if err := Save(dir, in); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir, "broker-host:7700")
	if err != nil {
		t.Fatal(err)
	}
	in.URL = "https://broker-host:7700"
	if got != in {
		t.Fatalf("got %+v, want %+v", got, in)
	}
	path := filepath.Join(dir, "brokers", "broker-host_7700.json")
	if runtime.GOOS != "windows" { // no Unix mode bits there
		if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
			t.Errorf("file mode %o", fi.Mode().Perm())
		}
		for _, d := range []string{dir, filepath.Join(dir, "brokers")} {
			if fi, _ := os.Stat(d); fi.Mode().Perm() != 0o700 {
				t.Errorf("%s mode %o", d, fi.Mode().Perm())
			}
		}
	}
	ents, _ := os.ReadDir(filepath.Join(dir, "brokers"))
	if len(ents) != 1 {
		t.Errorf("leftover temp files: %v", ents)
	}
}

func TestLoadRefusesPermissiveMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix owner or mode bits; see internal/platform")
	}
	dir := t.TempDir()
	if err := Save(dir, File{URL: "broker-host", Fingerprint: "SHA256:x"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "brokers", "broker-host_7700.json")
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir, "broker-host"); err == nil || !strings.Contains(err.Error(), "mode") {
		t.Fatalf("Load = %v, want a mode error", err)
	}
}

func TestLoadMissing(t *testing.T) {
	_, err := Load(t.TempDir(), "broker-host")
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want ErrNotExist", err)
	}
}

func TestSaveRefusesHTTP(t *testing.T) {
	if err := Save(t.TempDir(), File{URL: "http://broker-host"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestCheckWritable(t *testing.T) {
	dir := t.TempDir()
	if err := CheckWritable(dir, "broker-host"); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(filepath.Join(dir, "brokers"))
	if len(ents) != 0 {
		t.Fatalf("temp file left behind: %v", ents)
	}
	if os.Getuid() == 0 || runtime.GOOS == "windows" { // a 0500 directory stays writable for both
		return
	}
	ro := t.TempDir()
	os.Chmod(ro, 0o500)
	defer os.Chmod(ro, 0o700)
	if err := CheckWritable(filepath.Join(ro, "x"), "broker-host"); err == nil {
		t.Fatal("expected an error for an unwritable directory")
	}
}

func writeBroker(t *testing.T, dir, name, body string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "brokers"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "brokers", name)
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestResolvePrecedence(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, File{URL: "broker-a"}); err != nil {
		t.Fatal(err)
	}
	r, err := Resolve(dir, " https://flag:1 ", "https://env:2")
	if err != nil || r.URL != "https://flag:1" || r.Source != SourceFlag {
		t.Fatalf("flag: %+v %v", r, err)
	}
	r, err = Resolve(dir, "  ", "https://env:2")
	if err != nil || r.URL != "https://env:2" || r.Source != SourceEnv {
		t.Fatalf("env: %+v %v", r, err)
	}
	r, err = Resolve(dir, "", "")
	if err != nil || r.URL != "https://broker-a:7700" || r.Source != SourceDefault {
		t.Fatalf("default: %+v %v", r, err)
	}
}

func TestResolveNoneAndSeveral(t *testing.T) {
	dir := t.TempDir()
	var nb *NoBrokerError
	if _, err := Resolve(dir, "", ""); !errors.As(err, &nb) {
		t.Fatalf("no brokers dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "brokers"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(dir, "", ""); !errors.As(err, &nb) {
		t.Fatalf("empty brokers dir: %v", err)
	}
	// dot-files are ignored
	writeBroker(t, dir, ".tmp-123", "garbage", 0o600)
	if _, err := Resolve(dir, "", ""); !errors.As(err, &nb) {
		t.Fatalf("dot-file counted: %v", err)
	}
	Save(dir, File{URL: "zeta"})
	Save(dir, File{URL: "alpha"})
	var sb *SeveralBrokersError
	_, err := Resolve(dir, "", "")
	if !errors.As(err, &sb) || len(sb.URLs) != 2 || sb.URLs[0] != "https://alpha:7700" || sb.URLs[1] != "https://zeta:7700" {
		t.Fatalf("several: %v", err)
	}
}

func TestResolveOneFileWithoutPinOrCredentialAndLooseMode(t *testing.T) {
	dir := t.TempDir()
	Save(dir, File{URL: "broker-a"})
	if r, err := Resolve(dir, "", ""); err != nil || r.URL != "https://broker-a:7700" {
		t.Fatalf("bare file: %+v %v", r, err)
	}
	p := filepath.Join(dir, "brokers", "broker-a_7700.json")
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	if r, err := Resolve(dir, "", ""); err != nil || r.URL != "https://broker-a:7700" {
		t.Fatalf("loose file: %+v %v", r, err)
	}
}

func TestResolveBadFilesNameThePath(t *testing.T) {
	for name, tc := range map[string]struct{ file, body string }{
		"empty url":   {"broker-a_7700.json", `{"url": ""}`},
		"bad url":     {"broker-a_7700.json", `{"url": "http://broker-a"}`},
		"bad json":    {"broker-a_7700.json", `{`},
		"misnamed":    {"copy.json", `{"url": "https://broker-a:7700"}`},
		"wrong named": {"other_7700.json", `{"url": "https://broker-a:7700"}`},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			p := writeBroker(t, dir, tc.file, tc.body, 0o600)
			_, err := Resolve(dir, "", "")
			if err == nil || !strings.Contains(err.Error(), p) {
				t.Fatalf("err = %v, want one naming %s", err, p)
			}
			var nb *NoBrokerError
			var sb *SeveralBrokersError
			if errors.As(err, &nb) || errors.As(err, &sb) {
				t.Fatalf("wrong error type %T", err)
			}
		})
	}
}
