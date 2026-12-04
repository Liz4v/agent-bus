package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestBrokerRefusesBadMaxAttachment(t *testing.T) {
	for _, v := range []string{"0", "-5"} {
		var buf bytes.Buffer
		if code := runBroker(context.Background(), []string{"--max-attachment", v}, &buf); code != 2 {
			t.Errorf("--max-attachment %s: exit %d, want 2", v, code)
		}
		if !strings.Contains(buf.String(), "max-attachment") {
			t.Errorf("--max-attachment %s: message %q", v, buf.String())
		}
	}
}

func TestNewLoggerLevels(t *testing.T) {
	for _, c := range []struct {
		env          string
		debug, info  bool
		warnsAboutIt bool
	}{
		{"", false, true, false},
		{"info", false, true, false},
		{"debug", true, true, false},
		{"DEBUG", true, true, false},
		{"warn", false, false, false},
		{"error", false, false, false},
		{"verbose", false, true, true},
	} {
		var buf bytes.Buffer
		log := newLogger(&buf, c.env)
		warned := strings.Contains(buf.String(), "ignoring AGENT_BUS_LOG")
		buf.Reset()
		log.Debug("d")
		log.Info("i")
		out := buf.String()
		if got := strings.Contains(out, "msg=d"); got != c.debug {
			t.Errorf("AGENT_BUS_LOG=%q: debug logged = %v", c.env, got)
		}
		if got := strings.Contains(out, "msg=i"); got != c.info {
			t.Errorf("AGENT_BUS_LOG=%q: info logged = %v", c.env, got)
		}
		if warned != c.warnsAboutIt {
			t.Errorf("AGENT_BUS_LOG=%q: warned = %v", c.env, warned)
		}
	}
}

func TestBuildVersionFallsBackToDev(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })
	for in, want := range map[string]string{
		"v0.1.0":                   "v0.1.0",
		"v0.1.0+dev.abc1234.dirty": "v0.1.0+dev.abc1234.dirty",
		"":                         "dev",
		"has space":                "dev",
		strings.Repeat("x", 65):    "dev",
		"tab\there":                "dev",
	} {
		version = in
		if got := buildVersion(); got != want {
			t.Errorf("buildVersion(%q) = %q, want %q", in, got, want)
		}
	}
	version = "has space"
	var out bytes.Buffer
	if code := run([]string{"version"}, strings.NewReader(""), &out, &out); code != 0 || out.String() != "agent-bus dev\n" {
		t.Errorf("version printed %q (exit %d)", out.String(), code)
	}
}
