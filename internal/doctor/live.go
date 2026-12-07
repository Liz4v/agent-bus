package doctor

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Liz4v/agent-bus/internal/client"
	"github.com/Liz4v/agent-bus/internal/protocol"
	"github.com/Liz4v/agent-bus/internal/shim"
)

// checkLive asks the broker about the account (GET /v1/account) with the
// stored pin and credential. It runs only when the broker file is complete.
// It never writes the broker file, unlike `agent-bus status`.
func (e *Env) checkLive(ctx context.Context, st *state) []Check {
	if !st.usable {
		return nil
	}
	newClient := e.NewClient
	if newClient == nil {
		newClient = client.New
	}
	c, err := newClient(client.Config{BaseURL: st.url, Pin: st.file.Fingerprint, Credential: st.file.Credential, Version: e.Version})
	if err != nil {
		return []Check{{Area: "live", Level: Fail, Msg: err.Error()}}
	}
	defer c.CloseIdleConnections()
	acct, err := c.AccountStatus(ctx)
	if err != nil {
		return []Check{e.liveFailure(st, err)}
	}

	var out []Check
	switch acct.Status {
	case protocol.AccountActive:
		out = append(out, Check{Area: "live", Level: OK, Msg: fmt.Sprintf("the broker answers at the pin; account %q is active", acct.Name)})
		out = append(out, e.versionCheck(acct.BrokerVersion))
	case protocol.AccountPending:
		// The broker shows its version to active accounts only, so there is
		// nothing to compare yet.
		out = append(out, Check{Area: "live", Level: Warn,
			Msg: fmt.Sprintf("the broker answers at the pin; account %q is pending", acct.Name),
			Fix: "wait for the hostmaster's approval, then run agent-bus status"})
	case protocol.AccountRejected, protocol.AccountExpired, protocol.AccountRemoved:
		out = append(out, Check{Area: "live", Level: Fail,
			Msg: fmt.Sprintf("account %q is %s and can no longer be used", acct.Name, acct.Status),
			Fix: fmt.Sprintf("a person runs agent-bus register --broker %s --name NAME in a terminal", st.url)})
	default:
		out = append(out, Check{Area: "live", Level: Warn, Msg: fmt.Sprintf("account %q has the status %q", acct.Name, acct.Status)})
	}
	if acct.Status == protocol.AccountActive && (st.file.Hostmaster != acct.Hostmaster || st.file.Account != acct.Name) {
		out = append(out, Check{Area: "broker file", Level: Warn,
			Msg: "the local hostmaster hint or account name differs from the broker's answer",
			Fix: "agent-bus status refreshes it; restart Claude Code afterwards so the admin tools match"})
	}
	return out
}

// inSandbox reports whether this process runs inside Claude Code's Bash
// sandbox: its runtime (@anthropic-ai/sandbox-runtime) sets SANDBOX_RUNTIME=1
// in every sandboxed command, together with its own TMPDIR.
func (e *Env) inSandbox() bool { return e.getenv("SANDBOX_RUNTIME") == "1" }

func (e *Env) versionCheck(brokerVersion string) Check {
	mine := e.version()
	switch {
	case brokerVersion == "":
		return Check{Area: "version", Level: Warn,
			Msg: "the broker reports no version (a broker older than v0.1.0); this host is " + mine,
			Fix: "ask the hostmaster to upgrade the broker"}
	case protocol.SameBuild(brokerVersion, mine):
		return Check{Area: "version", Level: OK, Msg: "broker and this host run the same build, " + mine}
	case brokerVersion == "dev" || mine == "dev" || strings.HasSuffix(brokerVersion, "dirty") || strings.HasSuffix(mine, "dirty"):
		return Check{Area: "version", Level: Warn,
			Msg: fmt.Sprintf("broker %s, this host %s: a dev or dirty build can't be compared", brokerVersion, mine)}
	}
	return Check{Area: "version", Level: Warn,
		Msg: fmt.Sprintf("broker %s, this host %s: the builds differ (the shim negotiates features, so this may be fine)", brokerVersion, mine),
		Fix: "upgrade whichever side is older when a tool reports a missing feature"}
}

func (e *Env) liveFailure(st *state, err error) Check {
	var pin *client.PinError
	var api *client.APIError
	switch {
	case errors.As(err, &pin):
		return Check{Area: "live", Level: Fail,
			Msg: fmt.Sprintf("the broker's key %s does not match the pinned %s", pin.Got, pin.Expected),
			Fix: fmt.Sprintf("if the broker's key really changed, a person runs agent-bus unpin --broker %s and agent-bus pin --broker %s; otherwise this may be someone else answering at that address", st.url, st.url)}
	case errors.As(err, &api) && api.Status == 401:
		return Check{Area: "live", Level: Fail,
			Msg: "the broker does not recognise the stored credential (a retired account is forgotten after a week)",
			Fix: fmt.Sprintf("a person runs agent-bus register --broker %s --name NAME in a terminal", st.url)}
	case errors.As(err, &api):
		return Check{Area: "live", Level: Fail, Msg: err.Error()}
	}
	if e.inSandbox() {
		return Check{Area: "live", Level: Warn, Msg: "cannot reach the broker from inside the Bash sandbox: " + err.Error(),
			Fix: "this process runs in Claude Code's Bash sandbox (SANDBOX_RUNTIME=1), which keeps it off the network; the shim runs outside it. Run agent-bus doctor in a terminal for this row"}
	}
	fix := "check the broker's address and that it is running"
	if e.getenv("CLAUDECODE") != "" {
		fix += "; CLAUDECODE is set, so this may be Claude Code's Bash sandbox blocking the network: run agent-bus doctor in a terminal to be sure"
	}
	return Check{Area: "live", Level: Fail, Msg: "cannot reach the broker: " + err.Error(), Fix: fix}
}

// checkWake judges the wake socket directory without creating it. Under
// Claude Code's Bash tool with $TMPDIR as the source of the directory, a
// FAIL is only a WARN: the shim may see another $TMPDIR than this process.
// Inside the Bash sandbox it does: the sandbox sets its own TMPDIR
// (/tmp/claude), and the shim runs outside it, so the row says only that.
func (e *Env) checkWake() []Check {
	opt := shim.WakeOptions{RuntimeDir: e.RuntimeDir, TempDir: e.TempDir, UID: e.UID}
	if e.inSandbox() && e.RuntimeDir == "" {
		return []Check{{Area: "wake", Level: Warn,
			Msg: fmt.Sprintf("this process runs in Claude Code's Bash sandbox, whose TMPDIR (%s) is not the shim's, so the wake directory cannot be checked from here", e.TempDir),
			Fix: "run agent-bus doctor in a terminal for this row"}}
	}
	dir, err := shim.CheckWakeDir(opt)
	if err == nil {
		return []Check{{Area: "wake", Level: OK, Msg: dir + " would be usable for the wake socket"}}
	}
	level := Fail
	msg := err.Error()
	fix := fmt.Sprintf("the wake directory must be a real directory owned by you with mode 0700: remove it or run chmod 700 %s", dir)
	if len(dir)+1+shim.SocketNameLen > shim.MaxSocketPath {
		fix = "use a shorter TMPDIR or XDG_RUNTIME_DIR; a Unix socket path is limited to about 100 bytes"
	}
	if e.getenv("CLAUDECODE") != "" && e.RuntimeDir == "" {
		level = Warn
		msg += " (this process may not see the shim's temp directory)"
		fix += "; run agent-bus doctor in a terminal to be sure"
	}
	return []Check{{Area: "wake", Level: level, Msg: msg, Fix: fix}}
}
