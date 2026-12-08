package e2e

import (
	"strings"
	"testing"
	"time"
)

func declared(h *harness) int { return strings.Count(h.logs.String(), "features declared") }

// roomsWork joins both peers to one room and checks each sees the other.
func roomsWork(t *testing.T, a, b *peer) {
	t.Helper()
	a.ok("room_join", map[string]any{"room": "neg"})
	b.ok("room_join", map[string]any{"room": "neg"})
	a.ok("room_post", map[string]any{"kind": "info", "text": "hello from a"})
	if info := b.ok("room_info", map[string]any{"history": true}); !strings.Contains(info, "hello from a") {
		t.Fatalf("b does not see the post: %s", info)
	}
}

func TestNegotiationSameBuildExchangesNothing(t *testing.T) {
	h := newHarnessOpts(t, harnessOpts{Version: "v9.9.9"})
	a, b := startShimVersion(t, h, "a", "v9.9.9"), startShimVersion(t, h, "b", "v9.9.9")
	roomsWork(t, a, b)
	if n := declared(h); n != 0 {
		t.Errorf("declarations = %d, want 0", n)
	}
	if !strings.Contains(h.logs.String(), "client_version=v9.9.9") {
		t.Errorf("the open was not logged:\n%s", h.logs.String())
	}
}

func TestNegotiationMismatchDeclaresOnce(t *testing.T) {
	h := newHarnessOpts(t, harnessOpts{Version: "v9.9.9"})
	a, b := startShimVersion(t, h, "a", "v9.9.8"), startShimVersion(t, h, "b", "v9.9.9")
	roomsWork(t, a, b)
	roomsWork(t, a, b)
	if n := declared(h); n != 1 {
		t.Errorf("declarations = %d, want 1", n)
	}
	if !strings.Contains(h.logs.String(), `client_features="[rooms invites name_takeover]"`) {
		t.Errorf("the declared features were not logged:\n%s", h.logs.String())
	}
}

func TestNegotiationBrokerRefusesAnOldClient(t *testing.T) {
	h := newHarnessOpts(t, harnessOpts{Version: "v9.9.9", RequiredFeatures: []string{"zz"}})
	a := startShimVersion(t, h, "a", "v9.9.8")
	text, isErr := a.call("claim_name", map[string]any{"name": "alice"})
	if !isErr || !strings.Contains(text, "too old for the broker") || !strings.Contains(text, "upgrade agent-bus on this host") {
		t.Fatalf("%v %s", isErr, text)
	}
	if !strings.Contains(h.logs.String(), "session refused") {
		t.Errorf("the refusal was not logged:\n%s", h.logs.String())
	}
}

func TestNegotiationBrokerRestartWithANewVersionDeclaresAgain(t *testing.T) {
	h := newHarnessOpts(t, harnessOpts{Version: "v9.9.9"})
	a, b := startShimVersion(t, h, "a", "v9.9.8"), startShimVersion(t, h, "b", "v9.9.8")
	roomsWork(t, a, b)
	if n := declared(h); n != 2 {
		t.Fatalf("declarations before the restart = %d, want 2 (one per shim)", n)
	}
	// Restart with another build, and keep every sync failing, so the next
	// room call comes before any successful sync (D2).
	h.failSync.Store(true)
	h.restart(harnessOpts{Version: "v9.9.10"})
	deadline := time.Now().Add(5 * time.Second)
	for h.syncFails.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the shims never saw a failing sync")
		}
		time.Sleep(10 * time.Millisecond)
	}
	before := declared(h)
	a.ok("room_info", nil)
	if n := declared(h); n != before+1 {
		t.Errorf("declarations = %d, want %d: no re-declaration before the next sync", n, before+1)
	}
	// Once syncs work again, the new build is seen and the other shim also
	// declares again before its feature-dependent call.
	h.failSync.Store(false)
	b.ok("room_info", nil)
	if n := declared(h); n < before+2 {
		t.Errorf("declarations = %d, want at least %d", n, before+2)
	}
}
