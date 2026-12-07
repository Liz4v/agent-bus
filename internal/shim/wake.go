package shim

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Liz4v/agent-bus/internal/platform"
	"github.com/Liz4v/agent-bus/internal/protocol"
)

// WakeOptions configures the wake socket. Zero values mean the defaults.
type WakeOptions struct {
	RuntimeDir string // $XDG_RUNTIME_DIR; empty means use TempDir
	TempDir    string // default os.TempDir()
	UID        int    // default os.Getuid()
	PPID       int    // default os.Getppid()
	Debounce   time.Duration
	Rearm      time.Duration // 0 (default): a wait never times out; >0 makes it reply "rearm" after this long
	Log        *slog.Logger

	// Socket is a fixed, absolute wake-socket path (Hermes sidecar). Empty
	// means the default random name plus the PPID index file.
	Socket string
	// HandoverWait and HandoverPoll bound how long a fixed path that is
	// still served by another shim is re-checked (defaults 5 s and 200 ms).
	HandoverWait time.Duration
	HandoverPoll time.Duration
}

// Wake serves WAIT and STATUS over a Unix socket, answering from the mirror
// only (D7). It never causes a broker request.
type Wake struct {
	m    *Mirror
	sess *Session
	opt  WakeOptions

	dir, sock, index string
	ln               net.Listener
	lock             *os.File // fixed path only: flock held on <path>.lock for the shim's lifetime
	armed            atomic.Int32

	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
	wg     sync.WaitGroup
}

// MaxSocketPath is the longest wake-socket path the shim accepts (a Unix
// socket path is limited to 104 bytes on macOS and 108 on Linux).
const MaxSocketPath = 100

// SocketNameLen is the length of a default socket's file name: 16 hex digits
// and ".sock".
const SocketNameLen = 16 + len(".sock")

// CheckWakeDir is the read-only version of what StartWake checks before it
// listens: it returns the wake directory for opt (defaults applied) and an
// error when the directory could not be used. A directory that exists must be
// trusted (CheckSocketDir); a missing one is fine when its parent exists (it
// would be created); and a default socket in it must fit MaxSocketPath. It
// creates nothing. The index file is not looked at.
func CheckWakeDir(opt WakeOptions) (string, error) {
	opt = opt.withDefaults()
	dir := WakeDir(opt)
	if opt.Socket != "" {
		dir = filepath.Dir(opt.Socket)
		if !filepath.IsAbs(opt.Socket) {
			return dir, fmt.Errorf("wake socket path %q must be absolute", opt.Socket)
		}
		if len(opt.Socket) > MaxSocketPath {
			return dir, fmt.Errorf("wake socket path %q is too long for a Unix socket (limit %d bytes)", opt.Socket, MaxSocketPath)
		}
	} else if n := len(dir) + 1 + SocketNameLen; n > MaxSocketPath {
		return dir, fmt.Errorf("wake socket paths in %s would be %d bytes, over the limit of %d for a Unix socket; set a shorter TMPDIR or XDG_RUNTIME_DIR", dir, n, MaxSocketPath)
	}
	if _, err := os.Lstat(dir); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return dir, err
		}
		parent := filepath.Dir(dir)
		if fi, perr := os.Stat(parent); perr != nil || !fi.IsDir() {
			return dir, fmt.Errorf("wake directory %s does not exist and cannot be created: %s is not a directory", dir, parent)
		}
		return dir, nil
	}
	if err := CheckSocketDir(dir, opt.UID); err != nil {
		return dir, fmt.Errorf("refusing wake directory: %w", err)
	}
	return dir, nil
}

// CheckSocketDir verifies that dir is a real directory owned by uid with no
// group or other permission bits (D7).
func CheckSocketDir(dir string, uid int) error {
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.Mode().IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is not a real directory", dir)
	}
	if !platform.OwnedBy(fi, uid) {
		return fmt.Errorf("%s is not owned by uid %d", dir, uid)
	}
	if platform.LooseMode(fi) {
		return fmt.Errorf("%s has mode %o; group and other access is not allowed", dir, fi.Mode().Perm())
	}
	return nil
}

// WakeOptionsFromEnv returns options that honour $XDG_RUNTIME_DIR (D7); without
// it the socket directory falls back to os.TempDir()/agent-bus-<uid>.
func WakeOptionsFromEnv() WakeOptions {
	return WakeOptions{RuntimeDir: os.Getenv("XDG_RUNTIME_DIR")}
}

// WakeDir returns the directory the shim uses for its socket and index file.
func WakeDir(opt WakeOptions) string {
	if opt.RuntimeDir != "" {
		return filepath.Join(opt.RuntimeDir, "agent-bus")
	}
	return filepath.Join(opt.TempDir, platform.TempDirName(opt.UID))
}

func (o WakeOptions) withDefaults() WakeOptions {
	if o.TempDir == "" {
		o.TempDir = os.TempDir()
	}
	if o.UID == 0 {
		o.UID = os.Getuid()
	}
	if o.PPID == 0 {
		o.PPID = os.Getppid()
	}
	if o.Debounce == 0 {
		o.Debounce = protocol.WakeDebounce
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.HandoverWait == 0 {
		o.HandoverWait = 5 * time.Second
	}
	if o.HandoverPoll == 0 {
		o.HandoverPoll = 200 * time.Millisecond
	}
	return o
}

// StartWake creates the socket directory, listens and writes the index file.
// If the directory cannot be trusted it returns an error and the shim runs
// without a wake socket.
func StartWake(m *Mirror, sess *Session, opt WakeOptions) (*Wake, error) {
	opt = opt.withDefaults()
	w := &Wake{m: m, sess: sess, opt: opt, conns: map[net.Conn]struct{}{}}
	if opt.Socket != "" {
		return startFixedWake(w)
	}
	w.dir = WakeDir(opt)
	if _, err := os.Lstat(w.dir); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(w.dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("create wake directory: %w", err)
		}
	}
	if err := CheckSocketDir(w.dir, opt.UID); err != nil {
		return nil, fmt.Errorf("refusing wake directory: %w", err)
	}
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return nil, err
	}
	w.sock = filepath.Join(w.dir, hex.EncodeToString(rnd[:])+".sock")
	if len(w.sock) > MaxSocketPath {
		return nil, fmt.Errorf("wake socket path %q is too long for a Unix socket (limit 100 bytes, under macOS's 104 and Linux's 108); set a shorter TMPDIR or XDG_RUNTIME_DIR", w.sock)
	}
	ln, err := net.Listen("unix", w.sock)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", w.sock, err)
	}
	if err := platform.ChmodPrivate(w.sock); err != nil {
		ln.Close()
		return nil, err
	}
	w.ln = ln
	w.index = filepath.Join(w.dir, fmt.Sprintf("ppid-%d", opt.PPID))
	if err := writeFileAtomic(w.index, []byte(w.sock)); err != nil {
		ln.Close()
		os.Remove(w.sock)
		return nil, fmt.Errorf("write index file: %w", err)
	}
	w.wg.Add(1)
	go w.acceptLoop()
	return w, nil
}

// startFixedWake listens on the fixed path in opt.Socket. It writes no PID
// index file (the Stop hook is Claude-only).
func startFixedWake(w *Wake) (*Wake, error) {
	opt := w.opt
	path := opt.Socket
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("wake socket path %q must be absolute", path)
	}
	if len(path) > MaxSocketPath {
		return nil, fmt.Errorf("wake socket path %q is too long for a Unix socket (limit %d bytes)", path, MaxSocketPath)
	}
	w.dir = filepath.Dir(path)
	if _, err := os.Lstat(w.dir); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(w.dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("create wake directory: %w", err)
		}
	}
	if err := CheckSocketDir(w.dir, opt.UID); err != nil {
		return nil, fmt.Errorf("refusing wake directory: %w", err)
	}
	deadline := time.Now().Add(opt.HandoverWait)
	lock, err := lockFixedPath(path, deadline, opt.HandoverPoll)
	if err != nil {
		return nil, err
	}
	if err := claimFixedPath(path, opt, deadline); err != nil {
		lock.Close()
		return nil, err
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		lock.Close()
		return nil, fmt.Errorf("listen on %s: %w", path, err)
	}
	// Close removes the path itself, while it still holds the lock. Go's
	// default unlink-on-close would free the path before that, and a
	// successor's socket could then get the same inode number.
	ln.SetUnlinkOnClose(false)
	if err := platform.ChmodPrivate(path); err != nil {
		ln.Close()
		os.Remove(path)
		lock.Close()
		return nil, err
	}
	w.sock, w.ln, w.lock = path, ln, lock
	w.wg.Add(1)
	go w.acceptLoop()
	return w, nil
}

// lockFixedPath takes an exclusive flock on <path>.lock, polling until
// deadline. The lock is held for the shim's whole lifetime and released by
// the kernel if the shim dies, so only its holder ever removes or binds the
// socket path: a shim that is shutting down can never delete the socket of
// the shim that replaced it, and two successors cannot both reclaim a stale
// socket.
func lockFixedPath(path string, deadline time.Time, poll time.Duration) (*os.File, error) {
	f, err := platform.OpenLockFile(path + ".lock")
	if err != nil {
		return nil, fmt.Errorf("open wake lock: %w", err)
	}
	for {
		ok, err := platform.TryLock(f)
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("lock %s.lock: %w", path, err)
		}
		if ok {
			return f, nil
		}
		if !time.Now().Before(deadline) {
			f.Close()
			return nil, fmt.Errorf("%s is served by another shim", path)
		}
		time.Sleep(poll)
	}
}

// claimFixedPath makes sure nothing live occupies path: a stale socket (dial
// gives exactly ECONNREFUSED) is removed; a live one is re-checked until the
// handover window ends; anything else is refused without removing. The caller
// holds the path's lock, so a live socket here belongs to a shim that does not
// take the lock (an older agent-bus).
func claimFixedPath(path string, opt WakeOptions, deadline time.Time) error {
	for {
		fi, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("%s exists and is not a socket", path)
		}
		if !platform.OwnedBy(fi, opt.UID) {
			return fmt.Errorf("%s is not owned by uid %d", path, opt.UID)
		}
		c, err := net.DialTimeout("unix", path, time.Second)
		switch {
		case err == nil:
			c.Close()
			if !time.Now().Before(deadline) {
				return fmt.Errorf("%s is served by another shim", path)
			}
			time.Sleep(opt.HandoverPoll)
		case platform.IsConnRefused(err):
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			return nil
		default:
			return fmt.Errorf("probe %s: %w", path, err)
		}
	}
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + fmt.Sprintf(".%d.tmp", os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// Path returns the socket path.
func (w *Wake) Path() string { return w.sock }

// IndexPath returns the ancestry index file path.
func (w *Wake) IndexPath() string { return w.index }

// Armed reports whether at least one WAIT connection is open.
func (w *Wake) Armed() bool { return w.armed.Load() > 0 }

// Close stops serving, closes every client connection and removes the socket
// and (if it still holds our path) the index file.
func (w *Wake) Close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	for c := range w.conns {
		c.Close()
	}
	w.mu.Unlock()
	w.ln.Close()
	w.wg.Wait()
	os.Remove(w.sock)
	if w.lock != nil {
		// Fixed path: release the lock only after removing our socket, so a
		// successor binds only once the path is free.
		w.lock.Close()
	}
	if w.index == "" {
		return
	}
	if b, err := os.ReadFile(w.index); err == nil && string(b) == w.sock {
		os.Remove(w.index)
	}
}

func (w *Wake) acceptLoop() {
	defer w.wg.Done()
	for {
		c, err := w.ln.Accept()
		if err != nil {
			return
		}
		w.mu.Lock()
		if w.closed {
			w.mu.Unlock()
			c.Close()
			return
		}
		w.conns[c] = struct{}{}
		w.wg.Add(1)
		w.mu.Unlock()
		go func() {
			defer w.wg.Done()
			defer func() {
				c.Close()
				w.mu.Lock()
				delete(w.conns, c)
				w.mu.Unlock()
			}()
			w.serve(c)
		}()
	}
}

func (w *Wake) serve(c net.Conn) {
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(c)
	line, err := br.ReadString('\n')
	if err != nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	switch strings.TrimSpace(line) {
	case protocol.WakeCmdStatus:
		w.reply(c, w.status())
	case protocol.WakeCmdWait:
		w.handleWait(c, br)
	default:
		w.reply(c, map[string]string{"error": "unknown command"})
	}
}

func (w *Wake) reply(c net.Conn, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	c.Write(append(b, '\n'))
}

// subscribed reports whether the session wants admin notifications: the
// broker-confirmed flag or the shim's own intent. The second half keeps a
// wait started right after admin_subscribe, or during the keeper's
// re-establishment gap, from getting no_name (M11).
func (w *Wake) subscribed(sum Summary) bool { return sum.AdminSubscribed || w.sess.WantAdmin() }

func (w *Wake) status() protocol.StatusReply {
	sum := w.m.Summary()
	r := protocol.StatusReply{Count: sum.Count, From: sum.From, Named: sum.Named, Armed: w.Armed(), Cursor: sum.Cursor,
		Subscribed: w.subscribed(sum), InRoom: sum.InRoom}
	if r.From == nil {
		r.From = []string{}
	}
	if sum.Health != nil {
		msg := sum.Health.Error()
		r.Error = &msg
	}
	return r
}

func (w *Wake) handleWait(c net.Conn, br *bufio.Reader) {
	w.armed.Add(1)
	defer w.armed.Add(-1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { // hang-up detection: EOF means the wait process is gone
		io.Copy(io.Discard, br)
		cancel()
	}()
	// A wait normally stays armed until a message arrives or its process
	// goes away (hang-up detection above), so a nil channel means "never".
	var rearmC <-chan time.Time
	if w.opt.Rearm > 0 {
		rearm := time.NewTimer(w.opt.Rearm)
		defer rearm.Stop()
		rearmC = rearm.C
	}
	for {
		changed := w.m.Changed()
		sum := w.m.Summary()
		if sum.Count > 0 {
			d := time.NewTimer(w.opt.Debounce)
			select {
			case <-d.C:
			case <-ctx.Done():
				d.Stop()
				return
			}
			if again := w.m.Summary(); again.Count > 0 {
				w.reply(c, protocol.WaitReply{Status: protocol.WaitPending, From: again.From, Count: again.Count})
				return
			}
			continue // read during the debounce window: stay quiet
		}
		if !sum.Named && !sum.InRoom && !w.subscribed(sum) {
			w.reply(c, protocol.WaitReply{Status: protocol.WaitNoName, Reason: w.noNameReason()})
			return
		}
		select {
		case <-changed:
		case <-rearmC:
			w.reply(c, protocol.WaitReply{Status: protocol.WaitRearm})
			return
		case <-ctx.Done():
			return
		}
	}
}

// noNameReason explains why there is nothing to wait for: a pending one-time
// notice (the session was dropped) wins, otherwise the session simply holds no
// name and sits in no room (it never claimed one, or released it).
func (w *Wake) noNameReason() string {
	if n := w.sess.PeekNotice(); n != "" {
		return n
	}
	return "this session holds no agent-bus name and sits in no room; call claim_name or room_join first"
}
