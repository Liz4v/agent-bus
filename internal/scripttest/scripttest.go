// Package scripttest holds the tests of the shell scripts that ship with
// agent-bus: the plugin launcher (plugin/agent-bus-launch), install.sh and
// install.ps1. They run under go test and skip where the shell they need is
// absent. It also checks the links between the documents and the documentation
// pointers in CLAUDE.md and the skills. The package has no code of its own.
package scripttest
