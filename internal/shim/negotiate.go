package shim

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Liz4v/agent-bus/internal/client"
	"github.com/Liz4v/agent-bus/internal/protocol"
)

// UpgradeSide says which side must be upgraded.
type UpgradeSide int

const (
	// UpgradeClient: this agent-bus is too old for the broker.
	UpgradeClient UpgradeSide = iota
	// UpgradeBroker: the broker lacks a feature this agent-bus requires.
	UpgradeBroker
)

// UpgradeError is a negotiation refusal, rendered as text for the agent. The
// versions are data from the other side and are always quoted with %q.
type UpgradeError struct {
	Side          UpgradeSide
	Broker        string // broker URL
	ClientVersion string
	BrokerVersion string
	Missing       []string
}

func (e *UpgradeError) Error() string {
	missing := strings.Join(e.Missing, ", ")
	if e.Side == UpgradeBroker {
		return fmt.Sprintf("The broker at %s (version %s) lacks %s, which this agent-bus (version %s) requires. Tell the user: the hostmaster must upgrade the broker.",
			e.Broker, versionText(e.BrokerVersion, "version not reported"), missing, versionText(e.ClientVersion, "a version from before capability negotiation"))
	}
	return fmt.Sprintf("This agent-bus (version %s) is too old for the broker at %s (version %s), which requires: %s. Tell the user: a person must upgrade agent-bus on this host and restart the session.",
		versionText(e.ClientVersion, "a version from before capability negotiation"), e.Broker, versionText(e.BrokerVersion, "version not reported"), missing)
}

// versionText renders a received version quoted, or empty in words.
func versionText(v, empty string) string {
	if v == "" {
		return empty
	}
	return strconv.Quote(v)
}

// sessionEndedNotice is the one-time notice of a session ended by a
// negotiation refusal; the upgrade text itself is in the returned error.
const sessionEndedNotice = "The broker session ended, so your name (if any) and your room seat (if any) were released."

// brokerView is what the shim knows of the broker, kept by Session under s.mu.
type brokerView struct {
	version  string
	features map[string]bool
	// negotiated: step 2 is done or was not needed.
	negotiated bool
	// stale: the broker may have changed since the view was made.
	stale bool
	// mustDeclare: a sync failed since the last declaration, so the stale
	// view always declares again.
	mustDeclare bool
	// noted is the broker version the last successful sync reported.
	noted string
}

func featureSet(fs []string) map[string]bool {
	m := make(map[string]bool, len(fs))
	for _, f := range fs {
		m[f] = true
	}
	return m
}

func featureList(m map[string]bool) []string {
	var out []string
	for f := range m {
		out = append(out, f)
	}
	return out
}

// BrokerVersion returns the broker version of the view, "" for a broker from
// before capability negotiation (or no session).
func (s *Session) BrokerVersion() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view.version
}

// MarkStale makes the next feature gate declare again.
func (s *Session) MarkStale() {
	s.mu.Lock()
	s.view.stale = true
	s.mu.Unlock()
}

// NoteBrokerVersion records the broker version of a successful sync. It only
// sets a flag, and ignores a token that is not the current one.
func (s *Session) NoteBrokerVersion(token, v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token == "" || s.token != token {
		return
	}
	s.view.noted = v
	if v != s.view.version {
		s.view.stale = true
	}
}

// NoteSyncFailure records a failed sync (every broker restart causes one): the
// next feature gate declares again. It only sets flags.
func (s *Session) NoteSyncFailure(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token == "" || s.token != token {
		return
	}
	s.view.stale = true
	s.view.mustDeclare = true
}

func (s *Session) clientRequires() []string {
	if s.requireHook != nil {
		return s.requireHook()
	}
	return protocol.ClientRequires
}

// declare runs step 2 into v. It returns nil when v was updated (including a
// broker from before this change, which gives names-only); an *UpgradeError for
// a 426; any other error unchanged, with v untouched.
func (s *Session) declare(ctx context.Context, tok string, v *brokerView) error {
	own := s.c.Version()
	fr, err := s.c.DeclareFeatures(ctx, tok, protocol.FeaturesRequest{Version: own, Features: protocol.Features})
	if err == nil {
		*v = brokerView{version: fr.BrokerVersion, features: featureSet(fr.Features), negotiated: true, noted: v.noted}
		return nil
	}
	var ae *client.APIError
	if errors.As(err, &ae) && ae.Code == protocol.CodeUpgradeRequired {
		return &UpgradeError{Side: UpgradeClient, Broker: s.c.BaseURL(), ClientVersion: own, BrokerVersion: v.version, Missing: ae.Missing}
	}
	var mf *client.MissingFeatureError
	if errors.As(err, &mf) && mf.Feature == client.DeclareTag {
		*v = brokerView{features: map[string]bool{}, negotiated: true, noted: v.noted}
		return nil
	}
	return err
}

// negotiateLocked builds the view for a session just opened. The caller holds
// the registration mutex and has not stored the token. A nil view with a nil
// error never happens; a non-nil error means the session must not be stored
// (the broker already deleted it, or it is gone).
func (s *Session) negotiateLocked(ctx context.Context, tok string, open protocol.CreateSessionResponse) (brokerView, error) {
	own := s.c.Version()
	v := brokerView{version: open.BrokerVersion, noted: open.BrokerVersion}
	switch {
	case open.BrokerVersion == "":
		v.features, v.negotiated = map[string]bool{}, true
	case protocol.SameBuild(own, open.BrokerVersion):
		v.features, v.negotiated = featureSet(protocol.Features), true
	default:
		v.features = featureSet(open.Features)
		if err := s.declare(ctx, tok, &v); err != nil {
			var ue *UpgradeError
			var ae *client.APIError
			switch {
			case errors.As(err, &ue):
				return v, err
			case errors.Is(err, client.ErrUnauthorized) || (errors.As(err, &ae) && ae.Status == http.StatusUnauthorized):
				return v, err
			}
			// Transport failure or another broker error: keep the session, the
			// name tools need no declaration, and the next gate declares again.
			v.negotiated = false
		}
	}
	if missing := protocol.Missing(featureList(v.features), s.clientRequires()); len(missing) > 0 {
		s.deleteBestEffort(tok)
		return v, &UpgradeError{Side: UpgradeBroker, Broker: s.c.BaseURL(), ClientVersion: own, BrokerVersion: v.version, Missing: missing}
	}
	return v, nil
}

func (s *Session) deleteBestEffort(tok string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.c.DeleteSelf(ctx, tok)
}

// gateOutcome is what RequireFeature decides under the registration mutex; the
// drops happen after the mutex is released.
type gateOutcome struct {
	err        error
	drop401    bool
	dropNotice bool
	deleteSelf bool
}

// RequireFeature is the gate of a feature-dependent tool: it makes sure the
// broker view is current and holds name. It sends nothing for a feature the
// view lacks and returns a *client.MissingFeatureError with Status 0 then.
func (s *Session) RequireFeature(ctx context.Context, tok, name string) error {
	out := s.gate(ctx, tok, name)
	switch {
	case out.drop401:
		s.DropAfter401(ctx, tok, out.err)
	case out.dropNotice:
		if out.deleteSelf {
			s.deleteBestEffort(tok)
		}
		s.DropWithNotice(tok, sessionEndedNotice)
	}
	return out.err
}

func (s *Session) gate(ctx context.Context, tok, name string) gateOutcome {
	s.reg.Lock()
	defer s.reg.Unlock()
	s.mu.Lock()
	if tok == "" || s.token != tok {
		s.mu.Unlock()
		return gateOutcome{err: &client.APIError{Broker: s.c.BaseURL(), Status: http.StatusUnauthorized, Code: protocol.CodeUnauthorized, Message: "the session is no longer current"}}
	}
	v := s.view
	s.mu.Unlock()

	changed := true
	switch {
	case v.negotiated && v.stale && !v.mustDeclare && v.noted == "":
		// The broker went back to a build from before negotiation, and no sync
		// has failed since: names-only, no call needed.
		v = brokerView{features: map[string]bool{}, negotiated: true}
	case !v.negotiated || v.stale || v.mustDeclare:
		if err := s.declare(ctx, tok, &v); err != nil {
			var ue *UpgradeError
			switch {
			case errors.As(err, &ue):
				return gateOutcome{err: err, dropNotice: true}
			case errors.Is(err, client.ErrUnauthorized):
				return gateOutcome{err: err, drop401: true}
			}
			return gateOutcome{err: err}
		}
	default:
		changed = false
	}
	if changed {
		s.mu.Lock()
		s.view = v
		s.mu.Unlock()
	}
	if missing := protocol.Missing(featureList(v.features), s.clientRequires()); len(missing) > 0 {
		return gateOutcome{
			err:        &UpgradeError{Side: UpgradeBroker, Broker: s.c.BaseURL(), ClientVersion: s.c.Version(), BrokerVersion: v.version, Missing: missing},
			dropNotice: true, deleteSelf: true,
		}
	}
	if name != "" && !v.features[name] {
		return gateOutcome{err: &client.MissingFeatureError{Broker: s.c.BaseURL(), Feature: name}}
	}
	return gateOutcome{}
}
