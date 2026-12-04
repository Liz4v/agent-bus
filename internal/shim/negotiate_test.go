package shim

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Liz4v/agent-bus/internal/client"
	"github.com/Liz4v/agent-bus/internal/protocol"
	"github.com/Liz4v/agent-bus/internal/testutil"
)

// stubBroker is a TLS broker stand-in whose answers each test configures. It
// records every request except the sync long-polls.
type stubBroker struct {
	t       *testing.T
	url     string
	pin     string
	mu      sync.Mutex
	reqs    []string
	syncs   atomic.Int64
	openFn  func(w http.ResponseWriter, r *http.Request)
	declare func(w http.ResponseWriter, r *http.Request) // nil: a plain 404 (a broker from before negotiation)
	// roomFn answers /v1/room routes (default: 409 not_in_room).
	roomFn      func(w http.ResponseWriter, r *http.Request)
	syncVersion string
	syncRoom    string
	failSync    atomic.Bool
}

func jsonOut(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func openAnswer(brokerVersion string, features ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, 201, protocol.CreateSessionResponse{SessionToken: "tok", Account: "a", BrokerVersion: brokerVersion, Features: features})
	}
}

func declareAnswer(brokerVersion string, features ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, 200, protocol.FeaturesResponse{BrokerVersion: brokerVersion, Features: features})
	}
}

func refusal426(missing ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, 426, protocol.ErrorBody{Error: protocol.ErrorDetail{Code: protocol.CodeUpgradeRequired, Message: "ignored broker text", Missing: missing}})
	}
}

func dropConn(w http.ResponseWriter, r *http.Request) { panic(http.ErrAbortHandler) }

func newStub(t *testing.T) *stubBroker {
	t.Helper()
	sb := &stubBroker{t: t}
	ts, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/sync" {
			sb.syncs.Add(1)
			time.Sleep(20 * time.Millisecond)
			if sb.failSync.Load() {
				panic(http.ErrAbortHandler)
			}
			sb.mu.Lock()
			v, room := sb.syncVersion, sb.syncRoom
			sb.mu.Unlock()
			jsonOut(w, 200, protocol.SyncResponse{Version: 1, BrokerVersion: v, Room: room})
			return
		}
		sb.mu.Lock()
		sb.reqs = append(sb.reqs, r.Method+" "+r.URL.Path)
		openFn, declare, roomFn := sb.openFn, sb.declare, sb.roomFn
		sb.mu.Unlock()
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/sessions":
			openFn(w, r)
		case r.URL.Path == "/v1/sessions/self/features":
			if declare == nil {
				http.NotFound(w, r)
				return
			}
			declare(w, r)
		case r.Method == "DELETE" && r.URL.Path == "/v1/sessions/self":
			w.WriteHeader(204)
		case r.URL.Path == "/v1/name":
			jsonOut(w, 200, protocol.ClaimNameResponse{Name: "alice"})
		case strings.HasPrefix(r.URL.Path, "/v1/room"):
			if roomFn != nil {
				roomFn(w, r)
				return
			}
			jsonOut(w, 409, protocol.ErrorBody{Error: protocol.ErrorDetail{Code: protocol.CodeNotInRoom, Message: "not in a room"}})
		default:
			http.NotFound(w, r)
		}
	}))
	sb.url, sb.pin = ts.URL, pin
	return sb
}

func (sb *stubBroker) set(f func()) {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	f()
}

func (sb *stubBroker) count(req string) int {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	n := 0
	for _, r := range sb.reqs {
		if r == req {
			n++
		}
	}
	return n
}

func (sb *stubBroker) roomRequests() int {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	n := 0
	for _, r := range sb.reqs {
		if strings.Contains(r, "/v1/room") {
			n++
		}
	}
	return n
}

func (sb *stubBroker) all() []string {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	return append([]string(nil), sb.reqs...)
}

const declareRoute = "POST /v1/sessions/self/features"

func (sb *stubBroker) shim(t *testing.T, version string) *shimEnv {
	t.Helper()
	c, err := client.New(client.Config{BaseURL: sb.url, Pin: sb.pin, Credential: "cred", Version: version})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	return newShimWith(t, newTestBroker(t), c, nil, false)
}

var roomToolCalls = []struct {
	name string
	args map[string]any
}{
	{"room_join", map[string]any{"room": "r"}},
	{"room_post", map[string]any{"kind": "info", "text": "x"}},
	{"room_info", nil},
	{"room_update", map[string]any{"wake": "all"}},
	{"room_fetch", map[string]any{"attachment": 1}},
	{"room_leave", nil},
}

func TestOldBrokerNamesWorkAndRoomToolsRefuseWithoutRequests(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("")
	e := sb.shim(t, "v-new")
	if text, isErr := e.call("claim_name", map[string]any{"name": "alice"}); isErr {
		t.Fatalf("claim: %s", text)
	}
	for round := 0; round < 2; round++ {
		for _, c := range roomToolCalls {
			text, isErr := e.call(c.name, c.args)
			if !isErr || !strings.Contains(text, "does not support meeting rooms") || !strings.Contains(text, "from before capability negotiation") {
				t.Fatalf("%s: %v %s", c.name, isErr, text)
			}
		}
	}
	for _, r := range sb.all() {
		if r != "POST /v1/sessions" && r != "POST /v1/name" {
			t.Errorf("unexpected request %q after open", r)
		}
	}
	if sb.syncs.Load() == 0 {
		t.Error("the mirror never synced")
	}
}

func TestToolListIsUnchangedByTheBroker(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("")
	e := sb.shim(t, "v-new")
	res, err := e.cs.ListTools(bg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) != 11 {
		t.Errorf("tools = %d, want 11", len(res.Tools))
	}
}

func joinOK(w http.ResponseWriter, r *http.Request) {
	jsonOut(w, 200, protocol.RoomView{Room: "r"})
}

func TestSameBuildSendsNoDeclaration(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0")
	sb.roomFn = joinOK
	sb.set(func() { sb.syncVersion = "v1.0.0" })
	e := sb.shim(t, "v1.0.0")
	if text, isErr := e.call("room_join", map[string]any{"room": "r"}); isErr {
		t.Fatalf("join: %s", text)
	}
	if n := sb.count(declareRoute); n != 0 {
		t.Errorf("declarations = %d", n)
	}
}

func TestMismatchDeclaresExactlyOnce(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	sb.roomFn = joinOK
	sb.set(func() { sb.syncVersion = "v1.0.0" })
	e := sb.shim(t, "v0.9.0")
	for i := 0; i < 3; i++ {
		if text, isErr := e.call("room_join", map[string]any{"room": "r"}); isErr {
			t.Fatalf("join: %s", text)
		}
	}
	if n := sb.count(declareRoute); n != 1 {
		t.Errorf("declarations = %d, want 1", n)
	}
}

func TestBrokerRequiredFeatureMissingIsAClientUpgradeError(t *testing.T) {
	cases := map[string]struct {
		version string
		setup   func(sb *stubBroker)
	}{
		"step 2": {"v-old", func(sb *stubBroker) { sb.openFn = openAnswer("v1.0.0", "rooms"); sb.declare = refusal426("zz") }},
		"at open": {"", func(sb *stubBroker) {
			sb.openFn = func(w http.ResponseWriter, r *http.Request) { refusal426("zz")(w, r) }
		}},
	}
	for name, c := range cases {
		sb := newStub(t)
		c.setup(sb)
		e := sb.shim(t, c.version)
		text, isErr := e.call("claim_name", map[string]any{"name": "alice"})
		if !isErr || !strings.Contains(text, "too old for the broker") || !strings.Contains(text, "upgrade agent-bus on this host") || !strings.Contains(text, "zz") {
			t.Errorf("%s: %v %s", name, isErr, text)
		}
		if strings.Contains(text, "ignored broker text") {
			t.Errorf("%s: the broker's own text leaked", name)
		}
		if e.sess.Token() != "" {
			t.Errorf("%s: a token was kept", name)
		}
	}
}

func TestClientRequiredFeatureMissingAtEnsureDeletesTheSession(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	e := sb.shim(t, "v0.9.0")
	e.sess.requireHook = func() []string { return []string{"zz"} }
	text, isErr := e.call("claim_name", map[string]any{"name": "alice"})
	if !isErr || !strings.Contains(text, "lacks zz") || !strings.Contains(text, "hostmaster must upgrade the broker") {
		t.Fatalf("%v %s", isErr, text)
	}
	if e.sess.Token() != "" || sb.count("DELETE /v1/sessions/self") != 1 {
		t.Errorf("token %q, deletes %d", e.sess.Token(), sb.count("DELETE /v1/sessions/self"))
	}
}

func TestClientRequiredFeatureMissingAfterRedeclarationDropsWithSessionEndedNotice(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	e := sb.shim(t, "v0.9.0")
	e.mustOK("claim_name", map[string]any{"name": "alice"})
	tok := e.sess.Token()
	e.sess.requireHook = func() []string { return []string{"zz"} }
	e.sess.NoteSyncFailure(tok)
	text, isErr := e.call("room_join", map[string]any{"room": "r"})
	if !isErr || !strings.Contains(text, "lacks zz") || !strings.Contains(text, "The broker session ended") {
		t.Fatalf("%v %s", isErr, text)
	}
	if strings.Contains(text, "expired while this host was disconnected") {
		t.Errorf("wrong notice: %s", text)
	}
	if e.sess.Token() != "" || sb.count("DELETE /v1/sessions/self") != 1 {
		t.Errorf("token %q, deletes %d", e.sess.Token(), sb.count("DELETE /v1/sessions/self"))
	}
	if sb.roomRequests() != 0 {
		t.Error("a room request was sent")
	}
}

func TestReceivedVersionsAreRenderedQuoted(t *testing.T) {
	sb := newStub(t)
	evil := `a"b`
	sb.openFn = openAnswer(evil, "rooms")
	sb.declare = declareAnswer(evil) // no rooms
	sb.set(func() { sb.syncVersion = evil })
	e := sb.shim(t, "v1")
	e.mustOK("claim_name", map[string]any{"name": "alice"})
	text, isErr := e.call("room_info", nil)
	if !isErr || !strings.Contains(text, `version "a\"b"`) {
		t.Fatalf("%v %s", isErr, text)
	}
}

func TestKeeperStopsOnUpgradeError(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = refusal426("zz")
	c, err := client.New(client.Config{BaseURL: sb.url, Pin: sb.pin, Credential: "cred", Version: "v0.9.0"})
	if err != nil {
		t.Fatal(err)
	}
	e := newShimWith(t, newTestBroker(t), c, nil, true)
	fatal, reason := e.tools.keeper.restore(bg)
	if !fatal || !strings.Contains(reason, "too old") {
		t.Fatalf("restore: %v %q", fatal, reason)
	}
	e.sess.SetWantAdmin(true)
	e.tools.keeper.signal()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(e.sess.PeekNotice(), "could not be restored") {
		if time.Now().After(deadline) {
			t.Fatalf("no notice: %q", e.sess.PeekNotice())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if e.sess.WantAdmin() {
		t.Error("the keeper kept wanting the subscription")
	}
	if n := sb.count("POST /v1/sessions"); n != 2 {
		t.Errorf("opens = %d, want 2 (restore, then the keeper's one attempt)", n)
	}
}

func TestStep2TransportFailureKeepsSessionAndRetries(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = dropConn
	sb.roomFn = joinOK
	sb.set(func() { sb.syncVersion = "v1.0.0" })
	e := sb.shim(t, "v0.9.0")
	if text, isErr := e.call("claim_name", map[string]any{"name": "alice"}); isErr {
		t.Fatalf("claim: %s", text)
	}
	if e.sess.Token() == "" {
		t.Fatal("session dropped")
	}
	// A re-declaration that fails on transport inside the gate: the unreachable
	// text, no room request, the session kept, and the next call declares again.
	before := sb.count(declareRoute)
	text, isErr := e.call("room_join", map[string]any{"room": "r"})
	if !isErr || !strings.Contains(text, "unreachable") {
		t.Fatalf("join: %v %s", isErr, text)
	}
	if sb.roomRequests() != 0 || e.sess.Token() == "" {
		t.Errorf("room requests %d, token %q", sb.roomRequests(), e.sess.Token())
	}
	if sb.count(declareRoute) != before+1 {
		t.Errorf("declarations %d, want %d", sb.count(declareRoute), before+1)
	}
	sb.set(func() { sb.declare = declareAnswer("v1.0.0", "rooms") })
	if text, isErr := e.call("room_join", map[string]any{"room": "r"}); isErr {
		t.Fatalf("join after recovery: %s", text)
	}
	if sb.count(declareRoute) != before+2 {
		t.Errorf("declarations %d, want %d", sb.count(declareRoute), before+2)
	}
}

func TestNoteBrokerVersionMakesTheNextRoomCallDeclareAgain(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	sb.roomFn = joinOK
	sb.set(func() { sb.syncVersion = "v1.0.0" })
	e := sb.shim(t, "v0.9.0")
	e.mustOK("room_join", map[string]any{"room": "r"})
	n := sb.count(declareRoute)
	sb.set(func() { sb.syncVersion = "v2.0.0"; sb.declare = declareAnswer("v2.0.0", "rooms") })
	e.sess.NoteBrokerVersion(e.sess.Token(), "v2.0.0")
	e.mustOK("room_join", map[string]any{"room": "r"})
	if sb.count(declareRoute) != n+1 {
		t.Errorf("declarations %d, want %d", sb.count(declareRoute), n+1)
	}
	if v := e.sess.BrokerVersion(); v != "v2.0.0" {
		t.Errorf("view version %q", v)
	}
	// A stale token is ignored.
	e.sess.NoteBrokerVersion("other-token", "v3")
	e.mustOK("room_join", map[string]any{"room": "r"})
	if sb.count(declareRoute) != n+1 {
		t.Error("a note for another token caused a declaration")
	}
}

func TestSyncFailureMakesTheNextRoomCallDeclareFirst(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	sb.roomFn = joinOK
	sb.set(func() { sb.syncVersion = "v1.0.0" })
	e := sb.shim(t, "v0.9.0")
	e.mustOK("claim_name", map[string]any{"name": "alice"})
	n := sb.count(declareRoute)
	sb.failSync.Store(true) // the broker "restarts": every sync fails
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.sess.mu.Lock()
		must := e.sess.view.mustDeclare
		e.sess.mu.Unlock()
		if must {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the mirror never noted the sync failure")
		}
		time.Sleep(10 * time.Millisecond)
	}
	e.mustOK("room_info", nil)
	if sb.count(declareRoute) != n+1 {
		t.Errorf("declarations %d, want %d", sb.count(declareRoute), n+1)
	}
}

func TestSyncFailureAgainstAnOldBrokerGivesNamesOnlyWithoutARoomRequest(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms") // looks new at open, then the broker is replaced by an old one
	sb.declare = declareAnswer("v1.0.0", "rooms")
	e := sb.shim(t, "v0.9.0")
	e.mustOK("claim_name", map[string]any{"name": "alice"})
	sb.set(func() { sb.declare = nil })
	e.sess.NoteSyncFailure(e.sess.Token())
	text, isErr := e.call("room_info", nil)
	if !isErr || !strings.Contains(text, "does not support meeting rooms") {
		t.Fatalf("%v %s", isErr, text)
	}
	if sb.roomRequests() != 0 {
		t.Error("a room request was sent")
	}
	if v := e.sess.BrokerVersion(); v != "" {
		t.Errorf("view version %q, want names-only", v)
	}
}

func TestDowngradeMidSessionIsAMissingFeatureThenStale(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	sb.set(func() { sb.syncVersion = "v1.0.0" })
	sb.roomFn = func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }
	e := sb.shim(t, "v0.9.0")
	e.mustOK("claim_name", map[string]any{"name": "alice"})
	text, isErr := e.call("room_info", nil)
	if !isErr || !strings.Contains(text, "does not support meeting rooms") || !strings.Contains(text, `version "v1.0.0"`) {
		t.Fatalf("%v %s", isErr, text)
	}
	e.sess.mu.Lock()
	stale := e.sess.view.stale
	e.sess.mu.Unlock()
	if !stale {
		t.Error("the view was not marked stale")
	}
	n := sb.count(declareRoute)
	e.call("room_info", nil)
	if sb.count(declareRoute) != n+1 {
		t.Errorf("declarations %d, want %d", sb.count(declareRoute), n+1)
	}
}

func TestStep2UnauthorizedInGateIsNotJoinedWithoutRetry(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	sb.roomFn = joinOK
	sb.set(func() { sb.syncVersion = "v1.0.0" })
	e := sb.shim(t, "v0.9.0")
	e.mustOK("claim_name", map[string]any{"name": "alice"})
	e.sess.NoteSyncFailure(e.sess.Token())
	sb.set(func() {
		sb.declare = func(w http.ResponseWriter, r *http.Request) {
			jsonOut(w, 401, protocol.ErrorBody{Error: protocol.ErrorDetail{Code: protocol.CodeSessionReplaced, Message: "replaced"}})
		}
	})
	text, isErr := e.call("room_join", map[string]any{"room": "r"})
	if !isErr || !strings.Contains(text, notJoined) {
		t.Fatalf("%v %s", isErr, text)
	}
	if n := sb.count("POST /v1/sessions"); n != 1 {
		t.Errorf("opens = %d: the join retried on a fresh session", n)
	}
	if sb.roomRequests() != 0 {
		t.Error("a room request was sent")
	}
}

func TestRequireFeatureForANonCurrentTokenSendsNothing(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	e := sb.shim(t, "v0.9.0")
	e.mustOK("claim_name", map[string]any{"name": "alice"})
	before := len(sb.all())
	err := e.sess.RequireFeature(bg, "not-current", protocol.FeatureRooms)
	if !errors.Is(err, client.ErrUnauthorized) {
		t.Fatalf("got %v", err)
	}
	if len(sb.all()) != before {
		t.Error("a request was sent")
	}
}

// inRoomShim returns a shim whose mirror holds room "r" (the stub's sync says
// so), after a claim has started the session.
func inRoomShim(t *testing.T, sb *stubBroker) *shimEnv {
	t.Helper()
	sb.set(func() { sb.syncRoom = "r" })
	e := sb.shim(t, "v0.9.0")
	e.mustOK("claim_name", map[string]any{"name": "alice"})
	deadline := time.Now().Add(5 * time.Second)
	for e.m.Snapshot().Room != "r" {
		if time.Now().After(deadline) {
			t.Fatal("the mirror never learned the room")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return e
}

func declare401(code string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, 401, protocol.ErrorBody{Error: protocol.ErrorDetail{Code: code, Message: "no"}})
	}
}

func TestRejoinAsUpdateGateLocalRefusal(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("") // an old broker: names only
	e := inRoomShim(t, sb)
	text, isErr := e.call("room_join", map[string]any{"room": "r"})
	if !isErr || !strings.Contains(text, "does not support meeting rooms") {
		t.Fatalf("%v %s", isErr, text)
	}
	if sb.roomRequests() != 0 {
		t.Error("a room request was sent")
	}
}

func TestRejoinAsUpdateGateReplaced(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	sb.roomFn = joinOK
	e := inRoomShim(t, sb)
	e.sess.NoteSyncFailure(e.sess.Token())
	sb.set(func() { sb.declare = declare401(protocol.CodeSessionReplaced) })
	text, isErr := e.call("room_join", map[string]any{"room": "r"})
	if !isErr || !strings.Contains(text, notJoined) {
		t.Fatalf("%v %s", isErr, text)
	}
	if n := sb.count("POST /v1/sessions"); n != 1 {
		t.Errorf("opens = %d: the join retried on a fresh session", n)
	}
}

func TestRejoinAsUpdateGateSessionGoneJoinsNormally(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	sb.roomFn = joinOK
	e := inRoomShim(t, sb)
	e.sess.NoteSyncFailure(e.sess.Token())
	sb.set(func() { sb.declare = declare401(protocol.CodeUnauthorized) })
	n := sb.count("POST /v1/sessions")
	// The first declaration fails with 401, so the session is dropped and the
	// join goes on a fresh one, whose declaration answers normally.
	sb.set(func() {
		first := true
		sb.declare = func(w http.ResponseWriter, r *http.Request) {
			sb.mu.Lock()
			f := first
			first = false
			sb.mu.Unlock()
			if f {
				declare401(protocol.CodeUnauthorized)(w, r)
				return
			}
			declareAnswer("v1.0.0", "rooms")(w, r)
		}
	})
	e.mustOK("room_join", map[string]any{"room": "r"})
	if got := sb.count("POST /v1/sessions"); got != n+1 {
		t.Errorf("opens = %d, want %d", got, n+1)
	}
}

func TestNoteSyncFailureIgnoresAStaleToken(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	e := sb.shim(t, "v0.9.0")
	e.mustOK("claim_name", map[string]any{"name": "alice"})
	e.sess.NoteSyncFailure("other-token")
	e.sess.NoteSyncFailure("")
	e.sess.mu.Lock()
	must := e.sess.view.mustDeclare
	e.sess.mu.Unlock()
	if must {
		t.Error("a stale token set mustDeclare")
	}
}

func TestOpenStep2UnauthorizedStoresNoSession(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declare401(protocol.CodeUnauthorized)
	e := sb.shim(t, "v0.9.0")
	_, isErr := e.call("claim_name", map[string]any{"name": "alice"})
	if !isErr {
		t.Fatal("claim succeeded")
	}
	if tok := e.sess.Token(); tok != "" {
		t.Errorf("a session was stored: %q", tok)
	}
}

func TestGateUnauthorizedOnRoomInfoDropsTheSession(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	e := sb.shim(t, "v0.9.0")
	e.mustOK("claim_name", map[string]any{"name": "alice"})
	e.sess.NoteSyncFailure(e.sess.Token())
	sb.set(func() { sb.declare = declare401(protocol.CodeUnauthorized) })
	_, isErr := e.call("room_info", nil)
	if !isErr {
		t.Fatal("room_info succeeded")
	}
	if tok := e.sess.Token(); tok != "" {
		t.Errorf("the session was not dropped: %q", tok)
	}
	if sb.roomRequests() != 0 {
		t.Error("a room request was sent")
	}
}

func TestGateOtherErrorKeepsTheSession(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	sb.declare = declareAnswer("v1.0.0", "rooms")
	e := sb.shim(t, "v0.9.0")
	e.mustOK("claim_name", map[string]any{"name": "alice"})
	tok := e.sess.Token()
	e.sess.NoteSyncFailure(tok)
	sb.set(func() {
		sb.declare = func(w http.ResponseWriter, r *http.Request) {
			jsonOut(w, 500, protocol.ErrorBody{Error: protocol.ErrorDetail{Code: "internal", Message: "boom"}})
		}
	})
	_, isErr := e.call("room_info", nil)
	if !isErr {
		t.Fatal("room_info succeeded")
	}
	if e.sess.Token() != tok {
		t.Error("the session was dropped on a non-401 error")
	}
	if sb.roomRequests() != 0 {
		t.Error("a room request was sent")
	}
}

func TestMissingFeatureTextNamesAnUnknownFeature(t *testing.T) {
	sb := newStub(t)
	sb.openFn = openAnswer("v1.0.0", "rooms")
	e := sb.shim(t, "v0.9.0")
	text := e.tools.missingFeatureText(&client.MissingFeatureError{Broker: "https://b", Feature: "teleport"})
	if !strings.Contains(text, `"teleport" feature`) || !strings.Contains(text, "https://b") {
		t.Errorf("got %q", text)
	}
}
