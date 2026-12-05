package broker

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

func (e *acctEnv) invite(name string) protocol.InviteResponse {
	e.t.Helper()
	r, _, err := e.s.CreateInvite(bg, name)
	if err != nil {
		e.t.Fatalf("invite %s: %v", name, err)
	}
	return r
}

func (e *acctEnv) inviteCount() int {
	var n int
	e.s.db.QueryRow("SELECT COUNT(*) FROM invites").Scan(&n)
	return n
}

func wantErrCode(t *testing.T, err error, status int, code string) {
	t.Helper()
	var be *Error
	if !errors.As(err, &be) || be.Status != status || be.Code != code {
		t.Fatalf("error = %v, want %d %s", err, status, code)
	}
}

func TestCreateInviteStoresOnlyAHash(t *testing.T) {
	e := newAcctEnv(t)
	e.claim("boss")
	r, replaced, err := e.s.CreateInvite(bg, "Guest")
	if err != nil || replaced {
		t.Fatalf("create: %v replaced=%v", err, replaced)
	}
	if r.Name != "Guest" || r.Code == "" || r.ExpiresAt != e.clk.Now().Add(protocol.InviteExpiry).Unix() {
		t.Fatalf("response %+v", r)
	}
	var hash []byte
	var name string
	if err := e.s.db.QueryRow("SELECT name, code_hash FROM invites WHERE name_key = 'guest'").Scan(&name, &hash); err != nil {
		t.Fatal(err)
	}
	if name != "Guest" || string(hash) == r.Code || strings.Contains(string(hash), r.Code) {
		t.Fatalf("stored %q %q", name, hash)
	}
}

func TestCreateInviteReplacesTheOldCode(t *testing.T) {
	e := newAcctEnv(t)
	e.claim("boss")
	first := e.invite("guest")
	second, replaced, err := e.s.CreateInvite(bg, "GUEST")
	if err != nil || !replaced {
		t.Fatalf("replace: %v replaced=%v", err, replaced)
	}
	if e.inviteCount() != 1 {
		t.Fatalf("invites = %d", e.inviteCount())
	}
	if _, err := e.s.Register(bg, "guest", "", first.Code); err != ErrRegistrationRefused {
		t.Fatalf("old code: %v", err)
	}
	if res, err := e.s.Register(bg, "guest", "", second.Code); err != nil || res.Status != protocol.AccountActive {
		t.Fatalf("new code: %+v %v", res, err)
	}
}

func TestCreateInviteRefusals(t *testing.T) {
	e := newAcctEnv(t)
	e.claim("boss")
	e.pending("waiting")
	_, _, err := e.s.CreateInvite(bg, "WAITING")
	wantErrCode(t, err, 409, protocol.CodeWrongState)
	_, _, err = e.s.CreateInvite(bg, "boss")
	wantErrCode(t, err, 409, protocol.CodeWrongState)
	for _, bad := range []string{"", "a b", "*", strings.Repeat("a", 65)} {
		_, _, err = e.s.CreateInvite(bg, bad)
		wantErrCode(t, err, 400, protocol.CodeBadRequest)
	}
	// A pending request past its 24 h does not block the invite as "name in use".
	e.clk.Advance(protocol.PendingExpiry + time.Second)
	if _, _, err := e.s.CreateInvite(bg, "waiting"); err != nil {
		t.Fatalf("invite over an expired request: %v", err)
	}
}

func TestInviteLimit(t *testing.T) {
	e := newAcctEnv(t)
	e.claim("boss")
	for i := 0; i < protocol.InviteLimit; i++ {
		e.invite(fmt.Sprintf("g%d", i))
	}
	_, _, err := e.s.CreateInvite(bg, "overflow")
	wantErrCode(t, err, 409, protocol.CodeInviteLimit)
	if _, replaced, err := e.s.CreateInvite(bg, "g0"); err != nil || !replaced {
		t.Fatalf("replacing at the limit: %v replaced=%v", err, replaced)
	}
	// Expired invites do not count.
	e.clk.Advance(protocol.InviteExpiry + time.Second)
	if _, _, err := e.s.CreateInvite(bg, "overflow"); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
}

func TestExpiredInvitesAreIgnoredAndSwept(t *testing.T) {
	e := newAcctEnv(t)
	e.claim("boss")
	r := e.invite("guest")
	e.clk.Advance(protocol.InviteExpiry - time.Minute)
	if l, _ := e.s.ListAccounts(bg); len(l.Invites) != 1 {
		t.Fatalf("live invite missing: %+v", l.Invites)
	}
	e.clk.Advance(2 * time.Minute)
	// Not swept yet, but ignored: the name is no longer reserved, the code is dead.
	if e.inviteCount() != 1 {
		t.Fatal("setup: the invite was swept early")
	}
	if _, err := e.s.Register(bg, "guest", "", r.Code); err != ErrRegistrationRefused {
		t.Fatalf("expired code: %v", err)
	}
	e.pending("guest")
	e.invite("other")
	e.clk.Advance(protocol.InviteExpiry + time.Second)
	if err := e.s.ExpireInvites(bg); err != nil {
		t.Fatal(err)
	}
	if e.inviteCount() != 0 {
		t.Fatalf("%d invites survived ExpireInvites", e.inviteCount())
	}
}

func TestRegisterWithInviteBelowTheCap(t *testing.T) {
	e := newAcctEnv(t)
	boss := e.claim("boss")
	sub := e.session(boss.Credential)
	if _, err := e.s.SetAdminSub(bg, sub, true); err != nil {
		t.Fatal(err)
	}
	r := e.invite("Guest")
	res, err := e.s.Register(bg, "guest", "", r.Code)
	if err != nil || res.Status != protocol.AccountActive || res.Hostmaster || res.Name != "guest" {
		t.Fatalf("register: %+v %v", res, err)
	}
	if e.inviteCount() != 0 {
		t.Fatal("the invite survived its use")
	}
	if rs := sync0(t, e.s, sub, protocol.SyncRequest{}); len(rs.Messages) != 0 {
		t.Fatalf("an active invite use sent an event: %+v", rs.Messages)
	}
	if got := e.status(res.Credential); got != protocol.AccountActive {
		t.Fatalf("status %s", got)
	}
	logs := e.logs.String()
	if !strings.Contains(logs, "registration via invite") || strings.Contains(logs, r.Code) || strings.Contains(logs, res.Credential) {
		t.Fatalf("log: %s", logs)
	}
	// Single use.
	if _, err := e.s.Register(bg, "guest2", "", r.Code); err != ErrRegistrationRefused {
		t.Fatalf("reuse: %v", err)
	}
}

func TestRegisterWithInviteAtTheCapIgnoresThePendingLimit(t *testing.T) {
	e := newAcctEnv(t)
	boss := e.claim("boss")
	sub := e.session(boss.Credential)
	e.s.SetAdminSub(bg, sub, true)
	e.s.SetMaxAccounts(bg, 1)
	for i := 0; i < protocol.PendingLimit; i++ {
		e.pending(fmt.Sprintf("p%d", i))
	}
	sync0(t, e.s, sub, protocol.SyncRequest{})
	r := e.invite("guest")
	res, err := e.s.Register(bg, "guest", "", r.Code)
	if err != nil || res.Status != protocol.AccountPending {
		t.Fatalf("register: %+v %v", res, err)
	}
	if e.inviteCount() != 0 {
		t.Fatal("the invite survived its use")
	}
	rs := sync0(t, e.s, sub, protocol.SyncRequest{})
	if len(rs.Messages) == 0 || rs.Messages[len(rs.Messages)-1].Kind != protocol.KindRegistrationPending ||
		rs.Messages[len(rs.Messages)-1].Text != "guest" {
		t.Fatalf("events: %+v", rs.Messages)
	}
	if !strings.Contains(e.logs.String(), "registration via invite") {
		t.Fatal("not logged")
	}
}

func TestRegisterWithBadInviteLeavesItIntact(t *testing.T) {
	e := newAcctEnv(t)
	e.claim("boss")
	g, o := e.invite("guest"), e.invite("other")
	for _, c := range []struct{ name, code string }{
		{"guest", "wrong"}, {"guest", o.Code}, {"guest", ""}, {"GUEST", ""},
	} {
		if _, err := e.s.Register(bg, c.name, "", c.code); err != ErrRegistrationRefused {
			t.Fatalf("%v: %v", c, err)
		}
	}
	if e.inviteCount() != 2 {
		t.Fatalf("invites = %d", e.inviteCount())
	}
	if _, err := e.s.Register(bg, "guest", "", g.Code); err != nil {
		t.Fatalf("the real code stopped working: %v", err)
	}
}

func TestClaimOnAReservedNameIsRefused(t *testing.T) {
	e := newAcctEnv(t)
	boss := e.claim("boss")
	r := e.invite("reserved")
	// Recover mode: the claim names a reserved name, with and without its code.
	code, _, err := e.s.IssueClaim(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, inv := range []string{"", r.Code} {
		if _, err := e.s.Register(bg, "reserved", code, inv); err != ErrRegistrationRefused {
			t.Fatalf("claim with invite %q: %v", inv, err)
		}
	}
	if e.inviteCount() != 1 {
		t.Fatal("the invite was disturbed")
	}
	if got := e.status(boss.Credential); got != protocol.AccountActive {
		t.Fatalf("the old hostmaster was replaced anyway: %s", got)
	}
	if !strings.Contains(e.logs.String(), "name reserved by an invite") {
		t.Fatalf("reason not logged: %s", e.logs.String())
	}
}

func TestRejectCancelsAnInvite(t *testing.T) {
	e := newAcctEnv(t)
	e.claim("boss")
	r := e.invite("Guest")
	name, status, err := e.s.Reject(bg, "guest")
	if err != nil || name != "Guest" || status != protocol.InviteCancelled {
		t.Fatalf("reject: %q %q %v", name, status, err)
	}
	if _, err := e.s.Register(bg, "guest", "", r.Code); err != ErrRegistrationRefused {
		t.Fatalf("cancelled code: %v", err)
	}
	if _, _, err := e.s.Reject(bg, "guest"); err != ErrNoSuchAccount {
		t.Fatalf("second reject: %v", err)
	}
	e.pending("waiting")
	if name, status, err := e.s.Reject(bg, "waiting"); err != nil || name != "waiting" || status != protocol.AccountRejected {
		t.Fatalf("reject account: %q %q %v", name, status, err)
	}
}

func TestListAccountsShowsInvitesNeverCodes(t *testing.T) {
	e := newAcctEnv(t)
	e.claim("boss")
	empty, err := e.s.ListAccounts(bg)
	if err != nil || empty.Invites == nil || len(empty.Invites) != 0 || empty.InviteLimit != protocol.InviteLimit {
		t.Fatalf("empty list: %+v %v", empty, err)
	}
	b1, b2 := e.invite("bravo"), e.invite("alpha")
	l, err := e.s.ListAccounts(bg)
	if err != nil || len(l.Invites) != 2 || l.Invites[0].Name != "alpha" || l.Invites[1].Name != "bravo" {
		t.Fatalf("list: %+v %v", l.Invites, err)
	}
	if l.Invites[0].ExpiresAt != b2.ExpiresAt || l.PendingLimit != protocol.PendingLimit {
		t.Fatalf("list: %+v", l)
	}
	raw, _ := json.Marshal(l)
	for _, code := range []string{b1.Code, b2.Code} {
		if strings.Contains(string(raw), code) {
			t.Fatal("a code is in the list response")
		}
	}
}

func TestPendingExpiresAt24HoursNotBefore(t *testing.T) {
	e := newAcctEnv(t)
	e.claim("boss")
	p := e.pending("late")
	e.clk.Advance(23*time.Hour + 59*time.Minute)
	if got := e.status(p.Credential); got != protocol.AccountPending {
		t.Fatalf("at 23h59m: %s", got)
	}
	e.clk.Advance(time.Minute)
	if got := e.status(p.Credential); got != protocol.AccountExpired {
		t.Fatalf("at 24h: %s", got)
	}
}
