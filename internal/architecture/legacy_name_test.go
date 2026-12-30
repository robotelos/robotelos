// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
)

// The retired product name and the name of the commercial UI starter kit the earlier version
// was based on must not appear in a file name or in file content.
//
// Limits: this is a byte scan for the ASCII name, ignoring case. It does not see
// compressed content (PNG, zip, gz, PDF streams), UTF-16 text, text drawn inside
// images, or commit metadata. The exact imported issue archive preserves the
// original bytes for source provenance.
//
// The names are built from fragments so that this source does not contain them.
const (
	legacyName = "ma" + "sa" + "ic"
	kitName    = "maker" + "kit"
)

// retiredNames are lower-case ASCII letters only: containsFold folds case with a bit trick that is valid for letters.
var retiredNames = []string{legacyName, kitName}

// firstRetired returns the lowest offset at which any retired name occurs in data, or -1.
func firstRetired(data []byte) int {
	best := -1
	for _, name := range retiredNames {
		if off := containsFold(data, name); off >= 0 && (best < 0 || off < best) {
			best = off
		}
	}
	return best
}

// containsFold reports the first offset of needle (lower-case ASCII) in data, ignoring ASCII case, or -1.
func containsFold(data []byte, needle string) int {
	n := len(needle)
	for i := 0; i+n <= len(data); i++ {
		if data[i]|0x20 != needle[0] {
			continue
		}
		j := 1
		for ; j < n; j++ {
			if data[i+j]|0x20 != needle[j] {
				break
			}
		}
		if j == n {
			return i
		}
	}
	return -1
}

func TestContainsFoldFindsOnlyTheNameIgnoringCase(t *testing.T) {
	needle := legacyName
	mixed := strings.ToUpper(needle[:2]) + needle[2:]
	for _, tc := range []struct {
		in   string
		want int
	}{
		{"", -1},
		{needle[:len(needle)-1], -1},
		{"xx" + mixed, 2},
		{needle, 0},
		{needle[:2] + needle, 2},
		{strings.ToUpper(needle) + "!", 0},
	} {
		if got := containsFold([]byte(tc.in), needle); got != tc.want {
			t.Errorf("containsFold(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// listedFiles returns the tracked and the untracked, not ignored files of the worktree.
func listedFiles(t *testing.T, root string) []string {
	t.Helper()
	skip := os.Getenv("ROBOTELOS_SKIP_LEGACY_NAME_CHECK") == "1"
	gitBin, err := exec.LookPath("git")
	if err != nil {
		if skip {
			t.Skipf("git is not available: %v", err)
		}
		t.Fatalf("git is needed to list the files of the worktree (set ROBOTELOS_SKIP_LEGACY_NAME_CHECK=1 to skip): %v", err)
	}
	cmd := exec.CommandContext(t.Context(), gitBin, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	cmd.Dir = root
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		if skip {
			t.Skipf("git ls-files failed: %v", err)
		}
		t.Fatalf("git ls-files failed, is this a git worktree (set ROBOTELOS_SKIP_LEGACY_NAME_CHECK=1 to skip)? %v: %s", err, errOut.String())
	}
	seen := map[string]bool{}
	var files []string
	for p := range strings.SplitSeq(out.String(), "\x00") {
		if p != "" && !seen[p] {
			seen[p] = true
			files = append(files, p)
		}
	}
	return files
}

func TestNoFileCarriesTheLegacyName(t *testing.T) {
	root := repoRoot(t)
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

	type hit struct {
		path string
		msgs []string
	}
	var (
		mu   sync.Mutex
		hits []hit
		wg   sync.WaitGroup
	)
	jobs := make(chan string)
	for range min(runtime.GOMAXPROCS(0), 8) {
		wg.Go(func() {
			for f := range jobs {
				var msgs []string
				if firstRetired([]byte(f)) >= 0 {
					msgs = append(msgs, "the path contains the retired name")
				}
				full := filepath.Join(root, filepath.FromSlash(f))
				if info, err := os.Lstat(full); err != nil {
					if os.IsNotExist(err) {
						continue // deleted in the worktree, still in the index
					}
					msgs = append(msgs, fmt.Sprintf("cannot stat: %v", err))
				} else if info.Mode().Type() == fs.FileMode(0) {
					data, err := os.ReadFile(full)
					if err != nil {
						msgs = append(msgs, fmt.Sprintf("cannot read: %v", err))
					} else if off := firstRetired(data); off >= 0 && !matchesPinnedArchive(f, data, importedIssueArchive, importedIssueArchiveDigest) {
						msgs = append(msgs, fmt.Sprintf("the content contains the retired name at byte offset %d", off))
					}
				}
				if len(msgs) > 0 {
					mu.Lock()
					hits = append(hits, hit{f, msgs})
					mu.Unlock()
				}
			}
		})
	}
	for _, f := range files {
		jobs <- f
	}
	close(jobs)
	wg.Wait()

	sort.Slice(hits, func(i, j int) bool { return hits[i].path < hits[j].path })
	const limit = 50
	for i, h := range hits {
		if i == limit {
			t.Errorf("and %d more files", len(hits)-limit)
			break
		}
		t.Errorf("%s: %s", h.path, strings.Join(h.msgs, "; "))
	}
}

func TestFirstRetiredFindsEitherName(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int
	}{
		{"nothing here", -1},
		{"a " + strings.ToUpper(kitName), 2},
		{"a " + legacyName + " and " + kitName, 2},
		{kitName + " then " + legacyName, 0},
	} {
		if got := firstRetired([]byte(tc.in)); got != tc.want {
			t.Errorf("firstRetired(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
