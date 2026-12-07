package e2e

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Liz4v/agent-bus/internal/hermeswake"
	"github.com/Liz4v/agent-bus/internal/hook"
	"github.com/Liz4v/agent-bus/internal/shim"
	"github.com/Liz4v/agent-bus/internal/wait"
)

// armed is one running `agent-bus wait`.
type armed struct {
	done chan struct{}
	code int
	out  string
}

// startWait runs wait against the peer's wake socket, as the agent's
// background command does.
func startWait(p *peer) *armed {
	a := &armed{done: make(chan struct{})}
	go func() {
		var o, e bytes.Buffer
		a.code = wait.Run(bg, p.wake.Path(), &o, &e)
		a.out = o.String()
		close(a.done)
	}()
	time.Sleep(150 * time.Millisecond) // let it connect
	return a
}

func (a *armed) firedWithin(d time.Duration) bool {
	select {
	case <-a.done:
		return true
	case <-time.After(d):
		return false
	}
}

// fires reports whether a fresh wait on p exits within d, and what it said.
// A wait that does not exit is cancelled by closing nothing: the helper leaves
// it to the peer's wake.Close at test cleanup, so use it once per peer state.
func fires(t *testing.T, p *peer, d time.Duration) (bool, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(bg, d)
	defer cancel()
	var o, e bytes.Buffer
	code := wait.Run(ctx, p.wake.Path(), &o, &e)
	if ctx.Err() != nil {
		return false, ""
	}
	return code == wait.ExitPending, o.String()
}

func TestRoomsEndToEnd(t *testing.T) {
	h := newHarness(t)
	a, b, c := startShim(t, h, "A"), startShim(t, h, "B"), startShim(t, h, "C")

	// 1. alice creates the room, bob joins at normal and carol at quiet. Alice
	// sees both joins on read, and none of them woke her.
	if out := a.ok("room_join", map[string]any{"room": "standup", "branch": "main"}); !strings.Contains(out, "you created it") {
		t.Fatalf("A join: %s", out)
	}
	if out := b.ok("room_join", map[string]any{"room": "standup", "wake": "normal"}); strings.Contains(out, "you created it") || !strings.Contains(out, "2 member(s)") {
		t.Fatalf("B join: %s", out)
	}
	if out := c.ok("room_join", map[string]any{"room": "standup", "wake": "quiet"}); !strings.Contains(out, "3 member(s)") {
		t.Fatalf("C join: %s", out)
	}
	if woke, out := fires(t, a, 700*time.Millisecond); woke {
		t.Fatalf("joins woke alice: %s", out)
	}
	a.readUntil("acct-B joined the room.", "acct-C joined the room.")

	// 2. A topic wakes bob (normal) and not carol (quiet).
	bw := startWait(b)
	cw := startWait(c)
	a.ok("room_post", map[string]any{"kind": "info", "text": "Topic: the release", "topic": true})
	if !bw.firedWithin(5*time.Second) || bw.code != wait.ExitPending || !strings.Contains(bw.out, "acct-A@standup") || strings.Contains(bw.out, "the release") {
		t.Fatalf("bob's wait: code %d %q", bw.code, bw.out)
	}
	if cw.firedWithin(800 * time.Millisecond) {
		t.Fatalf("a topic woke the quiet member: %q", cw.out)
	}
	b.readUntil("Topic: the release", `topic="true"`)
	// A request to the room wakes alice, not carol.
	aw := startWait(a)
	b.ok("room_post", map[string]any{"kind": "request", "text": "May I merge?"})
	if !aw.firedWithin(5*time.Second) || !strings.Contains(aw.out, "acct-B@standup") {
		t.Fatalf("alice's wait: %q", aw.out)
	}
	if cw.firedWithin(800 * time.Millisecond) {
		t.Fatalf("a request to the room woke the quiet member: %q", cw.out)
	}
	a.readUntil("May I merge?")
	// An info addressed to carol wakes her even at quiet.
	b.ok("room_post", map[string]any{"kind": "info", "text": "carol, FYI", "to": []string{"acct-C"}})
	if !cw.firedWithin(5*time.Second) || !strings.Contains(cw.out, "acct-B@standup") {
		t.Fatalf("carol's wait: %q", cw.out)
	}
	c.readUntil("carol, FYI")

	// 3. Carol attaches a file; alice fetches it and compares the bytes.
	src := filepath.Join(t.TempDir(), "plan.txt")
	want := strings.Repeat("the plan\n", 5000)
	if err := os.WriteFile(src, []byte(want), 0o600); err != nil {
		t.Fatal(err)
	}
	c.ok("room_post", map[string]any{"kind": "info", "text": "the plan", "attach": src})
	got := a.readUntil("the plan", `attachment-name="plan.txt"`)
	i := strings.Index(got, `attachment="`)
	id := got[i+len(`attachment="`) : i+len(`attachment="`)+strings.Index(got[i+len(`attachment="`):], `"`)]
	dest := filepath.Join(t.TempDir(), "fetched.txt")
	if out := a.ok("room_fetch", map[string]any{"attachment": mustInt(t, id), "dest": dest}); !strings.Contains(out, "Saved to "+dest) || strings.Contains(out, "the plan") {
		t.Fatalf("fetch: %s", out)
	}
	if b, _ := os.ReadFile(dest); string(b) != want {
		t.Fatalf("fetched bytes differ (%d vs %d)", len(b), len(want))
	}

	// 4. Bob restarts: a new shim of the same account joins and takes the seat.
	// The old shim, whose mirror was long-polling, ends with the replaced
	// notice, not the generic expiry one.
	oldBobWait := startWait(b)
	b2 := startShim(t, h, "B")
	out := b2.ok("room_join", map[string]any{"room": "standup", "wake": "normal"})
	for _, want := range []string{"took over your account's seat", "Topic: the release", "May I merge?", `<room-topic account="acct-A"`} {
		if !strings.Contains(out, want) {
			t.Errorf("B2 join lacks %q: %s", want, out)
		}
	}
	if !oldBobWait.firedWithin(5*time.Second) || oldBobWait.code != wait.ExitNothing || !strings.Contains(oldBobWait.out, "took over this session's name or room seat") || !strings.Contains(oldBobWait.out, "standup") {
		t.Fatalf("old bob's wait: code %d %q", oldBobWait.code, oldBobWait.out)
	}
	if strings.Contains(oldBobWait.out, "expired while this host was disconnected") {
		t.Fatalf("the generic notice was shown: %q", oldBobWait.out)
	}
	// A room_join on the old shim does not take the seat back.
	text, isErr := b.call("room_join", map[string]any{"room": "standup"})
	if !isErr || !strings.Contains(text, "took over this session's name or room seat") || !strings.Contains(text, "Not joined") {
		t.Fatalf("old bob room_join: %v %s", isErr, text)
	}
	if info := b2.ok("room_info", nil); !strings.Contains(info, `account="acct-B" you="true"`) {
		t.Fatalf("the new session lost the seat: %s", info)
	}
	// Alice gets one rejoined line and no left line.
	got = a.readUntil("acct-B rejoined from a new session.")
	if strings.Count(got, "rejoined from a new session") != 1 || strings.Contains(got, "left the room") || strings.Contains(got, "lost its connection") {
		t.Fatalf("alice read: %s", got)
	}

	// 5. 25 posts leave a window of 20.
	for i := 1; i <= 25; i++ {
		b2.ok("room_post", map[string]any{"kind": "info", "text": "post number " + strconv.Itoa(i)})
	}
	info := c.ok("room_info", map[string]any{"history": true})
	if n := strings.Count(info, "<room-post"); n != 20 {
		t.Fatalf("window holds %d posts, want 20:\n%s", n, info)
	}
	if strings.Contains(info, "post number 5<") || !strings.Contains(info, "post number 25") || !strings.Contains(info, "post number 6<") {
		t.Fatalf("window content wrong:\n%s", info)
	}
	if !strings.Contains(info, "Topic: the release") {
		t.Fatalf("the topic must outlive its post: %s", info)
	}

	// 6. Everyone leaves and the room is gone.
	a.ok("room_leave", nil)
	b2.ok("room_leave", nil)
	if out := c.ok("room_leave", nil); !strings.Contains(out, "Left room standup") {
		t.Fatalf("C leave: %s", out)
	}
	if out := a.ok("room_join", map[string]any{"room": "standup"}); !strings.Contains(out, "you created it") || strings.Contains(out, "Topic: the release") {
		t.Fatalf("re-join must create a fresh room: %s", out)
	}

	// 7. Alice sits in a room with no name: her wait stays armed (a name-less
	// session without a room would be told to claim one), and the Stop hook
	// reminds her while nothing is armed.
	if woke, out := fires(t, a, 600*time.Millisecond); woke {
		t.Fatalf("a wait of a session in a room fired: %s", out)
	}
	// The shim disarms only once it reads the cancelled wait's hang-up, which
	// can trail the client's return on a slow runner.
	for deadline := time.Now().Add(3 * time.Second); a.wake.Armed(); {
		if time.Now().After(deadline) {
			t.Fatal("the shim still counts the cancelled wait as armed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	st := runHookByAncestry(t, a)
	if !strings.Contains(st, "wake is not armed") {
		t.Fatalf("hook for a seated, unarmed session: %q", st)
	}
	if out := c.ok("read", map[string]any{}); strings.Contains(out, "agent-bus: nothing") {
		t.Fatalf("C: %s", out)
	}
	cNo := startWait(c) // carol has left and holds no name: told at once
	if !cNo.firedWithin(3*time.Second) || cNo.code != wait.ExitNothing || !strings.Contains(cNo.out, "sits in no room") {
		t.Fatalf("carol's wait: code %d %q", cNo.code, cNo.out)
	}
}

func mustInt(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// runHookByAncestry runs the Stop hook the way Claude Code does when no wait
// task is listed: it finds the shim through the ppid index file.
func runHookByAncestry(t *testing.T, p *peer) string {
	t.Helper()
	idx := p.wake.IndexPath()
	if idx == "" {
		t.Fatal("the shim wrote no index file")
	}
	pid, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(idx), "ppid-"))
	if err != nil {
		t.Fatalf("index file %s: %v", idx, err)
	}
	dir := filepath.Dir(idx) // <runtime>/agent-bus
	var out, errb bytes.Buffer
	env := hook.DefaultEnv()
	env.Stdin, env.Stdout, env.Stderr = strings.NewReader(`{"hook_event_name":"Stop"}`), &out, &errb
	env.RuntimeDir = filepath.Dir(dir)
	env.Getpid = func() int { return 4242 }
	env.ParentOf = func(p int) (int, error) {
		if p == 4242 {
			return pid, nil
		}
		return 0, io.EOF
	}
	if code := hook.Run(env); code != 0 {
		t.Fatalf("hook exit %d", code)
	}
	return out.String()
}

func TestRoomMentionWakesTheHermesSidecar(t *testing.T) {
	h := newHarness(t)
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	fh := &fakeHermes{}
	hs := httptest.NewServer(fh)
	t.Cleanup(hs.Close)
	sockDir, err := os.MkdirTemp("", "hw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "agent-bus", "hermes.sock")

	a := startShimOpts(t, h, "A", shim.WakeOptions{Socket: sock})
	ctx, cancel := context.WithCancel(bg)
	sidecarDone := make(chan error, 1)
	go func() {
		sidecarDone <- hermeswake.Run(ctx, hermeswake.Config{
			Shim:        hermeswake.SocketShim{Path: sock},
			Notifier:    &hermeswake.Poster{URL: hs.URL, Secret: hermesSecret},
			Log:         quiet,
			Poll:        600 * time.Millisecond,
			Stuck:       time.Hour,
			MinSpacing:  150 * time.Millisecond,
			NoNameSleep: 100 * time.Millisecond,
			BackoffMin:  50 * time.Millisecond,
			BackoffMax:  200 * time.Millisecond,
		})
	}()
	t.Cleanup(func() { cancel(); <-sidecarDone })

	b := startShim(t, h, "B")
	a.ok("room_join", map[string]any{"room": "standup", "wake": "quiet"})
	b.ok("room_join", map[string]any{"room": "standup"})
	// A plain info does not wake a quiet member; a mention does, once, by name.
	b.ok("room_post", map[string]any{"kind": "info", "text": "TOPSECRET chatter"})
	fh.expectPosts(t, 0, 1200*time.Millisecond)
	b.ok("room_post", map[string]any{"kind": "request", "text": "TOPSECRET ping", "to": []string{"acct-A"}})
	fh.expectPosts(t, 1, 1500*time.Millisecond)
	fh.mu.Lock()
	defer fh.mu.Unlock()
	if fh.badSigs != 0 {
		t.Fatalf("%d POSTs failed signature verification", fh.badSigs)
	}
	if !strings.Contains(fh.bodies[0], "acct-B@standup") || strings.Contains(fh.bodies[0], "TOPSECRET") {
		t.Fatalf("payload: %s", fh.bodies[0])
	}
}
