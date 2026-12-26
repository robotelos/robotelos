// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	issueTraceBlockBegin = "<!-- robotelos-backlog:v1:begin -->"
	issueTraceBlockEnd   = "<!-- robotelos-backlog:v1:end -->"
	maxSnapshotIssueBody = 1 << 20
	maxSnapshotFileBytes = 16 << 20
)

var (
	ErrIssueTraceNotFound      = errors.New("managed issue trace block not found")
	safeSnapshotPageError      = regexp.MustCompile(`^page [1-9]\d* unavailable$`)
	safeSnapshotTraceError     = regexp.MustCompile(`^issue #[1-9]\d* managed trace is (missing|invalid)$`)
	safeSnapshotHierarchyError = regexp.MustCompile(`^issue #[1-9][0-9]* (native parent unavailable|parent relation conflict|parent issue is outside snapshot repository|parent issue unavailable)$`)
	snapshotRepositoryPattern  = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

// RemoteIssue contains the public fields retained by an offline snapshot.
// Body is consumed in memory to extract a validated trace and is never copied.
type RemoteIssue struct {
	Number    int
	Title     string
	Body      string
	State     string
	UpdatedAt string
	URL       string
	Type      *string
	Priority  *string
	Labels    []string
	// NativeParentCapability is supported, unsupported, or unknown. Unknown is
	// the safe default until the reader probes the repository capability.
	NativeParentCapability string
	NativeParentIssue      *int
	NativeParentRepository string
	NativeParentKnown      bool
	PullRequest            bool
}

type IssueSnapshot struct {
	SchemaVersion  int                  `json:"schemaVersion"`
	Repository     string               `json:"repository"`
	RetrievedAt    string               `json:"retrievedAt"`
	Query          string               `json:"query"`
	SourceRevision string               `json:"sourceRevision"`
	Completeness   SnapshotCompleteness `json:"completeness"`
	Issues         []SnapshotIssue      `json:"issues"`
}

type SnapshotCompleteness struct {
	Complete   bool     `json:"complete"`
	PageCount  int      `json:"pageCount"`
	IssueCount int      `json:"issueCount"`
	Errors     []string `json:"errors"`
}

type SnapshotIssue struct {
	Number         int                `json:"number"`
	Title          string             `json:"title"`
	BodyDigest     string             `json:"bodyDigest"`
	State          string             `json:"state"`
	StateSource    string             `json:"stateSource"`
	UpdatedAt      string             `json:"updatedAt"`
	URL            string             `json:"url"`
	Type           *string            `json:"type,omitempty"`
	Priority       *string            `json:"priority,omitempty"`
	Labels         []string           `json:"labels"`
	ParentIssue    *int               `json:"parentIssue,omitempty"`
	ParentRelation string             `json:"parentRelation"`
	Trace          *IssueTracePayload `json:"trace"`
	TraceSource    string             `json:"traceSource"`
	TraceError     *string            `json:"traceError,omitempty"`
}

type TraceQuery struct {
	IssueNumber int
	SpecID      string
}

type TraceEdge struct {
	IssueNumber int    `json:"issueNumber"`
	IssueURL    string `json:"issueUrl"`
	IssueState  string `json:"issueState"`
	StateSource string `json:"stateSource"`
	TraceSource string `json:"traceSource"`
	Field       string `json:"field"`
	SpecID      string `json:"specId"`
}

// ParseIssueTraceBody finds and validates the single managed trace block. It
// returns only typed metadata; callers must not persist the issue body.
func ParseIssueTraceBody(catalogPath string, model *Model, body string) (IssueTracePayload, error) {
	if model == nil {
		return IssueTracePayload{}, errors.New("architecture model is required")
	}
	catalog, err := loadIssueTemplateCatalog(catalogPath)
	if err != nil {
		return IssueTracePayload{}, err
	}
	schema, err := loadIssueTraceSchema(filepath.Dir(catalogPath), catalog.TraceSchema)
	if err != nil {
		return IssueTracePayload{}, err
	}
	return parseIssueTraceBodyWithCatalog(catalogPath, model, body, catalog, schema)
}

func parseIssueTraceBodyWithCatalog(catalogPath string, model *Model, body string, catalog issueTemplateCatalog, schema *jsonschema.Schema) (IssueTracePayload, error) {
	if len(body) > maxSnapshotIssueBody {
		return IssueTracePayload{}, fmt.Errorf("issue body exceeds %d bytes", maxSnapshotIssueBody)
	}
	lines := strings.Split(body, "\n")
	begin, end := -1, -1
	beginCount, endCount := 0, 0
	for index, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		switch line {
		case issueTraceBlockBegin:
			begin, beginCount = index, beginCount+1
		case issueTraceBlockEnd:
			end, endCount = index, endCount+1
		}
	}
	if beginCount == 0 && endCount == 0 {
		return IssueTracePayload{}, ErrIssueTraceNotFound
	}
	if beginCount != 1 || endCount != 1 || begin >= end {
		return IssueTracePayload{}, errors.New("managed issue trace markers are malformed")
	}
	raw := strings.TrimSpace(strings.Join(lines[begin+1:end], "\n"))
	if raw == "" {
		return IssueTracePayload{}, errors.New("managed issue trace payload is empty")
	}
	var envelope struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return IssueTracePayload{}, fmt.Errorf("decode managed issue trace: %w", err)
	}
	kind, exists := catalog.IssueKinds[envelope.Kind]
	if !exists {
		return IssueTracePayload{}, errors.New("managed issue trace has unsupported kind")
	}
	payload, schemaInput, err := parseIssueTrace(raw, envelope.Kind)
	if err != nil {
		return IssueTracePayload{}, err
	}
	if err := validateIssueTraceAgainstSchema(schema, schemaInput); err != nil {
		return IssueTracePayload{}, err
	}
	if err := validateIssueTrace(&payload, kind, model, catalogPath); err != nil {
		return IssueTracePayload{}, err
	}
	return payload, nil
}

// BuildIssueSnapshot normalizes an already-fetched page set and computes a
// stable source digest over records only. Retrieval time is deliberately
// separate so refreshes can be compared without changing trace semantics.
func BuildIssueSnapshot(catalogPath string, model *Model, repository, retrievedAt, query string, pageCount int, complete bool, fetchErrors []string, remoteIssues []RemoteIssue) (IssueSnapshot, error) {
	repository = strings.ToLower(strings.TrimSpace(repository))
	parts := strings.Split(repository, "/")
	if !snapshotRepositoryPattern.MatchString(repository) || len(parts) != 2 || parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." {
		return IssueSnapshot{}, errors.New("repository must use owner/name form")
	}
	retrieved, err := time.Parse(time.RFC3339, retrievedAt)
	if err != nil {
		return IssueSnapshot{}, fmt.Errorf("snapshot retrievedAt must be RFC3339: %w", err)
	}
	if strings.TrimSpace(query) == "" || pageCount < 0 {
		return IssueSnapshot{}, errors.New("snapshot query and non-negative page count are required")
	}
	if model == nil {
		return IssueSnapshot{}, errors.New("architecture model is required")
	}
	catalog, err := loadIssueTemplateCatalog(catalogPath)
	if err != nil {
		return IssueSnapshot{}, err
	}
	traceSchema, err := loadIssueTraceSchema(filepath.Dir(catalogPath), catalog.TraceSchema)
	if err != nil {
		return IssueSnapshot{}, err
	}
	errorsSafe := sanitizeSnapshotErrors(fetchErrors)
	issues := make([]SnapshotIssue, 0, len(remoteIssues))
	seen := make(map[int]bool, len(remoteIssues))
	for _, remote := range remoteIssues {
		if remote.PullRequest {
			continue
		}
		if remote.Number < 1 || seen[remote.Number] {
			return IssueSnapshot{}, errors.New("snapshot contains an invalid or duplicate issue number")
		}
		seen[remote.Number] = true
		state := strings.ToLower(strings.TrimSpace(remote.State))
		if state != "open" && state != "closed" {
			return IssueSnapshot{}, fmt.Errorf("issue #%d has an unsupported state", remote.Number)
		}
		updated, err := time.Parse(time.RFC3339, remote.UpdatedAt)
		if err != nil {
			return IssueSnapshot{}, fmt.Errorf("issue #%d has an invalid updatedAt timestamp", remote.Number)
		}
		parsedURL, err := url.ParseRequestURI(remote.URL)
		if err != nil || !isCanonicalIssueURL(parsedURL, repository, remote.Number) {
			return IssueSnapshot{}, fmt.Errorf("issue #%d has an invalid public URL", remote.Number)
		}
		if len(remote.Body) > maxSnapshotIssueBody {
			return IssueSnapshot{}, fmt.Errorf("issue #%d body exceeds %d bytes", remote.Number, maxSnapshotIssueBody)
		}
		bodyDigest := sha256.Sum256([]byte(remote.Body))
		item := SnapshotIssue{Number: remote.Number, Title: strings.TrimSpace(remote.Title), BodyDigest: hex.EncodeToString(bodyDigest[:]), State: state, StateSource: "live", UpdatedAt: updated.UTC().Format(time.RFC3339), URL: parsedURL.String(), Labels: normalizeSnapshotLabels(remote.Labels)}
		if item.Title == "" {
			return IssueSnapshot{}, fmt.Errorf("issue #%d has an empty title", remote.Number)
		}
		if remote.Type != nil {
			value := strings.TrimSpace(*remote.Type)
			if value != "" {
				item.Type = &value
			}
		}
		if remote.Priority != nil {
			value := strings.TrimSpace(*remote.Priority)
			if value != "" {
				item.Priority = &value
			}
		}
		trace, err := parseIssueTraceBodyWithCatalog(catalogPath, model, remote.Body, catalog, traceSchema)
		if err == nil {
			item.Trace = &trace
			item.TraceSource = "managed_block"
		} else {
			item.TraceSource = "unavailable"
			message := "managed trace is invalid"
			if errors.Is(err, ErrIssueTraceNotFound) {
				message = "managed trace is missing"
			}
			item.TraceError = &message
			errorsSafe = append(errorsSafe, fmt.Sprintf("issue #%d %s", remote.Number, message))
		}
		issues = append(issues, item)
	}
	if err := resolveSnapshotParents(repository, remoteIssues, issues, &errorsSafe); err != nil {
		return IssueSnapshot{}, err
	}
	sort.Slice(issues, func(i, j int) bool { return issues[i].Number < issues[j].Number })
	issueBytes, err := json.Marshal(issues)
	if err != nil {
		return IssueSnapshot{}, fmt.Errorf("encode normalized issue records: %w", err)
	}
	sourceDigest := sha256.Sum256(issueBytes)
	snapshot := IssueSnapshot{
		SchemaVersion:  1,
		Repository:     repository,
		RetrievedAt:    retrieved.UTC().Format(time.RFC3339),
		Query:          strings.TrimSpace(query),
		SourceRevision: hex.EncodeToString(sourceDigest[:]),
		Completeness:   SnapshotCompleteness{Complete: complete && len(errorsSafe) == 0, PageCount: pageCount, IssueCount: len(issues), Errors: errorsSafe},
		Issues:         issues,
	}
	if err := validateSnapshotSchema(filepath.Join(filepath.Dir(catalogPath), "snapshot.schema.json"), snapshot); err != nil {
		return IssueSnapshot{}, err
	}
	return snapshot, nil
}

// ParseIssueSnapshot validates a serialized snapshot before any local trace
// query consumes its issue state or edges.
func ParseIssueSnapshot(catalogPath string, model *Model, data []byte) (IssueSnapshot, error) {
	if len(data) > maxSnapshotFileBytes {
		return IssueSnapshot{}, fmt.Errorf("issue snapshot exceeds %d bytes", maxSnapshotFileBytes)
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	var snapshot IssueSnapshot
	if err := decoder.Decode(&snapshot); err != nil {
		return IssueSnapshot{}, fmt.Errorf("decode issue snapshot: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return IssueSnapshot{}, errors.New("issue snapshot has trailing data")
	}
	if err := ValidateIssueSnapshot(catalogPath, model, snapshot); err != nil {
		return IssueSnapshot{}, err
	}
	return snapshot, nil
}

// ReadIssueSnapshotFile opens a bounded regular snapshot without following
// symlinked path components and validates its contents before returning.
func ReadIssueSnapshotFile(catalogPath string, model *Model, snapshotPath string) (IssueSnapshot, error) {
	file, err := openRegularFileNoSymlinks(snapshotPath)
	if err != nil {
		return IssueSnapshot{}, fmt.Errorf("open issue snapshot: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return IssueSnapshot{}, fmt.Errorf("stat issue snapshot: %w", err)
	}
	if info.Size() > maxSnapshotFileBytes {
		_ = file.Close()
		return IssueSnapshot{}, fmt.Errorf("issue snapshot exceeds %d bytes", maxSnapshotFileBytes)
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxSnapshotFileBytes+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		return IssueSnapshot{}, fmt.Errorf("read issue snapshot: %w", errors.Join(readErr, closeErr))
	}
	return ParseIssueSnapshot(catalogPath, model, data)
}

// ValidateIssueSnapshot checks canonical ordering, digest binding, and the
// same versioned trace contract used while reading a live issue body.
func ValidateIssueSnapshot(catalogPath string, model *Model, snapshot IssueSnapshot) error {
	if model == nil {
		return errors.New("architecture model is required")
	}
	if snapshot.SchemaVersion != 1 || snapshot.Repository != strings.ToLower(strings.TrimSpace(snapshot.Repository)) || snapshot.Issues == nil || snapshot.Completeness.IssueCount != len(snapshot.Issues) || snapshot.Completeness.PageCount < 0 {
		return errors.New("snapshot identity, counts, or schema version are invalid")
	}
	if snapshot.Completeness.PageCount == 0 && (snapshot.Completeness.Complete || len(snapshot.Issues) != 0 || !equalStrings(snapshot.Completeness.Errors, []string{"page 1 unavailable"})) {
		return errors.New("an empty snapshot must record that page 1 was unavailable")
	}
	if _, err := time.Parse(time.RFC3339, snapshot.RetrievedAt); err != nil {
		return errors.New("snapshot retrievedAt is invalid")
	}
	if strings.TrimSpace(snapshot.Query) == "" {
		return errors.New("snapshot query is empty")
	}
	if snapshot.Completeness.Complete && len(snapshot.Completeness.Errors) != 0 {
		return errors.New("complete snapshot cannot contain errors")
	}
	for _, item := range snapshot.Completeness.Errors {
		if item != "snapshot retrieval incomplete" && !safeSnapshotPageError.MatchString(item) && !safeSnapshotTraceError.MatchString(item) && !safeSnapshotHierarchyError.MatchString(item) {
			return errors.New("snapshot contains an unsafe diagnostic")
		}
	}
	if err := validateSnapshotSchema(filepath.Join(filepath.Dir(catalogPath), "snapshot.schema.json"), snapshot); err != nil {
		return err
	}
	catalog, err := loadIssueTemplateCatalog(catalogPath)
	if err != nil {
		return err
	}
	traceSchema, err := loadIssueTraceSchema(filepath.Dir(catalogPath), catalog.TraceSchema)
	if err != nil {
		return err
	}
	seen := make(map[int]bool, len(snapshot.Issues))
	for index := range snapshot.Issues {
		issue := &snapshot.Issues[index]
		if issue.Number < 1 || seen[issue.Number] || strings.TrimSpace(issue.Title) == "" || !isCanonicalIssueURL(mustParseURL(issue.URL), snapshot.Repository, issue.Number) {
			return errors.New("snapshot contains an invalid or duplicate issue record")
		}
		seen[issue.Number] = true
		if issue.StateSource != "live" && issue.StateSource != "synthetic_fixture" {
			return fmt.Errorf("issue #%d has an unsupported state source", issue.Number)
		}
		if index > 0 && snapshot.Issues[index-1].Number >= issue.Number {
			return errors.New("snapshot issues are not sorted by number")
		}
		labels := normalizeSnapshotLabels(issue.Labels)
		if !equalStrings(labels, issue.Labels) {
			return fmt.Errorf("issue #%d labels are not normalized", issue.Number)
		}
		if issue.ParentRelation == "native" || issue.ParentRelation == "fallback" || issue.ParentRelation == "synthetic_fixture" {
			if issue.ParentIssue == nil || *issue.ParentIssue < 1 || *issue.ParentIssue == issue.Number {
				return fmt.Errorf("issue #%d has an invalid parent relation", issue.Number)
			}
		} else if issue.ParentIssue != nil {
			return fmt.Errorf("issue #%d has a parent number without a resolved parent relation", issue.Number)
		}
		if issue.Trace != nil && issue.Trace.Trace.ParentIssue != nil {
			unresolvedParent := !snapshot.Completeness.Complete && issue.ParentIssue == nil && (issue.ParentRelation == "conflict" || issue.ParentRelation == "unknown")
			if !unresolvedParent && (issue.ParentIssue == nil || *issue.ParentIssue != *issue.Trace.Trace.ParentIssue || (issue.ParentRelation != "fallback" && issue.ParentRelation != "synthetic_fixture")) {
				return fmt.Errorf("issue #%d has a conflicting managed parent relation", issue.Number)
			}
		}
		if issue.ParentRelation == "fallback" && (issue.Trace == nil || issue.Trace.Trace.ParentIssue == nil || issue.ParentIssue == nil || *issue.Trace.Trace.ParentIssue != *issue.ParentIssue) {
			return fmt.Errorf("issue #%d has a fallback parent without a matching managed trace", issue.Number)
		}
		if issue.ParentRelation == "native" && issue.Trace != nil && issue.Trace.Trace.ParentIssue != nil {
			return fmt.Errorf("issue #%d has conflicting native and managed parent relations", issue.Number)
		}
		if issue.Trace == nil {
			if snapshot.Completeness.Complete {
				return errors.New("complete snapshot contains an issue without a valid managed trace")
			}
			if issue.TraceError == nil || (*issue.TraceError != "managed trace is missing" && *issue.TraceError != "managed trace is invalid") {
				return fmt.Errorf("issue #%d has an invalid managed trace status", issue.Number)
			}
			if issue.TraceSource != "unavailable" {
				return fmt.Errorf("issue #%d has an invalid managed trace source", issue.Number)
			}
			continue
		}
		if issue.TraceSource != "managed_block" && issue.TraceSource != "reviewed_mapping" && issue.TraceSource != "synthetic_fixture" {
			return fmt.Errorf("issue #%d has an unsupported managed trace source", issue.Number)
		}
		if issue.TraceError != nil {
			return fmt.Errorf("issue #%d has both a managed trace and a trace error", issue.Number)
		}
		if snapshot.Completeness.Complete && (issue.ParentRelation == "unknown" || issue.ParentRelation == "conflict" || issue.ParentRelation == "outOfScope") {
			return errors.New("complete snapshot contains an unresolved hierarchy relation")
		}
		kind, exists := catalog.IssueKinds[issue.Trace.Kind]
		if !exists {
			return fmt.Errorf("issue #%d has an unsupported managed trace kind", issue.Number)
		}
		traceJSON, err := json.Marshal(issue.Trace)
		if err != nil {
			return fmt.Errorf("encode issue #%d trace", issue.Number)
		}
		if err := validateIssueTraceAgainstSchema(traceSchema, traceJSON); err != nil {
			return fmt.Errorf("issue #%d trace does not match schema", issue.Number)
		}
		copyTrace := *issue.Trace
		if err := validateIssueTrace(&copyTrace, kind, model, catalogPath); err != nil {
			return fmt.Errorf("issue #%d trace is invalid", issue.Number)
		}
		canonicalTrace, err := json.Marshal(copyTrace)
		if err != nil || !bytes.Equal(traceJSON, canonicalTrace) {
			return fmt.Errorf("issue #%d trace is not canonical", issue.Number)
		}
	}
	if len(snapshot.Issues) != 0 {
		if err := validateSnapshotParentGraph(snapshot.Issues, snapshot.Completeness.Complete); err != nil {
			return err
		}
	}
	issueBytes, err := json.Marshal(snapshot.Issues)
	if err != nil {
		return fmt.Errorf("encode normalized snapshot issues: %w", err)
	}
	digest := sha256.Sum256(issueBytes)
	if hex.EncodeToString(digest[:]) != snapshot.SourceRevision {
		return errors.New("snapshot source revision does not match normalized issues")
	}
	return nil
}

func validateSnapshotParentGraph(issues []SnapshotIssue, requireParents bool) error {
	indexes := make(map[int]int, len(issues))
	for i := range issues {
		indexes[issues[i].Number] = i
	}
	colors := make(map[int]uint8, len(indexes))
	var visit func(int) bool
	visit = func(number int) bool {
		if colors[number] == 1 {
			return false
		}
		if colors[number] == 2 {
			return true
		}
		colors[number] = 1
		issue := issues[indexes[number]]
		if issue.ParentIssue != nil {
			parentIndex, exists := indexes[*issue.ParentIssue]
			if !exists && requireParents {
				return false
			}
			if exists && !visit(issues[parentIndex].Number) {
				return false
			}
		}
		colors[number] = 2
		return true
	}
	for number := range indexes {
		if !visit(number) {
			return errors.New("complete snapshot contains an unavailable or cyclic parent relation")
		}
	}
	return nil
}

func mustParseURL(value string) *url.URL {
	parsed, err := url.ParseRequestURI(value)
	if err != nil {
		return nil
	}
	return parsed
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func resolveSnapshotParents(repository string, remoteIssues []RemoteIssue, issues []SnapshotIssue, snapshotErrors *[]string) error {
	remoteByNumber := make(map[int]RemoteIssue, len(remoteIssues))
	issueIndexes := make(map[int]int, len(issues))
	for _, remote := range remoteIssues {
		if !remote.PullRequest {
			remoteByNumber[remote.Number] = remote
		}
	}
	for i := range issues {
		issueIndexes[issues[i].Number] = i
	}
	for i := range issues {
		remote := remoteByNumber[issues[i].Number]
		switch {
		case remote.NativeParentCapability == "supported" && issues[i].Trace != nil && issues[i].Trace.Trace.ParentIssue != nil:
			issues[i].ParentRelation = "conflict"
			*snapshotErrors = append(*snapshotErrors, fmt.Sprintf("issue #%d parent relation conflict", remote.Number))
		case remote.NativeParentCapability == "unknown" || remote.NativeParentCapability == "supported" && !remote.NativeParentKnown:
			issues[i].ParentRelation = "unknown"
			*snapshotErrors = append(*snapshotErrors, fmt.Sprintf("issue #%d native parent unavailable", remote.Number))
		case remote.NativeParentCapability == "supported":
			issues[i].ParentRelation = "none"
			if remote.NativeParentIssue != nil {
				if *remote.NativeParentIssue < 1 {
					return fmt.Errorf("issue #%d has an invalid native parent issue", remote.Number)
				}
				if !strings.EqualFold(remote.NativeParentRepository, repository) {
					issues[i].ParentRelation = "outOfScope"
					*snapshotErrors = append(*snapshotErrors, fmt.Sprintf("issue #%d parent issue is outside snapshot repository", remote.Number))
					continue
				}
				if *remote.NativeParentIssue == remote.Number {
					return fmt.Errorf("issue #%d has an invalid native parent issue", remote.Number)
				}
				parent := *remote.NativeParentIssue
				issues[i].ParentIssue = &parent
				issues[i].ParentRelation = "native"
			}
		case remote.NativeParentCapability == "unsupported" && issues[i].Trace != nil && issues[i].Trace.Trace.ParentIssue != nil:
			issues[i].ParentRelation = "fallback"
			parent := *issues[i].Trace.Trace.ParentIssue
			if parent < 1 || parent == remote.Number {
				return fmt.Errorf("issue #%d has an invalid fallback parent issue", remote.Number)
			}
			issues[i].ParentIssue = &parent
		case remote.NativeParentCapability == "unsupported":
			issues[i].ParentRelation = "unsupported"
		default:
			return fmt.Errorf("issue #%d has an unsupported native parent capability state", remote.Number)
		}
	}
	numbers := make([]int, 0, len(issueIndexes))
	for number := range issueIndexes {
		numbers = append(numbers, number)
	}
	sort.Ints(numbers)
	for _, number := range numbers {
		index := issueIndexes[number]
		parent := issues[index].ParentIssue
		if parent == nil {
			continue
		}
		if _, ok := issueIndexes[*parent]; !ok {
			// A complete snapshot must contain every referenced parent. A
			// partial snapshot cannot safely infer that the parent is absent.
			*snapshotErrors = append(*snapshotErrors, fmt.Sprintf("issue #%d parent issue unavailable", number))
		}
	}
	colors := make(map[int]uint8, len(issueIndexes))
	var visit func(int) bool
	visit = func(number int) bool {
		if colors[number] == 1 {
			return false
		}
		if colors[number] == 2 {
			return true
		}
		colors[number] = 1
		if index, ok := issueIndexes[number]; ok && issues[index].ParentIssue != nil {
			if _, parentExists := issueIndexes[*issues[index].ParentIssue]; parentExists && !visit(*issues[index].ParentIssue) {
				return false
			}
		}
		colors[number] = 2
		return true
	}
	for _, number := range numbers {
		if !visit(number) {
			return errors.New("snapshot contains a parent relation cycle")
		}
	}
	return nil
}

func QueryIssueTrace(snapshot IssueSnapshot, query TraceQuery) []TraceEdge {
	var edges []TraceEdge
	for _, issue := range snapshot.Issues {
		if query.IssueNumber > 0 && issue.Number != query.IssueNumber || issue.Trace == nil {
			continue
		}
		trace := issue.Trace.Trace
		fields := []struct {
			name string
			ids  []string
		}{
			{"goals", trace.Goals},
			{"functionalRequirements", trace.FunctionalRequirements},
			{"qualityRequirements", trace.QualityRequirements},
			{"constraints", trace.Constraints},
			{"strategies", trace.Strategies},
			{"decisionRecords", trace.DecisionRecords},
			{"acceptanceScenarios", trace.AcceptanceScenarios},
		}
		for _, field := range fields {
			for _, id := range field.ids {
				if query.SpecID == "" || id == query.SpecID {
					edges = append(edges, TraceEdge{IssueNumber: issue.Number, IssueURL: issue.URL, IssueState: issue.State, StateSource: issue.StateSource, TraceSource: issue.TraceSource, Field: field.name, SpecID: id})
				}
			}
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].IssueNumber != edges[j].IssueNumber {
			return edges[i].IssueNumber < edges[j].IssueNumber
		}
		if edges[i].Field != edges[j].Field {
			return edges[i].Field < edges[j].Field
		}
		return edges[i].SpecID < edges[j].SpecID
	})
	return edges
}

func normalizeSnapshotLabels(labels []string) []string {
	seen := make(map[string]bool, len(labels))
	result := make([]string, 0, len(labels))
	for _, label := range labels {
		label = strings.TrimSpace(label)
		if label == "" || seen[label] {
			continue
		}
		seen[label] = true
		result = append(result, label)
	}
	sort.Strings(result)
	return result
}

func sanitizeSnapshotErrors(fetchErrors []string) []string {
	result := make([]string, 0, len(fetchErrors))
	for _, item := range fetchErrors {
		item = strings.TrimSpace(item)
		if safeSnapshotPageError.MatchString(item) || safeSnapshotTraceError.MatchString(item) {
			result = append(result, item)
		} else if item != "" {
			result = append(result, "snapshot retrieval incomplete")
		}
	}
	return result
}

func isCanonicalIssueURL(parsed *url.URL, repository string, issueNumber int) bool {
	if parsed == nil || parsed.Scheme != "https" || !strings.EqualFold(parsed.Host, "github.com") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.RawPath != "" {
		return false
	}
	parts := strings.Split(parsed.Path, "/")
	return len(parts) == 5 && parts[0] == "" && strings.EqualFold(parts[1]+"/"+parts[2], repository) && parts[3] == "issues" && parts[4] == strconv.Itoa(issueNumber)
}

func validateSnapshotSchema(schemaPath string, snapshot IssueSnapshot) error {
	file, err := openRegularFileNoSymlinks(schemaPath)
	if err != nil {
		return fmt.Errorf("open issue snapshot schema: %w", err)
	}
	const maxBytes = 1 << 20
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return fmt.Errorf("stat issue snapshot schema: %w", err)
	}
	if info.Size() > maxBytes {
		_ = file.Close()
		return fmt.Errorf("issue snapshot schema exceeds %d bytes", maxBytes)
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxBytes+1))
	closeErr := file.Close()
	if readErr != nil || closeErr != nil {
		return fmt.Errorf("read issue snapshot schema: %w", errors.Join(readErr, closeErr))
	}
	if len(data) > maxBytes {
		return fmt.Errorf("issue snapshot schema exceeds %d bytes", maxBytes)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		return fmt.Errorf("decode issue snapshot schema: %w", err)
	}
	traceSchemaPath := filepath.Join(filepath.Dir(schemaPath), "trace-payload.schema.json")
	traceSchemaFile, err := openRegularFileNoSymlinks(traceSchemaPath)
	if err != nil {
		return fmt.Errorf("open issue trace schema for snapshot validation: %w", err)
	}
	traceSchemaInfo, statErr := traceSchemaFile.Stat()
	if statErr != nil {
		_ = traceSchemaFile.Close()
		return fmt.Errorf("stat issue trace schema for snapshot validation: %w", statErr)
	}
	if traceSchemaInfo.Size() > maxBytes {
		_ = traceSchemaFile.Close()
		return fmt.Errorf("issue trace schema exceeds %d bytes", maxBytes)
	}
	traceSchemaBytes, readErr := io.ReadAll(io.LimitReader(traceSchemaFile, maxBytes+1))
	closeErr = traceSchemaFile.Close()
	if readErr != nil || closeErr != nil {
		return fmt.Errorf("read issue trace schema for snapshot validation: %w", errors.Join(readErr, closeErr))
	}
	if len(traceSchemaBytes) > maxBytes {
		return fmt.Errorf("issue trace schema exceeds %d bytes", maxBytes)
	}
	var traceSchema map[string]any
	if err := json.Unmarshal(traceSchemaBytes, &traceSchema); err != nil {
		return fmt.Errorf("decode issue trace schema for snapshot validation: %w", err)
	}
	traceSchemaID, ok := traceSchema["$id"].(string)
	if !ok || traceSchemaID == "" {
		return errors.New("issue trace schema has no $id")
	}
	if err := requireSnapshotSchemaReferences(document, traceSchemaID); err != nil {
		return err
	}
	schemaID, ok := document["$id"].(string)
	if !ok || schemaID == "" {
		return errors.New("issue snapshot schema has no $id")
	}
	compiler := newLocalSchemaCompiler()
	if err := compiler.AddResource(traceSchemaID, traceSchema); err != nil {
		return fmt.Errorf("register issue trace schema: %w", err)
	}
	if err := compiler.AddResource(schemaID, document); err != nil {
		return fmt.Errorf("register issue snapshot schema: %w", err)
	}
	compiled, err := compiler.Compile(schemaID)
	if err != nil {
		return fmt.Errorf("compile issue snapshot schema: %w", err)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("encode issue snapshot: %w", err)
	}
	var value any
	if err := json.Unmarshal(encoded, &value); err != nil {
		return fmt.Errorf("decode normalized issue snapshot: %w", err)
	}
	if err := compiled.Validate(value); err != nil {
		return fmt.Errorf("validate normalized issue snapshot: %w", err)
	}
	return nil
}

func requireSnapshotSchemaReferences(value any, traceSchemaID string) error {
	switch current := value.(type) {
	case map[string]any:
		for key, child := range current {
			if key == "$ref" {
				reference, ok := child.(string)
				if !ok || (!strings.HasPrefix(reference, "#") && reference != traceSchemaID) {
					return errors.New("snapshot schema contains an unsupported external reference")
				}
			}
			if err := requireSnapshotSchemaReferences(child, traceSchemaID); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range current {
			if err := requireSnapshotSchemaReferences(child, traceSchemaID); err != nil {
				return err
			}
		}
	}
	return nil
}
