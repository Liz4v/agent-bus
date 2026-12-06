package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// isolate points git at an empty config and fixed identities, so neither the
// user's signing setup nor their hooks interfere.
func isolate(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not on PATH")
	}
	empty := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_SYSTEM", empty)
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.invalid")
}

// marketplaceFixture has one plugin version, with other text around it that the
// rewrite must not touch.
const marketplaceFixture = `{
  "name": "agent-bus",
  "plugins": [
    {
      "name": "agent-bus",
      "source": "./",
      "version": "0.0.0",
      "hooks": {"Stop": [{"hooks": [{"timeout": 10}]}]}
    }
  ]
}
`

type repo struct {
	t   *testing.T
	dir string
}

func (rp *repo) git(args ...string) string {
	rp.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = rp.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		rp.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (rp *repo) write(name, content string) {
	rp.t.Helper()
	if err := os.WriteFile(filepath.Join(rp.dir, name), []byte(content), 0o644); err != nil {
		rp.t.Fatal(err)
	}
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	isolate(t)
	rp := &repo{t: t, dir: t.TempDir()}
	rp.git("init", "-q", "-b", "main")
	rp.write("README", "x\n")
	rp.write("VERSION", "0.0.0+dev\n")
	if err := os.MkdirAll(filepath.Join(rp.dir, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	rp.write(marketplacePath, marketplaceFixture)
	rp.git("add", "-A")
	rp.git("commit", "-q", "-m", "init")
	return rp
}

func (rp *repo) release(arg string) (code int, stdout, stderr string) {
	var so, se bytes.Buffer
	r := &releaser{dir: rp.dir, stdout: &so, stderr: &se}
	return r.run(arg), so.String(), se.String()
}

func (rp *repo) snapshot() string {
	v, _ := os.ReadFile(filepath.Join(rp.dir, "VERSION"))
	return rp.git("rev-parse", "HEAD") + "|" + string(v) + "|" + rp.git("tag", "--list")
}

func TestFirstRelease(t *testing.T) {
	rp := newRepo(t)
	start := rp.git("rev-parse", "HEAD")
	code, out, errOut := rp.release("0.1.0")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if v, _ := os.ReadFile(filepath.Join(rp.dir, "VERSION")); string(v) != "0.1.0+dev\n" {
		t.Errorf("VERSION at HEAD = %q", v)
	}
	if rp.git("show", "v0.1.0:VERSION") != "0.1.0" {
		t.Error("the tag does not carry VERSION 0.1.0")
	}
	if got := rp.git("rev-parse", "v0.1.0^{commit}"); got != rp.git("rev-parse", "HEAD~1") {
		t.Error("the tag is not on the release commit")
	}
	if rp.git("rev-parse", "HEAD~2") != start {
		t.Error("expected exactly two new commits")
	}
	if rp.git("cat-file", "-t", "v0.1.0") != "tag" {
		t.Error("the tag is not annotated")
	}
	if rp.git("log", "-1", "--format=%s", "HEAD~1") != "release: v0.1.0" || rp.git("log", "-1", "--format=%s") != "chore: open 0.1.0+dev" {
		t.Error("commit subjects")
	}
	if !strings.Contains(out, "git push origin main v0.1.0") || !strings.Contains(out, "Nothing was pushed") {
		t.Errorf("push hint: %s", out)
	}
	if rp.git("remote") != "" {
		t.Error("a remote appeared")
	}
}

func TestRefusalsLeaveEverythingUnchanged(t *testing.T) {
	rp := newRepo(t)
	if code, _, e := rp.release("0.2.0"); code != 0 {
		t.Fatal(e)
	}
	// A dirty tracked file.
	rp.write("README", "changed\n")
	cases := map[string]string{
		"1.2": "check 1", "v1.2.3-rc1": "check 1", "1.2.3+x": "check 1", "01.2.3": "check 1", "": "check 1",
		"0.3.0": "check 2",
	}
	for arg, want := range cases {
		before := rp.snapshot()
		code, _, e := rp.release(arg)
		if code == 0 || !strings.Contains(e, want) {
			t.Errorf("%q: exit %d, stderr %q (want %s)", arg, code, e, want)
		}
		if rp.snapshot() != before {
			t.Errorf("%q changed the repository", arg)
		}
	}
	rp.git("checkout", "README")
	for arg, want := range map[string]string{"0.2.0": "check 3", "v0.2.0": "check 3", "0.1.9": "check 4", "0.0.1": "check 4"} {
		before := rp.snapshot()
		code, _, e := rp.release(arg)
		if code == 0 || !strings.Contains(e, want) {
			t.Errorf("%q: exit %d, stderr %q (want %s)", arg, code, e, want)
		}
		if rp.snapshot() != before {
			t.Errorf("%q changed the repository", arg)
		}
	}
}

func TestNumericComparisonAndLeadingV(t *testing.T) {
	rp := newRepo(t)
	if code, _, e := rp.release("v0.9.0"); code != 0 {
		t.Fatal(e)
	}
	// 0.10.0 is greater than 0.9.0 numerically, though not as a string.
	if code, _, e := rp.release("0.10.0"); code != 0 {
		t.Fatalf("0.10.0: %s", e)
	}
	if rp.git("tag", "--list", "v0.10.0") != "v0.10.0" {
		t.Error("tag missing")
	}
}

func TestUntrackedFileDoesNotBlock(t *testing.T) {
	rp := newRepo(t)
	rp.write("scratch.txt", "x\n")
	if code, _, e := rp.release("0.1.0"); code != 0 {
		t.Fatalf("exit %d: %s", code, e)
	}
	if _, err := os.Stat(filepath.Join(rp.dir, "scratch.txt")); err != nil {
		t.Error("the untracked file was touched")
	}
}

func TestFailureAfterTheFirstCommitRollsBack(t *testing.T) {
	rp := newRepo(t)
	rp.write("note", "x\n")
	rp.git("add", "note")
	rp.git("commit", "-q", "-m", "second")
	before := rp.snapshot()
	var so, se bytes.Buffer
	r := &releaser{dir: rp.dir, stdout: &so, stderr: &se}
	// A lightweight tag of the same name appears between the checks and the writes.
	r.afterChecks = func() { rp.git("tag", "v0.1.0") }
	if code := r.run("0.1.0"); code == 0 {
		t.Fatal("expected a failure")
	}
	if !strings.Contains(se.String(), "put back as it was") {
		t.Errorf("stderr: %s", se.String())
	}
	// HEAD and VERSION are back; the tag that was not ours is left alone.
	after := rp.snapshot()
	if !strings.HasPrefix(after, strings.Split(before, "|")[0]+"|0.0.0+dev\n|") || !strings.Contains(after, "v0.1.0") {
		t.Errorf("before %q after %q", before, after)
	}
	if rp.git("status", "--porcelain", "--untracked-files=no") != "" {
		t.Error("the tree is dirty after the rollback")
	}
}

func TestDetachedHeadHint(t *testing.T) {
	rp := newRepo(t)
	rp.git("checkout", "-q", "--detach")
	code, out, e := rp.release("0.1.0")
	if code != 0 {
		t.Fatal(e)
	}
	if !strings.Contains(out, "detached") || !strings.Contains(out, "git push origin v0.1.0") || strings.Contains(out, "git push origin main") {
		t.Errorf("hint: %s", out)
	}
}

func TestFailureAfterTheTagRemovesTheTagAndRollsBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test hook is a shell script")
	}
	rp := newRepo(t)
	before := rp.snapshot()
	// A commit-msg hook that refuses only the development commit, which is
	// made after the tag exists.
	hook := "#!/bin/sh\ncase \"$(cat \"$1\")\" in chore:*) exit 1;; esac\n"
	path := filepath.Join(rp.dir, ".git", "hooks", "commit-msg")
	if err := os.WriteFile(path, []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, e := rp.release("0.1.0")
	if code == 0 {
		t.Fatal("expected a failure")
	}
	if !strings.Contains(e, "the development commit failed") || !strings.Contains(e, "put back as it was") {
		t.Errorf("stderr: %s", e)
	}
	if after := rp.snapshot(); after != before {
		t.Errorf("before %q after %q", before, after)
	}
	if rp.git("tag", "--list") != "" {
		t.Error("the tag was not removed")
	}
}

func TestNotARepositoryFailsBeforeWriting(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	var so, se bytes.Buffer
	r := &releaser{dir: dir, stdout: &so, stderr: &se}
	if code := r.run("0.1.0"); code == 0 {
		t.Fatal("expected a failure")
	}
	if !strings.Contains(se.String(), "git status") {
		t.Errorf("stderr: %s", se.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "VERSION")); err == nil {
		t.Error("VERSION was written")
	}
}

func TestMarketplaceVersionIsRewrittenInTheReleaseCommitOnly(t *testing.T) {
	rp := newRepo(t)
	code, out, e := rp.release("0.1.0")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, e)
	}
	path := filepath.ToSlash(marketplacePath)
	wantRelease := strings.Replace(marketplaceFixture, `"version": "0.0.0"`, `"version": "0.1.0"`, 1)
	if got := rp.git("show", "v0.1.0:"+path); got != strings.TrimSpace(wantRelease) {
		t.Errorf("the tagged marketplace:\n%s", got)
	}
	// the +dev commit leaves the file at the last release
	if b, _ := os.ReadFile(filepath.Join(rp.dir, marketplacePath)); string(b) != wantRelease {
		t.Errorf("marketplace at HEAD:\n%s", b)
	}
	if rp.git("diff", "--name-only", "HEAD~1", "HEAD") != "VERSION" {
		t.Errorf("the +dev commit touched more than VERSION: %s", rp.git("diff", "--name-only", "HEAD~1", "HEAD"))
	}
	if files := rp.git("diff", "--name-only", "HEAD~2", "HEAD~1"); !strings.Contains(files, "VERSION") || !strings.Contains(files, path) {
		t.Errorf("the release commit changed: %s", files)
	}
	if !strings.Contains(out, "publishes the GitHub release") {
		t.Errorf("no CI note: %s", out)
	}
}

func TestMarketplaceProblemsRefuseBeforeAnyWrite(t *testing.T) {
	for name, content := range map[string]string{
		"no version":   `{"plugins": [{"name": "agent-bus"}]}`,
		"two versions": `{"plugins": [{"version": "0.0.0"}, {"version": "0.0.0"}]}`,
		"not X.Y.Z":    `{"plugins": [{"version": "0.0"}]}`,
	} {
		rp := newRepo(t)
		rp.write(marketplacePath, content)
		rp.git("commit", "-q", "-am", "market")
		before := rp.snapshot()
		code, _, e := rp.release("0.1.0")
		if code == 0 || !strings.Contains(e, "check 5") {
			t.Errorf("%s: exit %d, stderr %q", name, code, e)
		}
		if rp.snapshot() != before {
			t.Errorf("%s: the repository changed", name)
		}
	}
	// a missing file
	rp := newRepo(t)
	rp.git("rm", "-q", marketplacePath)
	rp.git("commit", "-q", "-m", "drop")
	before := rp.snapshot()
	if code, _, e := rp.release("0.1.0"); code == 0 || !strings.Contains(e, "check 5") || !strings.Contains(e, "marketplace.json") {
		t.Errorf("missing: exit %d, stderr %q", code, e)
	}
	if rp.snapshot() != before {
		t.Error("a missing marketplace changed the repository")
	}
}

func TestRollbackRestoresTheMarketplace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test hook is a shell script")
	}
	rp := newRepo(t)
	hook := "#!/bin/sh\ncase \"$(cat \"$1\")\" in chore:*) exit 1;; esac\n"
	if err := os.WriteFile(filepath.Join(rp.dir, ".git", "hooks", "commit-msg"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := rp.release("0.1.0"); code == 0 {
		t.Fatal("expected a failure")
	}
	if b, _ := os.ReadFile(filepath.Join(rp.dir, marketplacePath)); string(b) != marketplaceFixture {
		t.Errorf("the marketplace was not restored:\n%s", b)
	}
}
