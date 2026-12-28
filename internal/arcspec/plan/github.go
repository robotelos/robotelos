// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// GitHubIssue is the scope snapshot used to bind a plan to one issue body.
type GitHubIssue struct {
	Repository string `json:"repository"`
	Number     int    `json:"number"`
	Title      string `json:"title"`
	Body       string `json:"body"`
	URL        string `json:"url"`
	State      string `json:"state"`
	UpdatedAt  string `json:"updatedAt"`
}

type GitHubComment struct {
	ID     int64  `json:"id"`
	Body   string `json:"body"`
	URL    string `json:"html_url"`
	Author string `json:"-"`
}

// Store is the narrow persistence interface used by plan lifecycle commands.
type Store interface {
	AuthenticatedUser(context.Context) (string, error)
	GetIssue(context.Context, string, int) (GitHubIssue, error)
	ListIssueComments(context.Context, string, int) ([]GitHubComment, error)
	CreateIssueComment(context.Context, string, int, string) (GitHubComment, error)
	EditIssueComment(context.Context, string, int64, string) (GitHubComment, error)
}

// GHRunner permits deterministic tests without live GitHub mutations.
type GHRunner interface {
	Run(context.Context, []string, []byte) ([]byte, error)
}

type execGHRunner struct{}

// BoundedGHRunner permits callers with tighter response envelopes to stop
// buffering at their own limit instead of relying on the runner default.
type BoundedGHRunner interface {
	RunBounded(context.Context, []string, []byte, int) ([]byte, error)
}

const (
	maxGHStdoutBytes = 32 << 20
	maxGHStderrBytes = 64 << 10
	maxGHCommandTime = 60 * time.Second
	maxGHWaitDelay   = 2 * time.Second
)

type boundedBuffer struct {
	buffer bytes.Buffer
	limit  int
}

func (buffer *boundedBuffer) Write(value []byte) (int, error) {
	remaining := buffer.limit - buffer.buffer.Len()
	if remaining <= 0 {
		return 0, fmt.Errorf("command output exceeds %d bytes", buffer.limit)
	}
	if len(value) > remaining {
		_, _ = buffer.buffer.Write(value[:remaining])
		return remaining, fmt.Errorf("command output exceeds %d bytes", buffer.limit)
	}
	return buffer.buffer.Write(value)
}

func (execGHRunner) Run(ctx context.Context, args []string, input []byte) ([]byte, error) {
	return (execGHRunner{}).RunBounded(ctx, args, input, maxGHStdoutBytes)
}

func (execGHRunner) RunBounded(ctx context.Context, args []string, input []byte, maxOutputBytes int) ([]byte, error) {
	if maxOutputBytes < 1 || maxOutputBytes > maxGHStdoutBytes {
		return nil, fmt.Errorf("GitHub command output limit must be between 1 and %d bytes", maxGHStdoutBytes)
	}
	boundedContext, cancel := context.WithTimeout(ctx, maxGHCommandTime)
	defer cancel()
	command := exec.CommandContext(boundedContext, "gh", args...)
	command.WaitDelay = maxGHWaitDelay
	if input != nil {
		command.Stdin = bytes.NewReader(input)
	}
	var output, stderr boundedBuffer
	output.limit = maxOutputBytes
	stderr.limit = maxGHStderrBytes
	command.Stdout = &output
	command.Stderr = &stderr
	err := command.Run()
	if err != nil {
		message := strings.TrimSpace(stderr.buffer.String())
		if message != "" {
			return nil, fmt.Errorf("gh command failed: %s", message)
		}
		return nil, fmt.Errorf("gh command failed: %w", err)
	}
	return output.buffer.Bytes(), nil
}

// GHStore uses the authenticated GitHub CLI and does not create or store credentials.
type GHStore struct {
	Runner GHRunner
}

func NewGHStore() GHStore { return GHStore{Runner: execGHRunner{}} }

func (store GHStore) runner() GHRunner {
	if store.Runner == nil {
		return execGHRunner{}
	}
	return store.Runner
}

func (store GHStore) AuthenticatedUser(ctx context.Context) (string, error) {
	output, err := store.runner().Run(ctx, []string{"api", "user"}, nil)
	if err != nil {
		return "", fmt.Errorf("read authenticated GitHub user: %w", err)
	}
	var user struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(output, &user); err != nil || strings.TrimSpace(user.Login) == "" {
		return "", errors.New("GitHub CLI returned an invalid authenticated-user response")
	}
	return user.Login, nil
}

func (store GHStore) GetIssue(ctx context.Context, repository string, number int) (GitHubIssue, error) {
	if err := validateRepository(repository); err != nil {
		return GitHubIssue{}, err
	}
	if number < 1 {
		return GitHubIssue{}, errors.New("issue number must be positive")
	}
	// The REST endpoint also works where GitHub GraphQL is not available, which
	// `gh issue view` needs.
	output, err := store.runner().Run(ctx, []string{"api", "repos/" + repository + "/issues/" + strconv.Itoa(number)}, nil)
	if err != nil {
		return GitHubIssue{}, fmt.Errorf("read GitHub issue %s#%d: %w", repository, number, err)
	}
	var wire struct {
		Number    int    `json:"number"`
		Title     string `json:"title"`
		Body      string `json:"body"`
		URL       string `json:"html_url"`
		State     string `json:"state"`
		UpdatedAt string `json:"updated_at"`
	}
	if err := json.Unmarshal(output, &wire); err != nil {
		return GitHubIssue{}, fmt.Errorf("decode GitHub issue %s#%d: %w", repository, number, err)
	}
	issue := GitHubIssue{Number: wire.Number, Title: wire.Title, Body: TrimIssueAttribution(wire.Body), URL: wire.URL, State: strings.ToUpper(wire.State), UpdatedAt: wire.UpdatedAt}
	if issue.Number != number {
		return GitHubIssue{}, fmt.Errorf("GitHub returned issue %d for requested issue %d", issue.Number, number)
	}
	issue.Repository = repository
	return issue, nil
}

func (store GHStore) ListIssueComments(ctx context.Context, repository string, number int) ([]GitHubComment, error) {
	if err := validateRepository(repository); err != nil {
		return nil, err
	}
	if number < 1 {
		return nil, errors.New("issue number must be positive")
	}
	endpoint := "repos/" + repository + "/issues/" + strconv.Itoa(number) + "/comments"
	output, err := store.runner().Run(ctx, []string{"api", "--paginate", endpoint}, nil)
	if err != nil {
		return nil, fmt.Errorf("list comments for %s#%d: %w", repository, number, err)
	}
	comments, err := decodeComments(output)
	if err != nil {
		return nil, fmt.Errorf("decode comments for %s#%d: %w", repository, number, err)
	}
	return comments, nil
}

func (store GHStore) CreateIssueComment(ctx context.Context, repository string, number int, body string) (GitHubComment, error) {
	if err := validateRepository(repository); err != nil {
		return GitHubComment{}, err
	}
	if number < 1 {
		return GitHubComment{}, errors.New("issue number must be positive")
	}
	return store.writeComment(ctx, "POST", "repos/"+repository+"/issues/"+strconv.Itoa(number)+"/comments", body)
}

func (store GHStore) EditIssueComment(ctx context.Context, repository string, commentID int64, body string) (GitHubComment, error) {
	if err := validateRepository(repository); err != nil {
		return GitHubComment{}, err
	}
	if commentID < 1 {
		return GitHubComment{}, errors.New("comment ID must be positive")
	}
	return store.writeComment(ctx, "PATCH", "repos/"+repository+"/issues/comments/"+strconv.FormatInt(commentID, 10), body)
}

func (store GHStore) writeComment(ctx context.Context, method, endpoint, body string) (GitHubComment, error) {
	input, err := json.Marshal(struct {
		Body string `json:"body"`
	}{Body: body})
	if err != nil {
		return GitHubComment{}, fmt.Errorf("encode GitHub comment request: %w", err)
	}
	output, err := store.runner().Run(ctx, []string{"api", "-X", method, endpoint, "--input", "-"}, input)
	if err != nil {
		return GitHubComment{}, err
	}
	comment, err := decodeComment(output)
	if err != nil {
		return GitHubComment{}, fmt.Errorf("decode GitHub comment response: %w", err)
	}
	return comment, nil
}

func decodeComments(data []byte) ([]GitHubComment, error) {
	var comments []GitHubComment
	var add func(any) error
	add = func(item any) error {
		switch item := item.(type) {
		case []any:
			for _, child := range item {
				if err := add(child); err != nil {
					return err
				}
			}
		case map[string]any:
			encoded, err := json.Marshal(item)
			if err != nil {
				return fmt.Errorf("encode GitHub API input: %w", err)
			}
			comment, err := decodeComment(encoded)
			if err != nil {
				return err
			}
			comments = append(comments, comment)
		default:
			return fmt.Errorf("unexpected paginated comment value %T", item)
		}
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	for {
		var value any
		err := decoder.Decode(&value)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode issue comment page: %w", err)
		}
		if err := add(value); err != nil {
			return nil, err
		}
	}
	return comments, nil
}

func decodeComment(data []byte) (GitHubComment, error) {
	var wire struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
		URL  string `json:"html_url"`
		User struct {
			Login string `json:"login"`
		} `json:"user"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return GitHubComment{}, fmt.Errorf("decode issue comment: %w", err)
	}
	if wire.ID < 1 {
		return GitHubComment{}, errors.New("comment response has no numeric ID")
	}
	return GitHubComment{ID: wire.ID, Body: trimManagedAttribution(wire.Body), URL: wire.URL, Author: wire.User.Login}, nil
}

// cloudAttribution is the line that Claude Code cloud sessions append to every
// issue and comment they write to GitHub. The session cannot leave it out.
const cloudAttribution = "---\n_Generated by [Claude Code](https://claude.ai/code)_"

// TrimIssueAttribution removes cloudAttribution from the end of an issue body,
// so that the body compares equal to what was written.
func TrimIssueAttribution(body string) string {
	return strings.TrimSuffix(body, "\n\n"+cloudAttribution)
}

// trimManagedAttribution removes cloudAttribution after the end marker of a
// managed plan comment, so that the canonical content compares equal to what
// was written. Any other text outside the marker stays and is rejected by
// ParseComment.
func trimManagedAttribution(body string) string {
	managed, trailer, found := strings.Cut(body, MarkerEnd)
	if !found || strings.TrimSpace(trailer) != cloudAttribution {
		return body
	}
	return managed + MarkerEnd + "\n"
}

func validateRepository(repository string) error {
	parts := strings.Split(repository, "/")
	if !repositoryPattern.MatchString(repository) || len(parts) != 2 || parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." {
		return errors.New("repository must use owner/name form")
	}
	return nil
}
