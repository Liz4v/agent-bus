package broker

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/protocol"
	"github.com/Liz4v/agent-bus/internal/secret"
)

// hostmasterEnv is an HTTP env with a claimed broker and a hostmaster session.
type hostmasterEnv struct {
	*httpEnv
	hostCred, hostTok string
}

func newHostmasterEnv(t *testing.T) *hostmasterEnv {
	e := newHTTPEnv(t)
	e.s.SetLogger(slog.New(slog.NewTextHandler(e.logs, nil)))
	code, _, err := e.s.IssueClaim(bg)
	if err != nil {
		t.Fatal(err)
	}
	c, body := e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: "boss", ClaimCode: code})
	var rr protocol.RegisterResponse
	json.Unmarshal(body, &rr)
	if c != 201 || !rr.Hostmaster {
		t.Fatalf("claim: %d %s", c, body)
	}
	c, body = e.do(rr.Credential, "POST", "/v1/sessions", struct{}{})
	var sr protocol.CreateSessionResponse
	json.Unmarshal(body, &sr)
	if c != 201 {
		t.Fatalf("session: %d %s", c, body)
	}
	return &hostmasterEnv{httpEnv: e, hostCred: rr.Credential, hostTok: sr.SessionToken}
}

func TestAdminRoutesForbiddenForNonHostmasterBeforeBodyValidation(t *testing.T) {
	e := newHostmasterEnv(t)
	user := e.session()
	for _, rt := range [][2]string{
		{"GET", "/v1/admin/accounts"}, {"POST", "/v1/admin/approve"}, {"POST", "/v1/admin/reject"},
		{"POST", "/v1/admin/remove"}, {"POST", "/v1/admin/max-accounts"}, {"POST", "/v1/admin/subscribe"},
	} {
		// A malformed body and a wildcard name both give 403, never 400.
		for _, body := range []any{"{", map[string]string{"name": "*"}, nil} {
			if code, b := e.do(user, rt[0], rt[1], body); code != 403 || errCode(b) != protocol.CodeForbidden {
				t.Errorf("%s %s: %d %s", rt[0], rt[1], code, b)
			}
		}
		if code, _ := e.do("", rt[0], rt[1], nil); code != 401 {
			t.Errorf("%s %s without a token: %d", rt[0], rt[1], code)
		}
		// The hostmaster credential is accepted on every admin route except
		// subscribe, which needs a session (adminAuthAny, tested separately).
		code, _ := e.do(e.hostCred, rt[0], rt[1], nil)
		if (rt[1] == "/v1/admin/subscribe") != (code == 401) {
			t.Errorf("%s %s with the hostmaster credential: %d", rt[0], rt[1], code)
		}
	}
}

func TestHostmasterFlowsOverHTTP(t *testing.T) {
	e := newHostmasterEnv(t)
	reg := func(name string) (int, protocol.RegisterResponse, []byte) {
		c, b := e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: name})
		var r protocol.RegisterResponse
		json.Unmarshal(b, &r)
		return c, r, b
	}
	c, alice, b := reg("alice")
	if c != 201 || alice.Status != protocol.AccountPending || alice.Hostmaster || alice.Credential == "" {
		t.Fatalf("register: %d %s", c, b)
	}
	// status over the credential
	var acct protocol.AccountResponse
	code, b := e.do(alice.Credential, "GET", "/v1/account", nil)
	json.Unmarshal(b, &acct)
	if code != 200 || acct.Status != protocol.AccountPending || acct.Name != "alice" {
		t.Fatalf("account: %d %s", code, b)
	}
	// list
	var l protocol.ListAccountsResponse
	code, b = e.do(e.hostTok, "GET", "/v1/admin/accounts", nil)
	json.Unmarshal(b, &l)
	if code != 200 || l.Pending != 1 || l.Active != 1 || l.MaxAccounts != protocol.DefaultMaxAccounts || len(l.Accounts) != 2 {
		t.Fatalf("list: %d %s", code, b)
	}
	// approve
	code, b = e.do(e.hostTok, "POST", "/v1/admin/approve", protocol.AdminNameRequest{Name: "alice"})
	if code != 200 || !strings.Contains(string(b), `"status":"active"`) {
		t.Fatalf("approve: %d %s", code, b)
	}
	if code, b = e.do(e.hostTok, "POST", "/v1/admin/approve", protocol.AdminNameRequest{Name: "alice"}); code != 409 || errCode(b) != protocol.CodeWrongState {
		t.Fatalf("approve twice: %d %s", code, b)
	}
	if code, b = e.do(e.hostTok, "POST", "/v1/admin/approve", protocol.AdminNameRequest{Name: "ghost"}); code != 404 || errCode(b) != protocol.CodeNoSuchAccount {
		t.Fatalf("approve missing: %d %s", code, b)
	}
	// reject
	_, bob, _ := reg("bob")
	if code, b = e.do(e.hostTok, "POST", "/v1/admin/reject", protocol.AdminNameRequest{Name: "bob"}); code != 200 || !strings.Contains(string(b), `"status":"rejected"`) {
		t.Fatalf("reject: %d %s", code, b)
	}
	code, b = e.do(bob.Credential, "GET", "/v1/account", nil)
	json.Unmarshal(b, &acct)
	if acct.Status != protocol.AccountRejected {
		t.Fatalf("rejected status: %s", b)
	}
	if code, b = e.do(bob.Credential, "POST", "/v1/sessions", struct{}{}); code != 403 || errCode(b) != protocol.CodeAccountRejected {
		t.Fatalf("rejected session: %d %s", code, b)
	}
	// remove
	if code, b = e.do(e.hostTok, "POST", "/v1/admin/remove", protocol.AdminNameRequest{Name: "boss"}); code != 409 || errCode(b) != protocol.CodeWrongState {
		t.Fatalf("remove hostmaster: %d %s", code, b)
	}
	if code, b = e.do(e.hostTok, "POST", "/v1/admin/remove", protocol.AdminNameRequest{Name: "alice"}); code != 204 {
		t.Fatalf("remove: %d %s", code, b)
	}
	code, b = e.do(alice.Credential, "GET", "/v1/account", nil)
	json.Unmarshal(b, &acct)
	if acct.Status != protocol.AccountRemoved {
		t.Fatalf("removed status: %s", b)
	}
	// validation
	for _, name := range []string{"", "*", "a b", strings.Repeat("a", 65)} {
		if code, b = e.do(e.hostTok, "POST", "/v1/admin/approve", protocol.AdminNameRequest{Name: name}); code != 400 || errCode(b) != protocol.CodeBadRequest {
			t.Errorf("name %q: %d %s", name, code, b)
		}
	}
	// max accounts
	var mr protocol.MaxAccountsResponse
	code, b = e.do(e.hostTok, "POST", "/v1/admin/max-accounts", protocol.MaxAccountsRequest{Max: 7})
	json.Unmarshal(b, &mr)
	if code != 200 || mr.MaxAccounts != 7 || mr.Active != 1 {
		t.Fatalf("max-accounts: %d %s", code, b)
	}
	if code, b = e.do(e.hostTok, "POST", "/v1/admin/max-accounts", protocol.MaxAccountsRequest{Max: 0}); code != 400 || errCode(b) != protocol.CodeBadRequest {
		t.Fatalf("max-accounts 0: %d %s", code, b)
	}
	// subscribe
	var sub protocol.SubscribeResponse
	reg("carol")
	code, b = e.do(e.hostTok, "POST", "/v1/admin/subscribe", protocol.SubscribeRequest{Subscribed: true})
	json.Unmarshal(b, &sub)
	if code != 200 || !sub.Subscribed || sub.Pending != 1 {
		t.Fatalf("subscribe: %d %s", code, b)
	}
	_, r, _ := e.sync(e.hostTok, protocol.SyncRequest{})
	if !r.AdminSubscribed {
		t.Fatal("sync does not report admin_subscribed")
	}
	// unknown credential
	if code, _ = e.do("nope", "GET", "/v1/account", nil); code != 401 {
		t.Fatalf("unknown credential: %d", code)
	}
	if code, _ = e.do("", "GET", "/v1/account", nil); code != 401 {
		t.Fatalf("no credential: %d", code)
	}
}

func TestRegisterRefusalsAreIdenticalOverHTTP(t *testing.T) {
	e := newHostmasterEnv(t)
	e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: "taken"})
	var first []byte
	var firstCode int
	for i, name := range []string{"taken", "TAKEN", "bad name", "", "x/y"} {
		code, b := e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: name})
		if i == 0 {
			first, firstCode = b, code
			if code != 403 || errCode(b) != protocol.CodeRegistrationRefused {
				t.Fatalf("%d %s", code, b)
			}
			continue
		}
		if code != firstCode || string(b) != string(first) {
			t.Errorf("%q: %d %s differs from %d %s", name, code, b, firstCode, first)
		}
	}
	// The same body for a claim code sent to a claimed broker with no recovery pending.
	code, b := e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: "zed", ClaimCode: "AAAAA-AAAAA-AAAAA-AAAAA"})
	if code != firstCode || string(b) != string(first) {
		t.Errorf("claim code on a claimed broker: %d %s", code, b)
	}
}

func TestRemoveForgetsDeletedSessionsInTracker(t *testing.T) {
	e := newHostmasterEnv(t)
	_, b := e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: "user"})
	var user protocol.RegisterResponse
	json.Unmarshal(b, &user)
	e.do(e.hostTok, "POST", "/v1/admin/approve", protocol.AdminNameRequest{Name: "user"})
	if code, b := e.do(user.Credential, "POST", "/v1/sessions", struct{}{}); code != 201 {
		t.Fatalf("session: %d %s", code, b)
	}
	var userSess int64
	if err := e.s.db.QueryRow("SELECT s.id FROM sessions s JOIN accounts a ON a.id = s.account_id WHERE a.name = 'user'").Scan(&userSess); err != nil {
		t.Fatal(err)
	}
	if e.tr.size() != 2 {
		t.Fatalf("tracker size %d, want 2", e.tr.size())
	}
	if code, b := e.do(e.hostTok, "POST", "/v1/admin/remove", protocol.AdminNameRequest{Name: "user"}); code != 204 {
		t.Fatalf("remove: %d %s", code, b)
	}
	if e.tr.size() != 1 {
		t.Fatalf("tracker still holds the removed session: size %d", e.tr.size())
	}
	e.tr.Touch(userSess) // a late deferred Touch must not re-add it
	if e.tr.size() != 1 {
		t.Fatalf("late Touch re-added a deleted session: size %d", e.tr.size())
	}
}

func TestAdminMutationsLogOneInfoLineWithoutSecrets(t *testing.T) {
	e := newHostmasterEnv(t)
	_, b := e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: "alice"})
	var alice protocol.RegisterResponse
	json.Unmarshal(b, &alice)
	before := e.logs.String()
	e.do(e.hostTok, "POST", "/v1/admin/approve", protocol.AdminNameRequest{Name: "alice"})
	e.do(e.hostTok, "POST", "/v1/admin/max-accounts", protocol.MaxAccountsRequest{Max: 9})
	e.do(e.hostTok, "POST", "/v1/admin/subscribe", protocol.SubscribeRequest{Subscribed: true})
	e.do(e.hostTok, "POST", "/v1/admin/subscribe", protocol.SubscribeRequest{Subscribed: false})
	e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: "bob"})
	e.do(e.hostTok, "POST", "/v1/admin/reject", protocol.AdminNameRequest{Name: "bob"})
	e.do(e.hostTok, "POST", "/v1/admin/remove", protocol.AdminNameRequest{Name: "alice"})
	added := strings.TrimPrefix(e.logs.String(), before)
	var audit []string
	for _, line := range strings.Split(added, "\n") {
		if strings.Contains(line, "admin action") {
			audit = append(audit, line)
		}
	}
	if len(audit) != 6 {
		t.Fatalf("want 6 audit lines, got %d:\n%s", len(audit), added)
	}
	for i, want := range []string{"action=approve target=alice", "action=max-accounts target=9", "action=subscribe", "action=unsubscribe", "action=reject target=bob", "action=remove target=alice"} {
		if !strings.Contains(audit[i], want) || !strings.Contains(audit[i], "actor=boss") || !strings.Contains(audit[i], "level=INFO") {
			t.Errorf("audit line %d = %s, want %s", i, audit[i], want)
		}
	}
	for _, sec := range []string{alice.Credential, e.hostCred, e.hostTok} {
		if strings.Contains(e.logs.String(), sec) {
			t.Fatalf("log holds a secret")
		}
	}
}

func sessionRows(e *hostmasterEnv) int {
	var n int
	e.s.db.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&n)
	return n
}

func TestAdminAuthAnyAcceptsTheHostmasterCredentialOnEveryRoute(t *testing.T) {
	e := newHostmasterEnv(t)
	sessions, tracked := sessionRows(e), e.tr.size()
	cred := e.hostCred
	for _, name := range []string{"a1", "a2"} {
		e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: name})
	}
	if code, b := e.do(cred, "GET", "/v1/admin/accounts", nil); code != 200 || !strings.Contains(string(b), `"invites":[]`) {
		t.Fatalf("list: %d %s", code, b)
	}
	if code, b := e.do(cred, "POST", "/v1/admin/approve", protocol.AdminNameRequest{Name: "a1"}); code != 200 {
		t.Fatalf("approve: %d %s", code, b)
	}
	if code, b := e.do(cred, "POST", "/v1/admin/reject", protocol.AdminNameRequest{Name: "a2"}); code != 200 || !strings.Contains(string(b), `"status":"rejected"`) {
		t.Fatalf("reject: %d %s", code, b)
	}
	if code, b := e.do(cred, "POST", "/v1/admin/max-accounts", protocol.MaxAccountsRequest{Max: 9}); code != 200 {
		t.Fatalf("max: %d %s", code, b)
	}
	code, b := e.do(cred, "POST", "/v1/admin/invite", protocol.InviteRequest{Name: "guest"})
	var ir protocol.InviteResponse
	json.Unmarshal(b, &ir)
	if code != 200 || ir.Code == "" || ir.Name != "guest" {
		t.Fatalf("invite: %d %s", code, b)
	}
	if code, b := e.do(cred, "POST", "/v1/admin/remove", protocol.AdminNameRequest{Name: "a1"}); code != 204 {
		t.Fatalf("remove: %d %s", code, b)
	}
	// A session token keeps working, on the same routes.
	if code, b := e.do(e.hostTok, "POST", "/v1/admin/invite", protocol.InviteRequest{Name: "guest"}); code != 200 {
		t.Fatalf("invite by session: %d %s", code, b)
	}
	if code, b := e.do(cred, "POST", "/v1/admin/subscribe", protocol.SubscribeRequest{Subscribed: true}); code != 401 {
		t.Fatalf("subscribe by credential: %d %s", code, b)
	}
	if got := sessionRows(e); got != sessions {
		t.Fatalf("session rows %d -> %d", sessions, got)
	}
	if got := e.tr.size(); got != tracked {
		t.Fatalf("tracker entries %d -> %d", tracked, got)
	}
}

func TestAdminAuthAnyRefusals(t *testing.T) {
	e := newHostmasterEnv(t)
	user := e.credential()
	_, b := e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: "waiting"})
	var pend protocol.RegisterResponse
	json.Unmarshal(b, &pend)
	_, rb := e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: "rejected"})
	var rej protocol.RegisterResponse
	json.Unmarshal(rb, &rej)
	e.do(e.hostTok, "POST", "/v1/admin/reject", protocol.AdminNameRequest{Name: "rejected"})
	// A replaced hostmaster session token.
	var id int64
	e.s.db.QueryRow("SELECT id FROM accounts WHERE name = 'boss'").Scan(&id)
	if _, err := e.s.db.Exec("INSERT INTO replaced(token_hash, account_id, at) VALUES(?,?,?)", secret.Hash("old-token"), id, e.s.now().Unix()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, bearer string
		status       int
		code         string
	}{
		{"non-hostmaster credential", user, 403, protocol.CodeForbidden},
		{"pending credential", pend.Credential, 403, protocol.CodeAccountPending},
		{"rejected credential", rej.Credential, 403, protocol.CodeAccountRejected},
		{"unknown bearer", "nonsense", 401, protocol.CodeUnauthorized},
		{"no bearer", "", 401, protocol.CodeUnauthorized},
		{"replaced session", "old-token", 401, protocol.CodeSessionReplaced},
	} {
		code, b := e.do(c.bearer, "POST", "/v1/admin/invite", "{")
		if code != c.status || errCode(b) != c.code {
			t.Errorf("%s: %d %s", c.name, code, b)
		}
		if code, b := e.do(c.bearer, "GET", "/v1/admin/accounts", nil); code != c.status || errCode(b) != c.code {
			t.Errorf("%s (list): %d %s", c.name, code, b)
		}
	}
}

func TestAdminInviteOverHTTPAndAuditLog(t *testing.T) {
	e := newHostmasterEnv(t)
	if code, b := e.do(e.hostCred, "POST", "/v1/admin/invite", protocol.InviteRequest{Name: "bad name"}); code != 400 || errCode(b) != protocol.CodeBadRequest {
		t.Fatalf("bad name: %d %s", code, b)
	}
	if code, b := e.do(e.hostCred, "POST", "/v1/admin/invite", "{"); code != 400 {
		t.Fatalf("malformed: %d %s", code, b)
	}
	if code, b := e.do(e.hostCred, "POST", "/v1/admin/invite", protocol.InviteRequest{Name: "boss"}); code != 409 || errCode(b) != protocol.CodeWrongState {
		t.Fatalf("existing account: %d %s", code, b)
	}
	_, b1 := e.do(e.hostCred, "POST", "/v1/admin/invite", protocol.InviteRequest{Name: "guest"})
	_, b2 := e.do(e.hostCred, "POST", "/v1/admin/invite", protocol.InviteRequest{Name: "guest"})
	var i1, i2 protocol.InviteResponse
	json.Unmarshal(b1, &i1)
	json.Unmarshal(b2, &i2)
	for i := 0; i < protocol.InviteLimit-1; i++ {
		if code, b := e.do(e.hostCred, "POST", "/v1/admin/invite", protocol.InviteRequest{Name: fmt.Sprintf("g%d", i)}); code != 200 {
			t.Fatalf("invite %d: %d %s", i, code, b)
		}
	}
	if code, b := e.do(e.hostCred, "POST", "/v1/admin/invite", protocol.InviteRequest{Name: "over"}); code != 409 || errCode(b) != protocol.CodeInviteLimit {
		t.Fatalf("limit: %d %s", code, b)
	}
	if code, b := e.do(e.hostCred, "POST", "/v1/admin/reject", protocol.AdminNameRequest{Name: "guest"}); code != 200 || !strings.Contains(string(b), `"status":"invite_cancelled"`) {
		t.Fatalf("cancel: %d %s", code, b)
	}
	if code, b := e.do(e.hostCred, "POST", "/v1/admin/reject", protocol.AdminNameRequest{Name: "guest"}); code != 404 || errCode(b) != protocol.CodeNoSuchAccount {
		t.Fatalf("reject nothing: %d %s", code, b)
	}
	logs := e.logs.String()
	for _, want := range []string{
		"action=invite target=guest actor=boss", "action=invite_replace target=guest actor=boss", "action=invite_cancel target=guest actor=boss",
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("audit line %q missing in:\n%s", want, logs)
		}
	}
	if strings.Contains(logs, i1.Code) || strings.Contains(logs, i2.Code) {
		t.Fatal("an invite code reached the log")
	}
	// reject of a pending account is still audited as reject.
	e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: "waiting"})
	e.do(e.hostCred, "POST", "/v1/admin/reject", protocol.AdminNameRequest{Name: "waiting"})
	if !strings.Contains(e.logs.String(), "action=reject target=waiting actor=boss") {
		t.Fatal("reject not audited")
	}
}

func TestRegisterOverHTTPWithInvite(t *testing.T) {
	e := newHostmasterEnv(t)
	_, b := e.do(e.hostCred, "POST", "/v1/admin/invite", protocol.InviteRequest{Name: "guest"})
	var ir protocol.InviteResponse
	json.Unmarshal(b, &ir)
	if code, b := e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: "guest"}); code != 403 || errCode(b) != protocol.CodeRegistrationRefused {
		t.Fatalf("reserved: %d %s", code, b)
	}
	code, b := e.do("", "POST", "/v1/register", protocol.RegisterRequest{Name: "guest", Invite: ir.Code})
	var rr protocol.RegisterResponse
	json.Unmarshal(b, &rr)
	if code != 201 || rr.Status != protocol.AccountActive || rr.Hostmaster {
		t.Fatalf("register: %d %s", code, b)
	}
}
