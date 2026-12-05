package client

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Liz4v/agent-bus/internal/protocol"
	"github.com/Liz4v/agent-bus/internal/testutil"
)

func (tb *testBroker) versioned(t *testing.T, cred, version string) *Client {
	t.Helper()
	c, err := New(Config{BaseURL: tb.ts.URL, Pin: tb.pin, Credential: cred, Version: version})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	return c
}

func TestOpenSessionSameBuildAndMismatch(t *testing.T) {
	tb := startBroker(t)
	tb.srv.SetBuild("v1.0.0", nil)
	tb.hostmaster(t, "boss")
	cred := tb.user(t, "alice")
	out, err := tb.versioned(t, cred, "v1.0.0").OpenSession(bg)
	if err != nil || out.BrokerVersion != "v1.0.0" || out.Features != nil || out.SessionToken == "" {
		t.Fatalf("same build: %+v %v", out, err)
	}
	out, err = tb.versioned(t, cred, "v0.9.0").OpenSession(bg)
	if err != nil || out.BrokerVersion != "v1.0.0" || len(out.Features) != len(protocol.Features) {
		t.Fatalf("mismatch: %+v %v", out, err)
	}
	if v := tb.versioned(t, cred, "v0.9.0").Version(); v != "v0.9.0" {
		t.Errorf("Version() = %q", v)
	}
}

func TestDeclareFeaturesAnswerAndRefusal(t *testing.T) {
	tb := startBroker(t)
	tb.srv.SetBuild("v1.0.0", nil)
	tb.hostmaster(t, "boss")
	c := tb.versioned(t, tb.user(t, "alice"), "v0.9.0")
	out, _ := c.OpenSession(bg)
	fr, err := c.DeclareFeatures(bg, out.SessionToken, protocol.FeaturesRequest{Version: "v0.9.0", Features: protocol.Features})
	if err != nil || fr.BrokerVersion != "v1.0.0" || len(fr.Features) != len(protocol.Features) {
		t.Fatalf("declare: %+v %v", fr, err)
	}
	tb.srv.SetBuild("v1.0.0", []string{"zz"})
	_, err = c.DeclareFeatures(bg, out.SessionToken, protocol.FeaturesRequest{Version: "v0.9.0", Features: protocol.Features})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != protocol.CodeUpgradeRequired || ae.Status != 426 || len(ae.Missing) != 1 || ae.Missing[0] != "zz" {
		t.Fatalf("refusal: %v", err)
	}
	if errors.Is(err, ErrUnauthorized) {
		t.Error("426 must not match ErrUnauthorized")
	}
}

func plainStub(t *testing.T, status int) *Client {
	t.Helper()
	srv, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "404 page not found", status)
	}))
	c, err := New(Config{BaseURL: srv.URL, Pin: pin, Credential: "c"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	return c
}

func TestPlainRouteErrorsBecomeMissingFeature(t *testing.T) {
	for _, status := range []int{404, 405} {
		c := plainStub(t, status)
		var mf *MissingFeatureError
		_, err := c.Room(bg, "t", false)
		if !errors.As(err, &mf) || mf.Feature != protocol.FeatureRooms || mf.Status != status {
			t.Errorf("room %d: %v", status, err)
		}
		if errors.Is(err, ErrUnauthorized) {
			t.Error("must not match ErrUnauthorized")
		}
		mf = nil
		_, err = c.FetchAttachment(bg, "t", 1, &strings.Builder{})
		if !errors.As(err, &mf) || mf.Feature != protocol.FeatureRooms {
			t.Errorf("fetch %d: %v", status, err)
		}
		mf = nil
		_, err = c.ClaimName(bg, "t", "x")
		if !errors.As(err, &mf) || mf.Feature != "" {
			t.Errorf("baseline %d: %v", status, err)
		}
		mf = nil
		_, err = c.DeclareFeatures(bg, "t", protocol.FeaturesRequest{})
		if !errors.As(err, &mf) || mf.Feature != DeclareTag {
			t.Errorf("declare %d: %v", status, err)
		}
	}
}

func replyStub(t *testing.T, status int, body string) *Client {
	t.Helper()
	srv, pin := testutil.TLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	c, err := New(Config{BaseURL: srv.URL, Pin: pin, Credential: "c"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.CloseIdleConnections)
	return c
}

func TestMalformedMissingListIsDropped(t *testing.T) {
	c := replyStub(t, 426, `{"error":{"code":"upgrade_required","message":"m","missing":["Bad Name"]}}`)
	_, err := c.DeclareFeatures(bg, "t", protocol.FeaturesRequest{})
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != protocol.CodeUpgradeRequired || ae.Missing != nil {
		t.Fatalf("got %+v %v", ae, err)
	}
}

func TestOversizedBuildInfoIsABadResponse(t *testing.T) {
	long := strings.Repeat("x", 65)
	cases := map[string]func(c *Client) error{
		"open": func(c *Client) error { _, err := c.OpenSession(bg); return err },
		"declare": func(c *Client) error {
			_, err := c.DeclareFeatures(bg, "t", protocol.FeaturesRequest{})
			return err
		},
		"sync":    func(c *Client) error { _, err := c.Sync(bg, "t", protocol.SyncRequest{}); return err },
		"account": func(c *Client) error { _, err := c.AccountStatus(bg); return err },
	}
	bodies := []string{
		`{"session_token":"t","account":"a","broker_version":"` + long + `","version":1,"features":[],"broker_version":"` + long + `"}`,
		`{"session_token":"t","account":"a","broker_version":"v","features":["Bad Name"]}`,
	}
	for name, call := range cases {
		for _, body := range bodies {
			c := replyStub(t, 200, body)
			if name == "sync" && strings.Contains(body, "Bad Name") {
				continue // a sync answer carries no features
			}
			if err := call(c); err == nil || !strings.Contains(err.Error(), "bad response") {
				t.Errorf("%s with %.40s...: %v", name, body, err)
			}
		}
	}
}

func TestMissingFeatureErrorText(t *testing.T) {
	named := (&MissingFeatureError{Broker: "https://b", Feature: "rooms"}).Error()
	if !strings.Contains(named, "https://b") || !strings.Contains(named, `"rooms"`) {
		t.Errorf("named: %q", named)
	}
	base := (&MissingFeatureError{Broker: "https://b"}).Error()
	if !strings.Contains(base, "lacks a route") || !strings.Contains(base, "https://b") {
		t.Errorf("baseline: %q", base)
	}
	if errors.Is(&MissingFeatureError{}, ErrUnauthorized) {
		t.Error("matches ErrUnauthorized")
	}
}
