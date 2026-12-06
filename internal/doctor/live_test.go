package doctor

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/broker"
	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/client"
	"github.com/Liz4v/agent-bus/internal/testutil"
)

// liveBroker is a real broker with a hostmaster ("boss", active) behind a
// TLS test server.
type liveBroker struct {
	store *broker.Store
	srv   *broker.Server
	url   string
	pin   string
	cred  string // boss's credential
}

func newLiveBroker(t *testing.T) *liveBroker {
	t.Helper()
	store, err := broker.OpenStore(filepath.Join(t.TempDir(), "d.db"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	srv := broker.NewServer(store, broker.NewTracker(nil), slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv.SetBuild("v1.0.0", nil)
	ts, pin := testutil.TLSServer(t, srv.Handler())
	code, _, err := store.IssueClaim(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	res, err := store.Register(context.Background(), "boss", code, "")
	if err != nil {
		t.Fatal(err)
	}
	return &liveBroker{store: store, srv: srv, url: ts.URL, pin: pin, cred: res.Credential}
}

// useBroker writes a broker file for b with the given account credential.
func (f *fx) useBroker(b *liveBroker, account, cred string, hostmaster bool) {
	f.t.Helper()
	f.env.NewClient = client.New
	if err := brokerfile.Save(f.cfgDir, brokerfile.File{URL: b.url, Fingerprint: b.pin, Account: account, Credential: cred, Hostmaster: hostmaster}); err != nil {
		f.t.Fatal(err)
	}
}

func TestLiveActiveSameBuild(t *testing.T) {
	f := newFx(t)
	b := newLiveBroker(t)
	f.useBroker(b, "boss", b.cred, true)
	f.configureClaude(b.url)
	before := fileBytes(t, f.cfgDir, b.url)
	code, out := f.run("", "")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if l := line(t, out, "OK  ", "live"); !strings.Contains(l, "active") {
		t.Errorf("live: %s", l)
	}
	if l := line(t, out, "OK  ", "version"); !strings.Contains(l, "v1.0.0") {
		t.Errorf("version: %s", l)
	}
	if strings.Contains(out, b.cred) {
		t.Fatal("credential printed")
	}
	if string(fileBytes(t, f.cfgDir, b.url)) != string(before) {
		t.Error("doctor changed the broker file")
	}
}

func fileBytes(t *testing.T, dir, url string) []byte {
	t.Helper()
	rel, err := brokerfile.PathFor(url)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLiveBrokerFileIsNeverRefreshed(t *testing.T) {
	f := newFx(t)
	b := newLiveBroker(t)
	f.useBroker(b, "boss", b.cred, false) // the hint is wrong: boss is the hostmaster
	before := fileBytes(t, f.cfgDir, b.url)
	_, out := f.run("", "")
	if l := line(t, out, "WARN", "broker file"); !strings.Contains(l, "hostmaster hint") {
		t.Errorf("hint: %s", l)
	}
	if !strings.Contains(out, "agent-bus status") {
		t.Errorf("no status fix:\n%s", out)
	}
	if string(fileBytes(t, f.cfgDir, b.url)) != string(before) {
		t.Error("doctor refreshed the broker file")
	}
}

func TestLivePendingHasNoVersionCompare(t *testing.T) {
	f := newFx(t)
	b := newLiveBroker(t)
	res, err := b.store.Register(context.Background(), "bob", "", "")
	if err != nil {
		t.Fatal(err)
	}
	f.useBroker(b, "bob", res.Credential, false)
	f.configureClaude(b.url)
	code, out := f.run("", "")
	if l := line(t, out, "WARN", "live"); !strings.Contains(l, "pending") {
		t.Errorf("pending: %s", l)
	}
	if !strings.Contains(out, "hostmaster's approval") || strings.Contains(out, "version:") {
		t.Errorf("output:\n%s", out)
	}
	if code != 0 {
		t.Errorf("pending is a WARN, exit %d", code)
	}
}

func TestLiveRejectedAndRemovedFail(t *testing.T) {
	f := newFx(t)
	b := newLiveBroker(t)
	res, err := b.store.Register(context.Background(), "bob", "", "")
	if err != nil {
		t.Fatal(err)
	}
	f.useBroker(b, "bob", res.Credential, false)
	if _, _, err := b.store.Reject(context.Background(), "bob"); err != nil {
		t.Fatal(err)
	}
	code, out := f.run("", "")
	if l := line(t, out, "FAIL", "live"); !strings.Contains(l, "rejected") || code != 1 {
		t.Errorf("rejected: %d %s", code, l)
	}
}

func TestLiveUnknownCredentialFails(t *testing.T) {
	f := newFx(t)
	b := newLiveBroker(t)
	f.useBroker(b, "ghost", "not-a-real-credential", false)
	code, out := f.run("", "")
	if l := line(t, out, "FAIL", "live"); !strings.Contains(l, "does not recognise") || code != 1 {
		t.Errorf("401: %d %s", code, l)
	}
}

func TestLivePinMismatchFails(t *testing.T) {
	f := newFx(t)
	b := newLiveBroker(t)
	b.pin = "SHA256:" + strings.Repeat("A", 43)
	f.useBroker(b, "boss", b.cred, true)
	code, out := f.run("", "")
	if l := line(t, out, "FAIL", "live"); !strings.Contains(l, "does not match the pinned") || code != 1 {
		t.Errorf("pin: %d %s", code, l)
	}
	if strings.Contains(out, b.cred) {
		t.Fatal("credential printed")
	}
}

func TestLiveUnreachableFailsAndHintsAtTheSandbox(t *testing.T) {
	f := newFx(t)
	f.env.NewClient = client.New
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close() // a closed loopback port: nothing answers
	if err := brokerfile.Save(f.cfgDir, brokerfile.File{URL: "https://" + addr, Fingerprint: "SHA256:x", Credential: secret, Account: "a"}); err != nil {
		t.Fatal(err)
	}
	code, out := f.run("", "")
	if l := line(t, out, "FAIL", "live"); !strings.Contains(l, "cannot reach") || code != 1 {
		t.Errorf("unreachable: %d %s", code, l)
	}
	if strings.Contains(out, "blocking the network") {
		t.Errorf("sandbox hint without CLAUDECODE:\n%s", out)
	}
	f.vars["CLAUDECODE"] = "1"
	_, out = f.run("", "")
	if !strings.Contains(out, "Bash sandbox blocking the network") {
		t.Errorf("no sandbox hint with CLAUDECODE:\n%s", out)
	}

	// inside the sandbox (its runtime sets SANDBOX_RUNTIME=1) the network
	// block is certain and the shim is outside it: a WARN, not a FAIL
	f.vars["SANDBOX_RUNTIME"] = "1"
	_, out = f.run("", "")
	if l := line(t, out, "WARN", "live"); !strings.Contains(l, "inside the Bash sandbox") {
		t.Errorf("in the sandbox: %s", l)
	}
	if !strings.Contains(out, "run agent-bus doctor in a terminal") {
		t.Errorf("no terminal fix in the sandbox:\n%s", out)
	}
	if strings.Contains(out, secret) {
		t.Fatal("credential printed")
	}
}

func TestLiveVersionsDifferAndDevBuilds(t *testing.T) {
	f := newFx(t)
	b := newLiveBroker(t)
	f.useBroker(b, "boss", b.cred, true)

	f.env.Version = "v0.9.0"
	_, out := f.run("", "")
	if l := line(t, out, "WARN", "version"); !strings.Contains(l, "v1.0.0") || !strings.Contains(l, "v0.9.0") || !strings.Contains(l, "differ") {
		t.Errorf("differ: %s", l)
	}

	f.env.Version = "dev"
	_, out = f.run("", "")
	if l := line(t, out, "WARN", "version"); !strings.Contains(l, "dev or dirty") {
		t.Errorf("dev: %s", l)
	}

	b.srv.SetBuild("v1.0.0", nil)
	f.env.Version = "v1.0.0-dirty"
	_, out = f.run("", "")
	if l := line(t, out, "WARN", "version"); !strings.Contains(l, "dev or dirty") {
		t.Errorf("dirty: %s", l)
	}
}

func TestVersionCheckWithoutABrokerVersion(t *testing.T) {
	f := newFx(t)
	if c := f.env.versionCheck(""); c.Level != Warn || !strings.Contains(c.Msg, "no version") {
		t.Errorf("%+v", c)
	}
}

// Server stub used where a real broker can't express the case.
func TestLiveAPIErrorOtherThan401(t *testing.T) {
	f := newFx(t)
	f.env.NewClient = client.New
	ts, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"code":"internal","message":"boom"}`, http.StatusInternalServerError)
	}))
	if err := brokerfile.Save(f.cfgDir, brokerfile.File{URL: ts.URL, Fingerprint: pin, Credential: secret, Account: "a"}); err != nil {
		t.Fatal(err)
	}
	code, out := f.run("", "")
	line(t, out, "FAIL", "live")
	if code != 1 || strings.Contains(out, secret) {
		t.Errorf("%d\n%s", code, out)
	}
}

func TestWakeRows(t *testing.T) {
	f := newFx(t)
	base := shortTemp(t)
	f.env.TempDir = base
	_, out := f.run("", "")
	if l := line(t, out, "OK  ", "wake"); !strings.Contains(l, "would be usable") {
		t.Errorf("ok: %s", l)
	}
	if entries, _ := os.ReadDir(base); len(entries) != 0 {
		t.Error("doctor created the wake directory")
	}

	long := filepath.Join(base, strings.Repeat("x", 120))
	f.env.TempDir = long
	if err := os.MkdirAll(long, 0o700); err != nil {
		t.Skip("cannot make a long path here:", err)
	}
	code, out := f.run("", "")
	if l := line(t, out, "FAIL", "wake"); !strings.Contains(l, "too long") && !strings.Contains(l, "over the limit") || code != 1 {
		t.Errorf("long: %d %s", code, l)
	}
	if !strings.Contains(out, "shorter TMPDIR") {
		t.Errorf("no TMPDIR fix:\n%s", out)
	}

	// under Claude Code's Bash tool, with the directory taken from TMPDIR, it is only a WARN
	f.vars["CLAUDECODE"] = "1"
	code, out = f.run("", "")
	if l := line(t, out, "WARN", "wake"); !strings.Contains(l, "may not see") {
		t.Errorf("claudecode: %s", l)
	}
	if !strings.Contains(out, "in a terminal") {
		t.Errorf("no terminal note:\n%s", out)
	}
	_ = code
}

// TestWakeInsideTheSandbox: the sandbox gives its commands their own TMPDIR,
// so the wake directory doctor would compute is not the shim's.
func TestWakeInsideTheSandbox(t *testing.T) {
	f := newFx(t)
	f.env.TempDir = "/tmp/claude"
	f.vars["SANDBOX_RUNTIME"] = "1"
	_, out := f.run("", "")
	if l := line(t, out, "WARN", "wake"); !strings.Contains(l, "cannot be checked from here") || !strings.Contains(l, "/tmp/claude") {
		t.Errorf("wake in the sandbox: %s", l)
	}
	// XDG_RUNTIME_DIR is not changed by the sandbox: the usual check runs
	f.env.RuntimeDir = shortTemp(t)
	_, out = f.run("", "")
	if strings.Contains(out, "cannot be checked from here") {
		t.Errorf("runtime dir ignored in the sandbox:\n%s", out)
	}
}

func TestWakeUntrustedDirFails(t *testing.T) {
	if os.Getuid() == 0 || strings.Contains(strings.ToLower(os.Getenv("OS")), "windows") {
		t.Skip("owner and mode checks don't apply")
	}
	f := newFx(t)
	base := shortTemp(t)
	f.env.TempDir = base
	dir := filepath.Join(base, "agent-bus-"+itoa(f.env.UID))
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	code, out := f.run("", "")
	if code != 1 {
		t.Errorf("exit %d\n%s", code, out)
	}
	line(t, out, "FAIL", "wake")
	if !strings.Contains(out, "chmod 700") {
		t.Errorf("no chmod fix:\n%s", out)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
