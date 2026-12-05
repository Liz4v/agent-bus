package broker

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Liz4v/agent-bus/internal/protocol"
	"github.com/Liz4v/agent-bus/internal/secret"
)

// ErrInviteLimit is returned when InviteLimit unexpired invites are
// outstanding.
var ErrInviteLimit = newErr(http.StatusConflict, protocol.CodeInviteLimit,
	"too many invites are outstanding; cancel one or wait for one to expire")

// CreateInvite creates an invite for name, or replaces the unexpired one for
// that name, and returns its code once; only a hash is stored. replaced is
// true when an unexpired invite was overwritten. A name that already belongs
// to an account is refused.
func (s *Store) CreateInvite(ctx context.Context, name string) (resp protocol.InviteResponse, replaced bool, err error) {
	if !protocol.ValidName(name) {
		return resp, false, newErr(http.StatusBadRequest, protocol.CodeBadRequest, "invalid name")
	}
	// Expiry commits on its own, so it sticks even when the request is refused.
	if err := s.ExpirePending(ctx); err != nil {
		return resp, false, err
	}
	key := protocol.NameKey(name)
	err = s.update(ctx, func(tx *Tx) error {
		resp, replaced = protocol.InviteResponse{}, false
		if err := tx.expirePending(); err != nil {
			return err
		}
		if err := tx.expireInvites(); err != nil {
			return err
		}
		var one int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM accounts WHERE name_key = ?", key).Scan(&one)
		if err == nil {
			return errWrongState("an account named " + strconv.Quote(name) + " exists")
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var others int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM invites WHERE name_key <> ? AND expires_at > ?",
			key, tx.now).Scan(&others); err != nil {
			return err
		}
		if others >= protocol.InviteLimit {
			return ErrInviteLimit
		}
		err = tx.QueryRowContext(ctx, "SELECT 1 FROM invites WHERE name_key = ?", key).Scan(&one)
		switch {
		case err == nil:
			replaced = true
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		code := secret.NewToken()
		exp := time.Unix(tx.now, 0).Add(protocol.InviteExpiry).Unix()
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO invites(name_key, name, code_hash, created_at, expires_at) VALUES(?,?,?,?,?)
			 ON CONFLICT(name_key) DO UPDATE SET name = excluded.name, code_hash = excluded.code_hash,
			   created_at = excluded.created_at, expires_at = excluded.expires_at`,
			key, name, secret.Hash(code), tx.now, exp); err != nil {
			return err
		}
		resp = protocol.InviteResponse{Name: name, Code: code, ExpiresAt: exp}
		return nil
	})
	if err != nil {
		return protocol.InviteResponse{}, false, err
	}
	return resp, replaced, nil
}

// inviteFor returns the unexpired invite for a name key.
func (tx *Tx) inviteFor(key string) (name string, codeHash []byte, ok bool, err error) {
	err = tx.QueryRowContext(tx.ctx, "SELECT name, code_hash FROM invites WHERE name_key = ? AND expires_at > ?",
		key, tx.now).Scan(&name, &codeHash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, false, nil
	}
	if err != nil {
		return "", nil, false, err
	}
	return name, codeHash, true, nil
}

// deleteInvite removes the invite for a name key.
func (tx *Tx) deleteInvite(key string) error {
	_, err := tx.ExecContext(tx.ctx, "DELETE FROM invites WHERE name_key = ?", key)
	return err
}

// expireInvites deletes invites past their expiry.
func (tx *Tx) expireInvites() error {
	_, err := tx.ExecContext(tx.ctx, "DELETE FROM invites WHERE expires_at <= ?", tx.now)
	return err
}

// ExpireInvites is the sweeper entry point for invite expiry.
func (s *Store) ExpireInvites(ctx context.Context) error {
	return s.update(ctx, func(tx *Tx) error { return tx.expireInvites() })
}

// listInvites returns the unexpired invites by name (never their codes).
func (tx *Tx) listInvites() ([]protocol.InviteInfo, error) {
	rows, err := tx.QueryContext(tx.ctx,
		"SELECT name, created_at, expires_at FROM invites WHERE expires_at > ? ORDER BY name_key", tx.now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []protocol.InviteInfo{}
	for rows.Next() {
		var i protocol.InviteInfo
		if err := rows.Scan(&i.Name, &i.CreatedAt, &i.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
