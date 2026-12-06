package broker

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/protocol"
)

func (e *httpEnv) open(cred string, body any) (int, protocol.CreateSessionResponse, []byte) {
	e.t.Helper()
	code, b := e.do(cred, "POST", "/v1/sessions", body)
	var r protocol.CreateSessionResponse
	if code == 201 {
		json.Unmarshal(b, &r)
	}
	return code, r, b
}

func (e *httpEnv) declare(tok string, req protocol.FeaturesRequest) (int, []byte) {
	return e.do(tok, "POST", "/v1/sessions/self/features", req)
}

func rowCount(t *testing.T, e *httpEnv) int {
	t.Helper()
	var n int
	if err := e.s.db.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestOpenWithoutVersionAnswersFullFeatures(t *testing.T) {
	e := newHTTPEnv(t)
	e.srv.SetBuild("v1.0.0", nil)
	for name, body := range map[string]any{"object": struct{}{}, "empty": "", "no version": `{}`} {
		code, r, b := e.open(e.credential(), body)
		if code != 201 || r.BrokerVersion != "v1.0.0" || !reflect.DeepEqual(r.Features, protocol.Features) {
			t.Errorf("%s: %d %s", name, code, b)
		}
	}
}

func TestOpenSameBuildOmitsFeatures(t *testing.T) {
	e := newHTTPEnv(t)
	e.srv.SetBuild("v1.0.0", nil)
	code, r, b := e.open(e.credential(), protocol.CreateSessionRequest{Version: "v1.0.0"})
	if code != 201 || r.BrokerVersion != "v1.0.0" || r.Features != nil || strings.Contains(string(b), `"features"`) {
		t.Fatalf("same build: %d %s", code, b)
	}
}

func TestOpenMismatchDevAndDirtyCarryFeatures(t *testing.T) {
	e := newHTTPEnv(t)
	for _, c := range []struct{ broker, client string }{
		{"v1.0.0", "v0.9.0"},
		{"dev", "dev"},
		{"v1.0.0+dev.abc1234.dirty", "v1.0.0+dev.abc1234.dirty"},
	} {
		e.srv.SetBuild(c.broker, nil)
		code, r, b := e.open(e.credential(), protocol.CreateSessionRequest{Version: c.client})
		if code != 201 || r.BrokerVersion != c.broker || len(r.Features) == 0 {
			t.Errorf("%+v: %d %s", c, code, b)
		}
	}
}

func TestOpenBadVersionIsRejectedWithoutSession(t *testing.T) {
	e := newHTTPEnv(t)
	for _, v := range []string{"a b", strings.Repeat("x", 65)} {
		code, b := e.do(e.credential(), "POST", "/v1/sessions", protocol.CreateSessionRequest{Version: v})
		if code != 400 || errCode(b) != protocol.CodeBadRequest {
			t.Errorf("version %q: %d %s", v, code, b)
		}
	}
	if n := rowCount(t, e); n != 0 {
		t.Errorf("sessions = %d", n)
	}
}

func TestDeclareAnswersFullListAndIgnoresUnknown(t *testing.T) {
	e := newHTTPEnv(t)
	e.srv.SetBuild("v1.0.0", nil)
	_, r, _ := e.open(e.credential(), protocol.CreateSessionRequest{Version: "v0.9.0"})
	code, b := e.declare(r.SessionToken, protocol.FeaturesRequest{Version: "v0.9.0", Features: []string{"zz-unknown"}})
	var fr protocol.FeaturesResponse
	json.Unmarshal(b, &fr)
	if code != 200 || fr.BrokerVersion != "v1.0.0" || !reflect.DeepEqual(fr.Features, protocol.Features) {
		t.Fatalf("declare: %d %s", code, b)
	}
}

func TestDeclareMalformedIs400(t *testing.T) {
	e := newHTTPEnv(t)
	tok := e.session()
	for _, req := range []protocol.FeaturesRequest{
		{Features: []string{"Bad Name"}},
		{Version: "a b"},
		{Features: make([]string, 33)},
	} {
		if code, b := e.declare(tok, req); code != 400 || errCode(b) != protocol.CodeBadRequest {
			t.Errorf("%+v: %d %s", req, code, b)
		}
	}
	if code, _ := e.do(tok, "POST", "/v1/sessions/self/features", "{"); code != 400 {
		t.Errorf("bad json: %d", code)
	}
}

func TestDeclareMissingRequiredFeatureRefusesAndDeletes(t *testing.T) {
	e := newHTTPEnv(t)
	e.srv.SetBuild("v1.0.0", []string{"zz"})
	_, r, _ := e.open(e.credential(), protocol.CreateSessionRequest{Version: "v0.9.0"})
	e.claimOK(r.SessionToken, "alice")
	before := e.tr.size()
	code, b := e.declare(r.SessionToken, protocol.FeaturesRequest{Version: "v0.9.0", Features: []string{"rooms"}})
	var eb protocol.ErrorBody
	json.Unmarshal(b, &eb)
	if code != 426 || eb.Error.Code != protocol.CodeUpgradeRequired || len(eb.Error.Missing) != 1 || eb.Error.Missing[0] != "zz" {
		t.Fatalf("refusal: %d %s", code, b)
	}
	if !strings.Contains(eb.Error.Message, `"v0.9.0"`) || !strings.Contains(eb.Error.Message, `"v1.0.0"`) {
		t.Errorf("message lacks versions: %s", eb.Error.Message)
	}
	if n := rowCount(t, e); n != 0 {
		t.Errorf("sessions left = %d", n)
	}
	if e.tr.size() != before-1 {
		t.Errorf("tracker size %d, want %d", e.tr.size(), before-1)
	}
	if code, _ := e.do(r.SessionToken, "POST", "/v1/sync", protocol.SyncRequest{}); code != 401 {
		t.Errorf("token still valid: %d", code)
	}
	// the name is free again
	e.srv.SetBuild("v1.0.0", nil)
	e.claimOK(e.session(), "alice")
}

func TestOpenWithoutVersionWhenBrokerRequiresIsRefused(t *testing.T) {
	e := newHTTPEnv(t)
	e.srv.SetBuild("v1.0.0", []string{"zz", "yy"})
	cred := e.credential()
	code, _, b := e.open(cred, struct{}{})
	var eb protocol.ErrorBody
	json.Unmarshal(b, &eb)
	if code != 426 || len(eb.Error.Missing) != 2 {
		t.Fatalf("refusal: %d %s", code, b)
	}
	if n := rowCount(t, e); n != 0 {
		t.Errorf("sessions = %d", n)
	}
	// An unauthenticated caller learns nothing about requirements.
	code, b = e.do("", "POST", "/v1/sessions", struct{}{})
	if code == 426 || strings.Contains(string(b), "zz") {
		t.Errorf("unauthenticated: %d %s", code, b)
	}
	code, b = e.do("not-a-credential", "POST", "/v1/sessions", struct{}{})
	if code == 426 || strings.Contains(string(b), "zz") {
		t.Errorf("bad credential: %d %s", code, b)
	}
	// A client with a version is not refused at open; the second step decides.
	if code, _, b := e.open(cred, protocol.CreateSessionRequest{Version: "v0.9.0"}); code != 201 {
		t.Errorf("with version: %d %s", code, b)
	}
}

func TestSyncAndAccountCarryBrokerVersion(t *testing.T) {
	e := newHTTPEnv(t)
	e.srv.SetBuild("v1.0.0", nil)
	cred := e.credential()
	_, r, _ := e.open(cred, struct{}{})
	_, sr, b := e.sync(r.SessionToken, protocol.SyncRequest{})
	if sr.BrokerVersion != "v1.0.0" {
		t.Errorf("sync: %s", b)
	}
	code, b := e.do(cred, "GET", "/v1/account", nil)
	var ar protocol.AccountResponse
	json.Unmarshal(b, &ar)
	if code != 200 || ar.BrokerVersion != "v1.0.0" || !reflect.DeepEqual(ar.Features, protocol.Features) {
		t.Errorf("account: %d %s", code, b)
	}
}

func TestNewServerAnswersDev(t *testing.T) {
	e := newHTTPEnv(t)
	_, r, _ := e.open(e.credential(), struct{}{})
	if r.BrokerVersion != "dev" {
		t.Errorf("broker_version = %q", r.BrokerVersion)
	}
	e.srv.SetBuild("", nil)
	_, r, _ = e.open(e.credential(), struct{}{})
	if r.BrokerVersion != "dev" {
		t.Errorf("empty SetBuild: %q", r.BrokerVersion)
	}
}

func TestAccountOfNonActiveAccountCarriesNoVersions(t *testing.T) {
	e := newHTTPEnv(t)
	_, cred := addAccount(e.t, e.s, "pendy", protocol.AccountPending, false)
	code, b := e.do(cred, "GET", "/v1/account", nil)
	if code != 200 || strings.Contains(string(b), "broker_version") || strings.Contains(string(b), "features") {
		t.Errorf("pending account: %d %s", code, b)
	}
}

func TestUnauthenticatedRoutesCarryNoVersions(t *testing.T) {
	e := newHTTPEnv(t)
	e.srv.SetBuild("v1.0.0-secret", nil)
	for _, c := range []struct{ method, path string }{
		{"POST", "/v1/register"}, {"GET", "/v1/nonexistent"}, {"POST", "/v1/sessions/self/features"},
	} {
		code, b := e.do("", c.method, c.path, `{}`)
		if strings.Contains(string(b), "v1.0.0-secret") || strings.Contains(string(b), "rooms") {
			t.Errorf("%s %s: %d %s", c.method, c.path, code, b)
		}
	}
}

func TestNegotiationLogsVersionsNotTokens(t *testing.T) {
	e := newHTTPEnv(t)
	cred := e.credential()
	_, r, _ := e.open(cred, protocol.CreateSessionRequest{Version: "v0.9.0"})
	e.declare(r.SessionToken, protocol.FeaturesRequest{Version: "v0.9.0", Features: []string{"rooms"}})
	e.open(cred, struct{}{})
	out := e.logs.String()
	for _, want := range []string{`msg="session opened"`, "client_version=v0.9.0", "client_version=none", `msg="features declared"`, "client_features=[rooms]"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, r.SessionToken) || strings.Contains(out, cred) {
		t.Error("log leaks a secret")
	}
}

func TestOpenMalformedOversizedAndCredentiallessBodies(t *testing.T) {
	e := newHTTPEnv(t)
	cred := e.credential()
	if code, b := e.do(cred, "POST", "/v1/sessions", "{not json"); code != 400 || errCode(b) != protocol.CodeBadRequest {
		t.Errorf("malformed: %d %s", code, b)
	}
	big := `{"version":"` + strings.Repeat("x", protocol.MaxBodyBytes+1) + `"}`
	if code, b := e.do(cred, "POST", "/v1/sessions", big); code != 413 {
		t.Errorf("oversized: %d %s", code, b)
	}
	if code, b := e.do("", "POST", "/v1/sessions", protocol.CreateSessionRequest{Version: "v1.0.0"}); code != 401 {
		t.Errorf("no credential: %d %s", code, b)
	}
	if n := rowCount(t, e); n != 0 {
		t.Errorf("sessions = %d", n)
	}
}
