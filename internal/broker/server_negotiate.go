package broker

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

// build is what the broker tells clients about itself. It is replaced as a
// whole by SetBuild, so a handler always sees a consistent set.
type build struct {
	version  string
	features []string
	requires []string
}

// SetBuild sets the broker's build version and required client features. An
// empty version becomes "dev", so a broker of this build never answers an
// empty broker_version (that is what a broker from before negotiation does).
// It is safe while requests run.
func (s *Server) SetBuild(version string, requires []string) {
	if version == "" {
		version = "dev"
	}
	s.build.Store(&build{version: version, features: protocol.Features, requires: requires})
}

// clientVersionLabel is how a client version is logged.
func clientVersionLabel(v string) string {
	if v == "" {
		return "none"
	}
	return v
}

// decodeOptional reads a JSON body like decode, but treats an empty body as {}.
func (s *Server) decodeOptional(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, protocol.MaxBodyBytes)
	err := json.NewDecoder(r.Body).Decode(v)
	if err == nil || errors.Is(err, io.EOF) {
		return true
	}
	var mb *http.MaxBytesError
	if errors.As(err, &mb) {
		s.writeErr(w, r, errTooLarge())
	} else {
		s.writeErr(w, r, newErr(http.StatusBadRequest, protocol.CodeBadRequest, "malformed JSON body"))
	}
	return false
}

func refusal(missing []string, msg string) *Error {
	e := newErr(http.StatusUpgradeRequired, protocol.CodeUpgradeRequired, msg)
	e.Missing = missing
	return e
}

func missingText(missing []string) string {
	return strings.Join(missing, ", ")
}

// createSession authenticates the account credential and opens a session. The
// order matters: the body is validated, then the credential is resolved, then
// the requirement check runs, so a refusal's missing list reaches only a
// caller holding a valid credential of an active account.
func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	var req protocol.CreateSessionRequest
	if !s.decodeOptional(w, r, &req) {
		return
	}
	if !protocol.ValidVersion(req.Version) {
		s.writeErr(w, r, newErr(http.StatusBadRequest, protocol.CodeBadRequest, "version is malformed or too long"))
		return
	}
	cred := bearer(r)
	if cred == "" {
		s.writeErr(w, r, ErrBadCredential)
		return
	}
	accountID, account, err := s.store.SessionAccount(r.Context(), cred)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	b := s.build.Load()
	if req.Version == "" && len(b.requires) > 0 {
		missing := protocol.Missing(nil, b.requires)
		s.log.Info("session refused", "account", account, "client_version", clientVersionLabel(req.Version), "missing", missing)
		s.writeErr(w, r, refusal(missing, fmt.Sprintf(
			"this agent-bus (a version from before capability negotiation) lacks features the broker (version %s) requires: %s; upgrade agent-bus on this host and restart the session",
			strconv.Quote(b.version), missingText(missing))))
		return
	}
	token, id, err := s.store.CreateSession(r.Context(), accountID)
	if err != nil {
		s.writeErr(w, r, err)
		return
	}
	s.tracker.Touch(id)
	s.log.Info("session opened", "account", account, "client_version", clientVersionLabel(req.Version))
	resp := protocol.CreateSessionResponse{SessionToken: token, Account: account, BrokerVersion: b.version}
	if !protocol.SameBuild(req.Version, b.version) {
		resp.Features = b.features
	}
	s.writeJSON(w, http.StatusCreated, resp)
}

// declareFeatures is POST /v1/sessions/self/features, the second negotiation
// step. Declaring informs and never gates a later request; the only
// enforcement is this refusal, which deletes the session.
func (s *Server) declareFeatures(w http.ResponseWriter, r *http.Request, session int64) {
	var req protocol.FeaturesRequest
	if !s.decode(w, r, &req) {
		return
	}
	if !protocol.ValidVersion(req.Version) || !protocol.ValidFeatures(req.Features) {
		s.writeErr(w, r, newErr(http.StatusBadRequest, protocol.CodeBadRequest, "version or features are malformed or too long"))
		return
	}
	b := s.build.Load()
	if missing := protocol.Missing(req.Features, b.requires); len(missing) > 0 {
		if err := s.store.DeleteSelf(r.Context(), session); err != nil {
			s.writeErr(w, r, err)
			return
		}
		s.tracker.Forget(session)
		s.log.Info("session refused", "client_version", clientVersionLabel(req.Version), "client_features", req.Features, "missing", missing)
		s.writeErr(w, r, refusal(missing, fmt.Sprintf(
			"this agent-bus (version %s) lacks features the broker (version %s) requires: %s; upgrade agent-bus on this host and restart the session",
			strconv.Quote(req.Version), strconv.Quote(b.version), missingText(missing))))
		return
	}
	s.log.Info("features declared", "client_version", clientVersionLabel(req.Version), "client_features", req.Features)
	s.writeJSON(w, http.StatusOK, protocol.FeaturesResponse{BrokerVersion: b.version, Features: b.features})
}
