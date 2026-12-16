// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
)

// docProblem is one link or path in a document that does not resolve.
type docProblem struct {
	file   string
	line   int
	target string
	reason string
}

func (p docProblem) String() string {
	return fmt.Sprintf("%s:%d: %s: %s", p.file, p.line, p.reason, p.target)
}

// TestDocsPathsResolve keeps the documents that agents and people read as working context pointing at
// files that exist on the branch: every relative Markdown link in docs/, in each AGENTS.md and in
// .claude/skills resolves, and every repository path written in backticks in an AGENTS.md or a skill
// exists. Backticked paths inside docs/ and #anchors are not checked.
func TestDocsPathsResolve(t *testing.T) {
	// listedFiles skips when this variable is "1"; this check must never skip, so it fails without git.
	t.Setenv("ROBOTELOS_SKIP_LEGACY_NAME_CHECK", "")
	root := repo.Path(t)
	files := listedFiles(t, root)
	if len(files) == 0 {
		t.Fatal("git lists no files")
	}
	// Reading each directory that holds a listed file makes the go test cache notice new files.
	dirs := map[string]bool{}
	for _, f := range files {
		dirs[filepath.Dir(filepath.Join(root, filepath.FromSlash(f)))] = true
	}
	for d := range dirs {
		_, _ = os.ReadDir(d)
	}

	exists := newDocTree(root, files)
	var problems []docProblem
	scanned := 0
	for _, f := range files {
		links, paths := scansLinks(f), scansPaths(f)
		if !links && !paths {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if errors.Is(err, fs.ErrNotExist) {
			continue // deleted in the worktree, still in the index
		}
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		scanned++
		if links {
			problems = append(problems, markdownLinkProblems(f, data, exists)...)
		}
		if paths {
			problems = append(problems, backtickPathProblems(f, data, exists)...)
		}
	}
	if scanned == 0 {
		t.Fatal("no documents were scanned")
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// scansLinks reports whether the relative Markdown links of a file are checked.
func scansLinks(file string) bool {
	if !strings.HasSuffix(file, ".md") {
		return false
	}
	return strings.HasPrefix(file, "docs/") || scansPaths(file)
}

// scansPaths reports whether the backticked repository paths of a file are checked.
func scansPaths(file string) bool {
	if path.Base(file) == "AGENTS.md" {
		return true
	}
	return strings.HasPrefix(file, ".claude/skills/") && strings.HasSuffix(file, ".md")
}

// newDocTree returns an exists function over the listed files: the path must match a listed file or
// directory exactly, with case, and must be on the disk (a file deleted in the worktree stays in the
// index). The disk lookup also records the path for the go test cache.
func newDocTree(root string, files []string) func(string) bool {
	known := map[string]bool{"": true}
	for _, f := range files {
		known[f] = true
		for d := path.Dir(f); d != "." && !known[d]; d = path.Dir(d) {
			known[d] = true
		}
	}
	return func(p string) bool {
		if !known[p] {
			return false
		}
		_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(p)))
		return err == nil
	}
}

// resolveRepoPath joins a target to the directory of the file that names it (or to the root when the target
// starts with "/") and reports false when the result leaves the repository.
func resolveRepoPath(file, target string) (string, bool) {
	var p string
	if strings.HasPrefix(target, "/") {
		p = path.Clean(strings.TrimLeft(target, "/"))
	} else {
		p = path.Join(path.Dir(file), target)
	}
	if p == ".." || strings.HasPrefix(p, "../") {
		return "", false
	}
	if p == "." {
		p = ""
	}
	return p, true
}

// markdownLine is one line of a Markdown file outside fenced code blocks.
type markdownLine struct {
	number int
	text   string // the line with code spans blanked out
	spans  []string
}

// markdownLines splits content into lines, drops "\r", skips fenced code blocks and separates code spans.
func markdownLines(content []byte) []markdownLine {
	var out []markdownLine
	var fenceChar byte
	fenceLen := 0
	for i, raw := range strings.Split(string(content), "\n") {
		line := strings.TrimSuffix(raw, "\r")
		trimmed := strings.TrimLeft(line, " \t")
		if fenceLen > 0 {
			// The fence closes with a run of the same character at least as long and nothing after it.
			if n := runLength(trimmed, fenceChar); n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
				fenceLen = 0
			}
			continue
		}
		if c := firstByte(trimmed); c == '`' || c == '~' {
			// An opening backtick fence has no backtick in its info string.
			if n := runLength(trimmed, c); n >= 3 && (c == '~' || !strings.Contains(trimmed[n:], "`")) {
				fenceChar, fenceLen = c, n
				continue
			}
		}
		text, spans := splitCodeSpans(line)
		out = append(out, markdownLine{number: i + 1, text: text, spans: spans})
	}
	return out
}

func firstByte(s string) byte {
	if s == "" {
		return 0
	}
	return s[0]
}

func runLength(s string, c byte) int {
	n := 0
	for n < len(s) && s[n] == c {
		n++
	}
	return n
}

// splitCodeSpans returns the line with each code span replaced by spaces and the trimmed span contents.
// A run of backticks opens a span that closes at the next run of the same length on the line; an
// unmatched run is literal text.
func splitCodeSpans(line string) (string, []string) {
	var b strings.Builder
	var spans []string
	for i := 0; i < len(line); {
		if line[i] != '`' {
			b.WriteByte(line[i])
			i++
			continue
		}
		n := runLength(line[i:], '`')
		end := -1
		for j := i + n; j < len(line); {
			if line[j] != '`' {
				j++
				continue
			}
			m := runLength(line[j:], '`')
			if m == n {
				end = j
				break
			}
			j += m
		}
		if end < 0 {
			b.WriteString(line[i : i+n])
			i += n
			continue
		}
		spans = append(spans, strings.TrimSpace(line[i+n:end]))
		b.WriteString(strings.Repeat(" ", end+n-i))
		i = end + n
	}
	return b.String(), spans
}

// referenceDefinition matches a link reference definition "[label]: destination"; footnotes start with "^".
var referenceDefinition = regexp.MustCompile(`^ {0,3}\[([^\]^][^\]]*)\]:[ \t]*(<[^>]*>|\S+)`)

// linkScheme matches a URL scheme such as "https:" or "mailto:".
var linkScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// markdownLinkProblems reports the relative links of a Markdown file whose target does not exist.
func markdownLinkProblems(file string, content []byte, exists func(string) bool) []docProblem {
	var problems []docProblem
	for _, l := range markdownLines(content) {
		var dests []string
		if m := referenceDefinition.FindStringSubmatch(l.text); m != nil {
			dests = append(dests, strings.TrimSuffix(strings.TrimPrefix(m[2], "<"), ">"))
		}
		for rest := l.text; ; {
			i := strings.Index(rest, "](")
			if i < 0 {
				break
			}
			rest = rest[i+2:]
			if d, ok := inlineDestination(rest); ok {
				dests = append(dests, d)
			}
		}
		for _, d := range dests {
			if reason := linkProblem(file, d, exists); reason != "" {
				problems = append(problems, docProblem{file: file, line: l.number, target: d, reason: reason})
			}
		}
	}
	return problems
}

// inlineDestination reads the destination at the start of s, the text after "](": either "<...>", or
// everything up to whitespace or the ")" that balances the open parentheses.
func inlineDestination(s string) (string, bool) {
	s = strings.TrimLeft(s, " \t")
	if strings.HasPrefix(s, "<") {
		end := strings.IndexByte(s, '>')
		if end < 0 {
			return "", false
		}
		return s[1:end], true
	}
	depth := 0
	for i := range len(s) {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return s[:i], true
			}
			depth--
		case ' ', '\t':
			return s[:i], true
		}
	}
	return "", false // the link does not close on this line
}

// linkProblem returns why a link destination does not resolve, or "" when it does or is not checked.
func linkProblem(file, dest string, exists func(string) bool) string {
	if dest == "" || strings.HasPrefix(dest, "#") || linkScheme.MatchString(dest) {
		return "" // empty, an anchor in the same file, or an external URL
	}
	target, _, _ := strings.Cut(dest, "#")
	target, _, _ = strings.Cut(target, "?")
	if target == "" {
		return ""
	}
	decoded, err := url.PathUnescape(target)
	if err != nil {
		return "link target is not valid percent-encoding"
	}
	p, ok := resolveRepoPath(file, decoded)
	if !ok {
		return "link target leaves the repository"
	}
	if !exists(p) {
		return "link target does not exist"
	}
	return ""
}

// generatedPaths are backticked paths that name build output, which git does not list.
var generatedPaths = map[string]bool{
	"dist/": true, // GoReleaser output
}

// backtickPathProblems reports the backticked repository paths of a file that do not exist, relative to the
// repository root or to the directory of the file.
func backtickPathProblems(file string, content []byte, exists func(string) bool) []docProblem {
	var problems []docProblem
	for _, l := range markdownLines(content) {
		for _, v := range l.spans {
			if !looksLikeRepoPath(v) {
				continue
			}
			p := strings.TrimSuffix(v, "/")
			fromRoot, okRoot := resolveRepoPath("", p)
			fromFile, okFile := resolveRepoPath(file, p)
			switch {
			case !okRoot && !okFile:
				problems = append(problems, docProblem{file: file, line: l.number, target: v, reason: "path leaves the repository"})
			case (okRoot && exists(fromRoot)) || (okFile && exists(fromFile)):
			default:
				problems = append(problems, docProblem{file: file, line: l.number, target: v, reason: "path does not exist"})
			}
		}
	}
	return problems
}

// looksLikeRepoPath reports whether a backticked value is meant as a repository path. Values that are
// commands, URLs, issue references, Go import paths, placeholders or patterns are not.
func looksLikeRepoPath(v string) bool {
	switch {
	case !strings.Contains(v, "/"):
		return false
	case strings.ContainsAny(v, " \t"): // a command line
		return false
	case strings.Contains(v, "://"), strings.HasPrefix(v, "/"): // a URL, a slash command or an absolute path
		return false
	case strings.ContainsAny(v, "$#"): // shell expansion or an issue reference such as owner/repo#<n>
		return false
	case strings.ContainsAny(v, "<>*"), strings.Contains(v, "..."), strings.Contains(v, "NNNN"): // a placeholder or pattern
		return false
	case generatedPaths[v]:
		return false
	case strings.HasPrefix(v, "node_modules/"): // installed packages, which git ignores (ui/AGENTS.md is written by next dev)
		return false
	}
	// A first segment with a dot that is not a dot directory is a host name: a Go import path such as github.com/x/y.
	first, _, _ := strings.Cut(v, "/")
	return !strings.Contains(first, ".") || strings.HasPrefix(first, ".")
}

// fixtureTree answers "exists" from the listed files only: exact, case-sensitive, directories as prefixes.
func fixtureTree(files ...string) func(string) bool {
	return func(p string) bool {
		if p == "" {
			return true
		}
		for _, f := range files {
			if f == p || strings.HasPrefix(f, p+"/") {
				return true
			}
		}
		return false
	}
}

func problemStrings(ps []docProblem) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, fmt.Sprintf("%d:%s", p.line, p.target))
	}
	return out
}

func TestMarkdownLinkProblemsFixtures(t *testing.T) {
	tree := fixtureTree("docs/a.md", "docs/a b.md", "docs/a_(b).md", "docs/sub/c.md", "README.md", "cmd/x/main.go")
	for _, tc := range []struct {
		name, file, content string
		want                []string
	}{
		{"existing inline link", "docs/x.md", "see [a](a.md)\n", nil},
		{"missing inline link names line and target", "docs/x.md", "one\nsee [b](b.md)\n", []string{"2:b.md"}},
		{"missing image", "docs/x.md", "![pic](img/p.png)\n", []string{"1:img/p.png"}},
		{"fragment is stripped", "docs/x.md", "[a](a.md#part) [b](b.md#part)\n", []string{"1:b.md#part"}},
		{"query is stripped", "docs/x.md", "[a](a.md?plain=1)\n", nil},
		{"title is stripped", "docs/x.md", "[a](a.md \"Title\") [c](c.md 'T')\n", []string{"1:c.md"}},
		{"angle brackets with a space", "docs/x.md", "[a](<a b.md>)\n", nil},
		{"percent-encoded", "docs/x.md", "[a](a%20b.md)\n", nil},
		{"balanced parentheses", "docs/x.md", "[a](a_(b).md)\n", nil},
		{"directory link", "docs/x.md", "[sub](sub/) [sub2](sub)\n", nil},
		{"relative to the file directory", "docs/sub/c.md", "[a](../a.md) [r](../../README.md)\n", nil},
		{"root-absolute link", "docs/x.md", "[r](/README.md) [m](/missing.md)\n", []string{"1:/missing.md"}},
		{"escapes the root", "docs/x.md", "[e](../../outside.md)\n", []string{"1:../../outside.md"}},
		{"case must match", "docs/x.md", "[A](A.md)\n", []string{"1:A.md"}},
		{
			"external and anchors are skipped", "docs/x.md",
			"[h](http://x/y.md) [s](https://x/y.md) [m](mailto:a@b.c) [p](#part) [e]()\n", nil,
		},
		{"code span is skipped", "docs/x.md", "`[x](missing.md)` and ``[y](`m`.md)``\n", nil},
		{"backtick fence is skipped", "docs/x.md", "```\n[x](missing.md)\n```\n[y](gone.md)\n", []string{"4:gone.md"}},
		{"tilde fence is skipped", "docs/x.md", "~~~text\n[x](missing.md)\n~~~\n", nil},
		{"indented fence in a list", "docs/x.md", "- item\n  ```go\n  re := `[a](b)`\n  ```\n", nil},
		{"shorter run does not close the fence", "docs/x.md", "````\n```\n[x](missing.md)\n````\n", nil},
		{"reference definition", "docs/x.md", "[a]: a.md\n  [b]: <gone.md> \"T\"\n[^1]: a note\n", []string{"2:gone.md"}},
		{"CRLF line endings", "docs/x.md", "one\r\n[a](a.md)\r\n[b](b.md)\r\n", []string{"3:b.md"}},
		{"bad percent escape", "docs/x.md", "[a](a%zz.md)\n", []string{"1:a%zz.md"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := problemStrings(markdownLinkProblems(tc.file, []byte(tc.content), tree))
			if !slices.Equal(got, tc.want) {
				t.Errorf("problems = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestBacktickPathProblemsFixtures(t *testing.T) {
	tree := fixtureTree("cmd/robotelos-control-plane/main.go", "scripts/check.ps1", "harness/conformance/c.go", "db/tests/a.sql")
	for _, tc := range []struct {
		name, file, content string
		want                []string
	}{
		{"stale command folder", ".claude/skills/p/SKILL.md", "| x | `cmd/controlplane`, `cmd/robotelos-control-plane` |\n", []string{"1:cmd/controlplane"}},
		{"existing file and directory", "AGENTS.md", "`scripts/check.ps1` `db/tests/` `./scripts/check.ps1`\n", nil},
		{"relative to the file directory", "harness/AGENTS.md", "`conformance/` and `harness/conformance`\n", nil},
		{"missing names line", "AGENTS.md", "a\nb `scripts/gone.sh`\n", []string{"2:scripts/gone.sh"}},
		{"case must match", "AGENTS.md", "`Scripts/check.ps1`\n", []string{"1:Scripts/check.ps1"}},
		{
			"patterns and placeholders", "AGENTS.md",
			"`dependabot/...` `<type>/<issue>-<slug>` `docs/adr/NNNN-*.md` `cmd/<name>/` `docs/**/*.md`\n", nil,
		},
		{
			"commands, URLs, references, imports", "AGENTS.md",
			"`go test ./...` `https://github.com/x/y/` `/export-diagram` `robotelos/robotelos#<n>` " +
				"`github.com/robotelos/robotelos/internal/repo` `$(git merge-base a b)`\n", nil,
		},
		{"generated output directory", "AGENTS.md", "`dist/`\n", nil},
		{
			"installed packages", "ui/AGENTS.md",
			"`node_modules/next/dist/docs/` `node_modules/next/dist/server/lib/generate-agent-files.js`\n", nil,
		},
		{"no slash is not a path", "AGENTS.md", "`make check` `README.md`\n", nil},
		{"fenced block is skipped", "AGENTS.md", "```\n`scripts/gone.sh`\n```\n", nil},
		{"double backtick span", "AGENTS.md", "``scripts/gone.sh``\n", []string{"1:scripts/gone.sh"}},
		{"CRLF line endings", "AGENTS.md", "`scripts/check.ps1`\r\n`scripts/gone.sh`\r\n", []string{"2:scripts/gone.sh"}},
		{"escapes the root", "AGENTS.md", "`../outside/x`\n", []string{"1:../outside/x"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := problemStrings(backtickPathProblems(tc.file, []byte(tc.content), tree))
			if !slices.Equal(got, tc.want) {
				t.Errorf("problems = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDocProblemNamesFileLineAndTarget(t *testing.T) {
	ps := markdownLinkProblems("docs/x.md", []byte("\n[b](b.md)\n"), fixtureTree())
	if len(ps) != 1 {
		t.Fatalf("problems = %v, want one", ps)
	}
	if got, want := ps[0].String(), "docs/x.md:2: link target does not exist: b.md"; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestDocsPathsCheckSelectsFiles(t *testing.T) {
	for _, tc := range []struct {
		file         string
		links, paths bool
	}{
		{"docs/README.md", true, false},
		{"docs/adr/0002-x.md", true, false},
		{"AGENTS.md", true, true},
		{"db/AGENTS.md", true, true},
		{".claude/skills/dev/SKILL.md", true, true},
		{".claude/skills/dev/notes.md", true, true},
		{"README.md", false, false},
		{"docs/diagram.svg", false, false},
		{"site/content/docs/a.md", false, false},
		{"xdocs/a.md", false, false},
		{"NOTAGENTS.md", false, false},
	} {
		if got := scansLinks(tc.file); got != tc.links {
			t.Errorf("scansLinks(%q) = %v, want %v", tc.file, got, tc.links)
		}
		if got := scansPaths(tc.file); got != tc.paths {
			t.Errorf("scansPaths(%q) = %v, want %v", tc.file, got, tc.paths)
		}
	}
}

// A file still in the git index but deleted in the worktree does not exist, and the match is case-sensitive.
func TestDocTreeNeedsTheListAndTheDisk(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"docs/a.md", "docs/sub/b.md"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(f)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exists := newDocTree(root, []string{"docs/a.md", "docs/sub/b.md", "docs/deleted.md"})
	for _, tc := range []struct {
		p    string
		want bool
	}{
		{"docs/a.md", true},
		{"docs/sub", true},
		{"docs", true},
		{"", true},
		{"docs/deleted.md", false},
		{"docs/A.md", false},
		{"docs/su", false},
		{"docs/c.md", false},
	} {
		if got := exists(tc.p); got != tc.want {
			t.Errorf("exists(%q) = %v, want %v", tc.p, got, tc.want)
		}
	}
}
