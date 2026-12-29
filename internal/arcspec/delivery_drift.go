// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// CheckRequirementDeliveryHistory compares one requirement of the validated
// model with its delivery baseline. For an active Agile story it also names the
// use cases to recheck.
func CheckRequirementDeliveryHistory(ctx context.Context, repositoryRoot string, model *Model, requirementID, ref string) (DeliveryHistoryResult, error) {
	if model == nil {
		return DeliveryHistoryResult{}, errors.New("architecture model is nil")
	}
	entity := model.Entities[requirementID]
	if entity == nil || entity.Type != "functional-requirement" {
		return DeliveryHistoryResult{}, fmt.Errorf("unknown functional requirement %q", requirementID)
	}
	if entity.Stereotype == "agile" && entity.Level == "story" && entity.Status != "deprecated" {
		return CheckStoryDeliveryHistory(ctx, repositoryRoot, model, requirementID, ref)
	}
	current, ok := model.RequirementSnapshot(requirementID)
	if !ok {
		return DeliveryHistoryResult{}, fmt.Errorf("validated requirement %s has no source snapshot", requirementID)
	}
	return CheckDeliveryHistory(ctx, repositoryRoot, deliveryRequirementPath(entity), current, ref)
}

// DeliveredRequirementIDs returns the requirements to check for drift: the
// given ones with the stories that refine a given use case, or without any
// given ID every requirement that has a delivery record.
func (model *Model) DeliveredRequirementIDs(selected []string) ([]string, error) {
	var ids []string
	if len(selected) == 0 {
		for id, entity := range model.Entities {
			if entity.Type == "functional-requirement" && entity.DeliveryState == ScalarFieldValue {
				ids = append(ids, id)
			}
		}
	}
	for _, id := range selected {
		entity := model.Entities[id]
		if entity == nil || entity.Type != "functional-requirement" {
			return nil, fmt.Errorf("unknown functional requirement %q", id)
		}
		ids = append(ids, id)
		if entity.Stereotype == "use-case" {
			stories, err := model.RefiningStoryIDs(id)
			if err != nil {
				return nil, err
			}
			ids = append(ids, stories...)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

// DeliveryRecordCommitted reports whether ref holds the same delivery record as
// the checked page. A record that differs is a check that nobody committed yet.
func DeliveryRecordCommitted(ctx context.Context, repositoryRoot string, model *Model, requirementID, ref string) (bool, error) {
	entity := model.Entities[requirementID]
	checked, ok := model.RequirementSnapshot(requirementID)
	if entity == nil || !ok {
		return false, fmt.Errorf("unknown functional requirement %q", requirementID)
	}
	commit, err := resolveDeliveryHistoryRef(ctx, repositoryRoot, ref)
	if err != nil {
		return false, err
	}
	blob, err := deliveryGit(ctx, repositoryRoot, "cat-file", "blob", commit+":"+deliveryRequirementPath(entity))
	if err != nil {
		return false, nil //nolint:nilerr // the page is not in ref, so its record is not committed
	}
	committed, err := parseDeliveryHistoryMetadata(blob)
	if err != nil {
		return false, fmt.Errorf("read the committed delivery record of %s: %w", requirementID, err)
	}
	current, err := parseDeliveryHistoryMetadata(checked)
	if err != nil {
		return false, fmt.Errorf("read the delivery record of %s: %w", requirementID, err)
	}
	return !deliveryFieldsChanged(&committed, current), nil
}

// MarkDeliveryOutdated records that a delivered requirement changed after its
// check. It changes only the delivery field, and only while the file still has
// the content that was checked.
func MarkDeliveryOutdated(model *Model, requirementID string) error {
	if model == nil {
		return errors.New("architecture model is nil")
	}
	entity := model.Entities[requirementID]
	checked, ok := model.RequirementSnapshot(requirementID)
	if entity == nil || !ok {
		return fmt.Errorf("unknown functional requirement %q", requirementID)
	}
	if entity.DeliveryRawValue != "implemented" && entity.DeliveryRawValue != "partial" {
		return fmt.Errorf("%s has no active delivery to mark outdated", requirementID)
	}
	text, fields, start, _, ok := deliveryFrontmatterMapping(checked)
	if !ok {
		return fmt.Errorf("%s has unsupported frontmatter", requirementID)
	}
	key, value, count := yamlMappingField(fields, "delivery")
	if count != 1 || key.Column != 1 || value.Kind != yaml.ScalarNode || value.Line != key.Line {
		return fmt.Errorf("%s: the delivery field must be a single line", requirementID)
	}
	lines := strings.SplitAfter(text[start:], "\n")
	line := lines[key.Line-1]
	ending := line[len(strings.TrimRight(line, "\r\n")):]
	lines[key.Line-1] = "delivery: outdated" + ending
	updated := text[:start] + strings.Join(lines, "")

	filePath := filepath.Join(model.root, filepath.FromSlash(entity.Path))
	if err := rejectSymlinkAncestors(filePath); err != nil {
		return fmt.Errorf("requirement %s: %w", requirementID, err)
	}
	current, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("read requirement %s: %w", requirementID, err)
	}
	if !bytes.Equal(current, checked) {
		return fmt.Errorf("%s changed since it was checked; run the check again", entity.Path)
	}
	return replaceFile(filePath, []byte(updated))
}

func replaceFile(filePath string, content []byte) (err error) {
	info, err := os.Lstat(filePath)
	if err != nil {
		return fmt.Errorf("stat %s: %w", filePath, err)
	}
	temporary, err := os.CreateTemp(filepath.Dir(filePath), ".requirement-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary file for %s: %w", filePath, err)
	}
	defer func() {
		if err != nil {
			_ = temporary.Close()
			_ = os.Remove(temporary.Name())
		}
	}()
	if _, err := temporary.Write(content); err != nil {
		return fmt.Errorf("write %s: %w", filePath, err)
	}
	if err := temporary.Chmod(info.Mode().Perm()); err != nil {
		return fmt.Errorf("set permissions of %s: %w", filePath, err)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", filePath, err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close %s: %w", filePath, err)
	}
	if err := os.Rename(temporary.Name(), filePath); err != nil {
		return fmt.Errorf("replace %s: %w", filePath, err)
	}
	return nil
}
