package enroll

import (
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
)

func TestInviteWithAndWithoutName(t *testing.T) {
	f := newFixture(t)
	brokerfile.Save(f.dir, brokerfile.File{URL: f.url, Fingerprint: f.pin, Account: "alice", Credential: "secret-credential"})
	// No terminal, no network: it needs neither.
	if err := f.env(false, "").Invite(f.url, "bob"); err != nil {
		t.Fatal(err)
	}
	args := registerLine(t, f.out.String())
	if args["fingerprint"] != f.pin || args["broker"] != f.url || args["name"] != "bob" {
		t.Fatalf("args: %v", args)
	}
	f.out.Reset()
	if err := f.env(false, "").Invite(f.url, ""); err != nil {
		t.Fatal(err)
	}
	if registerLine(t, f.out.String())["name"] != "NAME" {
		t.Fatalf("output: %s", f.out)
	}
	if f.hits.Load() != 0 || f.probes.Load() != 0 {
		t.Fatal("invite made a network call")
	}
	if strings.Contains(f.out.String(), "secret-credential") || strings.Contains(f.out.String(), "--invite") {
		t.Fatalf("output leaks or claims a code: %s", f.out)
	}
}

func TestInviteRefusals(t *testing.T) {
	f := newFixture(t)
	err := f.env(false, "").Invite(f.url, "bob")
	wantErr(t, err, "is not pinned here: run `agent-bus pin --broker "+f.url+"` first")
	brokerfile.Save(f.dir, brokerfile.File{URL: f.url, Account: "alice", Credential: "c"})
	wantErr(t, f.env(false, "").Invite(f.url, "bob"), "not pinned here")
	brokerfile.Save(f.dir, brokerfile.File{URL: f.url, Fingerprint: f.pin})
	wantErr(t, f.env(false, "").Invite(f.url, "bad name"), "not a valid account name")
	wantErr(t, f.env(false, "").Invite("not a url", "bob"), "")
}
