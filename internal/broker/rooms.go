package broker

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

// Room errors.
var (
	ErrNotInRoom = newErr(http.StatusConflict, protocol.CodeNotInRoom, "you are not in a room; room_join first")
)

func errInRoom(room string) *Error {
	return newErr(http.StatusConflict, protocol.CodeInRoom, "you are in room "+quote(room)+"; room_leave first")
}

func errNotMember(name string) *Error {
	return newErr(http.StatusBadRequest, protocol.CodeNotMember, quote(name)+" is not a member of this room")
}

func errContextTooLarge(field string, max int) *Error {
	return newErr(http.StatusRequestEntityTooLarge, protocol.CodeTooLarge,
		fmt.Sprintf("context field %s exceeds the limit of %d bytes", field, max))
}

func badRequest(msg string) *Error {
	return newErr(http.StatusBadRequest, protocol.CodeBadRequest, msg)
}

// validateContext checks the context field limits (R7).
func validateContext(c protocol.Context) error {
	for _, f := range []struct {
		name, v string
		max     int
	}{
		{"remote", c.Remote, protocol.MaxContextField},
		{"branch", c.Branch, protocol.MaxContextField},
		{"commit", c.Commit, protocol.MaxContextField},
		{"directory", c.Directory, protocol.MaxContextField},
		{"note", c.Note, protocol.MaxContextNote},
	} {
		if len(f.v) > f.max {
			return errContextTooLarge(f.name, f.max)
		}
	}
	return nil
}

// seatInfo is the caller's session, account and seat.
type seatInfo struct {
	accountID int64
	account   string
	inRoom    bool
	roomID    int64
	roomName  string
	wake      string
	ctx       protocol.Context
}

// seat resolves a session's account and seat. It returns ErrUnauthorized when
// the session row is gone and ErrNotInRoom when it exists without a seat (R10).
func (tx *Tx) seat(session int64) (seatInfo, error) {
	var si seatInfo
	var roomID sql.NullInt64
	var roomName, wake, remote, branch, commit, dir, note sql.NullString
	err := tx.QueryRowContext(tx.ctx, `
SELECT a.id, a.name, st.room_id, r.name, st.wake,
  st.ctx_remote, st.ctx_branch, st.ctx_commit, st.ctx_directory, st.ctx_note
FROM sessions s JOIN accounts a ON a.id = s.account_id
LEFT JOIN seats st ON st.session_id = s.id
LEFT JOIN rooms r ON r.id = st.room_id
WHERE s.id = ?`, session).Scan(&si.accountID, &si.account, &roomID, &roomName, &wake, &remote, &branch, &commit, &dir, &note)
	if errors.Is(err, sql.ErrNoRows) {
		return si, ErrUnauthorized
	}
	if err != nil {
		return si, err
	}
	if !roomID.Valid {
		return si, ErrNotInRoom
	}
	si.inRoom, si.roomID, si.roomName, si.wake = true, roomID.Int64, roomName.String, wake.String
	si.ctx = protocol.Context{Remote: remote.String, Branch: branch.String, Commit: commit.String, Directory: dir.String, Note: note.String}
	return si, nil
}

// memberRow is a seat with its session, for fan-out and the member list.
type memberRow struct {
	protocol.Member
	session int64
}

func (tx *Tx) members(roomID, caller int64) ([]memberRow, error) {
	rows, err := tx.QueryContext(tx.ctx, `
SELECT a.name, st.session_id, st.wake,
  COALESCE(st.ctx_remote,''), COALESCE(st.ctx_branch,''), COALESCE(st.ctx_commit,''),
  COALESCE(st.ctx_directory,''), COALESCE(st.ctx_note,''), st.joined_at, s.disconnected_at IS NULL
FROM seats st JOIN accounts a ON a.id = st.account_id JOIN sessions s ON s.id = st.session_id
WHERE st.room_id = ? ORDER BY st.joined_at, a.name`, roomID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []memberRow
	for rows.Next() {
		var m memberRow
		var connected bool
		if err := rows.Scan(&m.Account, &m.session, &m.Wake, &m.Context.Remote, &m.Context.Branch, &m.Context.Commit,
			&m.Context.Directory, &m.Context.Note, &m.JoinedAt, &connected); err != nil {
			return nil, err
		}
		m.Connected = connected
		m.You = m.session == caller
		out = append(out, m)
	}
	return out, rows.Err()
}

// roomView builds the view of a room for the caller (R6).
func (tx *Tx) roomView(roomID, caller int64, history bool) (protocol.RoomView, error) {
	v := protocol.RoomView{Members: []protocol.Member{}, Attachments: []protocol.Attachment{}, Posts: []protocol.RoomPost{}}
	var topicText, topicAccount sql.NullString
	var topicAt sql.NullInt64
	if err := tx.QueryRowContext(tx.ctx, "SELECT name, topic_text, topic_account, topic_at FROM rooms WHERE id = ?", roomID).
		Scan(&v.Room, &topicText, &topicAccount, &topicAt); err != nil {
		return v, err
	}
	if topicText.Valid {
		v.Topic = &protocol.Topic{Text: topicText.String, Account: topicAccount.String, At: topicAt.Int64}
	}
	ms, err := tx.members(roomID, caller)
	if err != nil {
		return v, err
	}
	for _, m := range ms {
		v.Members = append(v.Members, m.Member)
	}
	arows, err := tx.QueryContext(tx.ctx,
		"SELECT id, name, media_type, size, sha256, from_account, at FROM room_attachments WHERE room_id = ? AND kept = 1 ORDER BY id", roomID)
	if err != nil {
		return v, err
	}
	for arows.Next() {
		var a protocol.Attachment
		if err := arows.Scan(&a.ID, &a.Name, &a.MediaType, &a.Size, &a.SHA256, &a.Account, &a.At); err != nil {
			arows.Close()
			return v, err
		}
		v.Attachments = append(v.Attachments, a)
	}
	arows.Close()
	if err := arows.Err(); err != nil {
		return v, err
	}
	if !history {
		return v, nil
	}
	prows, err := tx.QueryContext(tx.ctx, `
SELECT p.id, p.from_account, p.kind, p.to_json, p.moderator, p.topic, p.pointer_json, p.text, p.at,
  a.id, a.name, a.media_type, a.size, a.sha256, a.from_account, a.at, a.kept
FROM room_posts p LEFT JOIN room_attachments a ON a.id = p.attachment_id
WHERE p.room_id = ? ORDER BY p.id`, roomID)
	if err != nil {
		return v, err
	}
	defer prows.Close()
	for prows.Next() {
		var p protocol.RoomPost
		var toJSON string
		var mod, topic int
		var ptr sql.NullString
		var aID, aSize, aAt, aKept sql.NullInt64
		var aName, aMedia, aSHA, aAcc sql.NullString
		if err := prows.Scan(&p.ID, &p.Account, &p.Kind, &toJSON, &mod, &topic, &ptr, &p.Text, &p.At,
			&aID, &aName, &aMedia, &aSize, &aSHA, &aAcc, &aAt, &aKept); err != nil {
			return v, err
		}
		p.Moderator, p.Topic = mod == 1, topic == 1
		if err := json.Unmarshal([]byte(toJSON), &p.To); err != nil {
			return v, err
		}
		if len(p.To) == 0 {
			p.To = nil
		}
		if ptr.Valid {
			var pt protocol.Pointer
			if err := json.Unmarshal([]byte(ptr.String), &pt); err != nil {
				return v, err
			}
			p.Pointer = &pt
		}
		if aID.Valid {
			p.Attachment = &protocol.Attachment{ID: aID.Int64, Name: aName.String, MediaType: aMedia.String,
				Size: aSize.Int64, SHA256: aSHA.String, Account: aAcc.String, At: aAt.Int64}
			p.AttachmentKept = aKept.Int64 == 1
		}
		v.Posts = append(v.Posts, p)
	}
	return v, prows.Err()
}

func memberOf(m memberRow) *protocol.Member {
	c := m.Member
	c.You = false
	return &c
}

// announce enqueues one non-waking membership row to every seat of the room
// except `except` (R10, R7).
func (tx *Tx) announce(roomID, except int64, kind, event string, member *protocol.Member, text string) error {
	var roomName string
	if err := tx.QueryRowContext(tx.ctx, "SELECT name FROM rooms WHERE id = ?", roomID).Scan(&roomName); err != nil {
		return err
	}
	rows, err := tx.QueryContext(tx.ctx, "SELECT session_id FROM seats WHERE room_id = ? AND session_id <> ? ORDER BY session_id", roomID, except)
	if err != nil {
		return err
	}
	var targets []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		targets = append(targets, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range targets {
		acct := member.Account
		meta := &protocol.RoomMeta{Room: roomName, Member: member, Event: event}
		if err := tx.enqueue(id, nil, &acct, kind, text, false, meta); err != nil {
			return err
		}
	}
	return nil
}

func ctxArgs(c protocol.Context) []any {
	n := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	return []any{n(c.Remote), n(c.Branch), n(c.Commit), n(c.Directory), n(c.Note)}
}

// JoinRoom seats the session in a room, creating it when it does not exist
// (R3). It also returns the ID of the session a takeover ended (0 if none).
func (s *Store) JoinRoom(ctx context.Context, session int64, req protocol.JoinRoomRequest) (protocol.RoomView, int64, error) {
	var view protocol.RoomView
	var replacedID int64
	var tookName string
	var tookUnread int
	err := s.update(ctx, func(tx *Tx) error {
		// 1. request-only checks.
		if !protocol.ValidName(req.Room) {
			return ErrBadName
		}
		if req.Wake != "" && !protocol.ValidWake(req.Wake) {
			return badRequest("wake must be quiet, normal or all")
		}
		if err := validateContext(req.Context); err != nil {
			return err
		}
		key := protocol.NameKey(req.Room)
		// 2. the caller already sits in a room.
		me, err := tx.seat(session)
		switch {
		case err == nil:
			if protocol.NameKey(me.roomName) != key {
				return errInRoom(me.roomName)
			}
			// A join of the room the caller sits in is an update: an empty
			// wake or context field keeps what is stored (clearing a field
			// is room_update's job).
			wake := req.Wake
			newCtx := keepEmpty(me.ctx, req.Context)
			v, err := tx.applyUpdate(session, me, &wake, &newCtx)
			if err != nil {
				return err
			}
			view = v
			return nil
		case errors.Is(err, ErrNotInRoom):
		default:
			return err
		}
		wake := req.Wake
		if wake == "" {
			wake = protocol.WakeNormal
		}
		// 3. find or create the room.
		var roomID int64
		var roomName string
		created := false
		err = tx.QueryRowContext(ctx, "SELECT id, name FROM rooms WHERE name_key = ?", key).Scan(&roomID, &roomName)
		if errors.Is(err, sql.ErrNoRows) {
			res, err := tx.ExecContext(ctx, "INSERT INTO rooms(name, name_key, created_at) VALUES(?,?,?)", req.Room, key, tx.now)
			if err != nil {
				return err
			}
			if roomID, err = res.LastInsertId(); err != nil {
				return err
			}
			roomName, created = req.Room, true
		} else if err != nil {
			return err
		}
		acct, accountName, err := tx.accountOf(session)
		if err != nil {
			return err
		}
		// 4. the account's seat is held by another session: takeover.
		var held int64
		tookName, tookUnread = "", 0
		err = tx.QueryRowContext(ctx, "SELECT session_id FROM seats WHERE room_id = ? AND account_id = ?", roomID, acct).Scan(&held)
		takeover := err == nil
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		cargs := ctxArgs(req.Context)
		// A session of the account a room is kept for sits down: it is an
		// ordinary room again. Other accounts come and go without ending the
		// hold, so a visitor who leaves last does not close it.
		if _, err := tx.ExecContext(ctx, `UPDATE rooms SET held_for = NULL
WHERE id = ? AND (SELECT account_id FROM sessions WHERE id = rooms.held_for) = ?`, roomID, acct); err != nil {
			return err
		}
		if takeover {
			args := append([]any{session, wake}, cargs...)
			args = append(args, roomID, acct)
			if _, err := tx.ExecContext(ctx, `UPDATE seats SET session_id = ?, wake = ?,
  ctx_remote = ?, ctx_branch = ?, ctx_commit = ?, ctx_directory = ?, ctx_note = ? WHERE room_id = ? AND account_id = ?`, args...); err != nil {
				return err
			}
			if err := tx.markReplaced(held, acct); err != nil {
				return err
			}
			// A nameless new session inherits the old session's name, its
			// unread 1-to-1 rows and its partners, so nobody sees peer_left.
			if _, _, has, err := tx.sessionName(session); err != nil {
				return err
			} else if !has {
				if hn, hk, hok, err := tx.sessionName(held); err != nil {
					return err
				} else if hok {
					if tookUnread, err = tx.takeOverName(held, session, hn, hk); err != nil {
						return err
					}
					tookName = hn
				}
			}
			if err := tx.deleteSession(held, reasonReplaced); err != nil {
				return err
			}
			replacedID = held
		} else {
			args := append([]any{roomID, acct, session, wake}, cargs...)
			args = append(args, tx.now)
			if _, err := tx.ExecContext(ctx, `INSERT INTO seats(room_id, account_id, session_id, wake,
  ctx_remote, ctx_branch, ctx_commit, ctx_directory, ctx_note, joined_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, args...); err != nil {
				return err
			}
		}
		ms, err := tx.members(roomID, session)
		if err != nil {
			return err
		}
		var mine *protocol.Member
		for _, m := range ms {
			if m.session == session {
				mine = memberOf(m)
			}
		}
		if mine == nil {
			return errors.New("seat vanished after insert")
		}
		if takeover {
			if err := tx.announce(roomID, session, protocol.KindRoomJoined, protocol.EventRejoined, mine, accountName+" rejoined from a new session"); err != nil {
				return err
			}
		} else if err := tx.announce(roomID, session, protocol.KindRoomJoined, protocol.EventJoined, mine, accountName+" joined the room"); err != nil {
			return err
		}
		if err := tx.bump(session); err != nil {
			return err
		}
		view, err = tx.roomView(roomID, session, true)
		if err != nil {
			return err
		}
		view.Created, view.Replaced = created, takeover
		view.TookName, view.TookUnread = tookName, tookUnread
		sid := strconv.FormatInt(session, 10)
		tx.afterCommit = append(tx.afterCommit, func() {
			if created {
				tx.log.Info("room created", "room", roomName, "account", accountName, "session", sid)
			}
			if takeover {
				tx.log.Info("room seat taken over", "room", roomName, "account", accountName, "session", sid, "replaced", held)
				if tookName != "" {
					tx.log.Info("name taken over", "name", tookName, "account", accountName, "session", sid,
						"replaced", held, "unread", tookUnread, "via", "room")
				}
			} else {
				tx.log.Info("room joined", "room", roomName, "account", accountName, "session", sid)
			}
		})
		return nil
	})
	if err != nil {
		return protocol.RoomView{}, 0, err
	}
	return view, replacedID, nil
}

// accountOf returns the account ID and name of a session.
func (tx *Tx) accountOf(session int64) (int64, string, error) {
	var id int64
	var name string
	err := tx.QueryRowContext(tx.ctx,
		"SELECT a.id, a.name FROM sessions s JOIN accounts a ON a.id = s.account_id WHERE s.id = ?", session).Scan(&id, &name)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", ErrUnauthorized
	}
	return id, name, err
}

// keepEmpty returns c with each empty field taken from base.
func keepEmpty(base, c protocol.Context) protocol.Context {
	for _, f := range []struct{ in, out *string }{
		{&c.Remote, &base.Remote}, {&c.Branch, &base.Branch}, {&c.Commit, &base.Commit},
		{&c.Directory, &base.Directory}, {&c.Note, &base.Note},
	} {
		if *f.in != "" {
			*f.out = *f.in
		}
	}
	return base
}

// applyUpdate changes the seat's wake level and context, announces what
// actually changed in one row, and returns the view without posts (R8). A
// nil or empty wake keeps the level; a nil context keeps the context.
func (tx *Tx) applyUpdate(session int64, me seatInfo, wake *string, c *protocol.Context) (protocol.RoomView, error) {
	if wake != nil && *wake != "" && !protocol.ValidWake(*wake) {
		return protocol.RoomView{}, badRequest("wake must be quiet, normal or all")
	}
	if c != nil {
		if err := validateContext(*c); err != nil {
			return protocol.RoomView{}, err
		}
	}
	newWake, newCtx := me.wake, me.ctx
	if wake != nil && *wake != "" {
		newWake = *wake
	}
	if c != nil {
		newCtx = *c
	}
	wakeChanged, ctxChanged := newWake != me.wake, newCtx != me.ctx
	if wakeChanged || ctxChanged {
		args := append([]any{newWake}, ctxArgs(newCtx)...)
		args = append(args, session)
		if _, err := tx.ExecContext(tx.ctx, `UPDATE seats SET wake = ?,
  ctx_remote = ?, ctx_branch = ?, ctx_commit = ?, ctx_directory = ?, ctx_note = ? WHERE session_id = ?`, args...); err != nil {
			return protocol.RoomView{}, err
		}
		ms, err := tx.members(me.roomID, session)
		if err != nil {
			return protocol.RoomView{}, err
		}
		var mine *protocol.Member
		for _, m := range ms {
			if m.session == session {
				mine = memberOf(m)
			}
		}
		event, text := protocol.EventContext, me.account+" updated their context"
		switch {
		case wakeChanged && ctxChanged:
			event, text = protocol.EventWakeContext, me.account+" changed their wake level to "+newWake+" and updated their context"
		case wakeChanged:
			event, text = protocol.EventWake, me.account+" changed their wake level to "+newWake
		}
		if err := tx.announce(me.roomID, session, protocol.KindRoomMember, event, mine, text); err != nil {
			return protocol.RoomView{}, err
		}
	}
	return tx.roomView(me.roomID, session, false)
}

// UpdateRoom changes the caller's wake level or context in place (R8).
func (s *Store) UpdateRoom(ctx context.Context, session int64, req protocol.UpdateRoomRequest) (protocol.RoomView, error) {
	var view protocol.RoomView
	err := s.update(ctx, func(tx *Tx) error {
		me, err := tx.seat(session)
		if err != nil {
			return err
		}
		view, err = tx.applyUpdate(session, me, req.Wake, req.Context)
		return err
	})
	return view, err
}

// Room returns the caller's room view; history includes the window's posts.
func (s *Store) Room(ctx context.Context, session int64, history bool) (protocol.RoomView, error) {
	var view protocol.RoomView
	err := s.update(ctx, func(tx *Tx) error {
		me, err := tx.seat(session)
		if err != nil {
			return err
		}
		view, err = tx.roomView(me.roomID, session, history)
		return err
	})
	return view, err
}

// LeaveRoom takes the caller out of its room and discards its unread room
// rows. It returns the room's name, or "" if the caller sat in none.
func (s *Store) LeaveRoom(ctx context.Context, session int64) (string, error) {
	var left string
	err := s.update(ctx, func(tx *Tx) error {
		me, err := tx.seat(session)
		if errors.Is(err, ErrNotInRoom) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM inbox WHERE session_id = ? AND room_meta IS NOT NULL", session); err != nil {
			return err
		}
		if err := tx.leaveRoom(session, protocol.LeaveLeft); err != nil {
			return err
		}
		left = me.roomName
		return tx.bump(session)
	})
	return left, err
}

// leaveRoom is the one path that removes a seat (R10). It tells the remaining
// members and closes the room when none is left. It does nothing for a session
// without a seat.
func (tx *Tx) leaveRoom(session int64, why string) error {
	var roomID int64
	var roomName, account string
	err := tx.QueryRowContext(tx.ctx, `
SELECT st.room_id, r.name, a.name FROM seats st
JOIN rooms r ON r.id = st.room_id JOIN accounts a ON a.id = st.account_id
WHERE st.session_id = ?`, session).Scan(&roomID, &roomName, &account)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	ms, err := tx.members(roomID, session)
	if err != nil {
		return err
	}
	var leaver *protocol.Member
	for _, m := range ms {
		if m.session == session {
			leaver = memberOf(m)
		}
	}
	if _, err := tx.ExecContext(tx.ctx, "DELETE FROM seats WHERE session_id = ?", session); err != nil {
		return err
	}
	if len(ms) <= 1 {
		var held sql.NullInt64
		if err := tx.QueryRowContext(tx.ctx, "SELECT held_for FROM rooms WHERE id = ?", roomID).Scan(&held); err != nil {
			return err
		}
		if held.Valid {
			tx.afterCommit = append(tx.afterCommit, func() {
				tx.log.Info("room left", "room", roomName, "account", account, "session", session, "reason", why)
				tx.log.Info("room kept", "room", roomName, "held_for", held.Int64)
			})
			return nil
		}
		if _, err := tx.ExecContext(tx.ctx, "DELETE FROM rooms WHERE id = ?", roomID); err != nil {
			return err
		}
		tx.removeRoomDir(roomID)
		tx.afterCommit = append(tx.afterCommit, func() {
			tx.log.Info("room left", "room", roomName, "account", account, "session", session, "reason", why)
			tx.log.Info("room closed", "room", roomName)
		})
		return nil
	}
	var text string
	switch why {
	case protocol.LeaveLeft:
		text = account + " left the room"
	case protocol.LeaveEnded:
		text = account + "'s session ended"
	case protocol.LeaveLost:
		text = account + " lost its connection"
	case protocol.LeaveRemoved:
		text = account + "'s account was removed by the hostmaster"
	default:
		text = account + " left the room"
	}
	tx.afterCommit = append(tx.afterCommit, func() {
		tx.log.Info("room left", "room", roomName, "account", account, "session", session, "reason", why)
	})
	return tx.announce(roomID, session, protocol.KindRoomLeft, why, leaver, text)
}

// holdRoom keeps the room that old sits in alone open for new, the session
// that is taking old's name over: the name takeover ends old, and without the
// hold its room would close with its posts and attachments before new could
// rejoin. It does nothing when old sits in no room or shares it.
func (tx *Tx) holdRoom(old, new int64) error {
	_, err := tx.ExecContext(tx.ctx, `UPDATE rooms SET held_for = ?
WHERE id = (SELECT room_id FROM seats WHERE session_id = ?)
  AND (SELECT COUNT(*) FROM seats st WHERE st.room_id = rooms.id) = 1`, new, old)
	return err
}

// keptRooms lists, by name, the rooms kept open for session.
func (tx *Tx) keptRooms(session int64) ([]string, error) {
	rows, err := tx.QueryContext(tx.ctx, "SELECT name FROM rooms WHERE held_for = ? ORDER BY name_key", session)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// closeHeldRooms ends the holds of a session that is ending: a kept room
// nobody sits in closes, one where other accounts sit becomes an ordinary
// room (it closes when its last member leaves).
func (tx *Tx) closeHeldRooms(session int64) error {
	rows, err := tx.QueryContext(tx.ctx, "SELECT id, name FROM rooms WHERE held_for = ? AND id NOT IN (SELECT room_id FROM seats)", session)
	if err != nil {
		return err
	}
	type room struct {
		id   int64
		name string
	}
	var rs []room
	for rows.Next() {
		var r room
		if err := rows.Scan(&r.id, &r.name); err != nil {
			rows.Close()
			return err
		}
		rs = append(rs, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range rs {
		if _, err := tx.ExecContext(tx.ctx, "DELETE FROM rooms WHERE id = ?", r.id); err != nil {
			return err
		}
		tx.removeRoomDir(r.id)
		name := r.name
		tx.afterCommit = append(tx.afterCommit, func() { tx.log.Info("room closed", "room", name) })
	}
	_, err = tx.ExecContext(tx.ctx, "UPDATE rooms SET held_for = NULL WHERE held_for = ?", session)
	return err
}

// removeRoomDir queues the removal of a closed room's attachment directory.
func (tx *Tx) removeRoomDir(roomID int64) {
	dir := tx.attachDir
	if dir == "" {
		return
	}
	path := filepath.Join(dir, strconv.FormatInt(roomID, 10))
	tx.afterCommit = append(tx.afterCommit, func() { os.RemoveAll(path) })
}

// Post adds a post to the caller's room and fans it out (R4).
func (s *Store) Post(ctx context.Context, session int64, req protocol.PostRequest) (int64, error) {
	var id int64
	err := s.update(ctx, func(tx *Tx) error {
		me, err := tx.seat(session)
		if err != nil {
			return err
		}
		id, err = tx.insertPost(session, me, req, nil)
		return err
	})
	return id, err
}

// insertPost validates and stores a post, trims the window, and fans it out to
// every other seat with the per-recipient wake flag (R4, R5). att is the
// post's attachment (nil for none).
func (tx *Tx) insertPost(session int64, me seatInfo, req protocol.PostRequest, att *protocol.Attachment) (int64, error) {
	if err := validatePost(req); err != nil {
		return 0, err
	}
	moderator := req.Moderator || req.Topic
	ms, err := tx.members(me.roomID, session)
	if err != nil {
		return 0, err
	}
	to, toKeys, err := resolveTo(ms, me.account, req.To)
	if err != nil {
		return 0, err
	}
	toJSON := "[]"
	if len(to) > 0 {
		b, _ := json.Marshal(to)
		toJSON = string(b)
	}
	var ptrJSON *string
	if req.Pointer != nil {
		b, _ := json.Marshal(req.Pointer)
		p := string(b)
		ptrJSON = &p
	}
	var attID any
	if att != nil {
		attID = att.ID
	}
	res, err := tx.ExecContext(tx.ctx, `INSERT INTO room_posts(room_id, from_account, kind, to_json, moderator, topic,
  pointer_json, attachment_id, text, at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		me.roomID, me.account, req.Kind, toJSON, b2i(moderator), b2i(req.Topic), ptrJSON, attID, req.Text, tx.now)
	if err != nil {
		return 0, err
	}
	postID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if req.Topic {
		if _, err := tx.ExecContext(tx.ctx, "UPDATE rooms SET topic_text = ?, topic_account = ?, topic_at = ? WHERE id = ?",
			req.Text, me.account, tx.now, me.roomID); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(tx.ctx, `DELETE FROM room_posts WHERE room_id = ? AND id NOT IN
  (SELECT id FROM room_posts WHERE room_id = ? ORDER BY id DESC LIMIT ?)`,
		me.roomID, me.roomID, protocol.RoomKeepPosts); err != nil {
		return 0, err
	}
	for _, m := range ms {
		if m.session == session {
			continue
		}
		meta := &protocol.RoomMeta{
			Room: me.roomName, PostID: postID, PostKind: req.Kind, To: to, Moderator: moderator,
			Topic: req.Topic, Pointer: req.Pointer, Attachment: att,
			Wake: wakes(m.Wake, protocol.NameKey(m.Account), toKeys, moderator, req.Kind, len(to)),
		}
		acct := me.account
		if err := tx.enqueue(m.session, nil, &acct, protocol.KindRoomPost, req.Text, false, meta); err != nil {
			return 0, err
		}
	}
	return postID, nil
}

// validatePost runs the checks that need only the request (R4), so an upload
// can fail them before its file is read.
func validatePost(req protocol.PostRequest) error {
	if !protocol.ValidPostKind(req.Kind) {
		return badRequest("kind must be request, answer or info")
	}
	if req.Text == "" {
		return ErrEmpty
	}
	if len(req.Text) > protocol.MaxMessageBytes {
		return errTooLarge()
	}
	if req.Topic && req.Kind != protocol.PostKindInfo {
		return badRequest("a topic post must have kind info")
	}
	if p := req.Pointer; p != nil {
		if p.Repo == "" && p.Commit == "" && p.Path == "" {
			return badRequest("a pointer needs at least one of repo, commit and path")
		}
		if len(p.Repo) > protocol.MaxPointerField || len(p.Commit) > protocol.MaxPointerField || len(p.Path) > protocol.MaxPointerField {
			return badRequest(fmt.Sprintf("a pointer field exceeds the limit of %d bytes", protocol.MaxPointerField))
		}
	}
	return nil
}

// resolveTo resolves `to` against the members by key and returns the
// members' spellings, deduplicated, with the set of their keys.
func resolveTo(ms []memberRow, self string, names []string) ([]string, map[string]bool, error) {
	byKey := map[string]string{}
	for _, m := range ms {
		byKey[protocol.NameKey(m.Account)] = m.Account
	}
	selfKey := protocol.NameKey(self)
	var to []string
	toKeys := map[string]bool{}
	for _, n := range names {
		k := protocol.NameKey(n)
		if k == selfKey {
			return nil, nil, badRequest("you cannot address yourself")
		}
		canon, ok := byKey[k]
		if !ok {
			return nil, nil, errNotMember(n)
		}
		if toKeys[k] {
			continue
		}
		toKeys[k] = true
		to = append(to, canon)
	}
	return to, toKeys, nil
}

// wakes is the per-recipient wake rule (R5).
func wakes(level, key string, to map[string]bool, moderator bool, kind string, nTo int) bool {
	if to[key] {
		return true
	}
	switch level {
	case protocol.WakeAll:
		return true
	case protocol.WakeNormal:
		return moderator || (kind == protocol.PostKindRequest && nTo == 0)
	}
	return false
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
