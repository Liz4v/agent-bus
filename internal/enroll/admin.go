package enroll

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/client"
	"github.com/Liz4v/agent-bus/internal/protocol"
)

// adminSession is what the admin flows share: the pinned client that carries
// the hostmaster credential, and the broker file it came from. No broker
// session is opened, so the hostmaster's agent session is never touched.
type adminSession struct {
	url  string
	file brokerfile.File
	c    *client.Client
}

// adminClient gates every admin flow: a terminal, a pinned broker file with a
// credential, an active hostmaster account, and a broker new enough to accept
// the credential on the admin routes (it lists the "invites" feature).
func (e *Env) adminClient(ctx context.Context, rawURL string) (*adminSession, error) {
	if err := e.requireTTY("admin"); err != nil {
		return nil, err
	}
	url, err := brokerfile.NormalizeURL(rawURL)
	if err != nil {
		return nil, err
	}
	f, err := brokerfile.Load(e.ConfigDir, url)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, fmt.Errorf("broker %s is not set up here: run `agent-bus claim --broker %s --name NAME` first", url, url)
	case err != nil:
		return nil, err
	}
	f.URL = url
	if f.Fingerprint == "" {
		return nil, fmt.Errorf("broker %s is not pinned: run `agent-bus pin --broker %s` first", url, url)
	}
	if f.Credential == "" {
		return nil, fmt.Errorf("broker %s is pinned but there is no account yet: run `agent-bus claim --broker %s --name NAME` first", url, url)
	}
	c, err := e.newClient(client.Config{BaseURL: url, Pin: f.Fingerprint, Credential: f.Credential})
	if err != nil {
		return nil, err
	}
	st, err := c.AccountStatus(ctx)
	if err != nil {
		var ae *client.APIError
		if errors.As(err, &ae) && ae.Status == 401 {
			return nil, fmt.Errorf("the broker %s does not recognise the stored credential for %q (a retired account is forgotten after a week); a person must register again", url, f.Account)
		}
		return nil, e.adminErr(url, err)
	}
	switch st.Status {
	case protocol.AccountActive:
	case protocol.AccountPending:
		return nil, fmt.Errorf("the account %s on %s is still waiting for the hostmaster's approval", st.Name, url)
	default:
		return nil, fmt.Errorf("the account %s on %s can no longer be used (%s); a person must register again", st.Name, url, st.Status)
	}
	if !st.Hostmaster {
		return nil, fmt.Errorf("the account %s is not the hostmaster of %s", st.Name, url)
	}
	if st.BrokerVersion == "" || !hasFeature(st.Features, protocol.FeatureInvites) {
		return nil, fmt.Errorf("the broker at %s is too old for `agent-bus admin`: upgrade the broker first", url)
	}
	return &adminSession{url: url, file: f, c: c}, nil
}

func hasFeature(have []string, want string) bool {
	return len(protocol.Missing(have, []string{want})) == 0
}

// adminErr adds the pin advice to a pin failure; other errors pass through.
func (e *Env) adminErr(url string, err error) error {
	var pe *client.PinError
	if errors.As(err, &pe) {
		return fmt.Errorf("%w; run `agent-bus unpin --broker %s` only if you know the broker's key changed", pe, url)
	}
	return err
}

func (a *adminSession) bearer() string { return a.file.Credential }

func localTime(unix int64) string { return time.Unix(unix, 0).Local().Format(time.RFC3339) }

// apiMsg returns the broker's message for a typed error, or the error text.
func apiMsg(err error) (code, msg string) {
	var ae *client.APIError
	if errors.As(err, &ae) {
		return ae.Code, ae.Message
	}
	return "", err.Error()
}

// AdminList prints the accounts, the outstanding invites and the limits.
func (e *Env) AdminList(ctx context.Context, rawURL string) error {
	a, err := e.adminClient(ctx, rawURL)
	if err != nil {
		return err
	}
	l, err := a.c.ListAccounts(ctx, a.bearer())
	if err != nil {
		return e.adminErr(a.url, err)
	}
	e.printf("Accounts on %s:\n", a.url)
	for _, ac := range l.Accounts {
		role := ""
		if ac.Hostmaster {
			role = ", hostmaster"
		}
		exp := ""
		if ac.ExpiresAt != nil {
			exp = ", request expires " + localTime(*ac.ExpiresAt)
		}
		e.printf("  %s: %s%s, created %s%s\n", ac.Name, ac.Status, role, localTime(ac.CreatedAt), exp)
	}
	if len(l.Invites) > 0 {
		e.printf("Invites:\n")
		for _, inv := range l.Invites {
			e.printf("  %s: expires %s\n", inv.Name, localTime(inv.ExpiresAt))
		}
	}
	e.printf("active %d of %d, pending %d (limit %d without an invite), invites %d of %d\n",
		l.Active, l.MaxAccounts, l.Pending, l.PendingLimit, len(l.Invites), l.InviteLimit)
	return nil
}

// AdminApprove approves one pending account.
func (e *Env) AdminApprove(ctx context.Context, rawURL, name string) error {
	a, err := e.adminClient(ctx, rawURL)
	if err != nil {
		return err
	}
	res, err := a.c.Approve(ctx, a.bearer(), name)
	if err != nil {
		code, msg := apiMsg(err)
		switch code {
		case protocol.CodeAccountLimit:
			max := ""
			if l, lerr := a.c.ListAccounts(ctx, a.bearer()); lerr == nil {
				max = fmt.Sprintf(" of %d", l.MaxAccounts)
			}
			return fmt.Errorf("the broker is at its limit%s active accounts: raise it with `agent-bus admin max N --broker %s`, then approve again", max, a.url)
		case protocol.CodeWrongState, protocol.CodeNoSuchAccount:
			return fmt.Errorf("cannot approve %s: %s", name, msg)
		}
		return e.adminErr(a.url, err)
	}
	e.printf("Approved %s.\n", res.Name)
	return nil
}

// AdminReject rejects a pending request, or cancels an outstanding invite,
// after the human types yes.
func (e *Env) AdminReject(ctx context.Context, rawURL, name string) error {
	a, err := e.adminClient(ctx, rawURL)
	if err != nil {
		return err
	}
	ok, err := e.confirm(fmt.Sprintf("Reject the request (or cancel the invite) for %s?", name))
	if err != nil {
		return err
	}
	if !ok {
		return ErrDeclined
	}
	res, err := a.c.Reject(ctx, a.bearer(), name)
	if err != nil {
		code, msg := apiMsg(err)
		if code == protocol.CodeWrongState || code == protocol.CodeNoSuchAccount {
			return fmt.Errorf("cannot reject %s: %s", name, msg)
		}
		return e.adminErr(a.url, err)
	}
	if res.Status == protocol.InviteCancelled {
		e.printf("Cancelled the invite for %s.\n", res.Name)
	} else {
		e.printf("Rejected %s.\n", res.Name)
	}
	return nil
}

// AdminRemove removes an active account after the human types yes.
func (e *Env) AdminRemove(ctx context.Context, rawURL, name string) error {
	a, err := e.adminClient(ctx, rawURL)
	if err != nil {
		return err
	}
	ok, err := e.confirm(fmt.Sprintf("Remove the account %s and end its sessions? This cannot be undone.", name))
	if err != nil {
		return err
	}
	if !ok {
		return ErrDeclined
	}
	if err := a.c.Remove(ctx, a.bearer(), name); err != nil {
		code, msg := apiMsg(err)
		if code == protocol.CodeWrongState || code == protocol.CodeNoSuchAccount {
			return fmt.Errorf("cannot remove %s: %s", name, msg)
		}
		return e.adminErr(a.url, err)
	}
	e.printf("Removed %s.\n", name)
	return nil
}

// AdminMax sets the active-account limit.
func (e *Env) AdminMax(ctx context.Context, rawURL string, n int) error {
	a, err := e.adminClient(ctx, rawURL)
	if err != nil {
		return err
	}
	res, err := a.c.SetMaxAccounts(ctx, a.bearer(), n)
	if err != nil {
		return e.adminErr(a.url, err)
	}
	e.printf("The limit is now %d active accounts (%d active).\n", res.MaxAccounts, res.Active)
	return nil
}

// AdminInvite creates (or replaces) the invite for name and prints the
// register command to send to the new user. The code is shown once, here.
func (e *Env) AdminInvite(ctx context.Context, rawURL, name string) error {
	if !protocol.ValidName(name) {
		return fmt.Errorf("%q is not a valid account name: use 1 to 64 letters, digits, '.', '_' or '-'", name)
	}
	a, err := e.adminClient(ctx, rawURL)
	if err != nil {
		return err
	}
	inv, err := a.c.CreateInvite(ctx, a.bearer(), name)
	if err != nil {
		code, msg := apiMsg(err)
		switch code {
		case protocol.CodeInviteLimit:
			return fmt.Errorf("%d invites are outstanding: cancel one with `agent-bus admin reject NAME --broker %s` or wait for one to expire", protocol.InviteLimit, a.url)
		case protocol.CodeWrongState:
			return fmt.Errorf("the name %s is already used by an account (active or pending); pick another name", name)
		case protocol.CodeBadRequest:
			return fmt.Errorf("the broker refused the name: %s", msg)
		}
		return e.adminErr(a.url, err)
	}
	e.printf("Invite for %s. Send the command below privately: it works once, until %s. It makes the account active without approval, or a pending request if the broker is at its account limit.\n\n",
		inv.Name, localTime(inv.ExpiresAt))
	e.printf("agent-bus register --broker %s --fingerprint %s --name %s --invite %s\n", a.url, a.file.Fingerprint, inv.Name, inv.Code)
	return nil
}
