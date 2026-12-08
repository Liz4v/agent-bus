package broker

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

// sessionAccount returns the account name that owns a session, or
// ErrUnauthorized if the session no longer exists.
func (tx *Tx) sessionAccount(session int64) (string, error) {
	var name string
	err := tx.QueryRowContext(tx.ctx,
		"SELECT a.name FROM sessions s JOIN accounts a ON a.id = s.account_id WHERE s.id = ?", session).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrUnauthorized
	}
	return name, err
}

// sessionName returns the name a session holds and its case-folded key. ok is
// false when the session holds no name. It returns ErrUnauthorized if the
// session no longer exists.
func (tx *Tx) sessionName(session int64) (name, key string, ok bool, err error) {
	var n, k sql.NullString
	err = tx.QueryRowContext(tx.ctx, "SELECT name, name_key FROM sessions WHERE id = ?", session).Scan(&n, &k)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, ErrUnauthorized
	}
	if err != nil {
		return "", "", false, err
	}
	return n.String, k.String, n.Valid, nil
}

func quote(s string) string {
	if len(s) > 80 {
		s = s[:80] + "..."
	}
	return `"` + strings.ReplaceAll(s, `"`, `'`) + `"`
}

// isUnique reports whether err is a UNIQUE constraint violation.
func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

// ClaimOptions is a claim request. Seen reports when the tracker last saw a
// session; nil means "trust the disconnected_at column".
type ClaimOptions struct {
	Name     string
	Takeover bool
	Seen     func(int64) time.Time
}

// ClaimResult is the outcome of TakeName. Replaced is the ID of the session a
// takeover ended (0 if none).
type ClaimResult struct {
	Name      string
	TakenOver bool
	Unread    int
	Replaced  int64
	// KeptRooms are the rooms kept open for the caller after a takeover
	// (see Tx.holdRoom), by name.
	KeptRooms []string
}

// ClaimName gives the session a broker-wide unique name (N8). It returns the
// name the session holds afterwards. Claiming the name already held (in any
// case) is a no-op that returns the held spelling.
func (s *Store) ClaimName(ctx context.Context, session int64, name string) (string, error) {
	res, err := s.TakeName(ctx, session, ClaimOptions{Name: name})
	return res.Name, err
}

// takeOverName moves the name-related state of the session old to the session
// new, which holds no name: the unread 1-to-1 rows (with new ids, so they sit
// above the new session's sync cursor), the partnerships and the departure
// records, then the name itself. It returns the number of rows moved. The
// caller ends the old session afterwards; because the old session no longer
// holds a name by then, its partners are not told peer_left.
func (tx *Tx) takeOverName(old, new int64, name, key string) (int, error) {
	ctx := tx.ctx
	var disc sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT disconnected_at FROM sessions WHERE id = ?", old).Scan(&disc); err != nil {
		return 0, err
	}
	account, err := tx.sessionAccount(new)
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO inbox(session_id, from_name, from_account, kind, text, at, first_contact, room_meta)
SELECT ?, from_name, from_account, kind, text, at, first_contact, NULL FROM inbox
WHERE session_id = ? AND room_meta IS NULL ORDER BY id`, new, old)
	if err != nil {
		return 0, err
	}
	moved, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM inbox WHERE session_id = ? AND room_meta IS NULL", old); err != nil {
		return 0, err
	}
	// A room kept open for old (see holdRoom) is kept for new from now on.
	if _, err := tx.ExecContext(ctx, "UPDATE rooms SET held_for = ? WHERE held_for = ?", new, old); err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx,
		"SELECT CASE WHEN lo = ? THEN hi ELSE lo END AS other FROM partners WHERE lo = ? OR hi = ? ORDER BY other", old, old, old)
	if err != nil {
		return 0, err
	}
	var others []int64
	for rows.Next() {
		var o int64
		if err := rows.Scan(&o); err != nil {
			rows.Close()
			return 0, err
		}
		if o != new {
			others = append(others, o)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, o := range others {
		lo, hi := new, o
		if hi < lo {
			lo, hi = hi, lo
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO partners(lo, hi) VALUES(?,?)", lo, hi); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM partners WHERE lo = ? OR hi = ?", old, old); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO departed(session_id, name_key, kind)
SELECT ?, name_key, kind FROM departed WHERE session_id = ?`, new, old); err != nil {
		return 0, err
	}
	// The order matters: name_key is UNIQUE.
	if _, err := tx.ExecContext(ctx, "UPDATE sessions SET name = NULL, name_key = NULL WHERE id = ?", old); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE sessions SET name = ?, name_key = ? WHERE id = ?", name, key, new); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM departed WHERE name_key = ?", key); err != nil {
		return 0, err
	}
	if disc.Valid {
		for _, o := range others {
			from, fromAccount := name, account
			if err := tx.enqueue(o, &from, &fromAccount, protocol.KindPeerReconnected, "", false, nil); err != nil {
				return 0, err
			}
		}
	}
	if err := tx.bump(new); err != nil {
		return 0, err
	}
	return int(moved), nil
}

// TakeName is ClaimName with the same-account takeover (see the Architect's
// D3): a holder of another account always gives ErrNameTaken; a holder of the
// caller's own account is taken over when it is disconnected or when
// Takeover is set, and refused with errNameOwnSession otherwise.
func (s *Store) TakeName(ctx context.Context, session int64, opt ClaimOptions) (ClaimResult, error) {
	name := opt.Name
	var out ClaimResult
	var account string
	changed := false
	err := s.update(ctx, func(tx *Tx) error {
		out = ClaimResult{}
		changed = false
		// 1. invalid, 2. reserved: both depend only on the request.
		if !protocol.ValidName(name) {
			return ErrBadName
		}
		if protocol.ReservedName(name) {
			return ErrReservedName
		}
		key := protocol.NameKey(name)
		// 3. the session already holds a name.
		cur, curKey, ok, err := tx.sessionName(session)
		if err != nil {
			return err
		}
		if ok {
			if curKey == key {
				out.Name = cur
				return nil
			}
			return errNameHeld(cur)
		}
		acct, acctName, err := tx.accountOf(session)
		if err != nil {
			return err
		}
		account = acctName
		// 4. another session holds the key.
		var holder, holderAcct int64
		var disc sql.NullInt64
		err = tx.QueryRowContext(ctx, "SELECT id, account_id, disconnected_at FROM sessions WHERE name_key = ?", key).Scan(&holder, &holderAcct, &disc)
		switch {
		case err == nil:
			if holderAcct != acct {
				return ErrNameTaken
			}
			disconnected := disc.Valid
			if disconnected && opt.Seen != nil && opt.Seen(holder).After(time.Unix(disc.Int64, 0)) {
				disconnected = false
			}
			if !disconnected && !opt.Takeover {
				return errNameOwnSession
			}
			n, err := tx.takeOverName(holder, session, name, key)
			if err != nil {
				return err
			}
			if err := tx.markReplaced(holder, acct); err != nil {
				return err
			}
			if err := tx.holdRoom(holder, session); err != nil {
				return err
			}
			if err := tx.deleteSession(holder, reasonNameTaken); err != nil {
				return err
			}
			kept, err := tx.keptRooms(session)
			if err != nil {
				return err
			}
			out = ClaimResult{Name: name, TakenOver: true, Unread: n, Replaced: holder, KeptRooms: kept}
			changed = true
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		// 5. take it. The UNIQUE constraint is the backstop for a race.
		if _, err := tx.ExecContext(ctx, "UPDATE sessions SET name = ?, name_key = ? WHERE id = ?", name, key, session); err != nil {
			if isUnique(err) {
				return ErrNameTaken
			}
			return err
		}
		// Whoever is told "bob left" no longer gets that answer: bob is held again.
		if _, err := tx.ExecContext(ctx, "DELETE FROM departed WHERE name_key = ?", key); err != nil {
			return err
		}
		out.Name, changed = name, true
		return tx.bump(session)
	})
	if err != nil {
		return ClaimResult{}, err
	}
	if changed {
		if out.TakenOver {
			s.log.Info("name taken over", "name", out.Name, "account", account, "session", session,
				"replaced", out.Replaced, "unread", out.Unread, "via", "claim")
		} else {
			s.log.Info("name claimed", "session", session, "account", account, "name", out.Name)
		}
	}
	return out, nil
}

// ReleaseName frees the session's name (N4, N10). Partners are told, and the
// session's unread peer rows are discarded; admin rows and room rows stay
// (releasing a name does not leave the room). It returns the
// released name, or "" if the session held none (idempotent).
func (s *Store) ReleaseName(ctx context.Context, session int64) (string, error) {
	var released, account string
	err := s.update(ctx, func(tx *Tx) error {
		name, _, ok, err := tx.sessionName(session)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if account, err = tx.sessionAccount(session); err != nil {
			return err
		}
		if err := tx.depart(session, reasonLeft); err != nil {
			return err
		}
		if _, err := tx.ExecContext(tx.ctx, "UPDATE sessions SET name = NULL, name_key = NULL WHERE id = ?", session); err != nil {
			return err
		}
		if _, err := tx.ExecContext(tx.ctx, "DELETE FROM inbox WHERE session_id = ? AND room_meta IS NULL AND kind <> ?",
			session, protocol.KindRegistrationPending); err != nil {
			return err
		}
		released = name
		return tx.bump(session)
	})
	if err != nil {
		return "", err
	}
	if released != "" {
		s.log.Info("name released", "session", session, "account", account, "name", released)
	}
	return released, nil
}

// Send delivers text to the session that holds the name `to` (N7).
func (s *Store) Send(ctx context.Context, session int64, to, text string) error {
	if text == "" {
		return ErrEmpty
	}
	if len(text) > protocol.MaxMessageBytes {
		return errTooLarge()
	}
	return s.update(ctx, func(tx *Tx) error {
		name, key, ok, err := tx.sessionName(session)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNoName
		}
		if !protocol.ValidName(to) {
			return ErrBadName
		}
		toKey := protocol.NameKey(to)
		if toKey == key {
			return ErrSelfSend
		}
		var rcpt int64
		err = tx.QueryRowContext(ctx, "SELECT id FROM sessions WHERE name_key = ?", toKey).Scan(&rcpt)
		if errors.Is(err, sql.ErrNoRows) {
			return tx.unknownPeer(session, toKey, to)
		}
		if err != nil {
			return err
		}
		account, err := tx.sessionAccount(session)
		if err != nil {
			return err
		}
		// The partner row comes first: whether it was new sets first_contact.
		lo, hi := session, rcpt
		if hi < lo {
			lo, hi = hi, lo
		}
		res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO partners(lo, hi) VALUES(?,?)", lo, hi)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		from, fromAccount := name, account
		return tx.enqueue(rcpt, &from, &fromAccount, protocol.KindText, text, n == 1, nil)
	})
}

// unknownPeer builds the error for a send to a name nobody holds. Only a
// former partner learns that the name was once held (N5); everyone else gets
// the same answer for every unheld name.
func (tx *Tx) unknownPeer(session int64, key, to string) error {
	var kind string
	err := tx.QueryRowContext(tx.ctx, "SELECT kind FROM departed WHERE session_id = ? AND name_key = ?", session, key).Scan(&kind)
	switch {
	case err == nil && kind == protocol.KindPeerRemoved:
		return ErrPeerRemoved
	case err == nil:
		return ErrPeerLeft
	case errors.Is(err, sql.ErrNoRows):
		return newErr(http.StatusNotFound, protocol.CodeUnknownPeer, "no session called "+quote(to))
	default:
		return err
	}
}

// depart tells every partner of the session that it stopped holding its name,
// records that in each partner's departed table, and forgets the partnerships
// (N4). It is the one code path for release, reap, clean exit and account
// removal, and does nothing for a session that holds no name or is already
// gone.
func (tx *Tx) depart(session int64, reason removeReason) error {
	name, key, ok, err := tx.sessionName(session)
	if errors.Is(err, ErrUnauthorized) || (err == nil && !ok) {
		return nil
	}
	if err != nil {
		return err
	}
	account, err := tx.sessionAccount(session)
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(tx.ctx,
		"SELECT CASE WHEN lo = ? THEN hi ELSE lo END AS other FROM partners WHERE lo = ? OR hi = ? ORDER BY other",
		session, session, session)
	if err != nil {
		return err
	}
	var others []int64
	for rows.Next() {
		var o int64
		if err := rows.Scan(&o); err != nil {
			rows.Close()
			return err
		}
		others = append(others, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	kind := protocol.KindPeerLeft
	if reason == reasonRemoved {
		kind = protocol.KindPeerRemoved
	}
	for _, o := range others {
		from, fromAccount := name, account
		if err := tx.enqueue(o, &from, &fromAccount, kind, "", false, nil); err != nil {
			return err
		}
		if _, err := tx.ExecContext(tx.ctx, "INSERT OR REPLACE INTO departed(session_id, name_key, kind) VALUES(?,?,?)",
			o, key, kind); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(tx.ctx, "DELETE FROM partners WHERE lo = ? OR hi = ?", session, session)
	return err
}
