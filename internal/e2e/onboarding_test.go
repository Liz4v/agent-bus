package e2e

import (
	"bytes"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/enroll"
	"github.com/Liz4v/agent-bus/internal/protocol"
	"github.com/Liz4v/agent-bus/internal/shim"
	"github.com/Liz4v/agent-bus/internal/wait"
)

// cli is one machine's enroll.Env with a fake terminal and its own config
// directory.
type cli struct {
	t   *testing.T
	h   *harness
	dir string
	out *bytes.Buffer
}

func (h *harness) cli(t *testing.T) *cli {
	return &cli{t: t, h: h, dir: t.TempDir(), out: &bytes.Buffer{}}
}

func (c *cli) env(input string) *enroll.Env {
	c.out.Reset()
	return &enroll.Env{
		Stdin: strings.NewReader(input), Stdout: c.out, Stderr: c.out,
		IsTTY: func() bool { return true }, ConfigDir: c.dir,
	}
}

// asHostmaster saves the hostmaster's broker file in this machine's config.
func (c *cli) asHostmaster() {
	c.t.Helper()
	if err := brokerfile.Save(c.dir, brokerfile.File{URL: c.h.url, Fingerprint: c.h.pin, Account: "boss", Credential: c.h.bossCred, Hostmaster: true}); err != nil {
		c.t.Fatal(err)
	}
}

// invite runs `admin invite name` and returns the printed register arguments.
func (c *cli) invite(name string) (fingerprint, code string) {
	c.t.Helper()
	if err := c.env("").AdminInvite(bg, c.h.url, name); err != nil {
		c.t.Fatal(err)
	}
	for _, line := range strings.Split(c.out.String(), "\n") {
		if strings.HasPrefix(line, "agent-bus register ") {
			f := strings.Fields(line)
			for i := 0; i+1 < len(f); i++ {
				switch f[i] {
				case "--fingerprint":
					fingerprint = f[i+1]
				case "--invite":
					code = f[i+1]
				}
			}
		}
	}
	if fingerprint == "" || code == "" {
		c.t.Fatalf("no register command in:\n%s", c.out)
	}
	return fingerprint, code
}

func (h *harness) sessionCount(account string) int {
	h.t.Helper()
	db, err := sql.Open("sqlite", "file:"+h.dbPath+"?mode=ro")
	if err != nil {
		h.t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM sessions s JOIN accounts a ON a.id = s.account_id WHERE a.name = ?", account).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

func TestOnboardingByInviteAndTheHostmasterSessionIsUntouched(t *testing.T) {
	h := newHarness(t)
	boss := startShimWith(t, h.client(h.bossCred), "M", shim.WakeOptions{}, nil, true)
	boss.ok("claim_name", map[string]any{"name": "hostess"})
	boss.ok("admin_subscribe", map[string]any{"subscribed": true})
	sessions := h.sessionCount("boss")
	if sessions != 1 {
		t.Fatalf("setup: %d hostmaster sessions", sessions)
	}
	admin := h.cli(t)
	admin.asHostmaster()

	// 1. An invite below the cap: active at once, no approval.
	fp, code := admin.invite("guest")
	if fp != h.pin {
		t.Fatalf("the invite carries %q, want the pin %q", fp, h.pin)
	}
	newcomer := h.cli(t)
	if err := newcomer.env("").Register(bg, h.url, "guest", fp, code); err != nil {
		t.Fatal(err)
	}
	if out := newcomer.out.String(); !strings.Contains(out, "Fingerprint matches the invite.") || !strings.Contains(out, "the account is active") {
		t.Fatalf("register output: %s", out)
	}
	bf, err := brokerfile.Load(newcomer.dir, h.url)
	if err != nil || bf.Credential == "" || bf.Fingerprint != h.pin {
		t.Fatalf("broker file: %+v %v", bf, err)
	}
	guest := startShimWith(t, h.client(bf.Credential), "G", shim.WakeOptions{}, nil, false)
	guest.ok("claim_name", map[string]any{"name": "guest-s"})
	guest.ok("send", map[string]any{"peer": "hostess", "text": "hello from the invited user"})
	boss.readUntil("hello from the invited user", `account="guest"`)

	// 2. An invite at the cap: pending, and the subscribed shim hears of it.
	if _, err := h.store.SetMaxAccounts(bg, 2); err != nil { // boss + guest
		t.Fatal(err)
	}
	waitOut := make(chan string, 1)
	go func() {
		var o, e bytes.Buffer
		wait.Run(bg, boss.wake.Path(), &o, &e)
		waitOut <- o.String()
	}()
	time.Sleep(300 * time.Millisecond)
	fp, code = admin.invite("late")
	late := h.cli(t)
	if err := late.env("").Register(bg, h.url, "late", fp, code); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(late.out.String(), "waiting for the hostmaster") {
		t.Fatalf("register at the cap: %s", late.out)
	}
	select {
	case o := <-waitOut:
		if !strings.Contains(o, protocol.SystemSender) {
			t.Fatalf("wait output: %q", o)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("the hostmaster shim was not woken by the pending invite registration")
	}
	if got := boss.ok("read", nil); !strings.Contains(got, "late") {
		t.Fatalf("read: %s", got)
	}
	// Approval fails at the cap, with the hint, then works after raising it.
	if err := admin.env("").AdminApprove(bg, h.url, "late"); err == nil || !strings.Contains(err.Error(), "agent-bus admin max N") {
		t.Fatalf("approve at the cap: %v", err)
	}
	if err := admin.env("").AdminMax(bg, h.url, 5); err != nil {
		t.Fatal(err)
	}
	if err := admin.env("").AdminApprove(bg, h.url, "late"); err != nil {
		t.Fatal(err)
	}
	lbf, _ := brokerfile.Load(late.dir, h.url)
	if st, err := h.client(lbf.Credential).AccountStatus(bg); err != nil || st.Status != protocol.AccountActive {
		t.Fatalf("late after approval: %+v %v", st, err)
	}

	// 3. A plain registration at the cap queues too, with the event.
	if err := admin.env("").AdminMax(bg, h.url, 3); err != nil { // boss, guest, late
		t.Fatal(err)
	}
	if _, err := h.client("").Register(bg, "plain", "", ""); err != nil {
		t.Fatalf("plain registration at the cap: %v", err)
	}
	if got := boss.readUntil("plain"); !strings.Contains(got, "plain") {
		t.Fatalf("read: %s", got)
	}
	if err := admin.env("").AdminList(bg, h.url); err != nil || !strings.Contains(admin.out.String(), "plain: pending") {
		t.Fatalf("list: %v\n%s", err, admin.out)
	}

	// 4. The hostmaster session is untouched by all the CLI calls: it still
	// holds its name, is still subscribed, and no session was added.
	if got := h.sessionCount("boss"); got != sessions {
		t.Fatalf("hostmaster sessions %d -> %d", sessions, got)
	}
	if list := boss.ok("admin_list_accounts", nil); !strings.Contains(list, "plain") {
		t.Fatalf("list through the shim: %s", list)
	}
	if info := boss.ok("read", nil); strings.Contains(strings.ToLower(info), "no name") {
		t.Fatalf("the hostmaster shim lost its name: %s", info)
	}
	guest.ok("send", map[string]any{"peer": "hostess", "text": fmt.Sprintf("still %s", "here")})
	boss.readUntil("still here")
	// Still subscribed: another registration wakes the shim.
	if _, err := h.client("").Register(bg, "another", "", ""); err != nil {
		t.Fatal(err)
	}
	boss.readUntil("another")
}
