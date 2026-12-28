// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// GenerateManifest inventories one pinned Git tree and pairs it with the current imported files.
// An existing adaptation note is retained only when both the source and imported content are unchanged.
func GenerateManifest(ctx context.Context, sourceRepo, ref, destinationRoot string, previous []Entry, noteUpdates map[string]string) ([]Entry, error) {
	if strings.TrimSpace(ref) == "" {
		return nil, errors.New("source ref is required")
	}
	resolved, err := runGit(ctx, sourceRepo, "rev-parse", "--verify", "--end-of-options", ref+"^{tree}")
	if err != nil {
		return nil, fmt.Errorf("resolve source ref %q: %w", ref, err)
	}
	listing, err := runGitBytes(ctx, sourceRepo, "ls-tree", "-r", "-l", "-z", "--full-tree", strings.TrimSpace(string(resolved)))
	if err != nil {
		return nil, fmt.Errorf("list source tree %q: %w", ref, err)
	}

	previousByPath := make(map[string]Entry, len(previous))
	for _, entry := range previous {
		previousByPath[entry.SourcePath] = entry
	}
	usedNoteUpdates := make(map[string]struct{}, len(noteUpdates))
	entries := make([]Entry, 0)
	for _, record := range bytesSplitNUL(listing) {
		if len(record) == 0 {
			continue
		}
		metadata, pathBytes, found := strings.Cut(string(record), "\t")
		if !found {
			return nil, fmt.Errorf("parse source tree entry %q: missing path separator", record)
		}
		parts := strings.Fields(metadata)
		if len(parts) != 4 {
			return nil, fmt.Errorf("parse source tree entry %q: expected mode, type, blob and size", record)
		}
		mode, objectType, sourceOID, sizeText := parts[0], parts[1], parts[2], parts[3]
		if objectType != "blob" {
			return nil, fmt.Errorf("unsupported Git object %q for %q", objectType, pathBytes)
		}
		if !isLocalSlashPath(pathBytes) {
			return nil, fmt.Errorf("unsafe source path %q", pathBytes)
		}
		sourceSize, err := strconv.ParseInt(sizeText, 10, 64)
		if err != nil || sourceSize < 0 {
			return nil, fmt.Errorf("invalid source size %q for %q", sizeText, pathBytes)
		}
		if mode != "100644" && mode != "100755" && mode != "120000" {
			return nil, fmt.Errorf("unsupported Git mode %q for %q", mode, pathBytes)
		}
		var sourceTarget string
		if mode == "120000" {
			target, err := runGitBytes(ctx, sourceRepo, "cat-file", "blob", sourceOID)
			if err != nil {
				return nil, fmt.Errorf("read source symlink %q: %w", pathBytes, err)
			}
			sourceTarget = string(target)
		}
		destination := importPrefix + pathBytes
		previousEntry, hasPrevious := previousByPath[pathBytes]
		absent, err := importedPathAbsent(destinationRoot, destination)
		if err != nil {
			return nil, err
		}
		// A missing file is an omission only with a reviewed note; otherwise
		// readImportedFile reports it as missing.
		_, noteProvided := noteUpdates[pathBytes]
		omitted := absent && (noteProvided || hasPrevious && previousEntry.Omitted())
		importMode, importBlobOID := omittedGitMode, omittedBlobOID
		var importedData []byte
		if !omitted {
			importMode, importedData, err = readImportedFile(destinationRoot, destination)
			if err != nil {
				return nil, fmt.Errorf("read imported file %q: %w", destination, err)
			}
			importBlobOID = gitBlobOID(importedData)
		}
		importTarget := ""
		if importMode == "120000" {
			importTarget = string(importedData)
		}
		owner, license := classifyImportOwnership(pathBytes, sourceOID)
		if omitted {
			license = omittedLicenseScope
		}
		entry := Entry{
			SourcePath: pathBytes, DestinationPath: destination,
			SourceGitMode: mode, SourceBlobOID: sourceOID, SourceSymlinkTarget: sourceTarget,
			ImportGitMode: importMode, ImportBlobOID: importBlobOID, ImportSymlinkTarget: importTarget,
			SourceSizeBytes: sourceSize, ImportSizeBytes: int64(len(importedData)),
			FileKind:     classifyFileKind(pathBytes, mode),
			ContentOwner: owner, LicenseScope: license,
		}
		changed := sourceModeAndBlobDiffer(entry)
		if changed {
			updatedNote, provided := noteUpdates[pathBytes]
			if provided {
				updatedNote = strings.TrimSpace(updatedNote)
				if updatedNote == "" {
					return nil, fmt.Errorf("adaptation note for %q must not be empty", pathBytes)
				}
				if hasPrevious && updatedNote == previousEntry.AdaptationNote &&
					(previousEntry.ImportGitMode != importMode || previousEntry.ImportBlobOID != entry.ImportBlobOID ||
						previousEntry.ImportSymlinkTarget != importTarget || previousEntry.ImportSizeBytes != entry.ImportSizeBytes) {
					return nil, fmt.Errorf("adaptation note for %q must be updated when imported content changes", pathBytes)
				}
				entry.AdaptationNote = updatedNote
				usedNoteUpdates[pathBytes] = struct{}{}
			} else {
				sameSource := hasPrevious && previousEntry.SourceGitMode == mode && previousEntry.SourceBlobOID == sourceOID &&
					previousEntry.SourceSymlinkTarget == sourceTarget && previousEntry.SourceSizeBytes == sourceSize
				sameImport := hasPrevious && previousEntry.ImportGitMode == importMode && previousEntry.ImportBlobOID == entry.ImportBlobOID &&
					previousEntry.ImportSymlinkTarget == importTarget && previousEntry.ImportSizeBytes == entry.ImportSizeBytes
				switch {
				case sameSource && sameImport && previousEntry.AdaptationNote != "":
					entry.AdaptationNote = previousEntry.AdaptationNote
				case hasPrevious && previousEntry.AdaptationNote != "":
					return nil, fmt.Errorf("imported content changed for %q; an updated adaptation note is required", pathBytes)
				default:
					return nil, fmt.Errorf("imported content differs from source for %q; an adaptation note is required", pathBytes)
				}
			}
		} else if _, provided := noteUpdates[pathBytes]; provided {
			return nil, fmt.Errorf("adaptation note supplied for unchanged source path %q", pathBytes)
		}
		if _, err := parseEntry(entry.fields()); err != nil {
			return nil, fmt.Errorf("source tree entry %q: %w", pathBytes, err)
		}
		entries = append(entries, entry)
	}
	for path := range noteUpdates {
		if _, ok := usedNoteUpdates[path]; !ok {
			return nil, fmt.Errorf("adaptation note supplied for unknown or unchanged source path %q", path)
		}
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("source tree %q has no tracked files", ref)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].SourcePath < entries[j].SourcePath })
	if err := VerifyImport(destinationRoot, entries); err != nil {
		return nil, err
	}
	return entries, nil
}

// WriteManifest writes entries as stable tab-separated records.
func WriteManifest(w io.Writer, entries []Entry) error {
	if len(entries) == 0 {
		return errors.New("import manifest has no entries")
	}
	ordered := append([]Entry(nil), entries...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].SourcePath < ordered[j].SourcePath })
	writer := csv.NewWriter(w)
	writer.Comma = '\t'
	if err := writer.Write(strings.Split(manifestHeader, ",")); err != nil {
		return fmt.Errorf("write import manifest header: %w", err)
	}
	seen := make(map[string]struct{}, len(ordered))
	for _, entry := range ordered {
		if _, ok := seen[entry.SourcePath]; ok {
			return fmt.Errorf("duplicate source path %q", entry.SourcePath)
		}
		seen[entry.SourcePath] = struct{}{}
		if _, err := parseEntry(entry.fields()); err != nil {
			return err
		}
		fields := entry.fields()
		for _, index := range []int{4, 7, 13} {
			switch fields[index] {
			case "":
				fields[index] = emptyCellToken
			case emptyCellToken:
				fields[index] = "\\" + emptyCellToken
			}
		}
		if err := writer.Write(fields); err != nil {
			return fmt.Errorf("write import manifest entry %q: %w", entry.SourcePath, err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return fmt.Errorf("flush import manifest: %w", err)
	}
	return nil
}

func (entry Entry) fields() []string {
	return []string{
		entry.SourcePath, entry.DestinationPath, entry.SourceGitMode, entry.SourceBlobOID, entry.SourceSymlinkTarget,
		entry.ImportGitMode, entry.ImportBlobOID, entry.ImportSymlinkTarget,
		strconv.FormatInt(entry.SourceSizeBytes, 10), strconv.FormatInt(entry.ImportSizeBytes, 10),
		entry.FileKind, entry.ContentOwner, entry.LicenseScope, entry.AdaptationNote,
	}
}

func sourceModeAndBlobDiffer(entry Entry) bool {
	return entry.SourceGitMode != entry.ImportGitMode || entry.SourceBlobOID != entry.ImportBlobOID ||
		entry.SourceSymlinkTarget != entry.ImportSymlinkTarget || entry.SourceSizeBytes != entry.ImportSizeBytes
}

func classifyFileKind(name, mode string) string {
	if mode == "120000" {
		return "symlink"
	}
	if mode == "100755" {
		return "executable"
	}
	if ext := filepath.Ext(name); ext != "" {
		return strings.TrimPrefix(strings.ToLower(ext), ".")
	}
	return "extensionless"
}

func classifyContentOwner(name string) string {
	switch {
	case strings.HasPrefix(name, "wiki/"), strings.HasPrefix(name, "raw/"), strings.HasPrefix(name, "brand/"),
		strings.HasPrefix(name, "custom/"), name == "README.md":
		return "Robotelos contributors"
	case strings.HasPrefix(name, "_system/"), strings.HasPrefix(name, "docs/"), strings.HasPrefix(name, ".agents/skills/"),
		strings.HasPrefix(name, ".claude/skills/"), name == "AGENTS.md":
		return "Systems42 contributors (including req42/arc42 attribution)"
	case name == "CHANGELOG.md", name == "CLAUDE.md":
		return "Robotelos contributors"
	case name == "ABOUT-SYSTEMS42.md":
		return "Systems42 contributors and Robotelos contributors"
	case name == "LICENSE":
		return "Robotelos contributors"
	default:
		return "source ownership not yet classified"
	}
}

func classifyLicenseScope(name string) string {
	switch {
	case strings.HasPrefix(name, "wiki/"), strings.HasPrefix(name, "raw/"), strings.HasPrefix(name, "brand/"),
		strings.HasPrefix(name, "custom/"), name == "README.md":
		return "Apache-2.0 per source README.md"
	case strings.HasPrefix(name, "_system/"), strings.HasPrefix(name, "docs/"), strings.HasPrefix(name, ".agents/skills/"),
		strings.HasPrefix(name, ".claude/skills/"), name == "AGENTS.md":
		return "CC-BY-SA-4.0 per ABOUT-SYSTEMS42.md"
	case name == "CHANGELOG.md", name == "CLAUDE.md":
		return "Apache-2.0 per owner decision of 2026-12-28"
	case name == "ABOUT-SYSTEMS42.md":
		return "CC-BY-SA-4.0 attribution and Apache-2.0 project notice"
	case name == "LICENSE":
		return "Apache-2.0"
	default:
		return "review required; retain source bytes and notices"
	}
}

func runGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return output, nil
}

func runGitBytes(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return runGit(ctx, dir, args...)
}

func bytesSplitNUL(data []byte) [][]byte {
	var records [][]byte
	start := 0
	for i, b := range data {
		if b == 0 {
			records = append(records, data[start:i])
			start = i + 1
		}
	}
	if start < len(data) {
		records = append(records, data[start:])
	}
	return records
}
