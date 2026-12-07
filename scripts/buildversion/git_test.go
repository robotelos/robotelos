// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)
	cmd := exec.CommandContext(t.Context(), "git", full...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRepo(t *testing.T, commits int) string {
	t.Helper()
	requireGit(t)
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	for range commits {
		git(t, dir, "commit", "-q", "--allow-empty", "-m", "c")
	}
	return dir
}

func resultOf(t *testing.T, dir string) Result {
	t.Helper()
	f, err := collectFacts(t.Context(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	r, err := Compute(f)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCollectFactsWithoutATag(t *testing.T) {
	dir := newRepo(t, 3)
	f, err := collectFacts(t.Context(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !f.NoTag || f.Count != 3 || f.Dirty || f.Shallow || f.Branch != "main" || len(f.Commit) != 40 || f.CommitTime.IsZero() {
		t.Fatalf("facts %+v", f)
	}
	r := resultOf(t, dir)
	if r.Version != "0.0.0-dev.3+"+f.Commit[:7] || r.TreeState != "clean" || r.Commit != f.Commit {
		t.Fatalf("result %+v", r)
	}
}

func TestCollectFactsTagsAndCommitsAfterATag(t *testing.T) {
	dir := newRepo(t, 2)
	git(t, dir, "tag", "v0.1.0")
	if r := resultOf(t, dir); r.Version != "0.1.0" || !r.IsStable || !strings.HasPrefix(r.ImageTags, "0.1.0 0.1 latest sha-") {
		t.Fatalf("stable tag: %+v", r)
	}
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "more")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "more")
	sha7 := git(t, dir, "rev-parse", "--short=7", "HEAD")
	if r := resultOf(t, dir); r.Version != "0.1.1-dev.2+"+sha7 {
		t.Fatalf("after a tag: %+v", r)
	}
	git(t, dir, "tag", "v0.2.0-rc.1")
	if r := resultOf(t, dir); r.Version != "0.2.0-rc.1" || r.IsStable || strings.Contains(r.ImageTags, "latest") {
		t.Fatalf("rc tag: %+v", r)
	}
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "more")
	sha7 = git(t, dir, "rev-parse", "--short=7", "HEAD")
	if r := resultOf(t, dir); r.Version != "0.2.0-rc.1.dev.1+"+sha7 {
		t.Fatalf("after an rc: %+v", r)
	}
}

func TestCollectFactsIgnoresTagsThatAreNotVersions(t *testing.T) {
	dir := newRepo(t, 1)
	git(t, dir, "tag", "nightly")
	if r := resultOf(t, dir); !strings.HasPrefix(r.Version, "0.0.0-dev.1+") {
		t.Fatalf("result %+v", r)
	}
}

func TestCollectFactsRefusesATagThatIsNotSemver(t *testing.T) {
	dir := newRepo(t, 1)
	git(t, dir, "tag", "v1.2")
	f, err := collectFacts(t.Context(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Compute(f); err == nil || !strings.Contains(err.Error(), "Semantic Versioning") {
		t.Fatalf("error %v", err)
	}
}

func TestCollectFactsDirtyTree(t *testing.T) {
	dir := newRepo(t, 1)
	git(t, dir, "tag", "v0.1.0")
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := resultOf(t, dir)
	if r.Version != "0.1.0+dirty" || r.TreeState != "dirty" || r.IsPublishable || r.ImageTags != "" {
		t.Fatalf("result %+v", r)
	}
}

// A user's status.showUntrackedFiles=no must not make a tree with untracked files look clean.
func TestCollectFactsUntrackedFilesCountEvenWhenGitConfigHidesThem(t *testing.T) {
	dir := newRepo(t, 1)
	git(t, dir, "tag", "v0.1.0")
	git(t, dir, "config", "status.showUntrackedFiles", "no")
	if err := os.WriteFile(filepath.Join(dir, "untracked.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := resultOf(t, dir); r.TreeState != "dirty" || r.IsPublishable {
		t.Fatalf("an untracked file must make the tree dirty: %+v", r)
	}
}

func TestCollectFactsDetachedHeadHasNoBranch(t *testing.T) {
	dir := newRepo(t, 2)
	git(t, dir, "checkout", "-q", "--detach")
	f, err := collectFacts(t.Context(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if f.Branch != "" {
		t.Fatalf("branch %q", f.Branch)
	}
}

func TestShallowCloneFailsAndNamesFetchDepth(t *testing.T) {
	src := newRepo(t, 3)
	git(t, src, "tag", "v0.1.0")
	dst := cloneShallow(t, src)
	f, err := collectFacts(t.Context(), dst, "")
	if err != nil {
		t.Fatal(err)
	}
	if !f.Shallow {
		t.Fatalf("facts %+v", f)
	}
	if _, err := Compute(f); err == nil || !strings.Contains(err.Error(), "fetch-depth: 0") {
		t.Fatalf("error %v", err)
	}
}

// cloneShallow makes a depth-1 clone of src through a file URL (a plain path would be a full local clone).
func cloneShallow(t *testing.T, src string) string {
	t.Helper()
	url := filepath.ToSlash(src)
	if !strings.HasPrefix(url, "/") {
		url = "/" + url
	}
	dst := filepath.Join(t.TempDir(), "clone")
	git(t, filepath.Dir(dst), "clone", "-q", "--depth", "1", "file://"+url, dst)
	return dst
}

func TestCollectFactsOutsideARepositoryFails(t *testing.T) {
	requireGit(t)
	dir := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	if _, err := collectFacts(t.Context(), dir, ""); err == nil {
		t.Fatal("no error outside a repository")
	}
}

func TestCollectFactsWithTagPicksThatTagWhenTwoTagsShareACommit(t *testing.T) {
	dir := newRepo(t, 2)
	git(t, dir, "tag", "-a", "-m", "rc", "v0.1.0-rc.1")
	git(t, dir, "tag", "v0.1.0")
	for tag, want := range map[string]string{"v0.1.0": "0.1.0", "v0.1.0-rc.1": "0.1.0-rc.1"} {
		f, err := collectFacts(t.Context(), dir, tag)
		if err != nil {
			t.Fatal(err)
		}
		r, err := Compute(f)
		if err != nil || r.Version != want {
			t.Fatalf("tag %s: %+v %v", tag, r, err)
		}
	}
}

func TestCollectFactsWithTagRefusesATagThatIsNotOnHead(t *testing.T) {
	dir := newRepo(t, 1)
	git(t, dir, "tag", "v0.1.0")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "more")
	for _, tag := range []string{"v0.1.0", "v0.9.9"} {
		f, err := collectFacts(t.Context(), dir, tag)
		if err == nil {
			_, err = Compute(f)
		}
		if err == nil || !strings.Contains(err.Error(), "tag "+tag+" is not on HEAD") {
			t.Fatalf("tag %s: error %v", tag, err)
		}
	}
}

func TestCollectFactsWithTagRefusesWhatIsNotAVersionTag(t *testing.T) {
	dir := newRepo(t, 1)
	for _, tag := range []string{"0.1.0", "v*", "v1.2", "--all"} {
		if _, err := collectFacts(t.Context(), dir, tag); err == nil || !strings.Contains(err.Error(), "Semantic Versioning") {
			t.Fatalf("tag %q: error %v", tag, err)
		}
	}
}

func TestListTags(t *testing.T) {
	dir := newRepo(t, 1)
	git(t, dir, "tag", "v0.1.0")
	git(t, dir, "tag", "-a", "-m", "rc", "v0.1.0-rc.1")
	git(t, dir, "tag", "nightly")
	tags, err := listTags(t.Context(), dir)
	if err != nil || len(tags) != 2 {
		t.Fatalf("tags %v err %v", tags, err)
	}
	empty := newRepo(t, 1)
	if tags, err := listTags(t.Context(), empty); err != nil || len(tags) != 0 {
		t.Fatalf("no tags: %v %v", tags, err)
	}
	if _, err := listTags(t.Context(), t.TempDir()); err == nil {
		t.Fatal("outside a repository")
	}
}
