// Package skills embeds the published Claude Code skills. The SKILL.md files
// under skills/ stay the single source: the plugin serves the directory itself
// and the binary carries the same bytes for `install-skills` and `setup`.
package skills

import (
	"embed"
	"fmt"
	"sort"
)

//go:embed */SKILL.md
var files embed.FS

// Hostmaster is the name of the skill for the hostmaster's admin tools.
const Hostmaster = "agent-bus-hostmaster"

// Names returns the embedded skill names, sorted.
func Names() []string {
	entries, err := files.ReadDir(".")
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// Read returns the SKILL.md of the named skill.
func Read(name string) ([]byte, error) {
	b, err := files.ReadFile(name + "/SKILL.md")
	if err != nil {
		return nil, fmt.Errorf("no embedded skill %q", name)
	}
	return b, nil
}
