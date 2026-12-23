package scripttest

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// The documents link to each other, and CLAUDE.md and the skills point into
// them with code spans such as `docs/security.md#names`. These tests keep both
// kinds of reference from breaking.

var (
	fenceLine   = regexp.MustCompile("^\\s*(`{3,}|~{3,})(.*)$")
	headingLine = regexp.MustCompile(`^ {0,3}#{1,6}[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$`)
	codeSpan    = regexp.MustCompile("`([^`]+)`")
	mdLink      = regexp.MustCompile(`\]\(([^)\s]+)[^)]*\)`)
	linkText    = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	urlScheme   = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9+.-]+:|//)`)
	pointer     = regexp.MustCompile(`^(docs/\S+\.md|CONTRIBUTING\.md|README\.md)(#\S*)?$`)
)

// prose returns the lines of a Markdown file that are outside code fences,
// indented fences included, keyed by line number.
func prose(text string) map[int]string {
	lines := map[int]string{}
	fence := ""
	for i, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		m := fenceLine.FindStringSubmatch(line)
		switch {
		case fence == "" && m != nil:
			fence = m[1]
		case fence == "":
			lines[i+1] = line
		case m != nil && strings.HasPrefix(m[1], fence) && strings.TrimSpace(m[2]) == "":
			fence = ""
		}
	}
	return lines
}

// anchor is GitHub's rule for the anchor of a heading, before the suffix that
// tells repeats apart.
func anchor(heading string) string {
	heading = linkText.ReplaceAllString(heading, "$1")
	var b strings.Builder
	for _, r := range strings.ToLower(heading) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

func anchors(text string) map[string]bool {
	found := map[string]bool{}
	lines := prose(text)
	numbers := make([]int, 0, len(lines))
	for n := range lines {
		numbers = append(numbers, n)
	}
	slices.Sort(numbers)
	seen := map[string]int{}
	for _, n := range numbers {
		m := headingLine.FindStringSubmatch(lines[n])
		if m == nil {
			continue
		}
		a := anchor(m[1])
		if k := seen[a]; k > 0 {
			found[fmt.Sprintf("%s-%d", a, k)] = true
		} else {
			found[a] = true
		}
		seen[a]++
	}
	return found
}

// existsExact reports whether the slash-separated path names a file under root
// in exactly this case, which os.Stat does not tell on macOS and Windows.
func existsExact(root, rel string) bool {
	dir := root
	for _, part := range strings.Split(rel, "/") {
		entries, err := os.ReadDir(dir)
		if err != nil || !slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == part }) {
			return false
		}
		dir = filepath.Join(dir, part)
	}
	return true
}

// checkTarget explains what is wrong with a reference from one file to
// another (both relative to root), or returns "".
func checkTarget(root, file, fragment string) string {
	if file == ".." || strings.HasPrefix(file, "../") || !existsExact(root, file) {
		return "no such file"
	}
	if fragment == "" {
		return ""
	}
	text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file)))
	if err != nil {
		return err.Error()
	}
	if !anchors(string(text))[fragment] {
		return "no heading has the anchor #" + fragment
	}
	return ""
}

// checkDocs returns one line for every broken link in the documents and every
// broken pointer in CLAUDE.md and the skills under root.
func checkDocs(root string) ([]string, error) {
	documents := []string{"README.md", "CONTRIBUTING.md"}
	err := filepath.WalkDir(filepath.Join(root, "docs"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".md" {
			return err
		}
		rel, err := filepath.Rel(root, p)
		documents = append(documents, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		return nil, err
	}

	var problems []string
	report := func(file string, line int, ref, problem string) {
		if problem != "" {
			problems = append(problems, fmt.Sprintf("%s:%d: %s: %s", file, line, ref, problem))
		}
	}
	for _, doc := range documents {
		text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(doc)))
		if err != nil {
			return nil, err
		}
		for n, line := range prose(string(text)) {
			for _, m := range mdLink.FindAllStringSubmatch(codeSpan.ReplaceAllString(line, ""), -1) {
				if urlScheme.MatchString(m[1]) {
					continue
				}
				file, fragment, _ := strings.Cut(m[1], "#")
				if file == "" {
					file = doc
				} else {
					file = path.Join(path.Dir(doc), file)
				}
				report(doc, n, m[1], checkTarget(root, file, fragment))
			}
		}
	}

	skills, err := filepath.Glob(filepath.Join(root, "skills", "*", "SKILL.md"))
	if err != nil {
		return nil, err
	}
	sources := []string{"CLAUDE.md"}
	for _, p := range skills {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil, err
		}
		sources = append(sources, filepath.ToSlash(rel))
	}
	for _, source := range sources {
		text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(source)))
		if err != nil {
			return nil, err
		}
		pointers := 0
		for n, line := range prose(string(text)) {
			for _, m := range codeSpan.FindAllStringSubmatch(line, -1) {
				p := pointer.FindStringSubmatch(m[1])
				if p == nil || strings.Contains(m[1], "*") {
					continue
				}
				pointers++
				report(source, n, m[1], checkTarget(root, p[1], strings.TrimPrefix(p[2], "#")))
			}
		}
		if pointers == 0 {
			problems = append(problems, source+": no documentation pointer found")
		}
	}
	slices.Sort(problems)
	return problems, nil
}

func TestDocumentLinks(t *testing.T) {
	problems, err := checkDocs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

func TestAnchor(t *testing.T) {
	for heading, want := range map[string]string{
		"Quickstart: your own broker":        "quickstart-your-own-broker",
		"Check the broker's key":             "check-the-brokers-key",
		"Names, messages and rooms":          "names-messages-and-rooms",
		"The `wait` command, a_b and [x](y)": "the-wait-command-a_b-and-x",
	} {
		if got := anchor(heading); got != want {
			t.Errorf("anchor(%q) = %q, want %q", heading, got, want)
		}
	}
	got := anchors("# Twice\r\n## Twice\r\n### Twice ###\r\n")
	for _, a := range []string{"twice", "twice-1", "twice-2"} {
		if !got[a] {
			t.Errorf("anchors are %v, missing %q", got, a)
		}
	}
}

func TestCheckDocsReportsBrokenReferences(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"README.md": "# Title\n[ok](docs/page.md#real) [same](#title) [web](https://example.com/x.md) `[code](nope.md)`\n" +
			"[gone](docs/gone.md)\n[case](docs/Page.md)\n[anchor](docs/page.md#nothing)\n" +
			"[comment](docs/page.md#only-a-comment)\n1. step\n   ```sh\n   # [in a fence](nope.md)\n   ```\n",
		"CONTRIBUTING.md":   "# Contributing\n",
		"docs/page.md":      "## Real\n\n   ```sh\n# only a comment\n   ```\n",
		"CLAUDE.md":         "See `docs/page.md#real`, `docs/**/*.md` and `docs/page.md#stale`.\n",
		"skills/a/SKILL.md": "No pointer here.\n",
	} {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := checkDocs(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"CLAUDE.md:1: docs/page.md#stale: no heading has the anchor #stale",
		"README.md:3: docs/gone.md: no such file",
		"README.md:4: docs/Page.md: no such file",
		"README.md:5: docs/page.md#nothing: no heading has the anchor #nothing",
		"README.md:6: docs/page.md#only-a-comment: no heading has the anchor #only-a-comment",
		"skills/a/SKILL.md: no documentation pointer found",
	}
	if !slices.Equal(got, want) {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
