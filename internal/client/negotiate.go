package client

import (
	"context"
	"fmt"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

// DeclareTag is the feature tag of the declaration route. It is never a member
// of protocol.Features and never crosses the wire: it lets a caller recognise
// that a code-less 404/405 came from that route (a broker from before
// capability negotiation).
const DeclareTag = "negotiation"

// MissingFeatureError reports that the broker lacks a feature. Status is the
// HTTP status of a code-less 404/405 answer, or 0 when the caller refused
// locally without sending a request. Feature is "" for a baseline route.
type MissingFeatureError struct {
	Broker  string
	Feature string
	Status  int
}

func (e *MissingFeatureError) Error() string {
	if e.Feature == "" {
		return fmt.Sprintf("broker %s lacks a route this agent-bus needs", e.Broker)
	}
	return fmt.Sprintf("broker %s does not support the %q feature", e.Broker, e.Feature)
}

// Is never matches ErrUnauthorized, so no session-drop path runs for it.
func (e *MissingFeatureError) Is(target error) bool { return false }

// Version returns the build version this client states when it opens a
// session.
func (c *Client) Version() string { return c.version }

// checkBuild bounds what the broker sent about itself.
func (c *Client) checkBuild(version string, features []string) error {
	if !protocol.ValidVersion(version) {
		return fmt.Errorf("broker %s: bad response: malformed broker version", c.base)
	}
	if !protocol.ValidFeatures(features) {
		return fmt.Errorf("broker %s: bad response: malformed feature list", c.base)
	}
	return nil
}

// OpenSession opens a session under the client's account credential, stating
// the client's build version, and returns the broker's whole answer.
func (c *Client) OpenSession(ctx context.Context) (protocol.CreateSessionResponse, error) {
	var out protocol.CreateSessionResponse
	if err := c.do(ctx, "", c.cred, "POST", "/v1/sessions", protocol.CreateSessionRequest{Version: c.version}, &out, callTimeout); err != nil {
		return protocol.CreateSessionResponse{}, err
	}
	if err := c.checkBuild(out.BrokerVersion, out.Features); err != nil {
		return protocol.CreateSessionResponse{}, err
	}
	return out, nil
}

// DeclareFeatures is the second negotiation step. A refusal is an *APIError
// with code upgrade_required (and Missing), after which the broker has deleted
// the session.
func (c *Client) DeclareFeatures(ctx context.Context, token string, req protocol.FeaturesRequest) (protocol.FeaturesResponse, error) {
	var out protocol.FeaturesResponse
	if err := c.do(ctx, DeclareTag, token, "POST", "/v1/sessions/self/features", req, &out, callTimeout); err != nil {
		return protocol.FeaturesResponse{}, err
	}
	if err := c.checkBuild(out.BrokerVersion, out.Features); err != nil {
		return protocol.FeaturesResponse{}, err
	}
	return out, nil
}
