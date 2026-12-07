package client

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Liz4v/agent-bus/internal/broker"
	"github.com/Liz4v/agent-bus/internal/protocol"
	"github.com/Liz4v/agent-bus/internal/testutil"
)

var bg = context.Background()

// testBroker is a real broker handler on a TLS test server.
type testBroker struct {
	store *broker.Store
	ts    *httptest.Server
	pin   string
	hits  atomic.Int64
	srv   *broker.Server
}

func startBroker(t *testing.T) *testBroker {
	t.Helper()
	store, err := broker.OpenStore(filepath.Join(t.TempDir(), "c.db"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	srv := broker.NewServer(store, broker.NewTracker(nil), slog.New(slog.NewTextHandler(io.Discard, nil)))
	tb := &testBroker{store: store, srv: srv}
	h := srv.Handler()
	tb.ts, tb.pin = testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tb.hits.Add(1)
		h.ServeHTTP(w, r)
	}))
	return tb
}

// client returns a pinned client with the given credential.
func (tb *testBroker) client(t *testing.T, cred string) *Client {
	t.Helper()
	c, err := New(Config{BaseURL: tb.ts.URL, Pin: tb.pin, Credential: cred})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	return c
}

// hostmaster claims the broker and returns the hostmaster credential.
func (tb *testBroker) hostmaster(t *testing.T, name string) string {
	t.Helper()
	code, _, err := tb.store.IssueClaim(bg)
	if err != nil {
		t.Fatal(err)
	}
	res, err := tb.store.Register(bg, name, code, "")
	if err != nil {
		t.Fatal(err)
	}
	return res.Credential
}

// user registers and approves an account, returning its credential.
func (tb *testBroker) user(t *testing.T, name string) string {
	t.Helper()
	res, err := tb.store.Register(bg, name, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tb.store.Approve(bg, name); err != nil {
		t.Fatal(err)
	}
	return res.Credential
}

// newBroker starts a broker with a hostmaster and one active user, and returns
// a client for the user.
func newBroker(t *testing.T) (*Client, *testBroker) {
	t.Helper()
	tb := startBroker(t)
	tb.hostmaster(t, "boss")
	return tb.client(t, tb.user(t, "alice")), tb
}

// session creates another active user and opens a session for it.
func session(t *testing.T, tb *testBroker, name string) string {
	t.Helper()
	tok, _, err := tb.client(t, tb.user(t, name)).CreateSession(bg)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestRoundTrip(t *testing.T) {
	c, tb := newBroker(t)
	a, account, err := c.CreateSession(bg)
	if err != nil || account != "alice" {
		t.Fatalf("create session: %q %v", account, err)
	}
	b := session(t, tb, "bob")
	claimed, err := c.ClaimName(bg, a, "alice-s")
	if err != nil || claimed.Name != "alice-s" {
		t.Fatalf("claim: %+v %v", claimed, err)
	}
	if got, err := c.ClaimName(bg, b, "bob-s"); err != nil || got.Name != "bob-s" {
		t.Fatalf("claim: %+v %v", got, err)
	}
	if err := c.Send(bg, a, "bob-s", "hello"); err != nil {
		t.Fatal(err)
	}
	r, err := c.Sync(bg, b, protocol.SyncRequest{})
	if err != nil || len(r.Messages) != 1 || r.Messages[0].Text != "hello" || r.Name != "bob-s" ||
		r.Messages[0].From == nil || *r.Messages[0].From != "alice-s" || !r.Messages[0].FirstContact ||
		r.Messages[0].FromAccount == nil || *r.Messages[0].FromAccount != "alice" {
		t.Fatalf("sync: %+v %v", r, err)
	}
	// typed errors
	err = c.Send(bg, a, "nobody", "x")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != protocol.CodeUnknownPeer || ae.Status != 404 {
		t.Fatalf("unknown peer: %v", err)
	}
	carol := session(t, tb, "carol")
	if _, err := c.ClaimName(bg, carol, "ALICE-S"); !errors.As(err, &ae) || ae.Code != protocol.CodeNameTaken {
		t.Fatalf("taken: %v", err)
	}
	if _, err := c.ClaimName(bg, b, "other"); !errors.As(err, &ae) || ae.Code != protocol.CodeNameHeld {
		t.Fatalf("held: %v", err)
	}
	if _, err := c.ClaimName(bg, carol, "admin"); !errors.As(err, &ae) || ae.Code != protocol.CodeBadName {
		t.Fatalf("reserved: %v", err)
	}
	if err := c.Send(bg, carol, "alice-s", "x"); !errors.As(err, &ae) || ae.Code != protocol.CodeNoName {
		t.Fatalf("no name: %v", err)
	}
	rel, err := c.ReleaseName(bg, b)
	if err != nil || rel.Released != "bob-s" {
		t.Fatalf("release: %+v %v", rel, err)
	}
	if rel, err = c.ReleaseName(bg, b); err != nil || rel.Released != "" {
		t.Fatalf("second release: %+v %v", rel, err)
	}
	if err := c.Send(bg, a, "bob-s", "x"); !errors.As(err, &ae) || ae.Code != protocol.CodePeerLeft {
		t.Fatalf("peer left: %v", err)
	}
	if err := c.DeleteSelf(bg, a); err != nil {
		t.Fatal(err)
	}
}

// An older broker has no /v1/name: its mux answers a plain-text 404, which the
// client reports as a MissingFeatureError so the shim can say the broker is
// too old (N12). The removed channel routes of a newer broker answer 410.
func TestUnknownRouteAndRemovedRouteCodes(t *testing.T) {
	c, _ := newBroker(t)
	tok, _, _ := c.CreateSession(bg)
	var ae *APIError
	err := c.do(bg, "", tok, "POST", "/v1/no-such-route", struct{}{}, nil, callTimeout)
	var mf *MissingFeatureError
	if !errors.As(err, &mf) || mf.Status != 404 || mf.Feature != "" {
		t.Fatalf("unknown route: %+v %v", mf, err)
	}
	err = c.do(bg, "", tok, "POST", "/v1/channels", struct{}{}, nil, callTimeout)
	if !errors.As(err, &ae) || ae.Status != 410 || ae.Code != protocol.CodeUpgradeRequired {
		t.Fatalf("removed route: %+v %v", ae, err)
	}
}

func TestUnauthorizedMapping(t *testing.T) {
	c, _ := newBroker(t)
	tok, _, _ := c.CreateSession(bg)
	if err := c.DeleteSelf(bg, tok); err != nil {
		t.Fatal(err)
	}
	_, err := c.Sync(bg, tok, protocol.SyncRequest{})
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("got %v, want ErrUnauthorized", err)
	}
	if _, err := c.ClaimName(bg, "garbage", "x"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("got %v, want ErrUnauthorized", err)
	}
}

func TestUnreachableBrokerNamesAddress(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	c, err := New(Config{BaseURL: "https://" + addr, Pin: "SHA256:x", Credential: "c"})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = c.CreateSession(bg)
	if err == nil || !strings.Contains(err.Error(), addr) {
		t.Fatalf("error does not name the broker: %v", err)
	}
	if errors.Is(err, ErrUnauthorized) {
		t.Fatal("unreachable mapped to unauthorized")
	}
}

func TestConnectionClosedMidLongPoll(t *testing.T) {
	ts, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		time.Sleep(100 * time.Millisecond)
		conn.Close()
	}))
	c, err := New(Config{BaseURL: ts.URL, Pin: pin})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = c.Sync(bg, "tok", protocol.SyncRequest{Wait: 20})
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("want a prompt error, got %v after %v", err, time.Since(start))
	}
	if !strings.Contains(err.Error(), c.BaseURL()) {
		t.Fatalf("error does not name the broker: %v", err)
	}
}

func TestCancelledContextAbortsSync(t *testing.T) {
	c, _ := newBroker(t)
	tok, _, _ := c.CreateSession(bg)
	first, _ := c.Sync(bg, tok, protocol.SyncRequest{})
	ctx, cancel := context.WithCancel(bg)
	errc := make(chan error, 1)
	go func() {
		_, err := c.Sync(ctx, tok, protocol.SyncRequest{Version: first.Version, Wait: 20})
		errc <- err
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case err := <-errc:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("got %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled sync did not return")
	}
}

// TestEmptySuccessIsAnError: a 2xx with no body (other than 204) means the
// request ended without an answer, so the client must not report success.
func TestEmptySuccessIsAnError(t *testing.T) {
	ts, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	c, err := New(Config{BaseURL: ts.URL, Pin: pin, Credential: "x"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	if err := c.Send(bg, "tok", "bob", "hi"); err == nil || !strings.Contains(err.Error(), "empty response") {
		t.Fatalf("send on an empty 200: err %v, want an empty-response error", err)
	}
	if _, err := c.Sync(bg, "tok", protocol.SyncRequest{}); err == nil {
		t.Fatal("sync on an empty 200 succeeded")
	}
}

func TestRegisterSendsInviteOnlyWhenNonEmpty(t *testing.T) {
	var bodies []string
	ts, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"credential":"c","name":"x","status":"pending","hostmaster":false}`))
	}))
	c, err := New(Config{BaseURL: ts.URL, Pin: pin})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	if _, err := c.Register(bg, "x", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Register(bg, "x", "", "the-code"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(bodies[0], "invite") || !strings.Contains(bodies[1], `"invite":"the-code"`) {
		t.Fatalf("bodies: %q", bodies)
	}
}

func TestInviteAndRejectAgainstARealBroker(t *testing.T) {
	tb := startBroker(t)
	cred := tb.hostmaster(t, "boss")
	boss := tb.client(t, cred)
	inv, err := boss.CreateInvite(bg, cred, "guest")
	if err != nil || inv.Name != "guest" || inv.Code == "" || inv.ExpiresAt == 0 {
		t.Fatalf("invite: %+v %v", inv, err)
	}
	l, err := boss.ListAccounts(bg, cred)
	if err != nil || len(l.Invites) != 1 || l.Invites[0].Name != "guest" || l.InviteLimit != protocol.InviteLimit {
		t.Fatalf("list: %+v %v", l, err)
	}
	// A credential bearer works for the admin calls.
	if _, err := tb.store.Register(bg, "waiting", "", ""); err != nil {
		t.Fatal(err)
	}
	rr, err := boss.Reject(bg, cred, "waiting")
	if err != nil || rr.Name != "waiting" || rr.Status != protocol.AccountRejected {
		t.Fatalf("reject: %+v %v", rr, err)
	}
	rr, err = boss.Reject(bg, cred, "guest")
	if err != nil || rr.Name != "guest" || rr.Status != protocol.InviteCancelled {
		t.Fatalf("cancel: %+v %v", rr, err)
	}
	for i := 0; i < protocol.InviteLimit; i++ {
		if _, err := boss.CreateInvite(bg, cred, "g"+strings.Repeat("x", i+1)); err != nil {
			t.Fatal(err)
		}
	}
	_, err = boss.CreateInvite(bg, cred, "over")
	wantAPI(t, err, 409, protocol.CodeInviteLimit)
}

func TestRejectAgainstAnOldBrokerAnswering204(t *testing.T) {
	status := http.StatusNoContent
	ts, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	c, err := New(Config{BaseURL: ts.URL, Pin: pin})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	rr, err := c.Reject(bg, "tok", "bob")
	if err != nil || rr.Name != "bob" || rr.Status != protocol.AccountRejected {
		t.Fatalf("204: %+v %v", rr, err)
	}
	// Any other 2xx with an empty body is still an error.
	status = http.StatusOK
	if _, err := c.Reject(bg, "tok", "bob"); err == nil {
		t.Fatal("an empty 200 was accepted")
	}
}

func TestClaimNameWithTakeover(t *testing.T) {
	c, tb := newBroker(t)
	a1, _, err := c.CreateSession(bg)
	if err != nil {
		t.Fatal(err)
	}
	a2, _, err := c.CreateSession(bg)
	if err != nil {
		t.Fatal(err)
	}
	b := session(t, tb, "bob")
	if _, err := c.ClaimName(bg, a1, "alice-s"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ClaimName(bg, b, "bob-s"); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(bg, b, "alice-s", "hello"); err != nil {
		t.Fatal(err)
	}
	// The holder is a live session of the same account.
	_, err = c.ClaimName(bg, a2, "alice-s")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != protocol.CodeNameOwnSession || ae.Status != 409 {
		t.Fatalf("own session: %v", err)
	}
	got, err := c.ClaimNameWith(bg, a2, protocol.ClaimNameRequest{Name: "alice-s", Takeover: true})
	if err != nil || got.Name != "alice-s" || !got.TakenOver || got.Unread != 1 {
		t.Fatalf("takeover: %+v %v", got, err)
	}
}
