// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/arcspec"
)

const (
	issueSnapshotQuery          = `query($owner:String!,$name:String!,$after:String){repository(owner:$owner,name:$name){nameWithOwner url visibility isPrivate issues(first:100,states:[OPEN,CLOSED],after:$after,orderBy:{field:CREATED_AT,direction:ASC}){totalCount nodes{number title body state updatedAt authorAssociation labels(first:100){nodes{name} pageInfo{hasNextPage}} issueType{name} parent{number repository{nameWithOwner}}} pageInfo{hasNextPage endCursor}}}}`
	issueSnapshotMaxBodyBytes   = 32 << 20
	issueSnapshotMaxOutputBytes = 16 << 20
	issueSnapshotMaxAge         = 24 * time.Hour
)

type snapshotRepositoryInfo struct {
	FullName   string
	Visibility string
	Private    bool
}

type issueSnapshotPage struct {
	Issues         []arcspec.RemoteIssue
	TotalCount     int
	HasNextPage    bool
	EndCursor      string
	LabelsComplete bool
	// Outside counts the issues of the page that people outside the project opened.
	Outside int
}

type issueSnapshotSource interface {
	RepositoryInfo(context.Context, string) (snapshotRepositoryInfo, error)
	IssuePage(context.Context, string, string) (issueSnapshotPage, error)
}

type githubRepositoryInfo struct {
	FullName   string `json:"full_name"`
	HTMLURL    string `json:"html_url"`
	Visibility string `json:"visibility"`
	Private    bool   `json:"private"`
}

var errSnapshotRepositoryNotPublic = errors.New("snapshot repository visibility is not public or could not be verified")

type githubGraphQLIssueResponse struct {
	Errors []json.RawMessage `json:"errors"`
	Data   struct {
		Repository *struct {
			NameWithOwner string `json:"nameWithOwner"`
			URL           string `json:"url"`
			Visibility    string `json:"visibility"`
			IsPrivate     bool   `json:"isPrivate"`
			Issues        *struct {
				TotalCount int `json:"totalCount"`
				Nodes      []struct {
					Number    int    `json:"number"`
					Title     string `json:"title"`
					Body      string `json:"body"`
					State     string `json:"state"`
					UpdatedAt string `json:"updatedAt"`
					// Relation of the author to the repository, such as MEMBER or NONE.
					AuthorAssociation string `json:"authorAssociation"`
					Labels            struct {
						Nodes []struct {
							Name string `json:"name"`
						} `json:"nodes"`
						PageInfo struct {
							HasNextPage bool `json:"hasNextPage"`
						} `json:"pageInfo"`
					} `json:"labels"`
					IssueType *struct {
						Name string `json:"name"`
					} `json:"issueType"`
					Parent *struct {
						Number     int `json:"number"`
						Repository struct {
							NameWithOwner string `json:"nameWithOwner"`
						} `json:"repository"`
					} `json:"parent"`
				} `json:"nodes"`
				PageInfo struct {
					HasNextPage bool   `json:"hasNextPage"`
					EndCursor   string `json:"endCursor"`
				} `json:"pageInfo"`
			} `json:"issues"`
		} `json:"repository"`
	} `json:"data"`
}

func (store ghBacklogIssueStore) RepositoryInfo(ctx context.Context, repository string) (snapshotRepositoryInfo, error) {
	if !validBacklogRepository(repository) {
		return snapshotRepositoryInfo{}, errors.New("repository must use owner/name form")
	}
	output, err := store.runBounded(ctx, []string{"api", "repos/" + repository}, nil, 1<<20)
	if err != nil || len(output) > 1<<20 {
		return snapshotRepositoryInfo{}, errors.New("could not verify repository visibility")
	}
	var info githubRepositoryInfo
	if err := json.Unmarshal(output, &info); err != nil {
		return snapshotRepositoryInfo{}, errors.New("could not decode repository visibility")
	}
	if !strings.EqualFold(info.FullName, repository) || info.Private || !strings.EqualFold(info.Visibility, "public") || !isCanonicalRepositoryURL(info.HTMLURL, repository) {
		return snapshotRepositoryInfo{}, errors.New("selected GitHub repository is not verified public")
	}
	return snapshotRepositoryInfo{FullName: info.FullName, Visibility: info.Visibility, Private: info.Private}, nil
}

func isCanonicalRepositoryURL(value, repository string) bool {
	parsed, err := url.ParseRequestURI(value)
	if err != nil || parsed.Scheme != "https" || parsed.Host != "github.com" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.RawPath != "" {
		return false
	}
	return strings.EqualFold(parsed.Path, "/"+repository)
}

func (store ghBacklogIssueStore) IssuePage(ctx context.Context, repository, cursor string) (issueSnapshotPage, error) {
	if !validBacklogRepository(repository) || len(cursor) > 1024 || strings.ContainsAny(cursor, "\r\n\x00") {
		return issueSnapshotPage{}, errors.New("invalid issue snapshot page request")
	}
	owner, name, _ := strings.Cut(repository, "/")
	args := []string{"api", "graphql", "-f", "query=" + issueSnapshotQuery, "-f", "owner=" + owner, "-f", "name=" + name}
	if cursor != "" {
		args = append(args, "-f", "after="+cursor)
	}
	output, err := store.runBounded(ctx, args, nil, issueSearchMaxResponseBytes)
	if err != nil || len(output) > issueSearchMaxResponseBytes {
		return issueSnapshotPage{}, errors.New("GitHub issue snapshot page unavailable")
	}
	var response githubGraphQLIssueResponse
	if err := json.Unmarshal(output, &response); err != nil {
		return issueSnapshotPage{}, errors.New("GitHub issue snapshot page unavailable")
	}
	if response.Data.Repository == nil || !strings.EqualFold(response.Data.Repository.NameWithOwner, repository) || !strings.EqualFold(response.Data.Repository.Visibility, "public") || response.Data.Repository.IsPrivate || !isCanonicalRepositoryURL(response.Data.Repository.URL, repository) {
		return issueSnapshotPage{}, errSnapshotRepositoryNotPublic
	}
	if len(response.Errors) != 0 || response.Data.Repository.Issues == nil {
		return issueSnapshotPage{}, errors.New("GitHub issue snapshot page unavailable")
	}
	connection := response.Data.Repository.Issues
	if !strings.EqualFold(response.Data.Repository.NameWithOwner, repository) || connection.TotalCount < 0 || len(connection.Nodes) > issueSearchPageSize {
		return issueSnapshotPage{}, errors.New("GitHub issue snapshot page has invalid repository or counts")
	}
	page := issueSnapshotPage{TotalCount: connection.TotalCount, HasNextPage: connection.PageInfo.HasNextPage, EndCursor: connection.PageInfo.EndCursor, LabelsComplete: true, Issues: make([]arcspec.RemoteIssue, 0, len(connection.Nodes))}
	for _, node := range connection.Nodes {
		// The page is part of the product site, so it takes no text from outside the project.
		// The token of a workflow sees a member with a private membership only as a
		// contributor, which is someone with a merged commit.
		switch node.AuthorAssociation {
		case "OWNER", "MEMBER", "COLLABORATOR", "CONTRIBUTOR":
		default:
			page.Outside++
			continue
		}
		state := strings.ToLower(node.State)
		if state != "open" && state != "closed" || node.Number < 1 {
			return issueSnapshotPage{}, errors.New("GitHub issue snapshot page has an invalid issue record")
		}
		labels := make([]string, 0, len(node.Labels.Nodes))
		for _, label := range node.Labels.Nodes {
			labels = append(labels, label.Name)
		}
		if node.Labels.PageInfo.HasNextPage {
			page.LabelsComplete = false
		}
		remote := arcspec.RemoteIssue{Number: node.Number, Title: node.Title, Body: node.Body, State: state, UpdatedAt: node.UpdatedAt, URL: fmt.Sprintf("https://github.com/%s/issues/%d", strings.ToLower(repository), node.Number), Labels: labels, NativeParentCapability: "supported", NativeParentKnown: true}
		if node.IssueType != nil {
			kind := node.IssueType.Name
			remote.Type = &kind
		}
		if node.Parent != nil {
			parentNumber := node.Parent.Number
			remote.NativeParentIssue = &parentNumber
			remote.NativeParentRepository = node.Parent.Repository.NameWithOwner
		}
		page.Issues = append(page.Issues, remote)
	}
	return page, nil
}

func fetchIssueSnapshot(ctx context.Context, source issueSnapshotSource, repository, retrievedAt, catalogPath string, model *arcspec.Model) (arcspec.IssueSnapshot, error) {
	repository = normalizeBacklogRepository(repository)
	if source == nil || !validBacklogRepository(repository) {
		return arcspec.IssueSnapshot{}, errors.New("a valid repository and issue snapshot source are required")
	}
	ctx, cancel := context.WithTimeout(ctx, issueSearchMaxDuration)
	defer cancel()
	repoInfo, err := source.RepositoryInfo(ctx, repository)
	if err != nil || repoInfo.Private || !strings.EqualFold(repoInfo.Visibility, "public") || !strings.EqualFold(repoInfo.FullName, repository) {
		return arcspec.IssueSnapshot{}, errors.New("snapshot requires a verified public repository")
	}
	var issues []arcspec.RemoteIssue
	var fetchErrors []string
	cursor := ""
	totalCount := -1
	pageCount := 0
	bodyBytes := 0
	outside := 0
	complete := true
	for pageNumber := 1; pageNumber <= issueSearchMaxPages; pageNumber++ {
		page, err := source.IssuePage(ctx, repository, cursor)
		if err != nil {
			if errors.Is(err, errSnapshotRepositoryNotPublic) {
				return arcspec.IssueSnapshot{}, errors.New("repository stopped verifying as public during pagination; snapshot discarded")
			}
			fetchErrors = append(fetchErrors, fmt.Sprintf("page %d unavailable", pageNumber))
			complete = false
			break
		}
		pageCount++
		if totalCount < 0 {
			totalCount = page.TotalCount
		} else if page.TotalCount != totalCount {
			fetchErrors = append(fetchErrors, "snapshot retrieval incomplete")
			complete = false
			break
		}
		outside += page.Outside
		for _, issue := range page.Issues {
			bodyBytes += len(issue.Body)
			if bodyBytes > issueSnapshotMaxBodyBytes {
				fetchErrors = append(fetchErrors, "snapshot retrieval incomplete")
				complete = false
				break
			}
			issues = append(issues, issue)
		}
		if !complete {
			break
		}
		if !page.LabelsComplete {
			fetchErrors = append(fetchErrors, "snapshot retrieval incomplete")
			complete = false
			break
		}
		if !page.HasNextPage {
			if len(issues)+outside != totalCount {
				fetchErrors = append(fetchErrors, "snapshot retrieval incomplete")
				complete = false
			}
			break
		}
		if page.EndCursor == "" || page.EndCursor == cursor {
			fetchErrors = append(fetchErrors, fmt.Sprintf("page %d unavailable", pageNumber+1))
			complete = false
			break
		}
		if pageNumber == issueSearchMaxPages {
			fetchErrors = append(fetchErrors, "snapshot retrieval incomplete")
			complete = false
			break
		}
		cursor = page.EndCursor
	}
	return arcspec.BuildIssueSnapshot(catalogPath, model, repository, retrievedAt, "state=all;order=createdAtAsc;author=project", pageCount, complete, fetchErrors, issues)
}

func newIssueSnapshotCommand(rootDir *string) *cobra.Command {
	return newIssueSnapshotCommandWithSource(rootDir, func() issueSnapshotSource { return newGHBacklogIssueStore() }, time.Now)
}

func newIssueSnapshotCommandWithSource(rootDir *string, newSource func() issueSnapshotSource, clock func() time.Time) *cobra.Command {
	var repository string
	command := &cobra.Command{
		Use:   "snapshot",
		Short: "Fetch a bounded, public-only GitHub issue snapshot as JSON",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(repository) == "" {
				return errors.New("--repo is required")
			}
			model, err := loadIssueModel(cmd, filepath.Join(*rootDir, "architecture", "arc"))
			if err != nil {
				return fmt.Errorf("load architecture model: %w", err)
			}
			catalog := filepath.Join(*rootDir, "architecture", "backlog", "v1", "template-catalog.yaml")
			snapshot, err := fetchIssueSnapshot(cmd.Context(), newSource(), repository, clock().UTC().Format(time.RFC3339), catalog, model)
			if err != nil {
				return err
			}
			encoded, err := encodeIssueSnapshot(snapshot)
			if err != nil {
				return err
			}
			if _, err := io.Copy(cmd.OutOrStdout(), bytes.NewReader(encoded)); err != nil {
				return fmt.Errorf("write issue snapshot: %w", err)
			}
			return nil
		},
	}
	command.Flags().StringVar(&repository, "repo", "", "public GitHub repository in owner/name form")
	return command
}

func encodeIssueSnapshot(snapshot arcspec.IssueSnapshot) ([]byte, error) {
	encoded, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode issue snapshot: %w", err)
	}
	encoded = append(encoded, '\n')
	if len(encoded) > issueSnapshotMaxOutputBytes {
		return nil, fmt.Errorf("issue snapshot output exceeds %d bytes", issueSnapshotMaxOutputBytes)
	}
	return encoded, nil
}

type issueTraceResult struct {
	Repository     string              `json:"repository"`
	RetrievedAt    string              `json:"retrievedAt"`
	SourceRevision string              `json:"sourceRevision"`
	Complete       bool                `json:"complete"`
	Errors         []string            `json:"errors"`
	Stale          bool                `json:"stale"`
	AsOf           string              `json:"asOf"`
	Edges          []arcspec.TraceEdge `json:"edges"`
}

func newIssueTraceCommand(rootDir *string, clock func() time.Time) *cobra.Command {
	var snapshotPath, specID string
	var issueNumber int
	command := &cobra.Command{
		Use:   "trace",
		Short: "Query a validated local issue snapshot by issue or architecture ID",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			query := arcspec.TraceQuery{IssueNumber: issueNumber, SpecID: strings.TrimSpace(specID)}
			if err := validateTraceQuery(query); err != nil {
				return err
			}
			if strings.TrimSpace(snapshotPath) == "" {
				return errors.New("--snapshot is required")
			}
			path := snapshotPath
			if !filepath.IsAbs(path) {
				path = filepath.Join(*rootDir, filepath.Clean(path))
			}
			catalog := filepath.Join(*rootDir, "architecture", "backlog", "v1", "template-catalog.yaml")
			model, err := loadIssueModel(cmd, filepath.Join(*rootDir, "architecture", "arc"))
			if err != nil {
				return fmt.Errorf("load architecture model: %w", err)
			}
			snapshot, err := arcspec.ReadIssueSnapshotFile(catalog, model, path)
			if err != nil {
				return err
			}
			stale := snapshotIsStale(snapshot, clock().UTC())
			edges := arcspec.QueryIssueTrace(snapshot, query)
			if edges == nil {
				edges = []arcspec.TraceEdge{}
			}
			result := issueTraceResult{Repository: snapshot.Repository, RetrievedAt: snapshot.RetrievedAt, SourceRevision: snapshot.SourceRevision, Complete: snapshot.Completeness.Complete, Errors: snapshot.Completeness.Errors, Stale: stale, AsOf: snapshot.RetrievedAt, Edges: edges}
			encoder := json.NewEncoder(cmd.OutOrStdout())
			encoder.SetIndent("", "  ")
			return encoder.Encode(result)
		},
	}
	command.Flags().StringVar(&snapshotPath, "snapshot", "", "local snapshot JSON path")
	command.Flags().IntVar(&issueNumber, "issue", 0, "query all architecture edges for one issue")
	command.Flags().StringVar(&specID, "spec-id", "", "query all issues linked to one architecture ID")
	return command
}

var architectureIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func parseSnapshotTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}

func snapshotIsStale(snapshot arcspec.IssueSnapshot, now time.Time) bool {
	retrieved := parseSnapshotTime(snapshot.RetrievedAt)
	return now.Sub(retrieved) > issueSnapshotMaxAge || retrieved.After(now.Add(5*time.Minute))
}

func validateTraceQuery(query arcspec.TraceQuery) error {
	if query.IssueNumber < 0 || query.IssueNumber > 0 && query.SpecID != "" || query.SpecID != "" && !architectureIDPattern.MatchString(query.SpecID) {
		return errors.New("trace query must name one positive issue number or one valid architecture ID")
	}
	if query.IssueNumber == 0 && query.SpecID == "" {
		return errors.New("trace query must name one positive issue number or one valid architecture ID")
	}
	return nil
}
