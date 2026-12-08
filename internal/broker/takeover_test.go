package broker

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

// tkEnv has one account ("me") with an old session a1 that holds "alice",
// and a partner b of another account that holds "bob" and has exchanged
// messages with alice.
type tkEnv struct {
	t    *testing.T
	s    *Store
	clk  *fakeClock
	tr   *Tracker
	sw   *Sweeper
	logs *syncBuffer
	acct int64
	a1   int64
	b    int64
}

func newTkEnv(t *testing.T) *tkEnv {
	s, clk := openTestStore(t)
	logs := &syncBuffer{}
	s.SetLogger(slog.New(slog.NewTextHandler(logs, nil)))
	tr := NewTracker(clk.Now)
	e := &tkEnv{t: t, s: s, clk: clk, tr: tr, sw: NewSweeper(s, tr, quiet), logs: logs}
	e.a1, e.acct = newSessionFor(t, s, "me")
	e.tr.Touch(e.a1)
	e.b = named(t, s, "bob")
	e.tr.Touch(e.b)
	claimAs(t, s, e.a1, "alice")
	mustSend(t, s, e.b, "alice", "hello")
	mustSend(t, s, e.a1, "bob", "hello back")
	e.drain(e.a1)
	e.drain(e.b)
	return e
}

func (e *tkEnv) drain(sess int64) {
	e.t.Helper()
	r := sync0(e.t, e.s, sess, protocol.SyncRequest{})
	if len(r.Messages) > 0 {
		sync0(e.t, e.s, sess, protocol.SyncRequest{Ack: lastID(r)})
	}
}

// newSess adds a session of the same account and marks it seen.
func (e *tkEnv) newSess() (string, int64) {
	e.t.Helper()
	tok, id, err := e.s.CreateSession(bg, e.acct)
	if err != nil {
		e.t.Fatal(err)
	}
	e.tr.Touch(id)
	return tok, id
}

// disconnectOld lets only b (and later sessions touched by the caller) stay
// seen, so the sweeper marks a1 disconnected.
func (e *tkEnv) disconnectOld(others ...int64) {
	e.clk.Advance(protocol.DisconnectAfter + time.Second)
	e.tr.Touch(e.b)
	for _, o := range others {
		e.tr.Touch(o)
	}
	if err := e.sw.Sweep(bg); err != nil {
		e.t.Fatal(err)
	}
	e.drain(e.b) // the peer_disconnected row
}

func (e *tkEnv) take(sess int64, name string, takeover bool) (ClaimResult, error) {
	return e.s.TakeName(bg, sess, ClaimOptions{Name: name, Takeover: takeover, Seen: e.tr.Get})
}

func (e *tkEnv) must(sess int64, name string, takeover bool) ClaimResult {
	e.t.Helper()
	r, err := e.take(sess, name, takeover)
	if err != nil {
		e.t.Fatalf("claim %q: %v", name, err)
	}
	return r
}

func (e *tkEnv) holder(key string) int64 {
	var id int64
	if err := e.s.db.QueryRow("SELECT id FROM sessions WHERE name_key = ?", key).Scan(&id); err != nil {
		return 0
	}
	return id
}

func TestTakeoverAutoDisconnectedHolderMovesState(t *testing.T) {
	e := newTkEnv(t)
	// Unread state at the old session: a text, a pending notice, a room row.
	mustSend(t, e.s, e.b, "alice", "one")
	mustSend(t, e.s, e.b, "alice", "two")
	err := e.s.update(bg, func(tx *Tx) error {
		return tx.enqueue(e.a1, nil, nil, protocol.KindRegistrationPending, "new account", false, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	other := newRoomUser(t, e.s, "pal")
	me := roomUser{name: "me", session: e.a1, account: e.acct}
	joinRoom(t, e.s, me, "r", protocol.WakeAll)
	joinRoom(t, e.s, other, "r", "")
	e.disconnectOld()
	// pal posts: a room row lands in a1's inbox too.
	postTo(t, e.s, other, protocol.PostRequest{Kind: "info", Text: "room hello"})
	before := inboxOf(t, e.s, e.a1)
	if countKind(before, protocol.KindText) != 2 || countKind(before, protocol.KindRoomPost) != 1 {
		t.Fatalf("setup: %v", kinds(protocol.SyncResponse{Messages: before}))
	}
	_, a2 := e.newSess()
	v0 := sync0(t, e.s, a2, protocol.SyncRequest{}).Version
	res := e.must(a2, "alice", false)
	if !res.TakenOver || res.Unread != 3 || res.Replaced != e.a1 || res.Name != "alice" {
		t.Fatalf("result = %+v", res)
	}
	r := sync0(t, e.s, a2, protocol.SyncRequest{})
	if r.Version == v0 || r.Name != "alice" {
		t.Fatalf("sync: version %d (was %d), name %q", r.Version, v0, r.Name)
	}
	if got := kinds(r); len(got) != 3 || got[0] != protocol.KindText || got[1] != protocol.KindText || got[2] != protocol.KindRegistrationPending {
		t.Fatalf("moved rows = %v", got)
	}
	if r.Messages[0].Text != "one" || r.Messages[1].Text != "two" || r.Messages[0].From == nil || *r.Messages[0].From != "bob" ||
		r.Messages[0].FromAccount == nil || *r.Messages[0].FromAccount != "acct-bob" {
		t.Fatalf("moved rows lost their fields: %+v", r.Messages)
	}
	if r.Messages[0].At == 0 || r.Messages[0].ID <= before[len(before)-1].ID-100 {
		t.Fatalf("at/id: %+v", r.Messages[0])
	}
	for _, m := range r.Messages {
		if m.Room != nil {
			t.Fatalf("a room row moved: %+v", m)
		}
	}
	if countRows(t, e.s, "SELECT COUNT(*) FROM inbox WHERE session_id = ?", e.a1) != 0 {
		t.Fatal("the old session's rows must be gone")
	}
}

func TestTakeoverKeepsFirstContactFlag(t *testing.T) {
	e := newTkEnv(t)
	c := named(t, e.s, "carol")
	mustSend(t, e.s, c, "alice", "fresh")
	e.disconnectOld(c)
	_, a2 := e.newSess()
	res := e.must(a2, "alice", false)
	if res.Unread != 1 {
		t.Fatalf("unread = %d", res.Unread)
	}
	r := sync0(t, e.s, a2, protocol.SyncRequest{})
	if len(r.Messages) != 1 || !r.Messages[0].FirstContact {
		t.Fatalf("first_contact lost: %+v", r.Messages)
	}
}

func TestTakeoverSyncCursor(t *testing.T) {
	e := newTkEnv(t)
	mustSend(t, e.s, e.b, "alice", "waiting")
	e.disconnectOld()
	_, a2 := e.newSess()
	// The new session has already synced past a higher id.
	for i := 0; i < 3; i++ {
		enqueueText(t, e.s, a2, "filler")
	}
	r := sync0(t, e.s, a2, protocol.SyncRequest{})
	cursor := lastID(r)
	e.must(a2, "alice", false)
	r = sync0(t, e.s, a2, protocol.SyncRequest{After: cursor})
	if len(r.Messages) != 1 || r.Messages[0].Text != "waiting" || r.Messages[0].ID <= cursor {
		t.Fatalf("after cursor: %+v", r.Messages)
	}
}

func TestTakeoverConnectedHolder(t *testing.T) {
	e := newTkEnv(t)
	mustSend(t, e.s, e.b, "alice", "unread")
	_, a2 := e.newSess()
	_, err := e.take(a2, "alice", false)
	wantCode(t, err, errNameOwnSession)
	if e.holder("alice") != e.a1 || countRows(t, e.s, "SELECT COUNT(*) FROM inbox WHERE session_id = ?", e.a1) != 1 {
		t.Fatal("a refused claim changed something")
	}
	if r := sync0(t, e.s, a2, protocol.SyncRequest{}); r.Name != "" {
		t.Fatalf("a2 holds %q", r.Name)
	}
	res := e.must(a2, "alice", true)
	if !res.TakenOver || res.Unread != 1 || e.holder("alice") != a2 {
		t.Fatalf("explicit takeover: %+v", res)
	}
}

func TestTakeoverLivenessViaSeen(t *testing.T) {
	e := newTkEnv(t)
	e.disconnectOld()
	_, a2 := e.newSess()
	// The old session came back, but the sweeper has not cleared the column yet.
	e.clk.Advance(time.Second)
	e.tr.Touch(e.a1)
	_, err := e.take(a2, "alice", false)
	wantCode(t, err, errNameOwnSession)
	// Without a Seen function the column is trusted.
	res, err := e.s.TakeName(bg, a2, ClaimOptions{Name: "alice"})
	if err != nil || !res.TakenOver {
		t.Fatalf("nil Seen: %+v %v", res, err)
	}
}

func TestTakeoverOtherAccountUnchanged(t *testing.T) {
	e := newTkEnv(t)
	other, _ := newSessionFor(t, e.s, "stranger")
	e.tr.Touch(other)
	errs := map[string]string{}
	for _, disconnected := range []bool{false, true} {
		if disconnected {
			e.disconnectOld()
			e.tr.Touch(other)
		}
		for _, flag := range []bool{false, true} {
			_, err := e.take(other, "alice", flag)
			if err != ErrNameTaken {
				t.Fatalf("disconnected=%v flag=%v: %v", disconnected, flag, err)
			}
			errs[err.Error()] = ""
		}
	}
	if len(errs) != 1 || e.holder("alice") != e.a1 {
		t.Fatalf("answers differ or the holder changed: %v", errs)
	}
}

func TestTakeoverExistingRules(t *testing.T) {
	e := newTkEnv(t)
	_, a2 := e.newSess()
	claimAs(t, e.s, a2, "zed")
	_, err := e.take(a2, "alice", true)
	wantCode(t, err, errNameHeld("zed"))
	res := e.must(a2, "ZED", true)
	if res.TakenOver || res.Name != "zed" {
		t.Fatalf("own name: %+v", res)
	}
	_, a3 := e.newSess()
	res = e.must(a3, "fresh", true)
	if res.TakenOver || res.Name != "fresh" || res.Replaced != 0 {
		t.Fatalf("free name with the flag: %+v", res)
	}
}

func TestTakeoverPartners(t *testing.T) {
	e := newTkEnv(t)
	// bob has a departed record for dave; alice has one for erin.
	erin := named(t, e.s, "erin")
	mustSend(t, e.s, e.a1, "erin", "hi")
	if err := e.s.update(bg, func(tx *Tx) error { return tx.deleteSession(erin, reasonLeft) }); err != nil {
		t.Fatal(err)
	}
	e.drain(e.b)
	e.disconnectOld()
	_, a2 := e.newSess()
	e.must(a2, "alice", false)
	if got := inboxOf(t, e.s, e.b); countKind(got, protocol.KindPeerLeft) != 0 {
		t.Fatalf("bob got peer_left: %v", got)
	}
	e.drain(e.b)
	e.drain(a2)
	mustSend(t, e.s, e.b, "alice", "again")
	r := sync0(t, e.s, a2, protocol.SyncRequest{})
	if len(r.Messages) != 1 || r.Messages[0].FirstContact {
		t.Fatalf("a partner's send: %+v", r.Messages)
	}
	e.drain(a2)
	// departed rows moved: a send to a former partner that left still says so.
	if err := e.s.Send(bg, a2, "erin", "x"); err == nil {
		t.Fatal("erin is gone")
	} else {
		wantCode(t, err, ErrPeerLeft)
	}
	// A later release by the new session tells the partner.
	if _, err := e.s.ReleaseName(bg, a2); err != nil {
		t.Fatal(err)
	}
	if got := inboxOf(t, e.s, e.b); countKind(got, protocol.KindPeerLeft) != 1 {
		t.Fatalf("bob after release: %v", got)
	}
}

func TestTakeoverReconnectNotice(t *testing.T) {
	e := newTkEnv(t)
	e.disconnectOld()
	_, a2 := e.newSess()
	e.must(a2, "alice", false)
	got := inboxOf(t, e.s, e.b)
	if countKind(got, protocol.KindPeerReconnected) != 1 || got[0].From == nil || *got[0].From != "alice" {
		t.Fatalf("disconnected old session: %+v", got)
	}
	// A connected old session: nothing.
	e2 := newTkEnv(t)
	_, c2 := e2.newSess()
	e2.must(c2, "alice", true)
	if got := inboxOf(t, e2.s, e2.b); len(got) != 0 {
		t.Fatalf("connected old session: %+v", got)
	}
}

func TestTakeoverEndsOldSessionAndSeat(t *testing.T) {
	e := newTkEnv(t)
	// A lone member's room closes; a shared room gets the ended line.
	me := roomUser{name: "me", session: e.a1, account: e.acct}
	joinRoom(t, e.s, me, "shared", "")
	pal := newRoomUser(t, e.s, "pal")
	joinRoom(t, e.s, pal, "shared", "")
	roomRows(t, e.s, pal.session)
	e.disconnectOld()
	_, a2 := e.newSess()
	e.must(a2, "alice", false)
	if countRows(t, e.s, "SELECT COUNT(*) FROM sessions WHERE id = ?", e.a1) != 0 ||
		countRows(t, e.s, "SELECT COUNT(*) FROM seats WHERE session_id = ?", e.a1) != 0 {
		t.Fatal("old session or seat still there")
	}
	rows := roomRows(t, e.s, pal.session)
	if len(rows) != 1 || rows[0].Kind != protocol.KindRoomLeft || rows[0].Room.Event != protocol.LeaveEnded {
		t.Fatalf("pal rows: %+v", rows)
	}
}

// A name takeover that ends a lone member keeps its room open for the new
// session, with its posts, until that session sits down or ends.
func TestTakeoverKeepsLoneRoom(t *testing.T) {
	e := newTkEnv(t)
	me := roomUser{name: "me", session: e.a1, account: e.acct}
	joinRoom(t, e.s, me, "solo", "")
	postTo(t, e.s, me, protocol.PostRequest{Kind: "info", Text: "notes"})
	_, a2 := e.newSess()
	if r := e.must(a2, "alice", true); len(r.KeptRooms) != 1 || r.KeptRooms[0] != "solo" {
		t.Fatalf("kept rooms = %v", r.KeptRooms)
	}
	if countRows(t, e.s, "SELECT COUNT(*) FROM rooms WHERE held_for = ?", a2) != 1 ||
		countRows(t, e.s, "SELECT COUNT(*) FROM seats") != 0 {
		t.Fatal("the lone member's room must be kept for the new session, without seats")
	}
	if !strings.Contains(e.logs.String(), "room kept") {
		t.Fatalf("no room kept line: %s", e.logs.String())
	}
	// The broker restarts: the kept room survives the startup cleanup.
	if err := e.s.CleanAttachments(bg); err != nil {
		t.Fatal(err)
	}
	// Another crash and claim: the hold moves on with the name.
	_, a3 := e.newSess()
	if r := e.must(a3, "alice", true); len(r.KeptRooms) != 1 || r.KeptRooms[0] != "solo" {
		t.Fatalf("moved kept rooms = %v", r.KeptRooms)
	}
	if countRows(t, e.s, "SELECT COUNT(*) FROM rooms WHERE held_for = ?", a3) != 1 {
		t.Fatal("the hold must move with the name")
	}
	// Rejoining finds the posts and makes the room an ordinary one again.
	v := joinRoom(t, e.s, roomUser{name: "me", session: a3, account: e.acct}, "solo", "")
	if v.Created || len(v.Posts) != 1 || v.Posts[0].Text != "notes" {
		t.Fatalf("rejoined view: created %v, posts %+v", v.Created, v.Posts)
	}
	if countRows(t, e.s, "SELECT COUNT(*) FROM rooms WHERE held_for IS NOT NULL") != 0 {
		t.Fatal("a seat must clear the hold")
	}
	if _, err := e.s.LeaveRoom(bg, a3); err != nil {
		t.Fatal(err)
	}
	if countRows(t, e.s, "SELECT COUNT(*) FROM rooms") != 0 {
		t.Fatal("an ordinary room closes when its last member leaves")
	}
}

// A kept room closes when the session it is kept for ends without rejoining,
// and the startup cleanup closes one kept for a session that no longer exists.
func TestTakeoverKeptRoomCloses(t *testing.T) {
	e := newTkEnv(t)
	me := roomUser{name: "me", session: e.a1, account: e.acct}
	joinRoom(t, e.s, me, "solo", "")
	_, a2 := e.newSess()
	e.must(a2, "alice", true)
	if err := e.s.DeleteSelf(bg, a2); err != nil {
		t.Fatal(err)
	}
	if countRows(t, e.s, "SELECT COUNT(*) FROM rooms") != 0 {
		t.Fatal("the kept room must close with its session")
	}

	e2 := newTkEnv(t)
	joinRoom(t, e2.s, roomUser{name: "me", session: e2.a1, account: e2.acct}, "solo", "")
	_, b2 := e2.newSess()
	e2.must(b2, "alice", true)
	// As after a rollback to a broker that deleted the session silently.
	if _, err := e2.s.db.Exec("UPDATE rooms SET held_for = -1"); err != nil {
		t.Fatal(err)
	}
	if err := e2.s.CleanAttachments(bg); err != nil {
		t.Fatal(err)
	}
	if countRows(t, e2.s, "SELECT COUNT(*) FROM rooms") != 0 {
		t.Fatal("a room kept for a vanished session must close at start")
	}

	// Another account comes and goes: the hold stays, and the room with it.
	e3 := newTkEnv(t)
	joinRoom(t, e3.s, roomUser{name: "me", session: e3.a1, account: e3.acct}, "solo", "")
	_, c2 := e3.newSess()
	e3.must(c2, "alice", true)
	pal := newRoomUser(t, e3.s, "pal")
	joinRoom(t, e3.s, pal, "solo", "")
	if countRows(t, e3.s, "SELECT COUNT(*) FROM rooms WHERE held_for = ?", c2) != 1 {
		t.Fatal("another account's join must not end the hold")
	}
	if _, err := e3.s.LeaveRoom(bg, pal.session); err != nil {
		t.Fatal(err)
	}
	if countRows(t, e3.s, "SELECT COUNT(*) FROM rooms WHERE held_for = ?", c2) != 1 {
		t.Fatal("a visitor leaving last must not close a kept room")
	}
	// The session it is kept for ends while another account sits there: the
	// room stays as an ordinary one and closes when that member leaves.
	joinRoom(t, e3.s, pal, "solo", "")
	if err := e3.s.DeleteSelf(bg, c2); err != nil {
		t.Fatal(err)
	}
	if countRows(t, e3.s, "SELECT COUNT(*) FROM seats") != 1 || countRows(t, e3.s, "SELECT COUNT(*) FROM rooms WHERE held_for IS NULL") != 1 {
		t.Fatal("pal's room must stay, with no hold")
	}
	if _, err := e3.s.LeaveRoom(bg, pal.session); err != nil {
		t.Fatal(err)
	}
	if countRows(t, e3.s, "SELECT COUNT(*) FROM rooms") != 0 {
		t.Fatal("the room must close when its last member leaves after the hold ended")
	}

	// Another session of the same account sits down: the hold ends.
	e4 := newTkEnv(t)
	joinRoom(t, e4.s, roomUser{name: "me", session: e4.a1, account: e4.acct}, "solo", "")
	_, d2 := e4.newSess()
	e4.must(d2, "alice", true)
	_, d3 := e4.newSess()
	joinRoom(t, e4.s, roomUser{name: "me", session: d3, account: e4.acct}, "solo", "")
	if countRows(t, e4.s, "SELECT COUNT(*) FROM rooms WHERE held_for IS NOT NULL") != 0 {
		t.Fatal("a join by the account the room is kept for must end the hold")
	}
}

func TestTakeoverOldTokenIsReplaced(t *testing.T) {
	s, _ := openTestStore(t)
	acc, _ := addAccount(t, s, "me", protocol.AccountActive, false)
	tok1, a1, _ := s.CreateSession(bg, acc)
	_, a2, _ := s.CreateSession(bg, acc)
	claimAs(t, s, a1, "alice")
	if _, err := s.TakeName(bg, a2, ClaimOptions{Name: "alice", Takeover: true}); err != nil {
		t.Fatal(err)
	}
	_, err := s.SessionByToken(bg, tok1)
	wantCode(t, err, ErrSessionReplaced)
}

func TestTakeoverUsesClaimedSpelling(t *testing.T) {
	e := newTkEnv(t)
	e.disconnectOld()
	_, a2 := e.newSess()
	res := e.must(a2, "ALICE", false)
	if res.Name != "ALICE" || sync0(t, e.s, a2, protocol.SyncRequest{}).Name != "ALICE" {
		t.Fatalf("spelling: %+v", res)
	}
}

func TestTakeoverRaceExactlyOneWins(t *testing.T) {
	e := newTkEnv(t)
	e.disconnectOld()
	_, a2 := e.newSess()
	_, a3 := e.newSess()
	var wg sync.WaitGroup
	errs := make([]error, 2)
	res := make([]ClaimResult, 2)
	for i, sess := range []int64{a2, a3} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i], errs[i] = e.take(sess, "alice", false)
		}()
	}
	wg.Wait()
	wins := 0
	for i := range errs {
		if errs[i] == nil && res[i].TakenOver {
			wins++
		} else if errs[i] != errNameOwnSession {
			t.Fatalf("loser %d: %+v %v", i, res[i], errs[i])
		}
	}
	if wins != 1 {
		t.Fatalf("%d winners", wins)
	}
}

func TestTakeoverRacesSweeperReap(t *testing.T) {
	// Reap first: the claim is a plain claim and the partner saw peer_left.
	e := newTkEnv(t)
	e.disconnectOld()
	e.clk.Advance(protocol.DisconnectGrace + time.Minute)
	e.tr.Touch(e.b)
	_, a2 := e.newSess()
	if err := e.sw.Sweep(bg); err != nil {
		t.Fatal(err)
	}
	res := e.must(a2, "alice", false)
	if res.TakenOver || e.holder("alice") != a2 {
		t.Fatalf("after reap: %+v", res)
	}
	if countKind(inboxOf(t, e.s, e.b), protocol.KindPeerLeft) != 1 {
		t.Fatal("partner must have seen peer_left")
	}
	// Takeover first, then the sweep: nothing breaks, the new session stays.
	e = newTkEnv(t)
	e.disconnectOld()
	_, a2 = e.newSess()
	e.must(a2, "alice", false)
	e.clk.Advance(protocol.DisconnectGrace + time.Minute)
	e.tr.Touch(e.b)
	e.tr.Touch(a2)
	if err := e.sw.Sweep(bg); err != nil {
		t.Fatal(err)
	}
	if e.holder("alice") != a2 {
		t.Fatal("the new session lost the name")
	}
	if countKind(inboxOf(t, e.s, e.b), protocol.KindPeerLeft) != 0 {
		t.Fatal("partner got peer_left")
	}
	// Concurrent: no error from either side, and alice ends up held.
	e = newTkEnv(t)
	e.disconnectOld()
	e.clk.Advance(protocol.DisconnectGrace + time.Minute)
	e.tr.Touch(e.b)
	_, a2 = e.newSess()
	var wg sync.WaitGroup
	wg.Add(2)
	var swErr, clErr error
	go func() { defer wg.Done(); swErr = e.sw.Sweep(bg) }()
	go func() { defer wg.Done(); _, clErr = e.take(a2, "alice", false) }()
	wg.Wait()
	if swErr != nil || clErr != nil || e.holder("alice") != a2 {
		t.Fatalf("concurrent: sweep=%v claim=%v holder=%d", swErr, clErr, e.holder("alice"))
	}
}

func TestTakeoverLogLine(t *testing.T) {
	e := newTkEnv(t)
	e.disconnectOld()
	_, a2 := e.newSess()
	e.must(a2, "alice", false)
	lines := 0
	for _, l := range strings.Split(e.logs.String(), "\n") {
		if !strings.Contains(l, "name taken over") {
			continue
		}
		lines++
		for _, want := range []string{"INFO", "name=alice", "account=me", "session=", "replaced=", "unread=0", "via=claim"} {
			if !strings.Contains(l, want) {
				t.Fatalf("log line %q lacks %q", l, want)
			}
		}
	}
	if lines != 1 {
		t.Fatalf("%d takeover lines", lines)
	}
	var hashes [][]byte
	rows, _ := e.s.db.Query("SELECT token_hash FROM replaced")
	for rows.Next() {
		var h []byte
		rows.Scan(&h)
		hashes = append(hashes, h)
	}
	rows.Close()
	for _, h := range hashes {
		if bytes.Contains([]byte(e.logs.String()), h) {
			t.Fatal("log holds a token hash")
		}
	}
}
