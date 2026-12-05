package client

import (
	"context"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

// Register asks the broker for an account called name. claimCode is set only
// when claiming or recovering the hostmaster account; invite only when the
// hostmaster issued one for name. It needs no authentication; a refusal is an
// *APIError with code registration_refused.
func (c *Client) Register(ctx context.Context, name, claimCode, invite string) (protocol.RegisterResponse, error) {
	var out protocol.RegisterResponse
	err := c.do(ctx, "", "", "POST", "/v1/register", protocol.RegisterRequest{Name: name, ClaimCode: claimCode, Invite: invite}, &out, callTimeout)
	return out, err
}

// AccountStatus reports the state of the client's own account, authenticated
// by its credential.
func (c *Client) AccountStatus(ctx context.Context) (protocol.AccountResponse, error) {
	var out protocol.AccountResponse
	if err := c.do(ctx, "", c.cred, "GET", "/v1/account", nil, &out, callTimeout); err != nil {
		return out, err
	}
	return out, c.checkBuild(out.BrokerVersion, out.Features)
}

// The admin methods below take a bearer: a hostmaster session token or the
// hostmaster's account credential (the latter needs a broker with the
// "invites" feature).

// ListAccounts lists the live accounts, the outstanding invites and the limits.
func (c *Client) ListAccounts(ctx context.Context, bearer string) (protocol.ListAccountsResponse, error) {
	var out protocol.ListAccountsResponse
	err := c.do(ctx, "", bearer, "GET", "/v1/admin/accounts", nil, &out, callTimeout)
	return out, err
}

// Approve activates the pending account called name.
func (c *Client) Approve(ctx context.Context, bearer, name string) (protocol.ApproveResponse, error) {
	var out protocol.ApproveResponse
	err := c.do(ctx, "", bearer, "POST", "/v1/admin/approve", protocol.AdminNameRequest{Name: name}, &out, callTimeout)
	return out, err
}

// Reject rejects the pending account called name, or cancels the outstanding
// invite for it when no account has that name. An old broker answers 204 with
// no body; that reads as {name, rejected}.
func (c *Client) Reject(ctx context.Context, bearer, name string) (protocol.RejectResponse, error) {
	var out protocol.RejectResponse
	if err := c.do(ctx, "", bearer, "POST", "/v1/admin/reject", protocol.AdminNameRequest{Name: name}, &out, callTimeout); err != nil {
		return protocol.RejectResponse{}, err
	}
	if out.Status == "" {
		out.Name, out.Status = name, protocol.AccountRejected
	}
	return out, nil
}

// CreateInvite creates (or replaces) the invite for name and returns its code,
// which the broker shows only once.
func (c *Client) CreateInvite(ctx context.Context, bearer, name string) (protocol.InviteResponse, error) {
	var out protocol.InviteResponse
	err := c.do(ctx, "", bearer, "POST", "/v1/admin/invite", protocol.InviteRequest{Name: name}, &out, callTimeout)
	return out, err
}

// Remove removes the active account called name and ends its sessions.
func (c *Client) Remove(ctx context.Context, bearer, name string) error {
	return c.do(ctx, "", bearer, "POST", "/v1/admin/remove", protocol.AdminNameRequest{Name: name}, nil, callTimeout)
}

// SetMaxAccounts sets the active-account cap.
func (c *Client) SetMaxAccounts(ctx context.Context, bearer string, max int) (protocol.MaxAccountsResponse, error) {
	var out protocol.MaxAccountsResponse
	err := c.do(ctx, "", bearer, "POST", "/v1/admin/max-accounts", protocol.MaxAccountsRequest{Max: max}, &out, callTimeout)
	return out, err
}

// SetAdminSubscription turns registration notifications for this session on
// or off and returns the current pending count.
func (c *Client) SetAdminSubscription(ctx context.Context, token string, on bool) (protocol.SubscribeResponse, error) {
	var out protocol.SubscribeResponse
	err := c.do(ctx, "", token, "POST", "/v1/admin/subscribe", protocol.SubscribeRequest{Subscribed: on}, &out, callTimeout)
	return out, err
}
