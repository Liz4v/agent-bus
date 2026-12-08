package broker

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

// Attachment errors.
var (
	ErrNoSuchAttachment = newErr(http.StatusNotFound, protocol.CodeNoSuchAttachment, "no such attachment")
	ErrAttachmentGone   = newErr(http.StatusGone, protocol.CodeAttachmentGone, "that attachment is no longer kept by the room")
	ErrUploadsDisabled  = newErr(http.StatusServiceUnavailable, protocol.CodeUnavailable, "this broker has no attachment storage configured")
)

func errFileTooLarge(max int64) *Error {
	return newErr(http.StatusRequestEntityTooLarge, protocol.CodeTooLarge,
		fmt.Sprintf("the attachment exceeds the limit of %d bytes", max))
}

var mediaTypeRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9!#$&^_.+-]*/[A-Za-z0-9][A-Za-z0-9!#$&^_.+-]*$`)

// sanitizeMediaType returns s when it is a plain type/subtype label of at most
// MaxMediaType bytes, and application/octet-stream otherwise (R12).
func sanitizeMediaType(s string) string {
	if len(s) > protocol.MaxMediaType || !mediaTypeRE.MatchString(s) {
		return "application/octet-stream"
	}
	return s
}

// validAttachmentName reports whether s is valid UTF-8 without control
// characters, 1 to MaxAttachmentName bytes.
func validAttachmentName(s string) bool {
	if s == "" || len(s) > protocol.MaxAttachmentName || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// receiveFile streams r into a new 0600 file under <dir>/tmp, hashing as it
// goes. More than max bytes gives too_large and removes the file.
func receiveFile(r io.Reader, dir string, max int64) (tmpPath string, size int64, sha string, err error) {
	tmpDir := filepath.Join(dir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o700); err != nil {
		return "", 0, "", err
	}
	f, err := os.CreateTemp(tmpDir, "up-")
	if err != nil {
		return "", 0, "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, max+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > max {
		err = errFileTooLarge(max)
	}
	if err != nil {
		os.Remove(f.Name())
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			err = errFileTooLarge(max)
		}
		return "", 0, "", err
	}
	return f.Name(), n, hex.EncodeToString(h.Sum(nil)), nil
}

// CheckPost fails fast, before an upload's file is read, with the seat errors
// and every post check that does not depend on the file. AttachPost checks
// again, since the members may change while the file streams.
func (s *Store) CheckPost(ctx context.Context, session int64, req protocol.PostRequest) error {
	if err := validatePost(req); err != nil {
		return err
	}
	return s.update(ctx, func(tx *Tx) error {
		me, err := tx.seat(session)
		if err != nil {
			return err
		}
		ms, err := tx.members(me.roomID, session)
		if err != nil {
			return err
		}
		_, _, err = resolveTo(ms, me.account, req.To)
		return err
	})
}

// AttachPost stores an uploaded file (already at tmpPath) and its post in one
// transaction (R12). tmpPath is consumed: it is renamed into place or removed.
// It returns the post ID and the attachment ID.
func (s *Store) AttachPost(ctx context.Context, session int64, req protocol.PostRequest, tmpPath, name, mediaType string, size int64, sha string) (int64, int64, error) {
	if s.attachDir == "" {
		os.Remove(tmpPath)
		return 0, 0, ErrUploadsDisabled
	}
	if !validAttachmentName(name) {
		os.Remove(tmpPath)
		return 0, 0, badRequest("the attachment name must be 1 to 255 bytes of UTF-8 without control characters")
	}
	mediaType = sanitizeMediaType(mediaType)
	var postID, attID int64
	err := s.update(ctx, func(tx *Tx) error {
		// Whatever happens, no file is left behind unless the commit succeeds.
		final := ""
		tx.onRollback = append(tx.onRollback, func() {
			os.Remove(tmpPath)
			if final != "" {
				os.Remove(final)
			}
		})
		me, err := tx.seat(session)
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO room_attachments(room_id, name, media_type, size, sha256, from_account, at, kept)
VALUES(?,?,?,?,?,?,?,1)`, me.roomID, name, mediaType, size, sha, me.account, tx.now)
		if err != nil {
			return err
		}
		if attID, err = res.LastInsertId(); err != nil {
			return err
		}
		roomDir := filepath.Join(tx.attachDir, strconv.FormatInt(me.roomID, 10))
		if err := os.MkdirAll(roomDir, 0o700); err != nil {
			return err
		}
		final = filepath.Join(roomDir, strconv.FormatInt(attID, 10))
		if err := os.Rename(tmpPath, final); err != nil {
			final = ""
			return err
		}
		att := &protocol.Attachment{ID: attID, Name: name, MediaType: mediaType, Size: size, SHA256: sha, Account: me.account, At: tx.now}
		if postID, err = tx.insertPost(session, me, req, att); err != nil {
			return err
		}
		// Prune to the newest RoomKeepAttachments; a pruned row stays as a
		// tombstone (kept = 0).
		rows, err := tx.QueryContext(ctx, `SELECT id FROM room_attachments WHERE room_id = ? AND kept = 1
ORDER BY id DESC LIMIT -1 OFFSET ?`, me.roomID, protocol.RoomKeepAttachments)
		if err != nil {
			return err
		}
		var pruned []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			pruned = append(pruned, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range pruned {
			if _, err := tx.ExecContext(ctx, "UPDATE room_attachments SET kept = 0 WHERE id = ?", id); err != nil {
				return err
			}
			path := filepath.Join(roomDir, strconv.FormatInt(id, 10))
			room, aid := me.roomName, id
			tx.afterCommit = append(tx.afterCommit, func() {
				os.Remove(path)
				tx.log.Info("attachment pruned", "room", room, "attachment", aid)
			})
		}
		room, account, aid, sz := me.roomName, me.account, attID, size
		tx.afterCommit = append(tx.afterCommit, func() {
			tx.log.Info("attachment stored", "room", room, "account", account, "attachment", aid, "size", sz)
		})
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return postID, attID, nil
}

// OpenAttachment opens an attachment of the caller's room (R12). The caller
// closes the file.
func (s *Store) OpenAttachment(ctx context.Context, session int64, id int64) (protocol.Attachment, *os.File, error) {
	var att protocol.Attachment
	var f *os.File
	err := s.update(ctx, func(tx *Tx) error {
		me, err := tx.seat(session)
		if errors.Is(err, ErrNotInRoom) {
			return ErrNoSuchAttachment
		}
		if err != nil {
			return err
		}
		var roomID, kept int64
		err = tx.QueryRowContext(ctx,
			"SELECT room_id, name, media_type, size, sha256, from_account, at, kept FROM room_attachments WHERE id = ?", id).
			Scan(&roomID, &att.Name, &att.MediaType, &att.Size, &att.SHA256, &att.Account, &att.At, &kept)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && roomID != me.roomID) {
			return ErrNoSuchAttachment
		}
		if err != nil {
			return err
		}
		att.ID = id
		if kept == 0 || s.attachDir == "" {
			return ErrAttachmentGone
		}
		f, err = os.Open(filepath.Join(s.attachDir, strconv.FormatInt(roomID, 10), strconv.FormatInt(id, 10)))
		if errors.Is(err, os.ErrNotExist) {
			return ErrAttachmentGone
		}
		return err
	})
	if err != nil {
		return protocol.Attachment{}, nil, err
	}
	return att, f, nil
}

// CleanAttachments is the startup cleanup (R12): close rooms without seats
// (except one kept for a session that still exists),
// then remove temp files, directories of vanished rooms and files that are not
// the id of a kept attachment of their room.
func (s *Store) CleanAttachments(ctx context.Context) error {
	err := s.update(ctx, func(tx *Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM rooms WHERE id NOT IN (SELECT room_id FROM seats)
  AND (held_for IS NULL OR held_for NOT IN (SELECT id FROM sessions))`)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			tx.afterCommit = append(tx.afterCommit, func() { tx.log.Info("rooms without seats closed", "count", n) })
		}
		return nil
	})
	if err != nil {
		return err
	}
	if s.attachDir == "" {
		return nil
	}
	if err := os.RemoveAll(filepath.Join(s.attachDir, "tmp")); err != nil {
		return err
	}
	entries, err := os.ReadDir(s.attachDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		roomID, perr := strconv.ParseInt(e.Name(), 10, 64)
		if perr != nil || !e.IsDir() {
			continue
		}
		dir := filepath.Join(s.attachDir, e.Name())
		var one int
		err := s.db.QueryRowContext(ctx, "SELECT 1 FROM rooms WHERE id = ?", roomID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			if err := os.RemoveAll(dir); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		keep := map[string]bool{}
		rows, err := s.db.QueryContext(ctx, "SELECT id FROM room_attachments WHERE room_id = ? AND kept = 1", roomID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			keep[strconv.FormatInt(id, 10)] = true
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		files, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, f := range files {
			if !keep[f.Name()] {
				if err := os.RemoveAll(filepath.Join(dir, f.Name())); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
