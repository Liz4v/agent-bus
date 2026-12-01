package main

import (
	"bytes"
	"strings"
	"testing"
)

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
