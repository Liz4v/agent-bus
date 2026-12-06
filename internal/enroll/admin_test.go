package enroll

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/client"
	"github.com/Liz4v/agent-bus/internal/testutil"
)

// hostmaster claims the broker and saves a pinned broker file with the
// hostmaster credential.
func (f *fixture) hostmaster() string {
	f.t.Helper()
	res, err := f.store.Register(bg, "boss", f.claimCode(), "")
	if err != nil {
		f.t.Fatal(err)
	}
	if err := brokerfile.Save(f.dir, brokerfile.File{URL: f.url, Fingerprint: f.pin, Account: "boss", Credential: res.Credential, Hostmaster: true}); err != nil {
		f.t.Fatal(err)
	}
	return res.Credential
}

func (f *fixture) pendingAccount(name string) string {
	f.t.Helper()
	res, err := f.store.Register(bg, name, "", "")
	if err != nil {
		f.t.Fatal(err)
	}
	return res.Credential
}

func wantErr(t *testing.T, err error, sub string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), sub) {
		t.Fatalf("got %v, want an error containing %q", err, sub)
	}
}

func TestAdminClientRefusals(t *testing.T) {
	f := newFixture(t)
	// No terminal: refused before any file or network access.
	wantErr(t, f.env(false, "").AdminList(bg, f.url), "human-only")
	if f.hits.Load() != 0 || f.probes.Load() != 0 {
		t.Fatal("a refused command made network calls")
	}
	// No file, then no pin, then no credential.
	wantErr(t, f.env(true, "").AdminList(bg, f.url), "not set up")
	brokerfile.Save(f.dir, brokerfile.File{URL: f.url})
	wantErr(t, f.env(true, "").AdminList(bg, f.url), "not pinned")
	brokerfile.Save(f.dir, brokerfile.File{URL: f.url, Fingerprint: f.pin})
	wantErr(t, f.env(true, "").AdminList(bg, f.url), "no account yet")
	if f.hits.Load() != 0 {
		t.Fatal("a local refusal reached the broker")
	}
	// An unknown credential.
	brokerfile.Save(f.dir, brokerfile.File{URL: f.url, Fingerprint: f.pin, Account: "x", Credential: "bogus"})
	wantErr(t, f.env(true, "").AdminList(bg, f.url), "does not recognise")
	// Not the hostmaster, and pending.
	f.hostmaster()
	f.pendingAccount("user")
	if _, err := f.store.Approve(bg, "user"); err != nil {
		t.Fatal(err)
	}
	user, _ := f.store.Register(bg, "user2", "", "")
	f.store.Approve(bg, "user2")
	brokerfile.Save(f.dir, brokerfile.File{URL: f.url, Fingerprint: f.pin, Account: "user2", Credential: user.Credential})
	wantErr(t, f.env(true, "").AdminList(bg, f.url), "is not the hostmaster")
	waiting := f.pendingAccount("waiting")
	brokerfile.Save(f.dir, brokerfile.File{URL: f.url, Fingerprint: f.pin, Account: "waiting", Credential: waiting})
	wantErr(t, f.env(true, "").AdminList(bg, f.url), "waiting for the hostmaster")
}

func TestAdminClientRefusesAnOldBroker(t *testing.T) {
	ts, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"name":"boss","status":"active","hostmaster":true,"broker_version":"v0.1.0","features":["rooms"]}`)
	}))
	f := newFixture(t)
	brokerfile.Save(f.dir, brokerfile.File{URL: ts.URL, Fingerprint: pin, Account: "boss", Credential: "c", Hostmaster: true})
	wantErr(t, f.env(true, "").AdminList(bg, ts.URL), "too old for `agent-bus admin`: upgrade the broker first")
}

func TestAdminListOutput(t *testing.T) {
	f := newFixture(t)
	cred := f.hostmaster()
	f.pendingAccount("waiting")
	if _, _, err := f.store.CreateInvite(bg, "guest"); err != nil {
		t.Fatal(err)
	}
	if err := f.env(true, "").AdminList(bg, f.url); err != nil {
		t.Fatal(err)
	}
	out := f.out.String()
	for _, want := range []string{"boss: active, hostmaster", "waiting: pending", "request expires", "Invites:", "guest: expires", "active 1 of 5, pending 1 (limit 20 without an invite), invites 1 of 20"} {
		if !strings.Contains(out, want) {
			t.Errorf("list lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, cred) {
		t.Fatal("the credential was printed")
	}
}

func TestAdminApproveAndLimitHint(t *testing.T) {
	f := newFixture(t)
	f.hostmaster()
	f.pendingAccount("alice")
	if err := f.env(true, "").AdminApprove(bg, f.url, "alice"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.out.String(), "Approved alice.") {
		t.Fatalf("output: %s", f.out)
	}
	wantErr(t, f.env(true, "").AdminApprove(bg, f.url, "alice"), "cannot approve alice")
	wantErr(t, f.env(true, "").AdminApprove(bg, f.url, "ghost"), "cannot approve ghost")
	if err := f.env(true, "").AdminMax(bg, f.url, 2); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.out.String(), "The limit is now 2 active accounts (2 active).") {
		t.Fatalf("output: %s", f.out)
	}
	f.pendingAccount("bob")
	err := f.env(true, "").AdminApprove(bg, f.url, "bob")
	wantErr(t, err, "at its limit of 2 active accounts: raise it with `agent-bus admin max N --broker "+f.url+"`")
}

func TestAdminRejectAndRemoveNeedYes(t *testing.T) {
	f := newFixture(t)
	f.hostmaster()
	f.pendingAccount("alice")
	f.pendingAccount("bob")
	f.store.Approve(bg, "bob")
	f.store.CreateInvite(bg, "guest")
	if err := f.env(true, "no\n").AdminReject(bg, f.url, "alice"); err != ErrDeclined {
		t.Fatalf("declined reject: %v", err)
	}
	if err := f.env(true, "\n").AdminRemove(bg, f.url, "bob"); err != ErrDeclined {
		t.Fatalf("declined remove: %v", err)
	}
	if l, _ := f.store.ListAccounts(bg); len(l.Accounts) != 3 || len(l.Invites) != 1 {
		t.Fatalf("a declined command changed something: %+v", l)
	}
	if err := f.env(true, "yes\n").AdminReject(bg, f.url, "alice"); err != nil || !strings.Contains(f.out.String(), "Rejected alice.") {
		t.Fatalf("reject: %v\n%s", err, f.out)
	}
	if err := f.env(true, "yes\n").AdminReject(bg, f.url, "guest"); err != nil || !strings.Contains(f.out.String(), "Cancelled the invite for guest.") {
		t.Fatalf("cancel: %v\n%s", err, f.out)
	}
	if err := f.env(true, "yes\n").AdminRemove(bg, f.url, "bob"); err != nil || !strings.Contains(f.out.String(), "Removed bob.") {
		t.Fatalf("remove: %v\n%s", err, f.out)
	}
	wantErr(t, f.env(true, "yes\n").AdminRemove(bg, f.url, "boss"), "cannot remove boss")
	wantErr(t, f.env(true, "yes\n").AdminReject(bg, f.url, "ghost"), "cannot reject ghost")
}

// registerLine finds the printed `agent-bus register ...` command and returns
// its arguments by flag.
func registerLine(t *testing.T, out string) map[string]string {
	t.Helper()
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "agent-bus register ") {
			continue
		}
		fields := strings.Fields(line)[2:]
		args := map[string]string{}
		for i := 0; i+1 < len(fields); i += 2 {
			args[strings.TrimPrefix(fields[i], "--")] = fields[i+1]
		}
		return args
	}
	t.Fatalf("no register command in:\n%s", out)
	return nil
}

func TestAdminInviteOutputRegisters(t *testing.T) {
	f := newFixture(t)
	f.hostmaster()
	if err := f.env(true, "").AdminInvite(bg, f.url, "guest"); err != nil {
		t.Fatal(err)
	}
	out := f.out.String()
	args := registerLine(t, out)
	if args["fingerprint"] != f.pin || args["broker"] != f.url || args["name"] != "guest" || args["invite"] == "" {
		t.Fatalf("command args: %v", args)
	}
	for _, want := range []string{"works once, until ", "without approval", "pending request if the broker is at its account limit"} {
		if !strings.Contains(out, want) {
			t.Errorf("note lacks %q:\n%s", want, out)
		}
	}
	// A second machine, with nothing pinned, registers through the command.
	f2 := &fixture{t: t, store: f.store, url: f.url, pin: f.pin, dir: filepath.Join(t.TempDir(), "other"), out: f.out}
	f.out.Reset()
	if err := f2.env(true, "").Register(bg, args["broker"], args["name"], args["fingerprint"], args["invite"]); err != nil {
		t.Fatal(err)
	}
	got := f2.file()
	if got.Account != "guest" || got.Credential == "" || got.Fingerprint != f.pin {
		t.Fatalf("file: %+v", got)
	}
	if !strings.Contains(f.out.String(), "the account is active") {
		t.Fatalf("output: %s", f.out)
	}
}

func TestAdminInviteErrors(t *testing.T) {
	f := newFixture(t)
	f.hostmaster()
	wantErr(t, f.env(true, "").AdminInvite(bg, f.url, "bad name"), "not a valid account name")
	wantErr(t, f.env(true, "").AdminInvite(bg, f.url, "boss"), "already used by an account")
	for i := 0; i < 20; i++ {
		if err := f.env(true, "").AdminInvite(bg, f.url, fmt.Sprintf("g%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	wantErr(t, f.env(true, "").AdminInvite(bg, f.url, "over"), "20 invites are outstanding: cancel one with `agent-bus admin reject NAME --broker "+f.url+"`")
	// Replacing at the limit still works.
	if err := f.env(true, "").AdminInvite(bg, f.url, "g0"); err != nil {
		t.Fatal(err)
	}
}

func TestAdminPinMismatchAdvice(t *testing.T) {
	f := newFixture(t)
	cred := f.hostmaster()
	wrong := "SHA256:" + strings.Repeat("A", 43)
	brokerfile.Save(f.dir, brokerfile.File{URL: f.url, Fingerprint: wrong, Account: "boss", Credential: cred, Hostmaster: true})
	err := f.env(true, "").AdminList(bg, f.url)
	wantErr(t, err, "does not match the pinned")
	wantErr(t, err, "run `agent-bus unpin --broker "+f.url+"` only if you know the broker's key changed")
	// Other errors pass through unchanged.
	plain := errors.New("plain")
	if got := f.env(true, "").adminErr(f.url, plain); got != plain {
		t.Fatalf("adminErr changed a non-pin error: %v", got)
	}
}

func TestApiMsg(t *testing.T) {
	if code, msg := apiMsg(errors.New("boom")); code != "" || msg != "boom" {
		t.Fatalf("plain error: %q %q", code, msg)
	}
	if code, msg := apiMsg(&client.APIError{Status: 400, Code: "bad_request", Message: "nope"}); code != "bad_request" || msg != "nope" {
		t.Fatalf("api error: %q %q", code, msg)
	}
}

func TestAdminMaxBrokerError(t *testing.T) {
	f := newFixture(t)
	f.hostmaster()
	wantErr(t, f.env(true, "").AdminMax(bg, f.url, 0), "max must be between")
}

// A hostmaster broker whose admin routes all fail with a server error: every
// admin command passes the error through instead of rewriting it.
func TestAdminRoutesFailing(t *testing.T) {
	ts, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/account" {
			fmt.Fprint(w, `{"name":"boss","status":"active","hostmaster":true,"broker_version":"v0.2.0","features":["rooms","invites"]}`)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, `{"code":"internal","message":"boom"}`)
	}))
	f := newFixture(t)
	brokerfile.Save(f.dir, brokerfile.File{URL: ts.URL, Fingerprint: pin, Account: "boss", Credential: "c", Hostmaster: true})
	e := func(in string) *Env { return f.env(true, in) }
	wantErr(t, e("").AdminList(bg, ts.URL), "boom")
	wantErr(t, e("").AdminApprove(bg, ts.URL, "alice"), "boom")
	wantErr(t, e("yes\n").AdminReject(bg, ts.URL, "alice"), "boom")
	wantErr(t, e("yes\n").AdminRemove(bg, ts.URL, "alice"), "boom")
	wantErr(t, e("").AdminMax(bg, ts.URL, 3), "boom")
	wantErr(t, e("").AdminInvite(bg, ts.URL, "guest"), "boom")
}

func TestAdminRejectRemoveRefusals(t *testing.T) {
	f := newFixture(t)
	f.hostmaster()
	// Reject an active account: the broker answers wrong_state.
	f.pendingAccount("bob")
	f.store.Approve(bg, "bob")
	wantErr(t, f.env(true, "yes\n").AdminReject(bg, f.url, "bob"), "cannot reject bob")
	// Remove a pending account and an unknown one.
	f.pendingAccount("carol")
	wantErr(t, f.env(true, "yes\n").AdminRemove(bg, f.url, "carol"), "cannot remove carol")
	wantErr(t, f.env(true, "yes\n").AdminRemove(bg, f.url, "ghost"), "cannot remove ghost")
}
