// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	deliveryHistoryTimeout      = 5 * time.Second
	deliveryHistoryTotalTimeout = 30 * time.Second
	deliveryHistoryMaxBytes     = 4 << 20
	deliveryHistoryMaxBlob      = 1 << 20
	deliveryHistoryMaxCommits   = 10000
)

// DeliveryCheckState is the stable result of a read-only delivery history check.
type DeliveryCheckState string

const (
	DeliveryCheckSkipped             DeliveryCheckState = "skipped"
	DeliveryCheckClean               DeliveryCheckState = "clean"
	DeliveryCheckDrift               DeliveryCheckState = "drift"
	DeliveryCheckBaselineUnavailable DeliveryCheckState = "baseline-unavailable"
)

// DeliveryHistoryResult includes the immutable history ref and the baseline provenance.
type DeliveryHistoryResult struct {
	RequirementID     string                  `json:"requirementId"`
	State             DeliveryCheckState      `json:"state"`
	HistoryAuthority  string                  `json:"historyAuthority"`
	HeadCommit        string                  `json:"headCommit,omitempty"`
	BaselineCommit    string                  `json:"baselineCommit,omitempty"`
	BaselinePath      string                  `json:"baselinePath,omitempty"`
	Reason            string                  `json:"reason,omitempty"`
	Refinements       []DeliveryHistoryResult `json:"refinements,omitempty"`
	RecheckUseCaseIDs []string                `json:"recheckUseCaseIds,omitempty"`
}

// CheckStoryDeliveryHistory reports active delivered use cases that may need
// rechecking after an Agile story becomes outdated or drifts from its baseline.
func CheckStoryDeliveryHistory(ctx context.Context, repositoryRoot string, model *Model, storyID, ref string) (DeliveryHistoryResult, error) {
	if model == nil {
		return DeliveryHistoryResult{}, errors.New("architecture model is nil")
	}
	story := model.Entities[storyID]
	if story == nil || story.Type != "functional-requirement" || story.Stereotype != "agile" || story.Level != "story" || story.Status == "deprecated" {
		return DeliveryHistoryResult{}, fmt.Errorf("%s is not an active Agile story", storyID)
	}
	current, ok := model.RequirementSnapshot(storyID)
	if !ok {
		return DeliveryHistoryResult{}, fmt.Errorf("validated story %s has no source snapshot", storyID)
	}
	result, err := CheckDeliveryHistory(ctx, repositoryRoot, deliveryRequirementPath(story), current, ref)
	if err != nil {
		return DeliveryHistoryResult{}, err
	}
	if story.Delivery != "outdated" && result.State != DeliveryCheckDrift {
		return result, nil
	}
	useCaseIDs, err := model.RefiningUseCaseIDs(storyID)
	if err != nil {
		return DeliveryHistoryResult{}, err
	}
	for _, useCaseID := range useCaseIDs {
		useCase := model.Entities[useCaseID]
		if useCase.Delivery == "implemented" || useCase.Delivery == "partial" {
			result.RecheckUseCaseIDs = append(result.RecheckUseCaseIDs, useCaseID)
		}
	}
	return result, nil
}

type deliveryHistoryCommit struct {
	commit string
	status string
	before string
	after  string
}

type deliveryHistoryMetadata struct {
	id                   string
	deliveryState        ScalarFieldState
	delivery             string
	deliveryCheckedState ScalarFieldState
	deliveryChecked      string
}

// CheckDeliveryHistory compares one validated requirement with its most recent
// committed active delivery baseline. It reads only local Git objects and the
// supplied current bytes; it never writes the page or the Git repository.
// Added paths are ambiguous with low-similarity renames and do not establish a baseline.
func CheckDeliveryHistory(ctx context.Context, repositoryRoot, relativePath string, current []byte, ref string) (DeliveryHistoryResult, error) {
	return checkDeliveryHistory(ctx, repositoryRoot, relativePath, current, ref, "")
}

// CheckDeliveryHistoryFromSource checks one imported requirement against an
// explicitly selected commit in a local reviewed origin checkout. Current
// bytes come from the validated monorepo snapshot; Git history comes only from
// sourceRoot at the full commit object ID.
func CheckDeliveryHistoryFromSource(ctx context.Context, model *Model, sourceRoot, requirementID, ref string) (DeliveryHistoryResult, error) {
	boundedContext, cancel := context.WithTimeout(ctx, deliveryHistoryTotalTimeout)
	defer cancel()
	if model == nil {
		return DeliveryHistoryResult{}, errors.New("architecture model is nil")
	}
	if !gitCommitPattern.MatchString(ref) {
		return DeliveryHistoryResult{}, errors.New("origin delivery check requires a full lowercase commit ID")
	}
	entity := model.Entities[requirementID]
	if entity == nil || entity.Type != "functional-requirement" {
		return unavailableDeliveryHistory(requirementID, sourceRoot, ref, "requirement is not present in the validated current architecture model"), nil
	}
	current, ok := model.RequirementSnapshot(requirementID)
	if !ok {
		return unavailableDeliveryHistory(requirementID, sourceRoot, ref, "validated requirement source snapshot is unavailable"), nil
	}
	if model.root == "" {
		return DeliveryHistoryResult{}, errors.New("architecture model has no repository root for the historical ID index")
	}
	architectureRoot := filepath.Dir(model.root)
	rooted, err := openArchitectureRoot(architectureRoot)
	if err != nil {
		return DeliveryHistoryResult{}, fmt.Errorf("open historical ID index root: %w", err)
	}
	var indexBytesTotal int64
	indexBytes, err := readRootedRegularFile(rooted, "arc-history-index.tsv", &indexBytesTotal)
	closeErr := rooted.Close()
	if err != nil {
		return DeliveryHistoryResult{}, fmt.Errorf("read historical ID index: %w", err)
	}
	if closeErr != nil {
		return DeliveryHistoryResult{}, fmt.Errorf("close historical ID index root: %w", closeErr)
	}
	records, err := ReadHistoricalIDIndex(bytes.NewReader(indexBytes))
	if err != nil {
		return DeliveryHistoryResult{}, fmt.Errorf("parse historical ID index: %w", err)
	}
	var record *HistoricalID
	for index := range records {
		if records[index].ID == requirementID {
			record = &records[index]
			break
		}
	}
	if record == nil || record.State != "active" {
		return unavailableDeliveryHistory(requirementID, sourceRoot, ref, "requirement has no active reviewed source-history path"), nil
	}
	if !strings.HasPrefix(record.CurrentPath, "wiki/functional-requirements/") || entity.Path != record.CurrentPath {
		return unavailableDeliveryHistory(requirementID, sourceRoot, ref, "reviewed source path does not match the current requirement path"), nil
	}
	root, err := filepath.Abs(sourceRoot)
	if err != nil {
		return DeliveryHistoryResult{}, fmt.Errorf("resolve source history authority: %w", err)
	}
	if err := rejectSymlinkAncestors(root); err != nil {
		return DeliveryHistoryResult{}, fmt.Errorf("source history authority: %w", err)
	}
	if err := requireRealDirectory(root); err != nil {
		return DeliveryHistoryResult{}, fmt.Errorf("source history authority: %w", err)
	}
	resolved, err := resolveDeliveryHistoryRef(boundedContext, root, ref)
	if err != nil || resolved != ref {
		return unavailableDeliveryHistory(requirementID, root, ref, "pinned source commit is unavailable or does not resolve to the requested full object ID"), nil
	}
	lineage, err := deliveryGit(boundedContext, root, "rev-list", "--first-parent", fmt.Sprintf("--max-count=%d", deliveryHistoryMaxCommits+1), ref)
	if err != nil || !containsLine(string(lineage), record.CreatedCommit) {
		return unavailableDeliveryHistory(requirementID, root, ref, "pinned source commit is not on the reviewed requirement's recorded first-parent origin lineage"), nil
	}
	entry, err := deliveryGit(boundedContext, root, "--literal-pathspecs", "ls-tree", "-z", "--full-tree", ref, "--", record.CurrentPath)
	if err != nil || !isRegularGitTreeEntry(entry, record.CurrentPath) {
		return unavailableDeliveryHistory(requirementID, root, ref, "pinned source path is not a regular requirement file"), nil
	}
	blob, err := deliveryGit(boundedContext, root, "cat-file", "blob", ref+":"+record.CurrentPath)
	if err != nil || len(blob) > deliveryHistoryMaxBlob {
		return unavailableDeliveryHistory(requirementID, root, ref, "pinned source commit does not contain a bounded requirement blob at the reviewed path"), nil
	}
	metadata, err := parseDeliveryHistoryMetadata(blob)
	if err != nil || metadata.id != requirementID {
		return unavailableDeliveryHistory(requirementID, root, ref, "pinned source path does not preserve the reviewed requirement ID"), nil
	}
	result, err := checkDeliveryHistory(boundedContext, root, record.CurrentPath, current, ref, ref)
	if err != nil {
		return result, err
	}
	if entity.Status != "deprecated" && entity.Level == "story" && entity.Stereotype == "agile" && (entity.Delivery == "outdated" || result.State == DeliveryCheckDrift) {
		useCaseIDs, err := model.RefiningUseCaseIDs(requirementID)
		if err != nil {
			return DeliveryHistoryResult{}, err
		}
		for _, useCaseID := range useCaseIDs {
			useCase := model.Entities[useCaseID]
			if useCase.Delivery == "implemented" || useCase.Delivery == "partial" {
				result.RecheckUseCaseIDs = append(result.RecheckUseCaseIDs, useCaseID)
			}
		}
	}
	return result, nil
}

func containsLine(output, wanted string) bool {
	for _, line := range strings.Split(output, "\n") {
		if line == wanted {
			return true
		}
	}
	return false
}

func isRegularGitTreeEntry(output []byte, expectedPath string) bool {
	if len(output) == 0 || output[len(output)-1] != 0 || bytes.Count(output, []byte{0}) != 1 {
		return false
	}
	entry := strings.TrimSuffix(string(output), "\x00")
	metadata, path, ok := strings.Cut(entry, "\t")
	if !ok || path != expectedPath {
		return false
	}
	fields := strings.Fields(metadata)
	return len(fields) == 3 && (fields[0] == "100644" || fields[0] == "100755") && fields[1] == "blob" && gitCommitPattern.MatchString(fields[2])
}

func checkDeliveryHistory(ctx context.Context, repositoryRoot, relativePath string, current []byte, ref, resolvedHead string) (DeliveryHistoryResult, error) {
	boundedContext, cancel := context.WithTimeout(ctx, deliveryHistoryTotalTimeout)
	defer cancel()
	ctx = boundedContext
	result := DeliveryHistoryResult{}
	if resolvedHead != "" {
		if !gitCommitPattern.MatchString(resolvedHead) {
			return result, errors.New("resolved delivery ref is not a full Git commit ID")
		}
		result.HeadCommit = resolvedHead
		historyRoot, err := filepath.Abs(repositoryRoot)
		if err != nil {
			return result, fmt.Errorf("resolve history authority: %w", err)
		}
		result.HistoryAuthority = historyRoot
	}
	entity, _, _, err := parseModelPage(relativePath, current)
	if err != nil {
		return result, err
	}
	if entity.Type != "functional-requirement" {
		return result, fmt.Errorf("%s is not a functional requirement", entity.ID)
	}
	result.RequirementID = entity.ID
	result.State = DeliveryCheckSkipped
	if entity.DeliveryState != ScalarFieldValue || entity.DeliveryRawValue == "" || entity.DeliveryRawValue == "removed" {
		result.Reason = "delivery is absent, null, empty, or removed"
		return result, nil
	}
	if entity.DeliveryRawValue != "implemented" && entity.DeliveryRawValue != "partial" && entity.DeliveryRawValue != "outdated" {
		return result, fmt.Errorf("%s has unsupported delivery state %q", entity.ID, entity.DeliveryRawValue)
	}
	if entity.DeliveryCheckedState != ScalarFieldValue {
		result.State = DeliveryCheckBaselineUnavailable
		result.Reason = "current active delivery record has no checked timestamp"
		return result, nil
	}
	if strings.TrimSpace(ref) == "" {
		return result, errors.New("delivery check requires an explicit Git ref")
	}
	if !isLocalSlashPath(relativePath) || strings.ContainsAny(relativePath, "\r\n\t") {
		return result, fmt.Errorf("unsafe requirement path %q", relativePath)
	}

	root, err := filepath.Abs(repositoryRoot)
	if err != nil {
		return result, fmt.Errorf("resolve history authority: %w", err)
	}
	if err := rejectSymlinkAncestors(root); err != nil {
		return result, fmt.Errorf("history authority: %w", err)
	}
	if err := requireRealDirectory(root); err != nil {
		return result, fmt.Errorf("history authority: %w", err)
	}
	result.HistoryAuthority = root
	if result.HeadCommit == "" {
		resolved, err := resolveDeliveryHistoryRef(ctx, root, ref)
		if err != nil {
			return result, err
		}
		result.HeadCommit = resolved
	}
	shallow, err := deliveryGit(ctx, root, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(string(shallow)) == "true" {
		result.State = DeliveryCheckBaselineUnavailable
		result.Reason = "history authority is shallow"
		return result, nil
	}
	output, err := deliveryGit(ctx, root, "log", "--follow", "--first-parent", "--diff-merges=first-parent", "--no-ext-diff", "--no-textconv", "--find-renames=50%", "--format=commit %H%x00", "--name-status", "-z", fmt.Sprintf("--max-count=%d", deliveryHistoryMaxCommits+1), result.HeadCommit, "--", relativePath)
	if err != nil {
		return result, fmt.Errorf("read delivery history: %w", err)
	}
	commits, err := parseDeliveryHistoryLog(output)
	if err != nil {
		return result, err
	}
	if len(commits) > deliveryHistoryMaxCommits {
		result.State = DeliveryCheckBaselineUnavailable
		result.Reason = "delivery history exceeds the commit inspection limit"
		return result, nil
	}
	if len(commits) == 0 {
		result.State = DeliveryCheckBaselineUnavailable
		result.Reason = "no committed history exists for the requirement path"
		return result, nil
	}

	for _, entry := range commits {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			result.State = DeliveryCheckBaselineUnavailable
			result.Reason = "delivery history inspection exceeded the total time limit"
			return result, nil
		}
		if entry.status != "A" && entry.status != "M" && entry.status != "R" && entry.status != "D" {
			result.State = DeliveryCheckBaselineUnavailable
			result.Reason = "delivery history contains an unsupported file-status transition"
			return result, nil
		}
		if entry.after == "" {
			continue
		}
		after, err := deliveryGit(ctx, root, "cat-file", "blob", entry.commit+":"+entry.after)
		if err != nil {
			result.State = DeliveryCheckBaselineUnavailable
			result.Reason = "cannot read a required historical requirement blob"
			return result, nil
		}
		if len(after) > deliveryHistoryMaxBlob {
			result.State = DeliveryCheckBaselineUnavailable
			result.Reason = "historical requirement blob exceeds the byte limit"
			return result, nil
		}
		afterMetadata, err := parseDeliveryHistoryMetadata(after)
		if err != nil {
			result.State = DeliveryCheckBaselineUnavailable
			result.Reason = "historical requirement metadata cannot be parsed safely"
			return result, nil
		}
		if afterMetadata.id != entity.ID {
			result.State = DeliveryCheckBaselineUnavailable
			result.Reason = "historical path does not preserve the current requirement ID"
			return result, nil
		}
		var beforeMetadata *deliveryHistoryMetadata
		if entry.status != "A" && entry.before != "" {
			parent, parentErr := deliveryGit(ctx, root, "rev-parse", "--verify", "--end-of-options", entry.commit+"^")
			if parentErr != nil {
				result.State = DeliveryCheckBaselineUnavailable
				result.Reason = "cannot resolve the required parent commit for a historical requirement change"
				return result, nil
			}
			before, showErr := deliveryGit(ctx, root, "cat-file", "blob", strings.TrimSpace(string(parent))+":"+entry.before)
			if showErr != nil {
				result.State = DeliveryCheckBaselineUnavailable
				result.Reason = "cannot read a required previous requirement blob"
				return result, nil
			}
			if len(before) > deliveryHistoryMaxBlob {
				result.State = DeliveryCheckBaselineUnavailable
				result.Reason = "historical requirement blob exceeds the byte limit"
				return result, nil
			}
			previous, previousErr := parseDeliveryHistoryMetadata(before)
			if previousErr != nil || previous.id != entity.ID {
				result.State = DeliveryCheckBaselineUnavailable
				result.Reason = "previous requirement metadata cannot be parsed safely or its ID changed"
				return result, nil
			}
			beforeMetadata = &previous
		}
		if !deliveryFieldsChanged(beforeMetadata, afterMetadata) || (afterMetadata.delivery != "implemented" && afterMetadata.delivery != "partial") {
			continue
		}
		if afterMetadata.deliveryCheckedState != ScalarFieldValue {
			result.State = DeliveryCheckBaselineUnavailable
			result.Reason = "committed active delivery record has no checked timestamp"
			return result, nil
		}
		if entry.status == "A" {
			result.State = DeliveryCheckBaselineUnavailable
			result.Reason = "an added path may be an import or low-similarity rename; provide a later explicit delivery check"
			return result, nil
		}
		result.BaselineCommit = entry.commit
		result.BaselinePath = entry.after
		baseline, err := deliveryGit(ctx, root, "cat-file", "blob", entry.commit+":"+entry.after)
		if err != nil {
			result.State = DeliveryCheckBaselineUnavailable
			result.Reason = "cannot read the selected delivery baseline blob"
			return result, nil
		}
		baseline = normalizeHistoricalNotation(baseline, current)
		currentHasRelease, err := hasTopLevelFrontmatterField(current, "release")
		if err != nil {
			return result, err
		}
		baselineComparable, err := stripDeliveryFrontmatterWithLegacyRelease(baseline, !currentHasRelease)
		if err != nil {
			result.State = DeliveryCheckBaselineUnavailable
			result.Reason = "selected delivery baseline has invalid frontmatter"
			return result, nil
		}
		currentComparable, err := stripDeliveryFrontmatter(current)
		if err != nil {
			return result, err
		}
		if bytes.Equal(baselineComparable, currentComparable) {
			result.State = DeliveryCheckClean
		} else {
			result.State = DeliveryCheckDrift
		}
		return result, nil
	}
	result.State = DeliveryCheckBaselineUnavailable
	result.Reason = "no committed change to delivery or delivery-checked records implemented or partial"
	return result, nil
}

// CheckUseCaseDeliveryHistory reports the use case and its active refining
// stories independently against one resolved commit and one total time budget.
func CheckUseCaseDeliveryHistory(ctx context.Context, repositoryRoot string, model *Model, useCaseID, ref string) (DeliveryHistoryResult, error) {
	if model == nil {
		return DeliveryHistoryResult{}, errors.New("architecture model is nil")
	}
	useCase := model.Entities[useCaseID]
	if useCase == nil || useCase.Type != "functional-requirement" || useCase.Stereotype != "use-case" {
		return DeliveryHistoryResult{}, fmt.Errorf("%s is not a functional requirement use case", useCaseID)
	}
	if strings.TrimSpace(ref) == "" {
		return DeliveryHistoryResult{}, errors.New("delivery check requires an explicit Git ref")
	}
	boundedContext, cancel := context.WithTimeout(ctx, deliveryHistoryTotalTimeout)
	defer cancel()
	root, err := filepath.Abs(repositoryRoot)
	if err != nil {
		return DeliveryHistoryResult{}, fmt.Errorf("resolve history authority: %w", err)
	}
	if err := rejectSymlinkAncestors(root); err != nil {
		return DeliveryHistoryResult{}, fmt.Errorf("history authority: %w", err)
	}
	if err := requireRealDirectory(root); err != nil {
		return DeliveryHistoryResult{}, fmt.Errorf("history authority: %w", err)
	}
	head, err := resolveDeliveryHistoryRef(boundedContext, root, ref)
	if err != nil {
		return DeliveryHistoryResult{}, err
	}
	current, ok := model.RequirementSnapshot(useCaseID)
	result := unavailableDeliveryHistory(useCaseID, root, head, "validated use-case source snapshot is unavailable")
	if ok {
		result, err = checkDeliveryHistory(boundedContext, root, deliveryRequirementPath(useCase), current, ref, head)
		if err != nil {
			result = unavailableDeliveryHistory(useCaseID, root, head, "use-case delivery history could not be inspected safely")
		}
	}
	storyIDs, err := model.RefiningStoryIDs(useCaseID)
	if err != nil {
		return DeliveryHistoryResult{}, err
	}
	result.Refinements = make([]DeliveryHistoryResult, 0, len(storyIDs))
	for index, storyID := range storyIDs {
		if boundedContext.Err() != nil {
			for _, remainingID := range storyIDs[index:] {
				result.Refinements = append(result.Refinements, unavailableDeliveryHistory(remainingID, root, head, "shared delivery-history time budget expired or was canceled"))
			}
			break
		}
		story := model.Entities[storyID]
		current, ok := model.RequirementSnapshot(storyID)
		if !ok {
			result.Refinements = append(result.Refinements, unavailableDeliveryHistory(storyID, root, head, "validated refining-story source snapshot is unavailable"))
			continue
		}
		refinement, err := checkDeliveryHistory(boundedContext, root, deliveryRequirementPath(story), current, ref, head)
		if err != nil {
			reason := "refining-story delivery history could not be inspected safely"
			if boundedContext.Err() != nil {
				reason = "shared delivery-history time budget expired or was canceled"
			}
			result.Refinements = append(result.Refinements, unavailableDeliveryHistory(storyID, root, head, reason))
			continue
		}
		result.Refinements = append(result.Refinements, refinement)
	}
	return result, nil
}

func unavailableDeliveryHistory(requirementID, root, head, reason string) DeliveryHistoryResult {
	return DeliveryHistoryResult{
		RequirementID:    requirementID,
		State:            DeliveryCheckBaselineUnavailable,
		HistoryAuthority: root,
		HeadCommit:       head,
		Reason:           reason,
	}
}

func deliveryRequirementPath(entity *Entity) string {
	return filepath.ToSlash(filepath.Join("architecture", "arc", filepath.FromSlash(entity.Path)))
}

func resolveDeliveryHistoryRef(ctx context.Context, root, ref string) (string, error) {
	resolved, err := deliveryGit(ctx, root, "rev-parse", "--verify", "--end-of-options", strings.TrimSpace(ref)+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("resolve delivery history ref: %w", err)
	}
	commit := strings.TrimSpace(string(resolved))
	if !gitCommitPattern.MatchString(commit) {
		return "", errors.New("git returned an invalid delivery history commit")
	}
	return commit, nil
}

func parseDeliveryHistoryMetadata(data []byte) (deliveryHistoryMetadata, error) {
	frontmatter, _, found := splitFrontmatter(data)
	if !found {
		return deliveryHistoryMetadata{}, errors.New("missing YAML frontmatter")
	}
	var document yaml.Node
	if err := yaml.Unmarshal(frontmatter, &document); err != nil {
		return deliveryHistoryMetadata{}, fmt.Errorf("decode YAML frontmatter: %w", err)
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return deliveryHistoryMetadata{}, errors.New("YAML frontmatter must be a mapping")
	}
	metadata := deliveryHistoryMetadata{}
	seen := make(map[string]bool, 3)
	fields := document.Content[0]
	for index := 0; index+1 < len(fields.Content); index += 2 {
		key, value := fields.Content[index], fields.Content[index+1]
		if key.Kind != yaml.ScalarNode {
			continue
		}
		if key.Value != "id" && key.Value != "delivery" && key.Value != "delivery-checked" {
			continue
		}
		if seen[key.Value] {
			return deliveryHistoryMetadata{}, fmt.Errorf("duplicate top-level %s field", key.Value)
		}
		seen[key.Value] = true
		switch key.Value {
		case "id":
			if value.Kind != yaml.ScalarNode || value.Tag != "!!str" || value.Value == "" {
				return deliveryHistoryMetadata{}, errors.New("requirement ID must be a non-empty string")
			}
			metadata.id = value.Value
		case "delivery":
			if value.Tag == "!!null" {
				metadata.deliveryState = ScalarFieldNull
				continue
			}
			if value.Kind != yaml.ScalarNode || value.Tag != "!!str" {
				return deliveryHistoryMetadata{}, errors.New("delivery must be a string or null")
			}
			metadata.deliveryState = ScalarFieldValue
			metadata.delivery = value.Value
		case "delivery-checked":
			if value.Tag == "!!null" {
				metadata.deliveryCheckedState = ScalarFieldNull
				continue
			}
			if value.Kind != yaml.ScalarNode || (value.Tag != "!!str" && value.Tag != "!!timestamp") {
				return deliveryHistoryMetadata{}, errors.New("delivery-checked must be an ISO 8601 timestamp or null")
			}
			if _, err := time.Parse(time.RFC3339Nano, value.Value); err != nil {
				return deliveryHistoryMetadata{}, errors.New("delivery-checked must include time and timezone")
			}
			metadata.deliveryCheckedState = ScalarFieldValue
			metadata.deliveryChecked = value.Value
		}
	}
	if metadata.id == "" {
		return deliveryHistoryMetadata{}, errors.New("requirement ID is missing")
	}
	return metadata, nil
}

func deliveryFieldsChanged(before *deliveryHistoryMetadata, after deliveryHistoryMetadata) bool {
	if before == nil {
		return after.deliveryState != ScalarFieldAbsent || after.deliveryCheckedState != ScalarFieldAbsent
	}
	if before.deliveryState != after.deliveryState || before.delivery != after.delivery || before.deliveryCheckedState != after.deliveryCheckedState {
		return true
	}
	if before.deliveryCheckedState != ScalarFieldValue {
		return false
	}
	beforeTime, beforeErr := time.Parse(time.RFC3339Nano, before.deliveryChecked)
	afterTime, afterErr := time.Parse(time.RFC3339Nano, after.deliveryChecked)
	return beforeErr != nil || afterErr != nil || !beforeTime.Equal(afterTime)
}

func parseDeliveryHistoryLog(output []byte) ([]deliveryHistoryCommit, error) {
	var commits []deliveryHistoryCommit
	var current *deliveryHistoryCommit
	finish := func() {
		if current != nil {
			commits = append(commits, *current)
			current = nil
		}
	}
	tokens := bytes.Split(output, []byte{0})
	for index := 0; index < len(tokens); index++ {
		token := strings.TrimLeft(string(tokens[index]), "\r\n")
		if token == "" {
			continue
		}
		if strings.HasPrefix(token, "commit ") {
			finish()
			commit := strings.TrimSpace(strings.TrimPrefix(token, "commit "))
			if !gitCommitPattern.MatchString(commit) {
				return nil, fmt.Errorf("delivery history contains invalid commit ID %q", commit)
			}
			current = &deliveryHistoryCommit{commit: commit}
			continue
		}
		if current == nil {
			return nil, errors.New("delivery history contains a file change without a commit")
		}
		status := strings.TrimSpace(token)
		if status == "A" || status == "D" || status == "M" || status == "T" {
			if index+1 >= len(tokens) {
				return nil, fmt.Errorf("delivery history status %s has no path", status)
			}
			path := string(tokens[index+1])
			index++
			current.status = status
			switch status {
			case "A":
				current.after = path
			case "D":
				current.before = path
			default:
				current.before, current.after = path, path
			}
			continue
		}
		if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
			if index+2 >= len(tokens) {
				return nil, fmt.Errorf("delivery history status %s has incomplete paths", status)
			}
			current.status = string(status[0])
			current.before, current.after = string(tokens[index+1]), string(tokens[index+2])
			index += 2
			continue
		}
		return nil, fmt.Errorf("delivery history contains malformed file status %q", token)
	}
	finish()
	return commits, nil
}

func stripDeliveryFrontmatter(data []byte) ([]byte, error) {
	return stripDeliveryFrontmatterWithLegacyRelease(data, false)
}

func stripDeliveryFrontmatterWithLegacyRelease(data []byte, stripLegacyRelease bool) ([]byte, error) {
	text := string(data)
	withoutBOM := strings.TrimPrefix(text, "\ufeff")
	bomBytes := len(text) - len(withoutBOM)
	if !strings.HasPrefix(withoutBOM, "---\n") && !strings.HasPrefix(withoutBOM, "---\r\n") {
		return nil, errors.New("missing YAML frontmatter")
	}
	openLineEnd := strings.IndexByte(withoutBOM, '\n') + 1
	if openLineEnd <= 0 {
		return nil, errors.New("missing YAML frontmatter opening delimiter")
	}
	closing := []string{"\n---\n", "\n---\r\n"}
	closeAt, closeLen := -1, 0
	for _, delimiter := range closing {
		if offset := strings.Index(withoutBOM[openLineEnd:], delimiter); offset >= 0 && (closeAt < 0 || openLineEnd+offset < closeAt) {
			closeAt, closeLen = openLineEnd+offset, len(delimiter)
		}
	}
	if closeAt < 0 {
		return nil, errors.New("missing YAML frontmatter closing delimiter")
	}
	// Keep the line ending before the closing delimiter with frontmatter. It
	// belongs to the final field, and remains significant when a historical
	// field is removed during normalization.
	frontmatter := withoutBOM[openLineEnd : closeAt+1]
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(frontmatter), &document); err != nil {
		return nil, fmt.Errorf("decode YAML frontmatter for comparison: %w", err)
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("YAML frontmatter for comparison must be a mapping")
	}
	if document.Content[0].Style&yaml.FlowStyle != 0 {
		return nil, errors.New("flow-style frontmatter cannot be safely normalized for delivery comparison")
	}
	removedLines := make(map[int]struct{}, 2)
	fields := document.Content[0]
	releaseCount := 0
	if stripLegacyRelease {
		for index := 0; index+1 < len(fields.Content); index += 2 {
			if fields.Content[index].Kind == yaml.ScalarNode && fields.Content[index].Value == "release" {
				releaseCount++
			}
		}
	}
	for index := 0; index+1 < len(fields.Content); index += 2 {
		key, value := fields.Content[index], fields.Content[index+1]
		if key.Kind != yaml.ScalarNode {
			continue
		}
		isDeliveryField := key.Value == "delivery" || key.Value == "delivery-checked"
		isRetiredRelease := stripLegacyRelease && releaseCount == 1 && key.Value == "release"
		if !isDeliveryField && !isRetiredRelease {
			continue
		}
		if value.Kind != yaml.ScalarNode || (key.Value != "release" && value.Tag != "!!str" && value.Tag != "!!timestamp" && value.Tag != "!!null") ||
			value.Line != key.Line || strings.ContainsAny(value.Value, "\r\n") || value.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
			if key.Value == "release" {
				continue // Keep unsupported legacy values visible as content drift.
			}
			return nil, fmt.Errorf("top-level %s field has an unsupported multiline or non-scalar form", key.Value)
		}
		removedLines[key.Line] = struct{}{}
	}
	var filtered strings.Builder
	filtered.Grow(len(frontmatter))
	for lineNumber, line := range strings.SplitAfter(frontmatter, "\n") {
		if _, remove := removedLines[lineNumber+1]; remove {
			continue
		}
		filtered.WriteString(line)
	}
	result := make([]byte, 0, len(data))
	result = append(result, text[:bomBytes+openLineEnd]...)
	result = append(result, filtered.String()...)
	result = append(result, withoutBOM[closeAt+1:closeAt+closeLen]...)
	result = append(result, withoutBOM[closeAt+closeLen:]...)
	return result, nil
}

func hasTopLevelFrontmatterField(data []byte, field string) (bool, error) {
	text := strings.TrimPrefix(string(data), "\ufeff")
	if !strings.HasPrefix(text, "---\n") && !strings.HasPrefix(text, "---\r\n") {
		return false, errors.New("missing YAML frontmatter")
	}
	openLineEnd := strings.IndexByte(text, '\n') + 1
	if openLineEnd <= 0 {
		return false, errors.New("missing YAML frontmatter opening delimiter")
	}
	closing := []string{"\n---\n", "\n---\r\n"}
	closeAt := -1
	for _, delimiter := range closing {
		if offset := strings.Index(text[openLineEnd:], delimiter); offset >= 0 && (closeAt < 0 || openLineEnd+offset < closeAt) {
			closeAt = openLineEnd + offset
		}
	}
	if closeAt < 0 {
		return false, errors.New("missing YAML frontmatter closing delimiter")
	}
	var effective map[string]any
	if err := yaml.Unmarshal([]byte(text[openLineEnd:closeAt]), &effective); err != nil {
		return false, fmt.Errorf("decode YAML frontmatter for comparison: %w", err)
	}
	if effective == nil {
		return false, errors.New("YAML frontmatter for comparison must be a mapping")
	}
	_, present := effective[field]
	return present, nil
}

func normalizeHistoricalNotation(baseline, current []byte) []byte {
	baselineText, baselineFields, baselineStart, baselineClose, ok := deliveryFrontmatterMapping(baseline)
	if !ok {
		return baseline
	}
	_, currentFields, _, _, ok := deliveryFrontmatterMapping(current)
	if !ok || hasYAMLMergeKey(baselineFields) || hasYAMLMergeKey(currentFields) {
		return baseline
	}
	if !hasYAMLScalarField(baselineFields, "type", "functional-requirement") || !hasYAMLScalarField(currentFields, "type", "functional-requirement") {
		return baseline
	}
	oldKey, oldValue, oldCount := yamlMappingField(baselineFields, "notation")
	_, _, oldStereotypeCount := yamlMappingField(baselineFields, "stereotype")
	_, newValue, newCount := yamlMappingField(currentFields, "stereotype")
	if oldCount != 1 || oldStereotypeCount != 0 || newCount != 1 || oldValue.Kind != yaml.ScalarNode || newValue.Kind != yaml.ScalarNode ||
		oldValue.Tag != newValue.Tag || oldValue.Value != newValue.Value || oldKey.Style != 0 || oldKey.Column != 1 ||
		oldValue.Line != oldKey.Line || oldValue.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return baseline
	}
	lineStart := baselineStart
	for line := 1; line < oldKey.Line; line++ {
		relative := strings.IndexByte(baselineText[lineStart:baselineClose], '\n')
		if relative < 0 {
			return baseline
		}
		lineStart += relative + 1
	}
	lineEnd := strings.IndexByte(baselineText[lineStart:baselineClose], '\n')
	if lineEnd < 0 {
		lineEnd = baselineClose - lineStart
	}
	lineText := baselineText[lineStart : lineStart+lineEnd]
	if !strings.HasPrefix(lineText, "notation:") {
		return baseline
	}
	return []byte(baselineText[:lineStart] + "stereotype" + lineText[len("notation"):] + baselineText[lineStart+lineEnd:])
}

func deliveryFrontmatterMapping(data []byte) (string, *yaml.Node, int, int, bool) {
	original := string(data)
	text := strings.TrimPrefix(original, "\ufeff")
	bomBytes := len(original) - len(text)
	if !strings.HasPrefix(text, "---\n") && !strings.HasPrefix(text, "---\r\n") {
		return "", nil, 0, 0, false
	}
	openLineEnd := strings.IndexByte(text, '\n') + 1
	if openLineEnd <= 0 {
		return "", nil, 0, 0, false
	}
	closeAt := -1
	for _, delimiter := range []string{"\n---\n", "\n---\r\n"} {
		if offset := strings.Index(text[openLineEnd:], delimiter); offset >= 0 && (closeAt < 0 || openLineEnd+offset < closeAt) {
			closeAt = openLineEnd + offset
		}
	}
	if closeAt < 0 {
		return "", nil, 0, 0, false
	}
	var document yaml.Node
	if err := yaml.Unmarshal([]byte(text[openLineEnd:closeAt]), &document); err != nil || len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return "", nil, 0, 0, false
	}
	return original, document.Content[0], bomBytes + openLineEnd, bomBytes + closeAt, true
}

func yamlMappingField(mapping *yaml.Node, name string) (*yaml.Node, *yaml.Node, int) {
	var key, value *yaml.Node
	count := 0
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		candidate := mapping.Content[index]
		if candidate.Kind == yaml.ScalarNode && candidate.Value == name {
			key, value = candidate, mapping.Content[index+1]
			count++
		}
	}
	return key, value, count
}

func hasYAMLMergeKey(mapping *yaml.Node) bool {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		key := mapping.Content[index]
		if key.Kind == yaml.ScalarNode && (key.Value == "<<" || key.Tag == "!!merge") {
			return true
		}
	}
	return false
}

func hasYAMLScalarField(mapping *yaml.Node, name, value string) bool {
	_, node, count := yamlMappingField(mapping, name)
	return count == 1 && node.Kind == yaml.ScalarNode && node.Tag == "!!str" && node.Value == value
}

type deliveryBoundedBuffer struct {
	buffer   bytes.Buffer
	maxBytes int
	overflow bool
}

func (buffer *deliveryBoundedBuffer) Write(data []byte) (int, error) {
	remaining := buffer.maxBytes - buffer.buffer.Len()
	if remaining < len(data) {
		if remaining > 0 {
			_, _ = buffer.buffer.Write(data[:remaining])
		}
		buffer.overflow = true
		return remaining, errors.New("git output exceeds the delivery-check byte limit")
	}
	return buffer.buffer.Write(data)
}

func deliveryGit(ctx context.Context, root string, args ...string) ([]byte, error) {
	commandContext, cancel := context.WithTimeout(ctx, deliveryHistoryTimeout)
	defer cancel()
	command := exec.CommandContext(commandContext, "git", append([]string{"--no-replace-objects", "--no-pager", "-C", root}, args...)...)
	command.Env = deliveryGitEnvironment(os.Environ())
	command.WaitDelay = time.Second
	stdout := &deliveryBoundedBuffer{maxBytes: deliveryHistoryMaxBytes}
	stderr := &deliveryBoundedBuffer{maxBytes: 32 << 10}
	command.Stdout = stdout
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		if stdout.overflow || stderr.overflow {
			return nil, errors.New("git output exceeds the delivery-check byte limit")
		}
		if errors.Is(commandContext.Err(), context.DeadlineExceeded) {
			return nil, errors.New("git delivery-history command exceeded the time limit")
		}
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.buffer.String()))
	}
	return bytes.Clone(stdout.buffer.Bytes()), nil
}

func deliveryGitEnvironment(environment []string) []string {
	filtered := make([]string, 0, len(environment)+2)
	for _, entry := range environment {
		if strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
			continue
		}
		filtered = append(filtered, entry)
	}
	return append(filtered, "GIT_NO_LAZY_FETCH=1", "GIT_OPTIONAL_LOCKS=0")
}
