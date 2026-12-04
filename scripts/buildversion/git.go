// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// collectFacts asks git in dir (the current directory when empty) for the Facts.
// With a tag, the version is that of the tag: git describe looks at that tag only, and Compute refuses the facts when the
// tag is not on HEAD.
func collectFacts(ctx context.Context, dir, tag string) (Facts, error) {
	var f Facts
	match := "v*"
	if tag != "" {
		// The tag is a glob for git describe: only a plain version tag may reach it.
		if _, _, err := parseTag(tag); err != nil {
			return f, err
		}
		match, f.Tag = tag, tag
	}
	shallow, err := gitOutput(ctx, dir, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return f, err
	}
	f.Shallow = shallow == "true"

	describe, err := gitOutput(ctx, dir, "describe", "--tags", "--match", match, "--long")
	switch {
	case err == nil:
		f.Describe = describe
	case strings.Contains(err.Error(), "No names found"), strings.Contains(err.Error(), "No tags can describe"):
		f.NoTag = true
	default:
		return f, err
	}

	count, err := gitOutput(ctx, dir, "rev-list", "--count", "HEAD")
	if err != nil {
		return f, err
	}
	if f.Count, err = strconv.Atoi(count); err != nil {
		return f, fmt.Errorf("git rev-list --count printed %q: %w", count, err)
	}
	status, err := gitOutput(ctx, dir, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return f, err
	}
	f.Dirty = status != ""
	if f.Commit, err = gitOutput(ctx, dir, "rev-parse", "HEAD"); err != nil {
		return f, err
	}
	seconds, err := gitOutput(ctx, dir, "show", "-s", "--format=%ct", "HEAD")
	if err != nil {
		return f, err
	}
	unix, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return f, fmt.Errorf("git show printed commit time %q: %w", seconds, err)
	}
	f.CommitTime = time.Unix(unix, 0)
	if f.Branch, err = gitOutput(ctx, dir, "branch", "--show-current"); err != nil {
		return f, err
	}
	return f, nil
}

// gitOutput runs git and returns its trimmed standard output. The error carries git's standard error.
func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// GIT_OPTIONAL_LOCKS=0: a read-only status must not take the index lock, which would race with a concurrent git.
	cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_OPTIONAL_LOCKS=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), errors.New(msg))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// listTags returns every tag that matches v*, one entry per tag.
func listTags(ctx context.Context, dir string) ([]string, error) {
	out, err := gitOutput(ctx, dir, "tag", "--list", "v*")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}
