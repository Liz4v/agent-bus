package enroll

import (
	"errors"
	"fmt"
	"os"

	"github.com/Liz4v/agent-bus/internal/brokerfile"
	"github.com/Liz4v/agent-bus/internal/protocol"
)

// Invite prints a `register` command line that carries this host's pin for the
// broker, to send to a new user. It makes no network call and needs no
// terminal. It prints no credential and no invite code: the new user's request
// still waits for the hostmaster's approval (a code-carrying invite comes from
// `agent-bus admin invite`).
func (e *Env) Invite(rawURL, name string) error {
	url, err := brokerfile.NormalizeURL(rawURL)
	if err != nil {
		return err
	}
	f, err := brokerfile.Load(e.ConfigDir, url)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err != nil || f.Fingerprint == "" {
		return fmt.Errorf("%s is not pinned here: run `agent-bus pin --broker %s` first", url, url)
	}
	if name != "" && !protocol.ValidName(name) {
		return fmt.Errorf("%q is not a valid account name: use 1 to 64 letters, digits, '.', '_' or '-'", name)
	}
	if name == "" {
		name = "NAME"
	}
	e.printf("Send this to the new user; their request then waits for the hostmaster's approval. The fingerprint lets their machine check the broker's key without asking them to compare it by hand.\n\n")
	e.printf("agent-bus register --broker %s --fingerprint %s --name %s\n", url, f.Fingerprint, name)
	return nil
}
