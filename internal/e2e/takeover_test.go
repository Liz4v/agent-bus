package e2e

import (
	"github.com/Liz4v/agent-bus/internal/shim"
	"strings"
	"testing"
)

// sameAccount starts a shim of the account acct-<account>.
func sameAccount(t *testing.T, h *harness, account, tag string) *peer {
	t.Helper()
	return startShimWith(t, h.client(h.account("acct-"+account)), tag, shim.WakeOptions{}, nil, false)
}

func TestNameTakeoverEndToEnd(t *testing.T) {
	h := newHarness(t)
	b := startShim(t, h, "B")
	a1 := sameAccount(t, h, "A", "A1")
	a2 := sameAccount(t, h, "A", "A2")
	a3 := sameAccount(t, h, "A", "A3")

	a1.ok("claim_name", map[string]any{"name": "alice"})
	b.ok("claim_name", map[string]any{"name": "bob"})
	b.ok("send", map[string]any{"peer": "alice", "text": "first"})

	// A2 cannot take the name of a live session without asking.
	text, isErr := a2.call("claim_name", map[string]any{"name": "alice"})
	if !isErr || !strings.Contains(text, "Ask the user") || !strings.Contains(text, "takeover: true") {
		t.Fatalf("own-session refusal: %v %s", isErr, text)
	}
	text = a2.ok("claim_name", map[string]any{"name": "alice", "takeover": true})
	if !strings.Contains(text, "took over the name alice") || !strings.Contains(text, "1 unread") {
		t.Fatalf("takeover: %s", text)
	}
	a2.readUntil("first")

	// B writes again: A2 gets it as a continuation, and B never saw peer_left.
	b.ok("send", map[string]any{"peer": "alice", "text": "second"})
	got := a2.readUntil("second")
	if strings.Contains(got, "first-contact") {
		t.Fatalf("the partnership must carry over: %s", got)
	}
	if got := b.ok("read", nil); strings.Contains(got, "peer_left") {
		t.Fatalf("B saw peer_left: %s", got)
	}
	// A1 learns it was replaced.
	text, _ = a1.call("send", map[string]any{"peer": "bob", "text": "x"})
	if !strings.Contains(text, "took over this session's name or room seat") {
		t.Fatalf("A1 notice: %s", text)
	}

	// Room variant: A2 holds alice and sits in room r; A3 (nameless) joins r.
	a2.ok("room_join", map[string]any{"room": "r"})
	b.ok("send", map[string]any{"peer": "alice", "text": "third"})
	out := a3.ok("room_join", map[string]any{"room": "r"})
	if !strings.Contains(out, "The name alice came with the seat") || !strings.Contains(out, "1 unread") {
		t.Fatalf("A3 join: %s", out)
	}
	a3.readUntil("third")
	if got := b.ok("read", nil); strings.Contains(got, "peer_left") {
		t.Fatalf("B saw peer_left after the room takeover: %s", got)
	}
	text, _ = a2.call("send", map[string]any{"peer": "bob", "text": "x"})
	if !strings.Contains(text, "took over this session's name or room seat") {
		t.Fatalf("A2 notice: %s", text)
	}
}
