// Command release cuts an agent-bus release: it checks the version and the
// tree, commits VERSION (and the plugin version in .claude-plugin/marketplace.json)
// as X.Y.Z with an annotated tag vX.Y.Z, then commits X.Y.Z+dev so every later
// build reports a non-release version; the marketplace keeps advertising the
// last release. It never pushes. It is run by `just release X.Y.Z` and is not
// shipped.
package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	versionArg = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	tagForm    = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

	// pluginVersion matches the "version": "X.Y.Z" of a marketplace plugin
	// entry; the file must hold exactly one.
	pluginVersion = regexp.MustCompile(`("version"\s*:\s*")(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(")`)
)

// marketplacePath is the plugin marketplace, relative to the repository root.
var marketplacePath = filepath.Join(".claude-plugin", "marketplace.json")

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: release X.Y.Z   (run it as `just release X.Y.Z`)")
		os.Exit(2)
	}
	r := &releaser{dir: ".", stdout: os.Stdout, stderr: os.Stderr}
	os.Exit(r.run(os.Args[1]))
}

// releaser cuts a release in the git repository at dir.
type releaser struct {
	dir            string
	stdout, stderr io.Writer
	// afterChecks is a test hook that runs once every check has passed and
	// before anything is written.
	afterChecks func()
}

func (r *releaser) git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return strings.TrimSpace(out.String()), fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

func (r *releaser) fail(format string, a ...any) int {
	fmt.Fprintf(r.stderr, "release: "+format+"\n", a...)
	return 1
}

// semver is a parsed MAJOR.MINOR.PATCH.
type semver [3]int

func parse(m []string) semver {
	var v semver
	for i := 0; i < 3; i++ {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v
}

func (a semver) greater(b semver) bool {
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func (r *releaser) run(arg string) int {
	// Check 1: the version is MAJOR.MINOR.PATCH, nothing else.
	m := versionArg.FindStringSubmatch(arg)
	if m == nil {
		return r.fail("check 1 failed: %q is not MAJOR.MINOR.PATCH (no pre-release or build suffix)", arg)
	}
	want := parse(m)
	number := fmt.Sprintf("%d.%d.%d", want[0], want[1], want[2])
	tag := "v" + number

	// Check 2: no change to a tracked file (untracked files do not count).
	status, err := r.git("status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return r.fail("%v", err)
	}
	if status != "" {
		return r.fail("check 2 failed: the working tree has changes to tracked files; commit or stash them first")
	}

	// Check 3: the tag does not exist.
	existing, err := r.git("tag", "--list")
	if err != nil {
		return r.fail("%v", err)
	}
	var latest *semver
	for _, t := range strings.Fields(existing) {
		if t == tag {
			return r.fail("check 3 failed: the tag %s already exists", tag)
		}
		if tm := tagForm.FindStringSubmatch(t); tm != nil {
			if v := parse(tm); latest == nil || v.greater(*latest) {
				latest = &v
			}
		}
	}

	// Check 4: the version is greater than every release tag.
	if latest != nil && !want.greater(*latest) {
		return r.fail("check 4 failed: %s is not greater than the latest release v%d.%d.%d", tag, latest[0], latest[1], latest[2])
	}

	// Check 5: the marketplace holds exactly one plugin version to rewrite.
	market, err := os.ReadFile(filepath.Join(r.dir, marketplacePath))
	if err != nil {
		return r.fail("check 5 failed: cannot read %s: %v", filepath.ToSlash(marketplacePath), err)
	}
	if n := len(pluginVersion.FindAllIndex(market, -1)); n != 1 {
		return r.fail("check 5 failed: %s must hold exactly one \"version\": \"X.Y.Z\" (the plugin's), found %d", filepath.ToSlash(marketplacePath), n)
	}

	start, err := r.git("rev-parse", "HEAD")
	if err != nil {
		return r.fail("%v", err)
	}
	if r.afterChecks != nil {
		r.afterChecks()
	}

	madeTag := false
	rollback := func(step string, cause error) int {
		if madeTag {
			r.git("tag", "-d", tag)
		}
		_, rerr := r.git("reset", "--hard", start)
		if rerr != nil {
			fmt.Fprintf(r.stderr, "release: rollback failed: %v\n", rerr)
		}
		return r.fail("%s failed (%v); the repository was put back as it was", step, cause)
	}

	if err := r.writeVersion(number + "\n"); err != nil {
		return rollback("writing VERSION", err)
	}
	updated := pluginVersion.ReplaceAll(market, []byte("${1}"+number+"${5}"))
	if err := os.WriteFile(filepath.Join(r.dir, marketplacePath), updated, 0o644); err != nil {
		return rollback("writing the plugin version", err)
	}
	if _, err := r.git("add", "VERSION", filepath.ToSlash(marketplacePath)); err != nil {
		return rollback("staging VERSION and the plugin version", err)
	}
	if _, err := r.git("commit", "-m", "release: "+tag); err != nil {
		return rollback("the release commit", err)
	}
	if _, err := r.git("tag", "-a", tag, "-m", "agent-bus "+tag); err != nil {
		return rollback("tagging", err)
	}
	madeTag = true
	if err := r.writeVersion(number + "+dev\n"); err != nil {
		return rollback("writing VERSION", err)
	}
	if _, err := r.git("add", "VERSION"); err != nil {
		return rollback("staging VERSION", err)
	}
	if _, err := r.git("commit", "-m", "chore: open "+number+"+dev"); err != nil {
		return rollback("the development commit", err)
	}

	fmt.Fprintf(r.stdout, "Released %s: the tag is on the release commit (VERSION and the plugin version are %s), and VERSION is now %s+dev.\n", tag, number, number)
	if branch, err := r.git("symbolic-ref", "--short", "-q", "HEAD"); err == nil && branch != "" {
		fmt.Fprintf(r.stdout, "Nothing was pushed. To publish: git push origin %s %s\n", branch, tag)
		fmt.Fprintf(r.stdout, "Pushing the tag publishes the GitHub release through CI (.github/workflows/release.yml).\n")
	} else {
		fmt.Fprintf(r.stdout, "Nothing was pushed. HEAD is detached, so these commits are on no branch. To publish the tag only: git push origin %s\n", tag)
		fmt.Fprintf(r.stdout, "Pushing the tag publishes the GitHub release through CI (.github/workflows/release.yml).\n")
	}
	return 0
}

func (r *releaser) writeVersion(content string) error {
	return os.WriteFile(filepath.Join(r.dir, "VERSION"), []byte(content), 0o644)
}
