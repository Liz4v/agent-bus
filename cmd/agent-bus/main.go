// Command agent-bus is the broker, the per-session shim, the wake-up wait
// command and the Stop hook, in one binary.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Liz4v/agent-bus/internal/broker"
	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/claudecfg"
	"github.com/Liz4v/agent-bus/internal/client"
	"github.com/Liz4v/agent-bus/internal/doctor"
	"github.com/Liz4v/agent-bus/internal/enroll"
	"github.com/Liz4v/agent-bus/internal/hermeswake"
	"github.com/Liz4v/agent-bus/internal/hook"
	"github.com/Liz4v/agent-bus/internal/protocol"
	"github.com/Liz4v/agent-bus/internal/shim"
	"github.com/Liz4v/agent-bus/internal/wait"
	"github.com/Liz4v/agent-bus/skills"
)

var version = "dev"

// buildVersion is the version this binary reports and states in negotiation.
// A stamped value that is empty or fails protocol.ValidVersion (only possible
// with hand-written -ldflags) becomes "dev", so no session open of such a
// build is refused and no client rejects such a broker's answers.
func buildVersion() string {
	if version == "" || !protocol.ValidVersion(version) {
		return "dev"
	}
	return version
}

const usage = `usage: agent-bus <command> [flags]

commands:
  broker      run the broker (HTTPS):       --listen :7700 --db /var/lib/agent-bus/agent-bus.db
              [--key <broker-key.pem>] [--control <control.sock>]
              [--attachments <dir>] [--max-attachment <bytes>]
  broker recover      print a fresh claim or recovery code (run on the broker host, as root)
  broker fingerprint  print the broker's key fingerprint (run on the broker host, as root)
              (both take --control <control.sock>)
  pin         trust a broker's key:         --broker https://host:7700 [--fingerprint SHA256:...]   (human only, needs a terminal)
  unpin       forget a broker's pinned key: --broker https://host:7700   (human only, needs a terminal)
  register    ask for an account:           --broker https://host:7700 --name NAME   (human only)
              [--fingerprint SHA256:...] [--invite CODE]   (both come from the hostmaster's invite command)
  claim       become the hostmaster:        --broker https://host:7700 --name NAME   (human only)
              (pin, unpin, register and claim always need --broker or AGENT_BUS_URL)
  setup       configure Claude Code:        [--broker URL]  the MCP server, the Stop hook and the skills
              (human only, needs a terminal); setup --remove undoes it (human only, needs a terminal)
  doctor      check this computer:          [--broker URL]  read-only report with fixes; exit 1 on a failure
  install-skills  write the Claude Code skills: [--hostmaster]
  admin       hostmaster tasks:             admin list|approve NAME|reject NAME|remove NAME|max N|invite NAME
              [--broker URL]   (human only, needs a terminal; reject and remove ask for yes)
  invite      print a register command with your pin: [--broker URL] [--name NAME]   (human only; no network)
  status      show your account's state:    [--broker URL]  (works without a terminal)
  shim        run the MCP shim (stdio):     [--broker URL]  (or AGENT_BUS_URL)
  wait        block until messages wait:    --socket <path from the wake_command tool>
  hermes-wake wake a Hermes gateway:        --socket <path> --url <webhook> --secret-file <file>
              (shim side: shim --wake-socket <path>; both default to AGENT_BUS_WAKE_SOCKET)
  hook stop   Claude Code Stop hook (reads the hook JSON on stdin)
  version     print the version

Where --broker is optional, the broker comes from --broker, else AGENT_BUS_URL,
else the only broker file set up on this computer (several files: say which).

AGENT_BUS_LOG=debug|info|warn|error sets the log level of broker, shim and
hermes-wake (default info; debug adds every successful broker sync).
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	switch args[0] {
	case "broker":
		if len(args) > 1 && (args[1] == "recover" || args[1] == "fingerprint") {
			return runBrokerControl(args[1], args[2:], stdout, stderr)
		}
		return runBroker(ctx, args[1:], stderr)
	case "pin", "unpin", "register", "claim":
		return runEnroll(ctx, args[0], args[1:], stdin, stdout, stderr)
	case "status":
		return runStatus(ctx, args[1:], stdin, stdout, stderr)
	case "doctor":
		return runDoctor(ctx, args[1:], stdout, stderr)
	case "install-skills":
		return runInstallSkills(args[1:], stdout, stderr)
	case "setup":
		return runSetup(ctx, args[1:], stdin, stdout, stderr)
	case "admin":
		return runAdmin(ctx, args[1:], stdin, stdout, stderr)
	case "invite":
		return runInvite(args[1:], stdin, stdout, stderr)
	case "shim":
		return runShim(ctx, args[1:], stderr)
	case "wait":
		return runWait(ctx, args[1:], stdout, stderr)
	case "hermes-wake":
		return runHermesWake(ctx, args[1:], stderr)
	case "hook":
		if len(args) == 2 && args[1] == "stop" {
			env := hook.DefaultEnv()
			env.Stdin, env.Stdout, env.Stderr = stdin, stdout, stderr
			return hook.Run(env)
		}
		fmt.Fprint(stderr, "usage: agent-bus hook stop\n")
		return 2
	case "version", "--version":
		fmt.Fprintln(stdout, "agent-bus", buildVersion())
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	}
	fmt.Fprintf(stderr, "agent-bus: unknown command %q\n\n%s", args[0], usage)
	return 2
}

const defaultDB = "/var/lib/agent-bus/agent-bus.db"

// runBrokerControl is `broker recover` and `broker fingerprint`: thin clients
// of the broker's host-side control socket.
func runBrokerControl(cmd string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("broker "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	control := fs.String("control", broker.DefaultControlPath(defaultDB), "the broker's control socket")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	switch cmd {
	case "fingerprint":
		fp, err := broker.ControlFingerprint(*control)
		if err != nil {
			fmt.Fprintf(stderr, "agent-bus broker fingerprint: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, fp)
	default:
		r, err := broker.ControlRecover(*control)
		if err != nil {
			fmt.Fprintf(stderr, "agent-bus broker recover: %v\n", err)
			return 1
		}
		what := "claim code (this broker has no hostmaster yet)"
		if r.Mode == protocol.ClaimModeRecover {
			what = "recovery code (using it replaces the current hostmaster)"
		}
		fmt.Fprintf(stdout, "%s: %s\n", what, r.ClaimCode)
		fmt.Fprintln(stdout, "Give it to the person who will run `agent-bus claim --broker URL --name NAME` in a terminal. It works once and stops working when the broker restarts or another code is issued.")
	}
	return 0
}

// brokerFlagHelp is the --broker help text of the commands that default to
// the single broker file.
const brokerFlagHelp = "broker URL, for example https://broker-host:7700 (or set AGENT_BUS_URL; with neither, the only broker file set up here is used)"

// resolveBroker picks the broker for a command that may default (D1): the
// flag, then AGENT_BUS_URL, then the single broker file. A resolution error is
// printed and code is not 0 (the command exits with it). A default is announced on
// stderr, so that stdout stays clean. code is 0 on success, 2 for a
// resolution error and 1 when there is no configuration directory.
func resolveBroker(cmd, flagURL string, stderr io.Writer) (url string, code int) {
	dir, err := brokerfile.Dir()
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus %s: %v\n", cmd, err)
		return "", 1
	}
	r, err := brokerfile.Resolve(dir, flagURL, os.Getenv("AGENT_BUS_URL"))
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus %s: %s\n", cmd, resolveMessage(err))
		return "", 2
	}
	if r.Source == brokerfile.SourceDefault {
		fmt.Fprintf(stderr, "agent-bus: using broker %s (the only broker set up here)\n", r.URL)
	}
	return r.URL, 0
}

// resolveMessage words a brokerfile.Resolve error for a terminal.
func resolveMessage(err error) string {
	var none *brokerfile.NoBrokerError
	var several *brokerfile.SeveralBrokersError
	switch {
	case errors.As(err, &none):
		return "no broker is set up here and none was given; pass --broker https://<host>:7700 or set AGENT_BUS_URL, or run the hostmaster's invite command (`agent-bus register --broker URL --invite CODE`)"
	case errors.As(err, &several):
		return "several brokers are set up here:\n  " + strings.Join(several.URLs, "\n  ") + "\nsay which one with --broker or AGENT_BUS_URL"
	}
	return err.Error()
}

// runEnroll runs the human-side trust commands (pin, unpin, register, claim).
func runEnroll(ctx context.Context, cmd string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	brokerURL := fs.String("broker", os.Getenv("AGENT_BUS_URL"), "broker URL, for example https://broker-host:7700 (or set AGENT_BUS_URL)")
	var name, fingerprint, invite *string
	if cmd == "register" || cmd == "claim" {
		name = fs.String("name", "", "the account name: letters, digits, '.', '_' and '-', at most 64 characters")
	}
	if cmd == "register" || cmd == "pin" {
		fingerprint = fs.String("fingerprint", "", "the broker's key fingerprint from the hostmaster's invite command; pin only on an exact match")
	}
	if cmd == "register" {
		invite = fs.String("invite", "", "the invite code from the hostmaster's invite command")
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*brokerURL) == "" {
		fmt.Fprintf(stderr, "agent-bus %s: no broker URL; pass --broker https://<host>:7700 or set AGENT_BUS_URL\n", cmd)
		return 2
	}
	if name != nil && *name == "" {
		fmt.Fprintf(stderr, "agent-bus %s: --name is required\n", cmd)
		return 2
	}
	dir, err := brokerfile.Dir()
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus %s: %v\n", cmd, err)
		return 1
	}
	env := &enroll.Env{Stdin: stdin, Stdout: stdout, Stderr: stderr, ConfigDir: dir,
		IsTTY: func() bool { return enroll.IsTTYReader(stdin) }, Version: buildVersion()}
	switch cmd {
	case "pin":
		err = env.Pin(ctx, *brokerURL, *fingerprint)
	case "unpin":
		err = env.Unpin(ctx, *brokerURL)
	case "register":
		err = env.Register(ctx, *brokerURL, *name, *fingerprint, *invite)
	case "claim":
		err = env.Claim(ctx, *brokerURL, *name)
	}
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus %s: %v\n", cmd, err)
		return 1
	}
	return 0
}

// runStatus is `agent-bus status`: it defaults to the single broker file.
func runStatus(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	brokerURL := fs.String("broker", "", brokerFlagHelp)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	url, code := resolveBroker("status", *brokerURL, stderr)
	if code != 0 {
		return code
	}
	dir, err := brokerfile.Dir()
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus status: %v\n", err)
		return 1
	}
	env := &enroll.Env{Stdin: stdin, Stdout: stdout, Stderr: stderr, ConfigDir: dir,
		IsTTY: func() bool { return enroll.IsTTYReader(stdin) }, Version: buildVersion()}
	if err := env.Status(ctx, url); err != nil {
		fmt.Fprintf(stderr, "agent-bus status: %v\n", err)
		return 1
	}
	return 0
}

// newDoctorEnv wires doctor to the real process: the one place that reads the
// environment, so the doctor package itself never does.
func newDoctorEnv(stdout io.Writer) (*doctor.Env, error) {
	dir, err := brokerfile.Dir()
	if err != nil {
		return nil, err
	}
	paths, err := claudecfg.NewPaths()
	if err != nil {
		return nil, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	home, _ := os.UserHomeDir()
	return &doctor.Env{
		Stdout: stdout, ConfigDir: dir, Claude: paths, Cwd: cwd, Home: home,
		GOOS: runtime.GOOS, Version: buildVersion(),
		Executable: os.Executable, LookPath: exec.LookPath, Getenv: os.Getenv,
		RuntimeDir: os.Getenv("XDG_RUNTIME_DIR"), TempDir: os.TempDir(), UID: os.Getuid(),
		Exec: claudecfg.ExecRunner, NewClient: client.New,
	}, nil
}

// runDoctor is `agent-bus doctor`: a read-only report. It needs no terminal,
// so agents may run it. Exit 1 when any check FAILs.
func runDoctor(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	brokerURL := fs.String("broker", "", brokerFlagHelp)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprint(stderr, "usage: agent-bus doctor [--broker URL]\n")
		return 2
	}
	env, err := newDoctorEnv(stdout)
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus doctor: %v\n", err)
		return 1
	}
	return env.Run(ctx, *brokerURL, os.Getenv("AGENT_BUS_URL"))
}

// runInstallSkills is `agent-bus install-skills [--hostmaster]`: it writes the
// embedded skills into the Claude Code skills directory, one line per skill. A
// developer symlink or a directory agent-bus didn't write is left alone, which
// is not a failure. It needs no terminal.
func runInstallSkills(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("install-skills", flag.ContinueOnError)
	fs.SetOutput(stderr)
	hostmaster := fs.Bool("hostmaster", false, "also install the skill for the hostmaster's admin tools")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprint(stderr, "usage: agent-bus install-skills [--hostmaster]\n")
		return 2
	}
	paths, err := claudecfg.NewPaths()
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus install-skills: %v\n", err)
		return 1
	}
	code := 0
	for _, name := range skills.Names() {
		if name == skills.Hostmaster && !*hostmaster {
			continue
		}
		content, err := skills.Read(name)
		if err == nil {
			var res claudecfg.SkillResult
			res, err = claudecfg.InstallSkill(paths.Skills(), name, content, buildVersion())
			if err == nil {
				fmt.Fprintln(stdout, skillLine(paths.Skills(), name, res))
				continue
			}
		}
		fmt.Fprintf(stderr, "agent-bus install-skills: %s: %v\n", name, err)
		code = 1
	}
	return code
}

func skillLine(dir, name string, res claudecfg.SkillResult) string {
	path := filepath.Join(dir, name)
	switch res.Action {
	case claudecfg.SkillWritten:
		return "written " + path
	case claudecfg.SkillUnchanged:
		return "unchanged " + path
	}
	if res.Info.Status == claudecfg.SkillDevLink {
		return fmt.Sprintf("left alone %s (a developer link to %s)", path, res.Info.Target)
	}
	return "left alone " + path + " (not written by agent-bus)"
}

// runSetup is `agent-bus setup [--remove] [--broker URL]`, a human-only
// terminal command. After a setup that got past the refusals and the
// confirmation (Setup returned nil or a *PartialError), including a run that
// changed nothing, it runs doctor and prints the restart note. Exit 1 on a
// refusal, a decline, a partial failure or a doctor FAIL; 2 on bad usage.
func runSetup(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	fs.SetOutput(stderr)
	remove := fs.Bool("remove", false, "undo setup: remove the MCP server, the Stop hook and the skills agent-bus wrote")
	brokerURL := fs.String("broker", "", brokerFlagHelp)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 || (*remove && *brokerURL != "") {
		fmt.Fprint(stderr, "usage: agent-bus setup [--broker URL]\n       agent-bus setup --remove\n")
		return 2
	}
	denv, err := newDoctorEnv(stdout)
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus setup: %v\n", err)
		return 1
	}
	env := &enroll.Env{Stdin: stdin, Stdout: stdout, Stderr: stderr, ConfigDir: denv.ConfigDir,
		IsTTY: func() bool { return enroll.IsTTYReader(stdin) }, Version: buildVersion(),
		Claude: denv.Claude, Cwd: denv.Cwd, Home: denv.Home, GOOS: denv.GOOS,
		Executable: denv.Executable, LookPath: denv.LookPath, Exec: denv.Exec}
	if *remove {
		err := env.SetupRemove(ctx)
		return setupExit(err, stderr)
	}
	err = env.Setup(ctx, *brokerURL, os.Getenv("AGENT_BUS_URL"))
	var partial *enroll.PartialError
	if err != nil && !errors.As(err, &partial) {
		fmt.Fprintf(stderr, "agent-bus setup: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "\nChecking the result with agent-bus doctor:")
	code := denv.Run(ctx, *brokerURL, os.Getenv("AGENT_BUS_URL"))
	fmt.Fprintln(stdout, "\nRestart Claude Code (every running session) so it loads the changes.")
	if partial != nil {
		return 1
	}
	return code
}

func setupExit(err error, stderr io.Writer) int {
	var partial *enroll.PartialError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &partial):
		return 1
	}
	fmt.Fprintf(stderr, "agent-bus setup: %v\n", err)
	return 1
}

const adminUsage = `usage: agent-bus admin <action> [--broker URL]

actions:
  list                 show accounts, invites and limits
  approve NAME         approve one pending account
  reject NAME          reject a pending request, or cancel an invite (asks for yes)
  remove NAME          remove an active account (asks for yes)
  max N                set the limit on active accounts
  invite NAME          create an invite and print the register command for NAME

NAME is taken as written even when it starts with '-' (admin reject -x);
after --broker, write -- before such a NAME (admin reject --broker URL -- -x).
`

// isBrokerFlag reports whether arg is the admin commands' one flag, in any
// of the forms Go's flag package accepts.
func isBrokerFlag(arg string) bool {
	for _, f := range []string{"-broker", "--broker"} {
		if arg == f || strings.HasPrefix(arg, f+"=") {
			return true
		}
	}
	return false
}

// runAdmin is `agent-bus admin <action>`: the hostmaster's terminal commands.
// Flags may come before or after the positional NAME or N.
func runAdmin(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, adminUsage)
		return 2
	}
	action, rest := args[0], args[1:]
	needsArg := false
	switch action {
	case "list":
	case "approve", "reject", "remove", "max", "invite":
		needsArg = true
	default:
		fmt.Fprintf(stderr, "agent-bus admin: unknown action %q\n\n%s", action, adminUsage)
		return 2
	}
	fs := flag.NewFlagSet("admin "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	brokerURL := fs.String("broker", "", brokerFlagHelp)
	// A name may start with '-' (NamePattern allows it), so when the first
	// argument is not --broker it is the positional, taken before any flag
	// parsing: `admin reject -h` must reject the account "-h". Otherwise Go's
	// flag package stops at the first non-flag argument, so parse, take the
	// one positional, and parse what follows it with the same FlagSet.
	positional, takenFirst := "", false
	if needsArg && len(rest) > 0 && !isBrokerFlag(rest[0]) && rest[0] != "--" {
		positional, rest, takenFirst = rest[0], rest[1:], true
	}
	if err := fs.Parse(rest); err != nil {
		return 2
	}
	if !takenFirst && fs.NArg() > 0 {
		positional = fs.Arg(0)
		if err := fs.Parse(fs.Args()[1:]); err != nil {
			return 2
		}
	}
	if fs.NArg() > 0 || (needsArg && positional == "") || (!needsArg && positional != "") {
		what := "no extra arguments"
		if needsArg {
			what = "exactly one NAME"
			if action == "max" {
				what = "exactly one number N"
			}
		}
		fmt.Fprintf(stderr, "agent-bus admin %s: expected %s\n\n%s", action, what, adminUsage)
		return 2
	}
	n := 0
	if action == "max" {
		v, err := strconv.Atoi(positional)
		if err != nil {
			fmt.Fprintf(stderr, "agent-bus admin max: %q is not a whole number\n\n%s", positional, adminUsage)
			return 2
		}
		n = v
	}
	url, code := resolveBroker("admin "+action, *brokerURL, stderr)
	if code != 0 {
		return code
	}
	dir, err := brokerfile.Dir()
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus admin %s: %v\n", action, err)
		return 1
	}
	env := &enroll.Env{Stdin: stdin, Stdout: stdout, Stderr: stderr, ConfigDir: dir,
		IsTTY: func() bool { return enroll.IsTTYReader(stdin) }, Version: buildVersion()}
	switch action {
	case "list":
		err = env.AdminList(ctx, url)
	case "approve":
		err = env.AdminApprove(ctx, url, positional)
	case "reject":
		err = env.AdminReject(ctx, url, positional)
	case "remove":
		err = env.AdminRemove(ctx, url, positional)
	case "max":
		err = env.AdminMax(ctx, url, n)
	case "invite":
		err = env.AdminInvite(ctx, url, positional)
	}
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus admin %s: %v\n", action, err)
		return 1
	}
	return 0
}

// runInvite is `agent-bus invite`: print a register command that carries this
// host's pin for the broker. It makes no network call.
func runInvite(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("invite", flag.ContinueOnError)
	fs.SetOutput(stderr)
	brokerURL := fs.String("broker", "", brokerFlagHelp)
	name := fs.String("name", "", "the new user's account name (optional)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	url, code := resolveBroker("invite", *brokerURL, stderr)
	if code != 0 {
		return code
	}
	dir, err := brokerfile.Dir()
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus invite: %v\n", err)
		return 1
	}
	env := &enroll.Env{Stdin: stdin, Stdout: stdout, Stderr: stderr, ConfigDir: dir, Version: buildVersion()}
	if err := env.Invite(url, *name); err != nil {
		fmt.Fprintf(stderr, "agent-bus invite: %v\n", err)
		return 1
	}
	return 0
}

// newLogger writes text logs to stderr at the level named by level, the value
// of AGENT_BUS_LOG: debug, info, warn or error (case-insensitive), info when
// empty. An unknown value is reported and the level stays info, so a typo
// never stops the broker or the shim.
func newLogger(stderr io.Writer, level string) *slog.Logger {
	var l slog.Level
	bad := level != "" && l.UnmarshalText([]byte(level)) != nil
	if bad {
		l = slog.LevelInfo
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: l}))
	if bad {
		log.Warn("ignoring AGENT_BUS_LOG: use debug, info, warn or error", "value", level)
	}
	return log
}

func runBroker(ctx context.Context, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("broker", flag.ContinueOnError)
	fs.SetOutput(stderr)
	listen := fs.String("listen", ":7700", "address to listen on (all interfaces by default)")
	db := fs.String("db", defaultDB, "SQLite database path")
	key := fs.String("key", "", "broker key file (default broker-key.pem next to the database)")
	control := fs.String("control", "", "host-side control socket (default control.sock next to the database)")
	attachments := fs.String("attachments", "", "directory for meeting-room attachment files (default attachments next to the database)")
	maxAttach := fs.Int64("max-attachment", protocol.DefaultMaxAttachmentBytes, "largest attachment accepted, in bytes")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *maxAttach < 1 {
		fmt.Fprintln(stderr, "agent-bus broker: --max-attachment must be at least 1 byte")
		return 2
	}
	log := newLogger(stderr, os.Getenv("AGENT_BUS_LOG"))
	if err := broker.Run(ctx, broker.Config{Addr: *listen, DBPath: *db, KeyPath: *key, ControlPath: *control,
		AttachmentsDir: *attachments, MaxAttachmentBytes: *maxAttach, Log: log, Version: buildVersion()}); err != nil {
		fmt.Fprintf(stderr, "agent-bus broker: %v\n", err)
		return 1
	}
	return 0
}

func runShim(ctx context.Context, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("shim", flag.ContinueOnError)
	fs.SetOutput(stderr)
	wakeSocket := fs.String("wake-socket", os.Getenv("AGENT_BUS_WAKE_SOCKET"), "fixed wake socket path (or AGENT_BUS_WAKE_SOCKET); for the Hermes sidecar")
	brokerURL := fs.String("broker", "", brokerFlagHelp)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	log := newLogger(stderr, os.Getenv("AGENT_BUS_LOG")) // stdout belongs to MCP

	// The broker file (pin and credential) is read once, here. If it is missing
	// or unusable the shim still serves MCP so its tools can explain what a
	// person must do; nothing then touches the missing client.
	var c *client.Client
	var setupErr error
	hostmaster := false
	dir, err := brokerfile.Dir()
	if err != nil {
		setupErr = &shim.SetupError{Msg: "agent-bus cannot find its configuration directory: " + err.Error()}
	} else {
		var cfg client.Config
		if r, rerr := brokerfile.Resolve(dir, *brokerURL, os.Getenv("AGENT_BUS_URL")); rerr != nil {
			setupErr = shim.ResolveSetupError(rerr)
		} else {
			if r.Source == brokerfile.SourceDefault {
				log.Info("using the only broker set up here", "broker", r.URL)
			}
			cfg, hostmaster, setupErr = shim.CheckSetup(r.URL, dir)
		}
		if setupErr == nil {
			cfg.Version = buildVersion()
			if c, err = client.New(cfg); err != nil {
				setupErr = &shim.SetupError{Msg: "agent-bus cannot use the broker file: " + err.Error()}
			}
		}
	}
	if setupErr != nil {
		log.Warn("agent-bus is not set up; every tool will say so", "reason", setupErr.Error())
		hostmaster = false
	}
	sess := shim.NewSession(c)
	mirror := shim.NewMirror(sess, shim.MirrorConfig{})
	var wakeInfo shim.WakeInfo // stays a true nil interface if the socket cannot start
	wakeOpt := shim.WakeOptionsFromEnv()
	wakeOpt.Log = log
	wakeOpt.Socket = *wakeSocket
	w, wakeErr := shim.StartWake(mirror, sess, wakeOpt)
	if wakeErr != nil {
		log.Warn("running without a wake socket", "err", wakeErr)
	} else {
		defer w.Close()
		wakeInfo = w
	}
	tools := shim.NewTools(sess, mirror, wakeInfo, setupErr, hostmaster)
	tools.SetWakeError(wakeErr)
	srv := tools.NewMCPServer(buildVersion())
	if err := tools.Run(ctx, srv, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		fmt.Fprintf(stderr, "agent-bus shim: %v\n", err)
		return 1
	}
	return 0
}

func runWait(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("wait", flag.ContinueOnError)
	fs.SetOutput(stderr)
	socket := fs.String("socket", "", "wake socket path (from the wake_command tool)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *socket == "" {
		fmt.Fprintln(stderr, "agent-bus wait: --socket is required; get the full command from the wake_command tool")
		return 2
	}
	return wait.Run(ctx, *socket, stdout, stderr)
}

func runHermesWake(ctx context.Context, args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("hermes-wake", flag.ContinueOnError)
	fs.SetOutput(stderr)
	socket := fs.String("socket", os.Getenv("AGENT_BUS_WAKE_SOCKET"), "shim wake socket path (or AGENT_BUS_WAKE_SOCKET)")
	url := fs.String("url", "http://127.0.0.1:8644/webhooks/agent-bus", "Hermes webhook route URL")
	home, _ := os.UserHomeDir()
	secretFile := fs.String("secret-file", filepath.Join(home, ".config", "agent-bus", "hermes-webhook-secret"), "file holding the webhook secret (mode 0600)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *socket == "" {
		fmt.Fprintln(stderr, "agent-bus hermes-wake: no wake socket; pass --socket or set AGENT_BUS_WAKE_SOCKET")
		return 2
	}
	secret, err := hermeswake.LoadSecret(*secretFile)
	if err != nil {
		fmt.Fprintf(stderr, "agent-bus hermes-wake: %v\n", err)
		return 2
	}
	log := newLogger(stderr, os.Getenv("AGENT_BUS_LOG"))
	err = hermeswake.Run(ctx, hermeswake.Config{
		Shim:     hermeswake.SocketShim{Path: *socket},
		Notifier: &hermeswake.Poster{URL: *url, Secret: secret},
		Log:      log,
	})
	if err != nil && ctx.Err() == nil {
		fmt.Fprintf(stderr, "agent-bus hermes-wake: %v\n", err)
		return 1
	}
	return 0
}
