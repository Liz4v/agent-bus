package shim

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/protocol"
	"github.com/Liz4v/agent-bus/internal/testutil"
)

// roomShim is a shim of its own account called name, with attachments enabled
// on the broker and a private cache directory.
func roomShim(t *testing.T, tb *testBroker, name string) *shimEnv {
	t.Helper()
	e := newShimWith(t, tb, tb.newClient(tb.user(name)), nil, false)
	cache := t.TempDir()
	e.tools.userCacheDir = func() (string, error) { return cache, nil }
	return e
}

func withAttachments(t *testing.T, tb *testBroker) {
	t.Helper()
	tb.store.SetAttachments(filepath.Join(t.TempDir(), "attachments"), 1<<20)
}

func TestRoomJoinPostInfoUpdateLeave(t *testing.T) {
	tb := newTestBroker(t)
	alice, bob := roomShim(t, tb, "alice"), roomShim(t, tb, "bob")
	out := alice.mustOK("room_join", map[string]any{"room": "standup", "branch": "feat-x", "note": "doing <b>things</b>"})
	for _, want := range []string{Preamble, "You are in room standup (you created it). 1 member(s).", `<room-member account="alice" you="true" wake="normal" connected="true" branch="feat-x"`, "doing <b>things</b>"} {
		if !strings.Contains(out, want) {
			t.Errorf("join lacks %q:\n%s", want, out)
		}
	}
	out = bob.mustOK("room_join", map[string]any{"room": "STANDUP", "wake": "quiet"})
	if !strings.Contains(out, "2 member(s)") || !strings.Contains(out, `account="alice"`) || !strings.Contains(out, `account="bob" you="true" wake="quiet"`) {
		t.Fatalf("bob's join: %s", out)
	}
	if strings.Contains(out, "you created it") {
		t.Fatalf("bob did not create the room: %s", out)
	}
	// alice learns about bob from read, as a framed event.
	alice.eventually(func(s Snapshot) bool { return rowsWithKind(s, protocol.KindRoomJoined) == 1 })
	got := alice.mustOK("read", nil)
	if !strings.Contains(got, `<room-event room="standup" account="bob" kind="room_joined"`) || !strings.Contains(got, "bob joined the room.") {
		t.Fatalf("alice read: %s", got)
	}
	// A topic post reaches bob, framed, and the history shows it.
	alice.mustOK("room_post", map[string]any{"kind": "info", "text": "Topic: ship it", "topic": true, "repo": "r1", "path": "main.go"})
	bob.eventually(func(s Snapshot) bool { return rowsWithKind(s, protocol.KindRoomPost) == 1 })
	got = bob.mustOK("read", nil)
	for _, want := range []string{`<room-post room="standup" from-account="alice" kind="info" moderator="true" topic="true" repo="r1" path="main.go"`, "Topic: ship it"} {
		if !strings.Contains(got, want) {
			t.Errorf("bob read lacks %q: %s", want, got)
		}
	}
	info := bob.mustOK("room_info", map[string]any{"history": true})
	if !strings.Contains(info, "<room-topic account=\"alice\"") || !strings.Contains(info, "Topic: ship it") || !strings.Contains(info, "<room-post") {
		t.Fatalf("info with history: %s", info)
	}
	if noHist := bob.mustOK("room_info", nil); strings.Contains(noHist, "<room-post") {
		t.Fatalf("info without history shows posts: %s", noHist)
	}
	// An update tells alice with one fixed sentence.
	upd := bob.mustOK("room_update", map[string]any{"wake": "all", "branch": "b2"})
	if !strings.Contains(upd, `wake="all"`) || !strings.Contains(upd, `branch="b2"`) {
		t.Fatalf("update: %s", upd)
	}
	alice.eventually(func(s Snapshot) bool { return rowsWithKind(s, protocol.KindRoomMember) == 1 })
	got = alice.mustOK("read", nil)
	if !strings.Contains(got, "bob changed their wake level to all and updated their context.") {
		t.Fatalf("alice read: %s", got)
	}
	if text, isErr := bob.call("room_update", nil); !isErr || !strings.Contains(text, "Nothing to change") {
		t.Fatalf("empty update: %v %s", isErr, text)
	}
	// Leaving.
	if got := bob.mustOK("room_leave", nil); !strings.Contains(got, "Left room standup") {
		t.Fatalf("leave: %s", got)
	}
	alice.eventually(func(s Snapshot) bool { return rowsWithKind(s, protocol.KindRoomLeft) == 1 })
	if got := alice.mustOK("read", nil); !strings.Contains(got, "bob left the room.") {
		t.Fatalf("alice read: %s", got)
	}
	if text, isErr := bob.call("room_info", nil); !isErr || !strings.Contains(text, "not in a room") {
		t.Fatalf("info after leave: %v %s", isErr, text)
	}
	if got := bob.mustOK("room_leave", nil); !strings.Contains(got, "not in a room") {
		t.Fatalf("second leave: %s", got)
	}
}

func TestRoomToolsFailBeforeJoin(t *testing.T) {
	tb := newTestBroker(t)
	e := roomShim(t, tb, "alice")
	for name, args := range map[string]map[string]any{
		"room_post":   {"kind": "info", "text": "x"},
		"room_info":   nil,
		"room_update": {"wake": "all"},
		"room_fetch":  {"attachment": 1},
	} {
		text, isErr := e.call(name, args)
		if !isErr || !strings.Contains(text, "You are not in a room; call room_join first") {
			t.Errorf("%s before any session: %v %s", name, isErr, text)
		}
	}
	// With a session but no seat, the broker's own answer is shown.
	e.mustOK("claim_name", map[string]any{"name": "al"})
	for name, args := range map[string]map[string]any{
		"room_post":   {"kind": "info", "text": "x"},
		"room_info":   nil,
		"room_update": {"wake": "all"},
		"room_fetch":  {"attachment": 1},
	} {
		text, isErr := e.call(name, args)
		if !isErr || !strings.Contains(text, "not in a room") {
			t.Errorf("%s without a seat: %v %s", name, isErr, text)
		}
	}
	if text, isErr := e.call("room_join", map[string]any{"room": "bad name"}); !isErr || !strings.Contains(text, "room must be") {
		t.Errorf("bad room: %v %s", isErr, text)
	}
	if text, isErr := e.call("room_join", map[string]any{"room": "r", "wake": "loud"}); !isErr || !strings.Contains(text, "wake must be") {
		t.Errorf("bad wake: %v %s", isErr, text)
	}
	if text, isErr := e.call("room_post", map[string]any{"kind": "shout", "text": "x"}); !isErr || !strings.Contains(text, "kind must be") {
		t.Errorf("bad kind: %v %s", isErr, text)
	}
}

func TestRoomJoinAnotherRoomIsRefused(t *testing.T) {
	tb := newTestBroker(t)
	e := roomShim(t, tb, "alice")
	e.mustOK("room_join", map[string]any{"room": "one"})
	text, isErr := e.call("room_join", map[string]any{"room": "two"})
	if !isErr || !strings.Contains(text, "room_leave first") {
		t.Fatalf("%v %s", isErr, text)
	}
}

func TestRoomRejoinOfTheSameRoomKeepsLevelAndContext(t *testing.T) {
	tb := newTestBroker(t)
	alice, bob := roomShim(t, tb, "alice"), roomShim(t, tb, "bob")
	alice.mustOK("room_join", map[string]any{"room": "r", "wake": "quiet", "branch": "b1", "note": "n1"})
	bob.mustOK("room_join", map[string]any{"room": "r"})
	alice.eventually(func(s Snapshot) bool { return s.Room == "r" })
	out := alice.mustOK("room_join", map[string]any{"room": "R"})
	if !strings.Contains(out, "updated your seat") || !strings.Contains(out, "room_info with history") || strings.Contains(out, "<room-post") {
		t.Fatalf("rejoin: %s", out)
	}
	info := alice.mustOK("room_info", nil)
	if !strings.Contains(info, `account="alice" you="true" wake="quiet"`) || !strings.Contains(info, `branch="b1"`) || !strings.Contains(info, "n1") {
		t.Fatalf("level and context must stay: %s", info)
	}
	// Given fields replace; an empty string clears.
	alice.mustOK("room_join", map[string]any{"room": "r", "branch": "b2", "note": ""})
	info = alice.mustOK("room_info", nil)
	if !strings.Contains(info, `branch="b2"`) || strings.Contains(info, "n1") || !strings.Contains(info, `wake="quiet"`) {
		t.Fatalf("after the second rejoin: %s", info)
	}
	// Nothing changed, so bob is told nothing the second time.
	bob.eventually(func(s Snapshot) bool { return rowsWithKind(s, protocol.KindRoomMember) >= 1 })
}

func TestRoomAttachFetchDefaultAndExplicitDest(t *testing.T) {
	tb := newTestBroker(t)
	withAttachments(t, tb)
	alice, bob := roomShim(t, tb, "alice"), roomShim(t, tb, "bob")
	alice.mustOK("room_join", map[string]any{"room": "files"})
	bob.mustOK("room_join", map[string]any{"room": "files"})
	src := filepath.Join(t.TempDir(), "notes.txt")
	content := strings.Repeat("hello attachment\n", 1000)
	os.WriteFile(src, []byte(content), 0o600)
	out := alice.mustOK("room_post", map[string]any{"kind": "info", "text": "see file", "attach": src})
	if !strings.Contains(out, "attachment 1 (notes.txt, ") {
		t.Fatalf("post: %s", out)
	}
	// The manifest carries the media type guessed from the extension.
	info := bob.mustOK("room_info", nil)
	if !strings.Contains(info, `<room-attachment id="1" name="notes.txt" media-type="text/plain"`) {
		t.Fatalf("manifest: %s", info)
	}
	// Default destination.
	got := bob.mustOK("room_fetch", map[string]any{"attachment": 1})
	cache, _ := bob.tools.userCacheDir()
	want := filepath.Join(cache, "agent-bus", "rooms", "files", "1-notes.txt")
	if !strings.Contains(got, "Saved to "+want) || strings.Contains(got, "hello attachment") {
		t.Fatalf("fetch: %s", got)
	}
	if b, _ := os.ReadFile(want); string(b) != content {
		t.Fatal("downloaded bytes differ")
	}
	if fi, _ := os.Stat(want); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	// A repeat returns the same path without downloading.
	before := tb.hitCount("GET /v1/room/attachments/1")
	got = bob.mustOK("room_fetch", map[string]any{"attachment": 1})
	if !strings.Contains(got, "Already saved at "+want) || tb.hitCount("GET /v1/room/attachments/1") != before {
		t.Fatalf("repeat fetch: %s", got)
	}
	// A different file at the default path is refused and left alone.
	os.WriteFile(want, []byte("mine"), 0o600)
	text, isErr := bob.call("room_fetch", map[string]any{"attachment": 1})
	if !isErr || !strings.Contains(text, "nothing was overwritten") {
		t.Fatalf("existing different file: %v %s", isErr, text)
	}
	if b, _ := os.ReadFile(want); string(b) != "mine" {
		t.Fatal("the existing file was changed")
	}
	// Explicit dest: a new path works, an existing one is refused untouched.
	dest := filepath.Join(t.TempDir(), "copy.bin")
	if got := bob.mustOK("room_fetch", map[string]any{"attachment": 1, "dest": dest}); !strings.Contains(got, "Saved to "+dest) {
		t.Fatalf("dest fetch: %s", got)
	}
	text, isErr = bob.call("room_fetch", map[string]any{"attachment": 1, "dest": dest})
	if !isErr || !strings.Contains(text, "already exists") {
		t.Fatalf("existing dest: %v %s", isErr, text)
	}
	if b, _ := os.ReadFile(dest); string(b) != content {
		t.Fatal("an existing dest was modified")
	}
	if _, isErr := bob.call("room_fetch", map[string]any{"attachment": 1, "dest": "relative/path"}); !isErr {
		t.Fatal("a relative dest must be refused")
	}
	// The file appears after the download started: it is not replaced.
	late := filepath.Join(t.TempDir(), "late.bin")
	bob.tools.beforePublish = func(d string) { os.WriteFile(d, []byte("appeared late"), 0o600) }
	text, isErr = bob.call("room_fetch", map[string]any{"attachment": 1, "dest": late})
	bob.tools.beforePublish = nil
	if !isErr || !strings.Contains(text, "already exists") {
		t.Fatalf("late file: %v %s", isErr, text)
	}
	if b, _ := os.ReadFile(late); string(b) != "appeared late" {
		t.Fatal("the late file was replaced")
	}
	// No temp files were left behind.
	for _, d := range []string{filepath.Dir(late), filepath.Dir(dest), filepath.Dir(want)} {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".agent-bus-fetch-") {
				t.Fatalf("temp file left in %s: %s", d, e.Name())
			}
		}
	}
	// An unknown id goes to the download and gets the broker's answer.
	text, isErr = bob.call("room_fetch", map[string]any{"attachment": 99})
	if !isErr || !strings.Contains(text, "no such attachment") {
		t.Fatalf("unknown id: %v %s", isErr, text)
	}
}

func TestRoomNamedDotDotStaysUnderTheCacheDirectory(t *testing.T) {
	tb := newTestBroker(t)
	withAttachments(t, tb)
	alice, bob := roomShim(t, tb, "alice"), roomShim(t, tb, "bob")
	alice.mustOK("room_join", map[string]any{"room": ".."})
	bob.mustOK("room_join", map[string]any{"room": ".."})
	src := filepath.Join(t.TempDir(), "x.bin")
	os.WriteFile(src, []byte("data"), 0o600)
	alice.mustOK("room_post", map[string]any{"kind": "info", "text": "f", "attach": src})
	got := bob.mustOK("room_fetch", map[string]any{"attachment": 1})
	cache, _ := bob.tools.userCacheDir()
	if !strings.Contains(got, "Saved to "+filepath.Join(cache, "agent-bus", "rooms", "room", "1-x.bin")) {
		t.Fatalf("fetch: %s", got)
	}
}

func TestSanitizeFileName(t *testing.T) {
	for in, want := range map[string]string{
		"notes.txt": "notes.txt", "../../etc/passwd": "passwd", "a b/é.txt": "_.txt", ".hidden": "hidden", "..": "room", `..\..\x.txt`: "x.txt",
		".": "room", "": "room", "a:b*c": "a_b_c", strings.Repeat("x", 300): strings.Repeat("x", 100),
	} {
		if got := sanitizeFileName(in, "room"); got != want {
			t.Errorf("sanitizeFileName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := sanitizeFileName("", "attachment"); got != "attachment" {
		t.Errorf("fallback: %q", got)
	}
}

func TestReplacedSessionRoomJoinReturnsNoticeThenJoins(t *testing.T) {
	tb := newTestBroker(t)
	cred := tb.user("dana")
	s1 := newShimWith(t, tb, tb.newClient(cred), nil, false)
	s2 := newShimWith(t, tb, tb.newClient(cred), nil, false)
	s1.mustOK("room_join", map[string]any{"room": "standup"})
	out := s2.mustOK("room_join", map[string]any{"room": "standup"})
	if !strings.Contains(out, "you took over your account's seat from an older session") {
		t.Fatalf("takeover join: %s", out)
	}
	eventuallyDropped(t, s1.sess)
	// The next room_join of the replaced session returns the notice and does not join.
	text, isErr := s1.call("room_join", map[string]any{"room": "standup"})
	if !isErr || !strings.Contains(text, "took over this session's name or room seat") || !strings.Contains(text, "Not joined. Call room_join again only if the user asks you to.") {
		t.Fatalf("first room_join: %v %s", isErr, text)
	}
	info := s2.mustOK("room_info", nil)
	if !strings.Contains(info, "1 member(s)") || !strings.Contains(info, `you="true"`) {
		t.Fatalf("the newer session must keep the seat: %s", info)
	}
	// Asked again, it joins (and takes the seat back).
	out = s1.mustOK("room_join", map[string]any{"room": "standup"})
	if !strings.Contains(out, "you took over") {
		t.Fatalf("second room_join: %s", out)
	}
}

func TestRoomPostOnAReplacedTokenShowsTheReplacedNotice(t *testing.T) {
	tb := newTestBroker(t)
	cred := tb.user("dana")
	s1 := newShimWith(t, tb, tb.newClient(cred), nil, false)
	s2 := newShimWith(t, tb, tb.newClient(cred), nil, false)
	s1.mustOK("room_join", map[string]any{"room": "standup"})
	s1.m.Stop() // the mirror cannot see the 401 first; the post does
	s2.mustOK("room_join", map[string]any{"room": "standup"})
	text, isErr := s1.call("room_post", map[string]any{"kind": "info", "text": "hi"})
	if !isErr || !strings.Contains(text, "took over this session's name or room seat") || !strings.Contains(text, "(room standup)") || !strings.Contains(text, notJoined) {
		t.Fatalf("post: %v %s", isErr, text)
	}
	// It must not tell the agent to rejoin: that would take the seat back
	// (PR #2 review, finding 1).
	if strings.Contains(text, "call room_join first") {
		t.Fatalf("replaced post suggests a rejoin: %s", text)
	}
	if strings.Contains(text, "expired while this host was disconnected") {
		t.Fatalf("generic notice: %s", text)
	}
}

// fakeRoomBroker answers sessions, sync and the room routes of fetch tests.
func fakeRoomBroker(t *testing.T, view protocol.RoomView, body, sha string) *shimEnv {
	t.Helper()
	ts, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/sessions":
			w.WriteHeader(201)
			w.Write([]byte(`{"session_token":"tok","account":"a","broker_version":"vtest","features":["rooms"]}`))
		case r.URL.Path == "/v1/sessions/self/features":
			w.Write([]byte(`{"broker_version":"vtest","features":["rooms"]}`))
		case r.URL.Path == "/v1/sync":
			json.NewEncoder(w).Encode(protocol.SyncResponse{Version: 1, Room: view.Room, BrokerVersion: "vtest"})
		case r.URL.Path == "/v1/room":
			json.NewEncoder(w).Encode(view)
		case strings.HasPrefix(r.URL.Path, "/v1/room/attachments/"):
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("X-Agent-Bus-Name", "a.txt")
			w.Header().Set("X-Agent-Bus-Sha256", sha)
			w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	tb := newTestBroker(t)
	e := newShimWith(t, tb, testClient(t, ts.URL, pin), nil, false)
	cache := t.TempDir()
	e.tools.userCacheDir = func() (string, error) { return cache, nil }
	if _, err := e.sess.Ensure(bg); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRoomFetchShaMismatchDeletesTheFile(t *testing.T) {
	view := protocol.RoomView{Room: "r", Attachments: []protocol.Attachment{{ID: 1, Name: "a.txt", Size: 5, SHA256: strings.Repeat("a", 64)}}}
	e := fakeRoomBroker(t, view, "hello", strings.Repeat("a", 64))
	text, isErr := e.call("room_fetch", map[string]any{"attachment": 1})
	if !isErr || !strings.Contains(text, "integrity check") {
		t.Fatalf("%v %s", isErr, text)
	}
	cache, _ := e.tools.userCacheDir()
	var files []string
	filepath.Walk(cache, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if len(files) != 0 {
		t.Fatalf("files left after a failed check: %v", files)
	}
	// A size mismatch fails the same way.
	view.Attachments[0].Size = 6
	e = fakeRoomBroker(t, view, "hello", "")
	if text, isErr := e.call("room_fetch", map[string]any{"attachment": 1}); !isErr || !strings.Contains(text, "integrity check") {
		t.Fatalf("size mismatch: %v %s", isErr, text)
	}
}

func TestNewShimOnABrokerWithoutRoomsGetsTheRoomsUpgradeText(t *testing.T) {
	ts, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/sessions" {
			w.WriteHeader(201)
			w.Write([]byte(`{"session_token":"tok","account":"a"}`))
			return
		}
		if r.URL.Path == "/v1/sync" {
			json.NewEncoder(w).Encode(protocol.SyncResponse{Version: 1})
			return
		}
		http.NotFound(w, r)
	}))
	tb := newTestBroker(t)
	e := newShimWith(t, tb, testClient(t, ts.URL, pin), nil, false)
	text, isErr := e.call("room_join", map[string]any{"room": "r"})
	if !isErr || !strings.Contains(text, "does not support meeting rooms") || !strings.Contains(text, "Messaging by name still works") || !strings.Contains(text, ts.URL) {
		t.Fatalf("join: %v %s", isErr, text)
	}
	if strings.Contains(text, "does not support names") {
		t.Fatalf("the names wording leaked: %s", text)
	}
	text, isErr = e.call("room_info", nil)
	if !isErr || !strings.Contains(text, "does not support meeting rooms") {
		t.Fatalf("info: %v %s", isErr, text)
	}
}
