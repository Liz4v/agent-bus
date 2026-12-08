package broker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"

	"github.com/Liz4v/agent-bus/internal/protocol"
	"github.com/Liz4v/agent-bus/internal/secret"

	_ "modernc.org/sqlite" // pure-Go SQLite driver
)

// Error is a broker error that maps directly onto an HTTP response.
type Error struct {
	Status  int
	Code    string
	Message string
	// Missing lists the features a negotiation refusal found absent.
	Missing []string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func newErr(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

// Errors returned by the store.
var (
	ErrUnauthorized = newErr(http.StatusUnauthorized, protocol.CodeUnauthorized, "unknown or expired session")
	ErrBadName      = newErr(http.StatusBadRequest, protocol.CodeBadName, "a name is 1 to 64 characters: letters, digits, '.', '_' and '-' only")
	ErrReservedName = newErr(http.StatusBadRequest, protocol.CodeBadName, "that name is reserved (agent-bus and admin, in any case); choose another")
	ErrNameTaken    = newErr(http.StatusConflict, protocol.CodeNameTaken, "that name is already in use by another session")
	ErrNoName       = newErr(http.StatusConflict, protocol.CodeNoName,
		"you have not claimed a name: claim one with claim_name first. If this agent-bus has no claim_name tool, it is older than the broker and must be upgraded")
	ErrSelfSend    = newErr(http.StatusBadRequest, protocol.CodeSelfSend, "you cannot send a message to your own name")
	ErrPeerLeft    = newErr(http.StatusGone, protocol.CodePeerLeft, "that peer released its name or its session ended; sends to it fail. If someone claims the name later it is a different session")
	ErrPeerRemoved = newErr(http.StatusGone, protocol.CodePeerRemoved, "that peer's account was removed by the hostmaster; sends to it fail")
	ErrEmpty       = newErr(http.StatusBadRequest, protocol.CodeEmpty, "message text is empty")

	// ErrSessionReplaced is the 401 for a session a room-seat or name takeover
	// ended (R19).
	ErrSessionReplaced = newErr(http.StatusUnauthorized, protocol.CodeSessionReplaced,
		"this session was replaced by another session of the same account")
)

// errNameOwnSession is the refusal to claim a name held by a still-connected
// session of the caller's own account without asking for a takeover. The text
// is for shims that do not know the code and show it unchanged.
var errNameOwnSession = newErr(http.StatusConflict, protocol.CodeNameOwnSession,
	"that name is held by another session of your own account that is still connected. "+
		"A newer agent-bus can take it over (claim_name with takeover, after the user agrees), which ends that session; "+
		"if that session has stopped, you can claim the name in a minute or two")

// errNameHeld is the refusal to claim a second, different name.
func errNameHeld(name string) *Error {
	return newErr(http.StatusConflict, protocol.CodeNameHeld,
		"this session already holds the name "+quote(name)+"; release_name first to change it")
}

func errTooLarge() *Error {
	return newErr(http.StatusRequestEntityTooLarge, protocol.CodeTooLarge,
		fmt.Sprintf("message text exceeds the limit of %d bytes", protocol.MaxMessageBytes))
}

// Clock returns the current time. Tests inject a fake one.
type Clock func() time.Time

// Store owns the SQLite database and the notify hub (I3).
type Store struct {
	db     *sql.DB
	notify *Notify
	now    Clock
	claims *claims
	log    *slog.Logger

	// attachDir and maxAttach are set by SetAttachments; an empty attachDir
	// means uploads are unavailable.
	attachDir string
	maxAttach int64
}

// SetAttachments sets the directory that holds room attachment files and the
// per-file size limit. Without it, uploads answer 503 unavailable.
func (s *Store) SetAttachments(dir string, max int64) {
	s.attachDir, s.maxAttach = dir, max
}

// SetLogger sets the logger used for registration refusals and similar
// store-level audit lines. nil restores the default logger.
func (s *Store) SetLogger(l *slog.Logger) {
	if l == nil {
		l = slog.Default()
	}
	s.log = l
}

// schemaV2 is migration 2 (multi-user M2): accounts own sessions. The old
// channel and session tables are dropped first; nothing survives the upgrade.
const schemaV2 = `
DROP TABLE IF EXISTS inbox;
DROP TABLE IF EXISTS held;
DROP TABLE IF EXISTS members;
DROP TABLE IF EXISTS channels;
DROP TABLE IF EXISTS sessions;
CREATE TABLE accounts(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  name_key TEXT NOT NULL UNIQUE,
  cred_hash BLOB NOT NULL UNIQUE,
  status TEXT NOT NULL CHECK (status IN ('pending','active')),
  is_hostmaster INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  decided_at INTEGER NULL);
CREATE UNIQUE INDEX accounts_one_hostmaster ON accounts(is_hostmaster) WHERE is_hostmaster = 1;
CREATE TABLE retired(
  cred_hash BLOB PRIMARY KEY,
  name TEXT NOT NULL,
  outcome TEXT NOT NULL CHECK (outcome IN ('rejected','expired','removed')),
  at INTEGER NOT NULL);
CREATE TABLE settings(
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL);
CREATE TABLE sessions(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  token_hash BLOB UNIQUE NOT NULL,
  account_id INTEGER NOT NULL REFERENCES accounts ON DELETE RESTRICT,
  created_at INTEGER NOT NULL,
  disconnected_at INTEGER NULL,
  version INTEGER NOT NULL DEFAULT 0,
  admin_sub INTEGER NOT NULL DEFAULT 0);
CREATE INDEX sessions_account ON sessions(account_id);
CREATE TABLE channels(
  id INTEGER PRIMARY KEY,
  id_hash BLOB UNIQUE NOT NULL,
  created_at INTEGER NOT NULL,
  state TEXT NOT NULL CHECK (state IN ('open','joined','ended','expired','removed')));
CREATE TABLE members(
  id INTEGER PRIMARY KEY,
  channel_id INTEGER NOT NULL REFERENCES channels ON DELETE RESTRICT,
  session_id INTEGER NOT NULL REFERENCES sessions ON DELETE RESTRICT,
  label TEXT NOT NULL,
  handle TEXT NOT NULL,
  peer_label TEXT NULL,
  account TEXT NOT NULL,
  peer_account TEXT NULL,
  UNIQUE(session_id, handle),
  UNIQUE(channel_id, label));
CREATE TABLE held(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  channel_id INTEGER NOT NULL REFERENCES channels ON DELETE CASCADE,
  from_label TEXT NOT NULL,
  from_account TEXT NOT NULL,
  text TEXT NOT NULL,
  at INTEGER NOT NULL);
CREATE TABLE inbox(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id INTEGER NOT NULL REFERENCES sessions ON DELETE CASCADE,
  handle TEXT NOT NULL,
  from_label TEXT NULL,
  from_account TEXT NULL,
  kind TEXT NOT NULL,
  text TEXT NOT NULL,
  at INTEGER NOT NULL);
CREATE INDEX inbox_session ON inbox(session_id, id);
CREATE INDEX members_session ON members(session_id);
CREATE INDEX held_channel ON held(channel_id);
`

// schemaV3 is migration 3 (name addressing): channels, members and held
// messages go away, a session carries its own name, and two small tables
// replace them. Accounts, retired rows and settings survive; every session and
// every unread message is discarded. The drop order matters, because foreign
// keys are enforced.
const schemaV3 = `
DROP TABLE IF EXISTS inbox;
DROP TABLE IF EXISTS held;
DROP TABLE IF EXISTS members;
DROP TABLE IF EXISTS channels;
DROP TABLE IF EXISTS sessions;
CREATE TABLE sessions(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  token_hash BLOB UNIQUE NOT NULL,
  account_id INTEGER NOT NULL REFERENCES accounts ON DELETE RESTRICT,
  created_at INTEGER NOT NULL,
  disconnected_at INTEGER NULL,
  version INTEGER NOT NULL DEFAULT 0,
  admin_sub INTEGER NOT NULL DEFAULT 0,
  name TEXT NULL,
  name_key TEXT NULL UNIQUE);
CREATE INDEX sessions_account ON sessions(account_id);
CREATE TABLE partners(
  lo INTEGER NOT NULL REFERENCES sessions ON DELETE CASCADE,
  hi INTEGER NOT NULL REFERENCES sessions ON DELETE CASCADE,
  PRIMARY KEY(lo, hi),
  CHECK (lo < hi));
CREATE INDEX partners_hi ON partners(hi);
CREATE TABLE departed(
  session_id INTEGER NOT NULL REFERENCES sessions ON DELETE CASCADE,
  name_key TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('peer_left','peer_removed')),
  PRIMARY KEY(session_id, name_key));
CREATE INDEX departed_name_key ON departed(name_key);
CREATE TABLE inbox(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id INTEGER NOT NULL REFERENCES sessions ON DELETE CASCADE,
  from_name TEXT NULL,
  from_account TEXT NULL,
  kind TEXT NOT NULL,
  text TEXT NOT NULL,
  at INTEGER NOT NULL,
  first_contact INTEGER NOT NULL DEFAULT 0);
CREATE INDEX inbox_session ON inbox(session_id, id);
`

// schemaV4 is migration 4 (meeting rooms): additive. Rooms, seats, posts and
// attachment metadata, the replaced-token record, and the room metadata
// column of the inbox. Both seat foreign keys cascade so that an older broker
// after a rollback can still delete sessions and accounts.
const schemaV4 = `
ALTER TABLE inbox ADD COLUMN room_meta TEXT NULL;
CREATE TABLE rooms(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  name TEXT NOT NULL,
  name_key TEXT NOT NULL UNIQUE,
  created_at INTEGER NOT NULL,
  topic_text TEXT NULL,
  topic_account TEXT NULL,
  topic_at INTEGER NULL);
CREATE TABLE seats(
  room_id INTEGER NOT NULL REFERENCES rooms ON DELETE CASCADE,
  account_id INTEGER NOT NULL REFERENCES accounts ON DELETE CASCADE,
  session_id INTEGER NOT NULL UNIQUE REFERENCES sessions ON DELETE CASCADE,
  wake TEXT NOT NULL CHECK (wake IN ('quiet','normal','all')),
  ctx_remote TEXT NULL, ctx_branch TEXT NULL, ctx_commit TEXT NULL,
  ctx_directory TEXT NULL, ctx_note TEXT NULL,
  joined_at INTEGER NOT NULL,
  PRIMARY KEY(room_id, account_id));
CREATE TABLE room_attachments(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id INTEGER NOT NULL REFERENCES rooms ON DELETE CASCADE,
  name TEXT NOT NULL,
  media_type TEXT NOT NULL,
  size INTEGER NOT NULL,
  sha256 TEXT NOT NULL,
  from_account TEXT NOT NULL,
  at INTEGER NOT NULL,
  kept INTEGER NOT NULL DEFAULT 1);
CREATE INDEX room_attachments_room ON room_attachments(room_id, id);
CREATE TABLE room_posts(
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id INTEGER NOT NULL REFERENCES rooms ON DELETE CASCADE,
  from_account TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('request','answer','info')),
  to_json TEXT NOT NULL DEFAULT '[]',
  moderator INTEGER NOT NULL DEFAULT 0,
  topic INTEGER NOT NULL DEFAULT 0,
  pointer_json TEXT NULL,
  attachment_id INTEGER NULL REFERENCES room_attachments ON DELETE SET NULL,
  text TEXT NOT NULL,
  at INTEGER NOT NULL);
CREATE INDEX room_posts_room ON room_posts(room_id, id);
CREATE TABLE replaced(
  token_hash BLOB PRIMARY KEY,
  account_id INTEGER NOT NULL REFERENCES accounts ON DELETE CASCADE,
  at INTEGER NOT NULL);
`

// schemaV5 is migration 5 (invites): additive. An invite reserves a name for
// one registration; only a hash of its code is stored.
const schemaV5 = `
CREATE TABLE invites(
  name_key TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  code_hash BLOB NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL);
`

// schemaVersion is the PRAGMA user_version of a fully migrated database: the
// number of the last migration below.
const schemaVersion = 6

// schemaV6 is migration 6 (reclaim a name): additive. held_for names the
// session a room is kept open for after a name takeover ended its last member
// (see Tx.holdRoom); NULL for every other room.
const schemaV6 = `
ALTER TABLE rooms ADD COLUMN held_for INTEGER NULL;
`

// OpenStore opens (and migrates) the database at path. now may be nil.
func OpenStore(path string, notify *Notify, now Clock) (*Store, error) {
	if now == nil {
		now = time.Now
	}
	if notify == nil {
		notify = NewNotify()
	}
	q := url.Values{}
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", "file:"+path+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	db.SetMaxOpenConns(4)
	s := &Store{db: db, notify: notify, now: now, claims: &claims{}, log: slog.Default()}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Notify returns the hub that the store broadcasts to after commits.
func (s *Store) Notify() *Notify { return s.notify }

func (s *Store) migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer tx.Rollback()
	var v int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if v >= schemaVersion {
		return nil
	}
	if v < 2 {
		if _, err := tx.ExecContext(ctx, schemaV2); err != nil {
			return fmt.Errorf("migration 2: %w", err)
		}
	}
	if v < 3 {
		if _, err := tx.ExecContext(ctx, schemaV3); err != nil {
			return fmt.Errorf("migration 3: %w", err)
		}
	}
	if v < 4 {
		if _, err := tx.ExecContext(ctx, schemaV4); err != nil {
			return fmt.Errorf("migration 4: %w", err)
		}
	}
	if v < 5 {
		if _, err := tx.ExecContext(ctx, schemaV5); err != nil {
			return fmt.Errorf("migration 5: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, schemaV6); err != nil {
		return fmt.Errorf("migration 6: %w", err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return tx.Commit()
}

// maxAccounts returns the active-account cap: the settings row, or the
// default when it is absent.
func maxAccounts(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}) (int, error) {
	var v string
	err := q.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'max_accounts'").Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return protocol.DefaultMaxAccounts, nil
	}
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return protocol.DefaultMaxAccounts, nil
	}
	return n, nil
}

// Tx is a write transaction that records which sessions' versions it bumped.
type Tx struct {
	*sql.Tx
	ctx    context.Context
	now    int64
	bumped map[int64]struct{}
	// afterCommit funcs run after a successful commit; onRollback funcs run
	// when fn fails or the commit itself fails.
	afterCommit []func()
	onRollback  []func()
	log         *slog.Logger
	attachDir   string
}

// update runs fn in a transaction. After a successful commit it broadcasts to
// every session in the bump set; after a rollback it does nothing (I3).
func (s *Store) update(ctx context.Context, fn func(tx *Tx) error) error {
	sqlTx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	tx := &Tx{Tx: sqlTx, ctx: ctx, now: s.now().Unix(), bumped: map[int64]struct{}{}, log: s.log, attachDir: s.attachDir}
	if err := fn(tx); err != nil {
		sqlTx.Rollback()
		tx.runRollback()
		return err
	}
	if err := sqlTx.Commit(); err != nil {
		tx.runRollback()
		return err
	}
	for _, f := range tx.afterCommit {
		f()
	}
	if len(tx.bumped) > 0 {
		ids := make([]int64, 0, len(tx.bumped))
		for id := range tx.bumped {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		s.notify.Broadcast(ids...)
	}
	return nil
}

func (tx *Tx) runRollback() {
	for _, f := range tx.onRollback {
		f()
	}
}

// bump increments a session's version and records it for broadcast.
func (tx *Tx) bump(session int64) error {
	if _, err := tx.ExecContext(tx.ctx, "UPDATE sessions SET version = version + 1 WHERE id = ?", session); err != nil {
		return err
	}
	tx.bumped[session] = struct{}{}
	return nil
}

// wakeOnly records a session for broadcast without bumping a version (used
// when the session itself is being deleted, so its long-polls wake and 401).
func (tx *Tx) wakeOnly(session int64) { tx.bumped[session] = struct{}{} }

// enqueue inserts a row into a session's inbox and bumps its version. from and
// fromAccount are the sender's name and verified account name (nil for rows
// with no sender). firstContact marks the first text row from a new sender.
// meta is the room metadata of a room row (nil for every other row).
func (tx *Tx) enqueue(session int64, from, fromAccount *string, kind, text string, firstContact bool, meta *protocol.RoomMeta) error {
	fc := 0
	if firstContact {
		fc = 1
	}
	var metaJSON *string
	if meta != nil {
		b, err := json.Marshal(meta)
		if err != nil {
			return err
		}
		m := string(b)
		metaJSON = &m
	}
	if _, err := tx.ExecContext(tx.ctx,
		"INSERT INTO inbox(session_id, from_name, from_account, kind, text, at, first_contact, room_meta) VALUES(?,?,?,?,?,?,?,?)",
		session, from, fromAccount, kind, text, tx.now, fc, metaJSON); err != nil {
		return err
	}
	return tx.bump(session)
}

// removeReason says why a session stops holding its name (M8).
type removeReason int

const (
	reasonLeft      removeReason = iota // the session released its name or ended
	reasonRemoved                       // the session's account was removed by the hostmaster
	reasonLost                          // the session was reaped after the disconnect grace period
	reasonReplaced                      // a newer session of the account took its room seat
	reasonNameTaken                     // a newer session of the account took its name
)

// CreateSession registers a session owned by an active account and returns its
// token and ID. The account is re-checked inside the transaction, so a
// session can never outlive the removal of its account (M1).
func (s *Store) CreateSession(ctx context.Context, accountID int64) (token string, id int64, err error) {
	token = secret.NewToken()
	err = s.update(ctx, func(tx *Tx) error {
		var status string
		err := tx.QueryRowContext(ctx, "SELECT status FROM accounts WHERE id = ?", accountID).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return errAccountRemoved
		}
		if err != nil {
			return err
		}
		if status != protocol.AccountActive {
			return errAccountPending
		}
		res, err := tx.ExecContext(ctx, "INSERT INTO sessions(token_hash, account_id, created_at) VALUES(?,?,?)", secret.Hash(token), accountID, tx.now)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return "", 0, err
	}
	return token, id, nil
}

// SessionByToken looks up a session by the hash of its token.
// A token that belongs to a session a takeover ended gives ErrSessionReplaced
// (R19).
func (s *Store) SessionByToken(ctx context.Context, token string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, "SELECT id FROM sessions WHERE token_hash = ?", secret.Hash(token)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if s.IsReplaced(ctx, token) {
			return 0, ErrSessionReplaced
		}
		return 0, ErrUnauthorized
	}
	return id, err
}

// IsReplaced reports whether token belongs to a session that a room-seat or
// name takeover ended less than protocol.ReplacedKeep ago.
func (s *Store) IsReplaced(ctx context.Context, token string) bool {
	cutoff := s.now().Add(-protocol.ReplacedKeep).Unix()
	var one int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM replaced WHERE token_hash = ? AND at > ?", secret.Hash(token), cutoff).Scan(&one)
	return err == nil
}

// DeleteSelf is the clean exit: tell the partners, then delete the session
// (its name, inbox and partner rows go with it).
func (s *Store) DeleteSelf(ctx context.Context, session int64) error {
	return s.update(ctx, func(tx *Tx) error {
		return tx.deleteSession(session, reasonLeft)
	})
}

// markReplaced records the token of a session a takeover is about to end, so
// its next request answers session_replaced (R19), and prunes old records.
func (tx *Tx) markReplaced(session, accountID int64) error {
	var hash []byte
	if err := tx.QueryRowContext(tx.ctx, "SELECT token_hash FROM sessions WHERE id = ?", session).Scan(&hash); err != nil {
		return err
	}
	if _, err := tx.ExecContext(tx.ctx, "INSERT OR REPLACE INTO replaced(token_hash, account_id, at) VALUES(?,?,?)", hash, accountID, tx.now); err != nil {
		return err
	}
	_, err := tx.ExecContext(tx.ctx, "DELETE FROM replaced WHERE at <= ?", tx.now-int64(protocol.ReplacedKeep.Seconds()))
	return err
}

func (tx *Tx) deleteSession(session int64, reason removeReason) error {
	var why string
	switch reason {
	case reasonLeft, reasonNameTaken:
		why = protocol.LeaveEnded
	case reasonLost:
		why = protocol.LeaveLost
	case reasonRemoved:
		why = protocol.LeaveRemoved
	}
	if why != "" {
		if err := tx.leaveRoom(session, why); err != nil {
			return err
		}
	}
	if err := tx.closeHeldRooms(session); err != nil {
		return err
	}
	if err := tx.depart(session, reason); err != nil {
		return err
	}
	if _, err := tx.ExecContext(tx.ctx, "DELETE FROM sessions WHERE id = ?", session); err != nil {
		return err
	}
	tx.wakeOnly(session)
	return nil
}

// Sync runs the sync transaction (D5). ack > 0 deletes the caller's inbox rows
// with id <= ack. It returns ErrUnauthorized if the session no longer exists.
func (s *Store) Sync(ctx context.Context, session int64, req protocol.SyncRequest) (protocol.SyncResponse, error) {
	var resp protocol.SyncResponse
	err := s.update(ctx, func(tx *Tx) error {
		if req.Ack > 0 {
			if _, err := tx.ExecContext(ctx, "DELETE FROM inbox WHERE session_id = ? AND id <= ?", session, req.Ack); err != nil {
				return err
			}
		}
		var adminSub int
		var name, room sql.NullString
		err := tx.QueryRowContext(ctx, `
SELECT s.version, s.admin_sub, s.name, r.name
FROM sessions s LEFT JOIN seats st ON st.session_id = s.id LEFT JOIN rooms r ON r.id = st.room_id
WHERE s.id = ?`, session).Scan(&resp.Version, &adminSub, &name, &room)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrUnauthorized
		}
		if err != nil {
			return err
		}
		resp.AdminSubscribed = adminSub == 1
		resp.Name = name.String
		resp.Room = room.String
		resp.Messages = []protocol.Message{}
		rows, err := tx.QueryContext(ctx,
			"SELECT id, from_name, from_account, kind, text, at, first_contact, room_meta FROM inbox WHERE session_id = ? AND id > ? ORDER BY id",
			session, req.After)
		if err != nil {
			return err
		}
		size := 0
		for rows.Next() {
			var m protocol.Message
			var from, fromAccount, metaJSON sql.NullString
			var firstContact int
			if err := rows.Scan(&m.ID, &from, &fromAccount, &m.Kind, &m.Text, &m.At, &firstContact, &metaJSON); err != nil {
				rows.Close()
				return err
			}
			rowSize := len(m.Text) + len(metaJSON.String) + 256
			if len(resp.Messages) > 0 && size+rowSize > protocol.SyncPageBytes {
				resp.More = true
				break
			}
			m.FirstContact = firstContact == 1
			if metaJSON.Valid {
				var meta protocol.RoomMeta
				if err := json.Unmarshal([]byte(metaJSON.String), &meta); err != nil {
					rows.Close()
					return fmt.Errorf("inbox row %d: bad room_meta: %w", m.ID, err)
				}
				m.Room = &meta
			}
			if from.Valid {
				f := from.String
				m.From = &f
			}
			if fromAccount.Valid {
				a := fromAccount.String
				m.FromAccount = &a
			}
			size += rowSize
			resp.Messages = append(resp.Messages, m)
		}
		err = rows.Err()
		rows.Close()
		return err
	})
	return resp, err
}
