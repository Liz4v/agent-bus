package broker

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

// roomUser is an account with one session.
type roomUser struct {
	name    string
	session int64
	account int64
}

func newRoomUser(t *testing.T, s *Store, name string) roomUser {
	t.Helper()
	id, acc := newSessionFor(t, s, name)
	return roomUser{name: name, session: id, account: acc}
}

func joinRoom(t *testing.T, s *Store, u roomUser, room, wake string) protocol.RoomView {
	t.Helper()
	v, _, err := s.JoinRoom(bg, u.session, protocol.JoinRoomRequest{Room: room, Wake: wake})
	if err != nil {
		t.Fatalf("%s joins %q: %v", u.name, room, err)
	}
	return v
}

func postTo(t *testing.T, s *Store, u roomUser, req protocol.PostRequest) int64 {
	t.Helper()
	id, err := s.Post(bg, u.session, req)
	if err != nil {
		t.Fatalf("%s posts: %v", u.name, err)
	}
	return id
}

// roomRows returns the room rows of a session's inbox and acknowledges them.
func roomRows(t *testing.T, s *Store, session int64) []protocol.Message {
	t.Helper()
	r := sync0(t, s, session, protocol.SyncRequest{})
	var out []protocol.Message
	for _, m := range r.Messages {
		if m.Room != nil {
			out = append(out, m)
		}
	}
	if len(r.Messages) > 0 {
		sync0(t, s, session, protocol.SyncRequest{Ack: lastID(r)})
	}
	return out
}

func countRows(t *testing.T, s *Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRoomJoinCreatesAndSecondJoinAnnounces(t *testing.T) {
	s, _ := openTestStore(t)
	alice, bob := newRoomUser(t, s, "alice"), newRoomUser(t, s, "bob")
	v := joinRoom(t, s, alice, "Standup", "")
	if !v.Created || v.Room != "Standup" || len(v.Members) != 1 || !v.Members[0].You || v.Members[0].Wake != protocol.WakeNormal {
		t.Fatalf("first join: %+v", v)
	}
	v = joinRoom(t, s, bob, "standup", protocol.WakeQuiet)
	if v.Created || v.Room != "Standup" || len(v.Members) != 2 {
		t.Fatalf("second join (case-insensitive): %+v", v)
	}
	rows := roomRows(t, s, alice.session)
	if len(rows) != 1 || rows[0].Kind != protocol.KindRoomJoined || protocol.Wakes(rows[0]) {
		t.Fatalf("alice should get one non-waking room_joined: %+v", rows)
	}
	if rows[0].Room.Event != protocol.EventJoined || rows[0].Room.Member == nil || rows[0].Room.Member.Account != "bob" || rows[0].Room.Member.Wake != protocol.WakeQuiet {
		t.Fatalf("room_joined meta: %+v", rows[0].Room)
	}
	if rows[0].Room.Member.You {
		t.Fatal("the member carried in an event must not say you")
	}
}

func TestRoomJoinRefusals(t *testing.T) {
	s, _ := openTestStore(t)
	alice := newRoomUser(t, s, "alice")
	cases := []struct {
		name string
		req  protocol.JoinRoomRequest
		want *Error
	}{
		{"bad name", protocol.JoinRoomRequest{Room: "bad name"}, ErrBadName},
		{"empty name", protocol.JoinRoomRequest{Room: ""}, ErrBadName},
		{"bad wake", protocol.JoinRoomRequest{Room: "r", Wake: "loud"}, badRequest("")},
		{"long branch", protocol.JoinRoomRequest{Room: "r", Context: protocol.Context{Branch: strings.Repeat("x", protocol.MaxContextField+1)}}, errContextTooLarge("", 0)},
		{"long note", protocol.JoinRoomRequest{Room: "r", Context: protocol.Context{Note: strings.Repeat("x", protocol.MaxContextNote+1)}}, errContextTooLarge("", 0)},
	}
	for _, c := range cases {
		_, _, err := s.JoinRoom(bg, alice.session, c.req)
		wantCode(t, err, c.want)
	}
	if countRows(t, s, "SELECT COUNT(*) FROM rooms") != 0 {
		t.Fatal("a refused join must not create a room")
	}
	// A context at the limit is fine, and too_large is 413.
	ok := protocol.Context{Branch: strings.Repeat("x", protocol.MaxContextField), Note: strings.Repeat("n", protocol.MaxContextNote)}
	if _, _, err := s.JoinRoom(bg, alice.session, protocol.JoinRoomRequest{Room: "r", Context: ok}); err != nil {
		t.Fatal(err)
	}
	if e := errContextTooLarge("branch", 256); e.Status != 413 {
		t.Fatalf("status %d", e.Status)
	}
}

func TestRoomJoinOtherRoomIsRefusedAndSameRoomUpdates(t *testing.T) {
	s, _ := openTestStore(t)
	alice, bob := newRoomUser(t, s, "alice"), newRoomUser(t, s, "bob")
	joinRoom(t, s, alice, "one", "")
	joinRoom(t, s, bob, "one", "")
	roomRows(t, s, alice.session)
	_, _, err := s.JoinRoom(bg, alice.session, protocol.JoinRoomRequest{Room: "two"})
	wantCode(t, err, errInRoom(""))
	// The same room (in any case) acts as an update.
	v, _, err := s.JoinRoom(bg, alice.session, protocol.JoinRoomRequest{Room: "ONE", Wake: protocol.WakeAll, Context: protocol.Context{Branch: "b"}})
	if err != nil {
		t.Fatal(err)
	}
	var me protocol.Member
	for _, m := range v.Members {
		if m.You {
			me = m
		}
	}
	if me.Wake != protocol.WakeAll || me.Context.Branch != "b" {
		t.Fatalf("same-room join did not update: %+v", me)
	}
	rows := roomRows(t, s, bob.session)
	if len(rows) != 1 || rows[0].Kind != protocol.KindRoomMember || rows[0].Room.Event != protocol.EventWakeContext {
		t.Fatalf("bob should see one wake_context row: %+v", rows)
	}
	// An empty wake keeps the level.
	if _, _, err := s.JoinRoom(bg, alice.session, protocol.JoinRoomRequest{Room: "one", Context: protocol.Context{Branch: "b"}}); err != nil {
		t.Fatal(err)
	}
	if rows := roomRows(t, s, bob.session); len(rows) != 0 {
		t.Fatalf("nothing changed, nothing sent: %+v", rows)
	}
}

// Doug's PR #2 review, finding 2: a same-room join that leaves context fields
// empty (a shim whose mirror missed the first join) must not wipe them.
func TestRoomSameRoomJoinKeepsEmptyContextFields(t *testing.T) {
	s, _ := openTestStore(t)
	alice, bob := newRoomUser(t, s, "alice"), newRoomUser(t, s, "bob")
	full := protocol.Context{Remote: "github.com/acme/api", Branch: "fix-login", Note: "I own the login bug"}
	if _, _, err := s.JoinRoom(bg, alice.session, protocol.JoinRoomRequest{Room: "standup", Context: full}); err != nil {
		t.Fatal(err)
	}
	joinRoom(t, s, bob, "standup", "")
	roomRows(t, s, alice.session)
	mine := func(v protocol.RoomView) protocol.Member {
		t.Helper()
		for _, m := range v.Members {
			if m.You {
				return m
			}
		}
		t.Fatal("no own member entry")
		return protocol.Member{}
	}
	// Only the wake level: the context stays, and bob hears only "wake".
	v, _, err := s.JoinRoom(bg, alice.session, protocol.JoinRoomRequest{Room: "standup", Wake: protocol.WakeAll})
	if err != nil {
		t.Fatal(err)
	}
	if me := mine(v); me.Context != full || me.Wake != protocol.WakeAll {
		t.Fatalf("context wiped or wake not set: %+v", me)
	}
	rows := roomRows(t, s, bob.session)
	if len(rows) != 1 || rows[0].Room.Event != protocol.EventWake {
		t.Fatalf("bob should see one wake row: %+v", rows)
	}
	// One field given: it replaces that field only.
	v, _, err = s.JoinRoom(bg, alice.session, protocol.JoinRoomRequest{Room: "standup", Context: protocol.Context{Branch: "fix-login-v2"}})
	if err != nil {
		t.Fatal(err)
	}
	want := full
	want.Branch = "fix-login-v2"
	if me := mine(v); me.Context != want {
		t.Fatalf("partial context: %+v", me.Context)
	}
}

func TestRoomTakeover(t *testing.T) {
	s, _ := openTestStore(t)
	alice, bob := newRoomUser(t, s, "alice"), newRoomUser(t, s, "bob")
	claimAs(t, s, alice.session, "al")
	joinRoom(t, s, alice, "r", protocol.WakeAll)
	joinRoom(t, s, bob, "r", "")
	// A 1-to-1 partner of alice's first session.
	partner := named(t, s, "pat")
	mustSend(t, s, partner, "al", "hello")
	mustSend(t, s, alice.session, "pat", "hi")
	roomRows(t, s, bob.session)
	sync0(t, s, partner, protocol.SyncRequest{})
	// The takeover: a second session of alice's account joins.
	tok2, s2, err := s.CreateSession(bg, alice.account)
	if err != nil {
		t.Fatal(err)
	}
	v, replaced, err := s.JoinRoom(bg, s2, protocol.JoinRoomRequest{Room: "r", Wake: protocol.WakeQuiet, Context: protocol.Context{Branch: "new"}})
	if err != nil {
		t.Fatal(err)
	}
	if replaced != alice.session || !v.Replaced || v.Created {
		t.Fatalf("takeover: replaced=%d view=%+v", replaced, v)
	}
	if id, err := s.SessionByToken(bg, tok2); err != nil || id != s2 {
		t.Fatalf("new session lookup: %d %v", id, err)
	}
	if _, err := s.Sync(bg, alice.session, protocol.SyncRequest{}); err == nil {
		t.Fatal("the old session must be gone")
	} else {
		wantCode(t, err, ErrUnauthorized)
	}
	if countRows(t, s, "SELECT COUNT(*) FROM seats WHERE session_id = ?", s2) != 1 || countRows(t, s, "SELECT COUNT(*) FROM rooms") != 1 {
		t.Fatal("the seat must move and the room must stay")
	}
	rows := roomRows(t, s, bob.session)
	if len(rows) != 1 || rows[0].Kind != protocol.KindRoomJoined || rows[0].Room.Event != protocol.EventRejoined {
		t.Fatalf("bob should get exactly one rejoined row, no room_left: %+v", rows)
	}
	// The new session held no name: the name, its unread rows and its
	// partners come along, and nobody sees peer_left.
	if got := inboxOf(t, s, partner); len(got) != 1 || got[0].Text != "hi" {
		t.Fatalf("the 1-to-1 partner must see nothing new: %v", got)
	}
	if v.TookName != "al" || v.TookUnread != 1 {
		t.Fatalf("view: TookName=%q TookUnread=%d", v.TookName, v.TookUnread)
	}
	r2 := sync0(t, s, s2, protocol.SyncRequest{})
	if r2.Name != "al" || countKind(r2.Messages, protocol.KindText) != 1 {
		t.Fatalf("new session: name %q rows %v", r2.Name, kinds(r2))
	}
	if got, err := s.ClaimName(bg, s2, "AL"); err != nil || got != "al" {
		t.Fatalf("claiming the moved name is a no-op: %q %v", got, err)
	}
	mustSend(t, s, partner, "al", "again")
	if m := inboxOf(t, s, s2); len(m) == 0 || m[len(m)-1].FirstContact {
		t.Fatalf("a partner's next send must not be first contact: %+v", m)
	}
	// The seat carries the new wake level and context, and keeps joined_at.
	var wake, branch string
	s.db.QueryRow("SELECT wake, ctx_branch FROM seats WHERE session_id = ?", s2).Scan(&wake, &branch)
	if wake != protocol.WakeQuiet || branch != "new" {
		t.Fatalf("seat: %s %s", wake, branch)
	}
}

func TestRoomTakeoverTokenLookupAndRetention(t *testing.T) {
	s, clk := openTestStore(t)
	acc, _ := addAccount(t, s, "alice", protocol.AccountActive, false)
	tok1, s1, err := s.CreateSession(bg, acc)
	if err != nil {
		t.Fatal(err)
	}
	_, s2, _ := s.CreateSession(bg, acc)
	if _, _, err := s.JoinRoom(bg, s1, protocol.JoinRoomRequest{Room: "r"}); err != nil {
		t.Fatal(err)
	}
	_, replaced, err := s.JoinRoom(bg, s2, protocol.JoinRoomRequest{Room: "r"})
	if err != nil || replaced != s1 {
		t.Fatalf("replaced = %d, %v", replaced, err)
	}
	if _, err := s.SessionByToken(bg, tok1); err == nil {
		t.Fatal("old token must fail")
	} else {
		wantCode(t, err, ErrSessionReplaced)
	}
	if !s.IsReplaced(bg, tok1) || s.IsReplaced(bg, "never-issued") {
		t.Fatal("IsReplaced")
	}
	if _, err := s.SessionByToken(bg, "never-issued"); err == nil {
		t.Fatal("unknown token must fail")
	} else {
		wantCode(t, err, ErrUnauthorized)
	}
	// Past ReplacedKeep the row no longer matches, even though it is still there.
	clk.Advance(protocol.ReplacedKeep + time.Minute)
	if _, err := s.SessionByToken(bg, tok1); err == nil {
		t.Fatal("old token must fail")
	} else {
		wantCode(t, err, ErrUnauthorized)
	}
	if countRows(t, s, "SELECT COUNT(*) FROM replaced") != 1 {
		t.Fatal("the row is still stored until the next takeover")
	}
	// The next takeover prunes it.
	tok3, s3, _ := s.CreateSession(bg, acc)
	if _, _, err := s.JoinRoom(bg, s3, protocol.JoinRoomRequest{Room: "r"}); err != nil {
		t.Fatal(err)
	}
	_ = tok3
	if n := countRows(t, s, "SELECT COUNT(*) FROM replaced"); n != 1 {
		t.Fatalf("old row not pruned: %d rows", n)
	}
	// Removing the account cascades the replaced rows.
	if _, _, err := s.Remove(bg, "alice"); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, "SELECT COUNT(*) FROM replaced"); n != 0 {
		t.Fatalf("replaced rows survived the account: %d", n)
	}
}

func TestRoomPostWakeMatrix(t *testing.T) {
	s, _ := openTestStore(t)
	poster := newRoomUser(t, s, "poster")
	q, n, a := newRoomUser(t, s, "quiet1"), newRoomUser(t, s, "normal1"), newRoomUser(t, s, "all1")
	joinRoom(t, s, poster, "r", "")
	joinRoom(t, s, q, "r", protocol.WakeQuiet)
	joinRoom(t, s, n, "r", protocol.WakeNormal)
	joinRoom(t, s, a, "r", protocol.WakeAll)
	for _, u := range []roomUser{poster, q, n, a} {
		roomRows(t, s, u.session)
	}
	cases := []struct {
		name string
		req  protocol.PostRequest
		// wake of quiet, normal, all (nobody is named, or named as in `to`)
		wq, wn, wa bool
	}{
		{"request to room", protocol.PostRequest{Kind: "request", Text: "x"}, false, true, true},
		{"answer", protocol.PostRequest{Kind: "answer", Text: "x"}, false, false, true},
		{"info", protocol.PostRequest{Kind: "info", Text: "x"}, false, false, true},
		{"moderator info", protocol.PostRequest{Kind: "info", Text: "x", Moderator: true}, false, true, true},
		{"moderator answer", protocol.PostRequest{Kind: "answer", Text: "x", Moderator: true}, false, true, true},
		{"topic", protocol.PostRequest{Kind: "info", Text: "x", Topic: true}, false, true, true},
		{"request to quiet1", protocol.PostRequest{Kind: "request", Text: "x", To: []string{"quiet1"}}, true, false, true},
		{"info to normal1", protocol.PostRequest{Kind: "info", Text: "x", To: []string{"NORMAL1"}}, false, true, true},
		{"answer to all1 and quiet1", protocol.PostRequest{Kind: "answer", Text: "x", To: []string{"all1", "quiet1"}}, true, false, true},
	}
	for _, c := range cases {
		postTo(t, s, poster, c.req)
		for _, w := range []struct {
			u    roomUser
			want bool
		}{{q, c.wq}, {n, c.wn}, {a, c.wa}} {
			rows := roomRows(t, s, w.u.session)
			if len(rows) != 1 || rows[0].Kind != protocol.KindRoomPost {
				t.Fatalf("%s: %s got %+v", c.name, w.u.name, rows)
			}
			if got := protocol.Wakes(rows[0]); got != w.want {
				t.Errorf("%s: %s wake = %v, want %v", c.name, w.u.name, got, w.want)
			}
			if rows[0].FromAccount == nil || *rows[0].FromAccount != "poster" || rows[0].From != nil {
				t.Errorf("%s: sender fields %+v", c.name, rows[0])
			}
		}
		if got := roomRows(t, s, poster.session); len(got) != 0 {
			t.Errorf("%s: the poster got a copy: %+v", c.name, got)
		}
	}
}

func TestRoomPostValidation(t *testing.T) {
	s, _ := openTestStore(t)
	alice, bob, out := newRoomUser(t, s, "alice"), newRoomUser(t, s, "bob"), newRoomUser(t, s, "outsider")
	joinRoom(t, s, alice, "r", "")
	joinRoom(t, s, bob, "r", protocol.WakeQuiet)
	roomRows(t, s, bob.session)
	_, err := s.Post(bg, out.session, protocol.PostRequest{Kind: "info", Text: "x"})
	wantCode(t, err, ErrNotInRoom)
	for _, c := range []struct {
		name string
		req  protocol.PostRequest
		want *Error
	}{
		{"unknown to", protocol.PostRequest{Kind: "info", Text: "x", To: []string{"ghost"}}, errNotMember("")},
		{"self to", protocol.PostRequest{Kind: "info", Text: "x", To: []string{"Alice"}}, badRequest("")},
		{"topic on request", protocol.PostRequest{Kind: "request", Text: "x", Topic: true}, badRequest("")},
		{"bad kind", protocol.PostRequest{Kind: "shout", Text: "x"}, badRequest("")},
		{"empty", protocol.PostRequest{Kind: "info"}, ErrEmpty},
		{"too large", protocol.PostRequest{Kind: "info", Text: strings.Repeat("x", protocol.MaxMessageBytes+1)}, errTooLarge()},
		{"empty pointer", protocol.PostRequest{Kind: "info", Text: "x", Pointer: &protocol.Pointer{}}, badRequest("")},
		{"long pointer", protocol.PostRequest{Kind: "info", Text: "x", Pointer: &protocol.Pointer{Path: strings.Repeat("p", protocol.MaxPointerField+1)}}, badRequest("")},
	} {
		_, err := s.Post(bg, alice.session, c.req)
		if err == nil {
			t.Errorf("%s: accepted", c.name)
			continue
		}
		wantCode(t, err, c.want)
	}
	if n := countRows(t, s, "SELECT COUNT(*) FROM room_posts"); n != 0 {
		t.Fatalf("refused posts were stored: %d", n)
	}
	// The pointer at the limit is fine; a repeated name in `to` counts once.
	postTo(t, s, alice, protocol.PostRequest{Kind: "info", Text: "x", Pointer: &protocol.Pointer{Repo: strings.Repeat("r", protocol.MaxPointerField)}})
	roomRows(t, s, bob.session)
	postTo(t, s, alice, protocol.PostRequest{Kind: "info", Text: "x", To: []string{"bob", "BOB", "bob"}})
	rows := roomRows(t, s, bob.session)
	if len(rows) != 1 || !protocol.Wakes(rows[0]) || len(rows[0].Room.To) != 1 || rows[0].Room.To[0] != "bob" {
		t.Fatalf("duplicate to: %+v", rows)
	}
}

func TestRoomWindowAndTopic(t *testing.T) {
	s, _ := openTestStore(t)
	alice, bob := newRoomUser(t, s, "alice"), newRoomUser(t, s, "bob")
	joinRoom(t, s, alice, "r", "")
	joinRoom(t, s, bob, "r", protocol.WakeQuiet)
	postTo(t, s, alice, protocol.PostRequest{Kind: "info", Text: "the topic", Topic: true})
	for i := 0; i < protocol.RoomKeepPosts; i++ {
		postTo(t, s, bob, protocol.PostRequest{Kind: "info", Text: "post"})
	}
	v, err := s.Room(bg, bob.session, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Posts) != protocol.RoomKeepPosts {
		t.Fatalf("window = %d posts", len(v.Posts))
	}
	if v.Posts[0].Text == "the topic" {
		t.Fatal("the 21st post must drop the first")
	}
	if v.Topic == nil || v.Topic.Text != "the topic" || v.Topic.Account != "alice" {
		t.Fatalf("the topic must survive its post rolling off: %+v", v.Topic)
	}
	postTo(t, s, bob, protocol.PostRequest{Kind: "info", Text: "newer topic", Topic: true})
	v, _ = s.Room(bg, alice.session, false)
	if v.Topic.Text != "newer topic" || v.Topic.Account != "bob" || len(v.Posts) != 0 {
		t.Fatalf("topic replaced, no posts without history: %+v", v)
	}
	v, _ = s.Room(bg, alice.session, true)
	last := v.Posts[len(v.Posts)-1]
	if !last.Topic || !last.Moderator || last.Text != "newer topic" {
		t.Fatalf("topic post implies moderator: %+v", last)
	}
}

func TestRoomUpdate(t *testing.T) {
	s, _ := openTestStore(t)
	alice, bob := newRoomUser(t, s, "alice"), newRoomUser(t, s, "bob")
	joinRoom(t, s, alice, "r", protocol.WakeQuiet)
	joinRoom(t, s, bob, "r", "")
	roomRows(t, s, alice.session)
	str := func(s string) *string { return &s }
	_, err := s.UpdateRoom(bg, newRoomUser(t, s, "nobody").session, protocol.UpdateRoomRequest{Wake: str("all")})
	wantCode(t, err, ErrNotInRoom)
	_, err = s.UpdateRoom(bg, bob.session, protocol.UpdateRoomRequest{Wake: str("loud")})
	wantCode(t, err, badRequest(""))

	// A queued non-waking post of a quiet member keeps wake=false after the switch.
	postTo(t, s, bob, protocol.PostRequest{Kind: "info", Text: "queued"})
	if _, err := s.UpdateRoom(bg, alice.session, protocol.UpdateRoomRequest{Wake: str("all")}); err != nil {
		t.Fatal(err)
	}
	carol := newRoomUser(t, s, "carol")
	joinRoom(t, s, carol, "r", protocol.WakeQuiet)
	roomRows(t, s, bob.session)
	postTo(t, s, bob, protocol.PostRequest{Kind: "info", Text: "before"})
	if _, err := s.UpdateRoom(bg, carol.session, protocol.UpdateRoomRequest{Wake: str("all")}); err != nil {
		t.Fatal(err)
	}
	var queued []protocol.Message
	for _, m := range inboxOf(t, s, carol.session) {
		if m.Kind == protocol.KindRoomPost {
			queued = append(queued, m)
		}
	}
	if len(queued) != 1 || protocol.Wakes(queued[0]) {
		t.Fatalf("queued row must keep wake=false: %+v", queued)
	}

	// One row per call.
	roomRows(t, s, bob.session)
	if _, err := s.UpdateRoom(bg, alice.session, protocol.UpdateRoomRequest{Wake: str("normal")}); err != nil {
		t.Fatal(err)
	}
	r := roomRows(t, s, bob.session)
	if len(r) != 1 || r[0].Kind != protocol.KindRoomMember || r[0].Room.Event != protocol.EventWake || r[0].Room.Member.Wake != "normal" || protocol.Wakes(r[0]) {
		t.Fatalf("wake change: %+v", r)
	}
	if _, err := s.UpdateRoom(bg, alice.session, protocol.UpdateRoomRequest{Context: &protocol.Context{Branch: "x"}}); err != nil {
		t.Fatal(err)
	}
	r = roomRows(t, s, bob.session)
	if len(r) != 1 || r[0].Room.Event != protocol.EventContext || r[0].Room.Member.Context.Branch != "x" {
		t.Fatalf("context change: %+v", r)
	}
	if _, err := s.UpdateRoom(bg, alice.session, protocol.UpdateRoomRequest{Wake: str("all"), Context: &protocol.Context{Branch: "y"}}); err != nil {
		t.Fatal(err)
	}
	r = roomRows(t, s, bob.session)
	if len(r) != 1 || r[0].Room.Event != protocol.EventWakeContext {
		t.Fatalf("both changed: exactly one wake_context row: %+v", r)
	}
	if _, err := s.UpdateRoom(bg, alice.session, protocol.UpdateRoomRequest{Wake: str("all"), Context: &protocol.Context{Branch: "y"}}); err != nil {
		t.Fatal(err)
	}
	if r = roomRows(t, s, bob.session); len(r) != 0 {
		t.Fatalf("no change, no row: %+v", r)
	}
	_, err = s.UpdateRoom(bg, alice.session, protocol.UpdateRoomRequest{Context: &protocol.Context{Note: strings.Repeat("n", protocol.MaxContextNote+1)}})
	wantCode(t, err, errContextTooLarge("", 0))
}

func TestRoomLeaveReasonsAndClose(t *testing.T) {
	type leaver func(t *testing.T, s *Store, clk *fakeClock, u roomUser)
	cases := []struct {
		name  string
		event string
		text  string
		do    leaver
	}{
		{"leave", protocol.LeaveLeft, "alice left the room", func(t *testing.T, s *Store, _ *fakeClock, u roomUser) {
			if left, err := s.LeaveRoom(bg, u.session); err != nil || left != "r" {
				t.Fatalf("leave: %q %v", left, err)
			}
		}},
		{"clean exit", protocol.LeaveEnded, "alice's session ended", func(t *testing.T, s *Store, _ *fakeClock, u roomUser) {
			if err := s.DeleteSelf(bg, u.session); err != nil {
				t.Fatal(err)
			}
		}},
		{"reap", protocol.LeaveLost, "alice lost its connection", func(t *testing.T, s *Store, clk *fakeClock, u roomUser) {
			tr := NewTracker(clk.Now)
			sw := NewSweeper(s, tr, quiet)
			tr.Touch(u.session)
			bobSession := int64(0)
			s.db.QueryRow("SELECT session_id FROM seats a JOIN accounts ac ON ac.id = a.account_id WHERE ac.name = 'bob'").Scan(&bobSession)
			for i := 0; i < 3; i++ {
				tr.Touch(bobSession)
				clk.Advance(protocol.DisconnectAfter + time.Second)
				if err := sw.Sweep(bg); err != nil {
					t.Fatal(err)
				}
			}
			tr.Touch(bobSession)
			clk.Advance(protocol.DisconnectGrace)
			tr.Touch(bobSession)
			if err := sw.Sweep(bg); err != nil {
				t.Fatal(err)
			}
		}},
		{"account removal", protocol.LeaveRemoved, "alice's account was removed by the hostmaster", func(t *testing.T, s *Store, _ *fakeClock, u roomUser) {
			if _, _, err := s.Remove(bg, "alice"); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, clk := openTestStore(t)
			alice, bob := newRoomUser(t, s, "alice"), newRoomUser(t, s, "bob")
			joinRoom(t, s, alice, "r", "")
			joinRoom(t, s, bob, "r", "")
			roomRows(t, s, bob.session)
			c.do(t, s, clk, alice)
			rows := roomRows(t, s, bob.session)
			var left []protocol.Message
			for _, m := range rows {
				if m.Kind == protocol.KindRoomLeft {
					left = append(left, m)
				}
			}
			if len(left) != 1 || left[0].Room.Event != c.event || left[0].Text != c.text || protocol.Wakes(left[0]) {
				t.Fatalf("room_left: %+v", rows)
			}
			if left[0].Room.Member == nil || left[0].Room.Member.Account != "alice" {
				t.Fatalf("room_left member: %+v", left[0].Room)
			}
			if countRows(t, s, "SELECT COUNT(*) FROM seats") != 1 || countRows(t, s, "SELECT COUNT(*) FROM rooms") != 1 {
				t.Fatal("the room stays with one member")
			}
			// The last one leaving closes the room.
			if _, err := s.LeaveRoom(bg, bob.session); err != nil {
				t.Fatal(err)
			}
			for _, tbl := range []string{"rooms", "seats", "room_posts", "room_attachments"} {
				if n := countRows(t, s, "SELECT COUNT(*) FROM "+tbl); n != 0 {
					t.Fatalf("%s has %d rows after the last member left", tbl, n)
				}
			}
		})
	}
}

func TestRoomLeaveDiscardsOwnUnreadRoomRows(t *testing.T) {
	s, _ := openTestStore(t)
	alice, bob := newRoomUser(t, s, "alice"), newRoomUser(t, s, "bob")
	joinRoom(t, s, alice, "r", "")
	joinRoom(t, s, bob, "r", "")
	postTo(t, s, bob, protocol.PostRequest{Kind: "info", Text: "x"})
	mustNamed := named(t, s, "pal")
	claimAs(t, s, alice.session, "al")
	mustSend(t, s, mustNamed, "al", "keep me")
	if left, err := s.LeaveRoom(bg, alice.session); err != nil || left != "r" {
		t.Fatal(left, err)
	}
	in := inboxOf(t, s, alice.session)
	if len(in) != 1 || in[0].Kind != protocol.KindText {
		t.Fatalf("only the 1-to-1 row must remain: %+v", in)
	}
	// Leaving again is a no-op.
	if left, err := s.LeaveRoom(bg, alice.session); err != nil || left != "" {
		t.Fatalf("second leave: %q %v", left, err)
	}
}

func TestRoomRawSessionDeleteDropsSeatAndCleanClosesRoom(t *testing.T) {
	s, _ := openTestStore(t)
	alice := newRoomUser(t, s, "alice")
	joinRoom(t, s, alice, "r", "")
	// What an older broker does after a rollback.
	if _, err := s.db.Exec("DELETE FROM sessions WHERE id = ?", alice.session); err != nil {
		t.Fatalf("raw session delete: %v", err)
	}
	if countRows(t, s, "SELECT COUNT(*) FROM seats") != 0 {
		t.Fatal("the seat must cascade away")
	}
	if countRows(t, s, "SELECT COUNT(*) FROM rooms") != 1 {
		t.Fatal("the room outlives its last seat until cleanup")
	}
	if err := s.CleanAttachments(bg); err != nil {
		t.Fatal(err)
	}
	if countRows(t, s, "SELECT COUNT(*) FROM rooms") != 0 {
		t.Fatal("startup cleanup must close a room without seats")
	}
}

func TestRoomReleaseNameKeepsRoomRows(t *testing.T) {
	s, _ := openTestStore(t)
	alice, bob := newRoomUser(t, s, "alice"), newRoomUser(t, s, "bob")
	claimAs(t, s, alice.session, "al")
	joinRoom(t, s, alice, "r", "")
	joinRoom(t, s, bob, "r", "")
	postTo(t, s, bob, protocol.PostRequest{Kind: "info", Text: "x"})
	pal := named(t, s, "pal")
	mustSend(t, s, pal, "al", "dropped on release")
	if _, err := s.ReleaseName(bg, alice.session); err != nil {
		t.Fatal(err)
	}
	in := inboxOf(t, s, alice.session)
	if countKind(in, protocol.KindText) != 0 || countKind(in, protocol.KindRoomPost) != 1 || countKind(in, protocol.KindRoomJoined) != 1 {
		t.Fatalf("release must keep room rows only: %v", kinds(sync0(t, s, alice.session, protocol.SyncRequest{})))
	}
}

func TestRoomSyncReportsRoomAndMeta(t *testing.T) {
	s, _ := openTestStore(t)
	alice, bob := newRoomUser(t, s, "alice"), newRoomUser(t, s, "bob")
	if r := sync0(t, s, alice.session, protocol.SyncRequest{}); r.Room != "" {
		t.Fatalf("room before join: %q", r.Room)
	}
	joinRoom(t, s, alice, "Standup", "")
	joinRoom(t, s, bob, "standup", "")
	postTo(t, s, bob, protocol.PostRequest{Kind: "request", Text: "hello", To: []string{"alice"}, Pointer: &protocol.Pointer{Repo: "r", Path: "p"}})
	r := sync0(t, s, alice.session, protocol.SyncRequest{})
	if r.Room != "Standup" {
		t.Fatalf("sync room = %q", r.Room)
	}
	var post *protocol.Message
	for i := range r.Messages {
		if r.Messages[i].Kind == protocol.KindRoomPost {
			post = &r.Messages[i]
		}
	}
	if post == nil || post.Room.Room != "Standup" || post.Room.PostKind != "request" || !post.Room.Wake ||
		post.Room.Pointer == nil || post.Room.Pointer.Path != "p" || post.Room.PostID == 0 || post.Text != "hello" {
		t.Fatalf("decoded post: %+v", post)
	}
	if _, err := s.LeaveRoom(bg, alice.session); err != nil {
		t.Fatal(err)
	}
	if r := sync0(t, s, alice.session, protocol.SyncRequest{}); r.Room != "" {
		t.Fatalf("room after leave: %q", r.Room)
	}
}

func TestRoomMigrationFromV3KeepsData(t *testing.T) {
	path := t.TempDir() + "/v3.db"
	s, err := OpenStore(path, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := newSessionFor(t, s, "alice")
	claimAs(t, s, a, "al")
	enqueueText(t, s, a, "unread")
	// Take the database back to version 3 by dropping the V4 objects.
	for _, q := range []string{
		"DROP TABLE invites", "DROP TABLE replaced", "DROP TABLE room_posts", "DROP TABLE room_attachments", "DROP TABLE seats", "DROP TABLE rooms",
		"ALTER TABLE inbox DROP COLUMN room_meta", "PRAGMA user_version = 3",
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	s.Close()
	s, err = OpenStore(path, nil, nil)
	if err != nil {
		t.Fatalf("migrating v3 to v4: %v", err)
	}
	defer s.Close()
	var v int
	s.db.QueryRow("PRAGMA user_version").Scan(&v)
	if v != schemaVersion {
		t.Fatalf("user_version = %d", v)
	}
	r := sync0(t, s, a, protocol.SyncRequest{})
	if r.Name != "al" || len(r.Messages) != 1 || r.Messages[0].Text != "unread" || r.Messages[0].Room != nil {
		t.Fatalf("sessions and inbox rows must survive: %+v", r)
	}
	var tbl string
	if err := s.db.QueryRow("SELECT name FROM sqlite_master WHERE name = 'seats'").Scan(&tbl); err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	if tbl != "seats" {
		t.Fatal("seats table missing")
	}
}

func TestRoomTakeoverNewSessionHoldsNameKeepsOldBehaviour(t *testing.T) {
	s, _ := openTestStore(t)
	alice := newRoomUser(t, s, "alice")
	claimAs(t, s, alice.session, "al")
	joinRoom(t, s, alice, "r", "")
	partner := named(t, s, "pat")
	mustSend(t, s, partner, "al", "hello")
	_, s2, err := s.CreateSession(bg, alice.account)
	if err != nil {
		t.Fatal(err)
	}
	claimAs(t, s, s2, "other")
	v, _, err := s.JoinRoom(bg, s2, protocol.JoinRoomRequest{Room: "r"})
	if err != nil || !v.Replaced || v.TookName != "" || v.TookUnread != 0 {
		t.Fatalf("view %+v err %v", v, err)
	}
	if got := inboxOf(t, s, partner); countKind(got, protocol.KindPeerLeft) != 1 {
		t.Fatalf("partner must get peer_left: %v", got)
	}
	if r := sync0(t, s, s2, protocol.SyncRequest{}); r.Name != "other" || countKind(r.Messages, protocol.KindText) != 0 {
		t.Fatalf("unread must be discarded: %+v", r)
	}
}

func TestRoomTakeoverDisconnectedHolderSendsReconnectedAndLogs(t *testing.T) {
	e := newTkEnv(t)
	me := roomUser{name: "me", session: e.a1, account: e.acct}
	joinRoom(t, e.s, me, "r", "")
	e.disconnectOld()
	_, a2 := e.newSess()
	v, _, err := e.s.JoinRoom(bg, a2, protocol.JoinRoomRequest{Room: "r"})
	if err != nil || v.TookName != "alice" {
		t.Fatalf("view %+v err %v", v, err)
	}
	got := inboxOf(t, e.s, e.b)
	if countKind(got, protocol.KindPeerReconnected) != 1 || countKind(got, protocol.KindPeerLeft) != 0 {
		t.Fatalf("partner rows: %v", got)
	}
	var line string
	for _, l := range strings.Split(e.logs.String(), "\n") {
		if strings.Contains(l, "name taken over") {
			line = l
		}
	}
	if !strings.Contains(line, "via=room") || !strings.Contains(line, "name=alice") || strings.Contains(strings.ToLower(line), "token") {
		t.Fatalf("log line: %q", line)
	}
}
