// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package arcspec contains development-time tooling for the imported architecture corpus.
package arcspec

import (
	"crypto/sha1"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	manifestHeader = "source_path,destination_path,source_git_mode,source_blob_oid,source_symlink_target,import_git_mode,import_blob_oid,import_symlink_target,source_size_bytes,import_size_bytes,file_kind,content_owner,license_scope,adaptation_note"
	importPrefix   = "architecture/arc/"
	emptyCellToken = "<empty>"

	// Git writes this mode and blob ID for the missing side of a deletion. The
	// manifest uses them for a source file that was reviewed and left out.
	omittedGitMode = "000000"
	omittedBlobOID = "0000000000000000000000000000000000000000"

	omittedLicenseScope = "not applicable; file not imported"
)

// Entry records one source file and its mechanical import destination.
type Entry struct {
	SourcePath          string
	DestinationPath     string
	SourceGitMode       string
	SourceBlobOID       string
	SourceSymlinkTarget string
	ImportGitMode       string
	ImportBlobOID       string
	ImportSymlinkTarget string
	SourceSizeBytes     int64
	ImportSizeBytes     int64
	FileKind            string
	ContentOwner        string
	LicenseScope        string
	AdaptationNote      string
}

// Omitted reports whether the source file was deliberately not imported.
func (entry Entry) Omitted() bool {
	return entry.ImportGitMode == omittedGitMode
}

// CountOmitted returns the number of source files that were deliberately not imported.
func CountOmitted(entries []Entry) int {
	count := 0
	for _, entry := range entries {
		if entry.Omitted() {
			count++
		}
	}
	return count
}

// ReadManifest reads a tab-separated import manifest and rejects ambiguous or unsafe paths.
func ReadManifest(r io.Reader) ([]Entry, error) {
	reader := csv.NewReader(r)
	reader.Comma = '\t'
	reader.FieldsPerRecord = 14
	reader.ReuseRecord = false
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read import manifest header: %w", err)
	}
	if got := strings.Join(header, ","); got != manifestHeader {
		return nil, fmt.Errorf("unexpected import manifest header %q", got)
	}

	var entries []Entry
	sources := make(map[string]struct{})
	destinations := make(map[string]struct{})
	for line := 2; ; line++ {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read import manifest line %d: %w", line, err)
		}
		for _, index := range []int{4, 7, 13} {
			switch fields[index] {
			case emptyCellToken:
				fields[index] = ""
			case "\\" + emptyCellToken:
				fields[index] = emptyCellToken
			}
		}
		entry, err := parseEntry(fields)
		if err != nil {
			return nil, fmt.Errorf("import manifest line %d: %w", line, err)
		}
		if _, ok := sources[entry.SourcePath]; ok {
			return nil, fmt.Errorf("import manifest line %d: duplicate source path %q", line, entry.SourcePath)
		}
		if _, ok := destinations[entry.DestinationPath]; ok {
			return nil, fmt.Errorf("import manifest line %d: duplicate destination path %q", line, entry.DestinationPath)
		}
		sources[entry.SourcePath] = struct{}{}
		destinations[entry.DestinationPath] = struct{}{}
		entries = append(entries, entry)
	}
	if len(entries) == 0 {
		return nil, errors.New("import manifest has no entries")
	}
	return entries, nil
}

func parseEntry(fields []string) (Entry, error) {
	source, destination := fields[0], fields[1]
	if !isLocalSlashPath(source) {
		return Entry{}, fmt.Errorf("unsafe source path %q", source)
	}
	if destination != importPrefix+source || !isLocalSlashPath(destination) {
		return Entry{}, fmt.Errorf("destination %q must be %q", destination, importPrefix+source)
	}
	omitted := fields[5] == omittedGitMode
	if omitted != (fields[6] == omittedBlobOID) || omitted && fields[9] != "0" {
		return Entry{}, fmt.Errorf("an omitted file needs mode %s, a zero blob ID and size 0 for %q", omittedGitMode, source)
	}
	for index, mode := range []string{fields[2], fields[5]} {
		if index == 1 && omitted {
			continue
		}
		if mode != "100644" && mode != "100755" && mode != "120000" {
			return Entry{}, fmt.Errorf("unsupported Git mode %q for %q", mode, source)
		}
	}
	for _, oid := range []string{fields[3], fields[6]} {
		if len(oid) != sha1.Size*2 {
			return Entry{}, fmt.Errorf("invalid SHA-1 blob ID %q for %q", oid, source)
		}
		if _, err := hex.DecodeString(oid); err != nil || strings.ToLower(oid) != oid {
			return Entry{}, fmt.Errorf("invalid SHA-1 blob ID %q for %q", oid, source)
		}
	}
	sourceSize, err := strconv.ParseInt(fields[8], 10, 64)
	if err != nil || sourceSize < 0 {
		return Entry{}, fmt.Errorf("invalid source byte size %q for %q", fields[8], source)
	}
	importSize, err := strconv.ParseInt(fields[9], 10, 64)
	if err != nil || importSize < 0 {
		return Entry{}, fmt.Errorf("invalid imported byte size %q for %q", fields[9], source)
	}
	if (fields[2] == "120000") != (fields[4] != "") || (fields[5] == "120000") != (fields[7] != "") {
		return Entry{}, fmt.Errorf("symlink targets must be present only for symlink modes for %q", source)
	}
	if fields[10] == "" || fields[11] == "" || fields[12] == "" {
		return Entry{}, fmt.Errorf("file kind, content owner, and license scope are required for %q", source)
	}
	if fields[2] == "120000" && (int64(len(fields[4])) != sourceSize || gitBlobOID([]byte(fields[4])) != fields[3]) {
		return Entry{}, fmt.Errorf("source symlink target does not match its blob metadata for %q", source)
	}
	if fields[5] == "120000" && (int64(len(fields[7])) != importSize || gitBlobOID([]byte(fields[7])) != fields[6]) {
		return Entry{}, fmt.Errorf("imported symlink target does not match its blob metadata for %q", source)
	}
	if (fields[2] != fields[5] || fields[3] != fields[6] || fields[4] != fields[7] || fields[8] != fields[9]) && fields[13] == "" {
		return Entry{}, fmt.Errorf("adaptation note is required when imported content differs from source for %q", source)
	}
	return Entry{
		SourcePath: source, DestinationPath: destination,
		SourceGitMode: fields[2], SourceBlobOID: fields[3], SourceSymlinkTarget: fields[4],
		ImportGitMode: fields[5], ImportBlobOID: fields[6], ImportSymlinkTarget: fields[7],
		SourceSizeBytes: sourceSize, ImportSizeBytes: importSize,
		FileKind: fields[10], ContentOwner: fields[11], LicenseScope: fields[12], AdaptationNote: fields[13],
	}, nil
}

func isLocalSlashPath(value string) bool {
	return value != "" && !strings.Contains(value, "\\") && !strings.ContainsRune(value, 0) &&
		!path.IsAbs(value) && path.Clean(value) == value && value != "." && !strings.HasPrefix(value, "../")
}

// VerifyImport checks that the imported tree contains the manifest files with their recorded Git blobs and modes, and
// besides them only pages marked as authored in this repository.
func VerifyImport(root string, entries []Entry) error {
	if len(entries) == 0 {
		return errors.New("import manifest has no entries")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolve repository root: %w", err)
	}
	manifestPaths := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if _, err := parseEntry([]string{
			entry.SourcePath, entry.DestinationPath, entry.SourceGitMode, entry.SourceBlobOID,
			entry.SourceSymlinkTarget, entry.ImportGitMode, entry.ImportBlobOID, entry.ImportSymlinkTarget,
			strconv.FormatInt(entry.SourceSizeBytes, 10), strconv.FormatInt(entry.ImportSizeBytes, 10),
			entry.FileKind, entry.ContentOwner, entry.LicenseScope, entry.AdaptationNote,
		}); err != nil {
			return err
		}
		if _, ok := manifestPaths[entry.DestinationPath]; ok {
			return fmt.Errorf("duplicate destination path %q", entry.DestinationPath)
		}
		manifestPaths[entry.DestinationPath] = struct{}{}
		if err := verifyEntry(root, entry); err != nil {
			return err
		}
	}

	base := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(importPrefix, "/")))
	baseInfo, err := os.Lstat(base)
	if err != nil {
		return fmt.Errorf("stat imported architecture tree: %w", err)
	}
	if !baseInfo.IsDir() || baseInfo.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("imported architecture tree %q must be a real directory", base)
	}
	err = filepath.WalkDir(base, func(filePath string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, filePath)
		if err != nil {
			return fmt.Errorf("relative path for %s: %w", filePath, err)
		}
		relative = filepath.ToSlash(relative)
		if _, ok := manifestPaths[relative]; ok {
			return nil
		}
		local, err := isLocalPage(filePath, strings.TrimPrefix(relative, importPrefix), d)
		if err != nil {
			return err
		}
		if !local {
			return fmt.Errorf("unlisted imported file %q", relative)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("scan import destination: %w", err)
	}
	return nil
}

// isLocalPage reports whether a file outside the manifest is a wiki or source page written in this repository.
// VerifyHistory checks its ID and that it is still in the first status of its type.
func isLocalPage(filePath, page string, d fs.DirEntry) (bool, error) {
	if !d.Type().IsRegular() || path.Ext(page) != ".md" ||
		!strings.HasPrefix(page, "wiki/") && !strings.HasPrefix(page, "raw/sources/") {
		return false, nil
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return false, fmt.Errorf("read %s: %w", filePath, err)
	}
	entity, _, _, err := parseModelPage(page, data)
	if err != nil {
		return false, fmt.Errorf("unlisted imported file %q: %w", importPrefix+page, err)
	}
	return entity.LocalAuthoring, nil
}

func verifyEntry(root string, entry Entry) error {
	if entry.Omitted() {
		absent, err := importedPathAbsent(root, entry.DestinationPath)
		if err != nil {
			return err
		}
		if !absent {
			return fmt.Errorf("imported file %q is present but recorded as omitted", entry.DestinationPath)
		}
		return nil
	}
	mode, data, err := readImportedFile(root, entry.DestinationPath)
	if err != nil {
		return err
	}
	if mode != entry.ImportGitMode {
		return fmt.Errorf("mode mismatch for %q: got %s, want %s", entry.DestinationPath, mode, entry.ImportGitMode)
	}
	if mode == "120000" && string(data) != entry.ImportSymlinkTarget {
		return fmt.Errorf("symlink target mismatch for %q: got %q, want %q", entry.DestinationPath, data, entry.ImportSymlinkTarget)
	}
	if int64(len(data)) != entry.ImportSizeBytes {
		return fmt.Errorf("size mismatch for %q: got %d, want %d", entry.DestinationPath, len(data), entry.ImportSizeBytes)
	}
	if got := gitBlobOID(data); got != entry.ImportBlobOID {
		return fmt.Errorf("blob mismatch for %q: got %s, want %s", entry.DestinationPath, got, entry.ImportBlobOID)
	}
	return nil
}

func importedPathAbsent(root, destination string) (bool, error) {
	_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(destination)))
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("stat imported file %q: %w", destination, err)
	}
	return false, nil
}

func readImportedFile(root, destination string) (string, []byte, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", nil, fmt.Errorf("resolve repository root: %w", err)
	}
	filePath := filepath.Join(root, filepath.FromSlash(destination))
	if err := rejectSymlinkParents(root, filePath); err != nil {
		return "", nil, err
	}
	info, err := os.Lstat(filePath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil, fmt.Errorf("missing imported file %q", destination)
		}
		return "", nil, fmt.Errorf("stat imported file %q: %w", destination, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Readlink(filePath)
		if err != nil {
			return "", nil, fmt.Errorf("read symlink %q: %w", destination, err)
		}
		base := filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(importPrefix, "/")))
		if err := validateSymlinkTarget(base, filePath, target); err != nil {
			return "", nil, fmt.Errorf("symlink %q: %w", destination, err)
		}
		return "120000", []byte(target), nil
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("unsupported file type for imported path %q", destination)
	}
	mode := "100644"
	if info.Mode().Perm()&0o111 != 0 {
		mode = "100755"
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", nil, fmt.Errorf("read imported file %q: %w", destination, err)
	}
	return mode, data, nil
}

func validateSymlinkTarget(base, linkPath, target string) error {
	targetPath := filepath.FromSlash(target)
	if filepath.IsAbs(targetPath) {
		return fmt.Errorf("absolute target %q is not allowed", target)
	}
	resolved, err := filepath.EvalSymlinks(linkPath)
	if err != nil {
		return fmt.Errorf("resolve target %q: %w", target, err)
	}
	resolvedBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		return fmt.Errorf("resolve import root %q: %w", base, err)
	}
	relative, err := filepath.Rel(resolvedBase, resolved)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("target %q escapes imported tree", target)
	}
	return nil
}

func rejectSymlinkParents(root, filePath string) error {
	relative, err := filepath.Rel(root, filepath.Dir(filePath))
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return fmt.Errorf("imported path %q escapes repository root", filePath)
	}
	current := root
	for part := range strings.SplitSeq(relative, string(filepath.Separator)) {
		if part == "." || part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return fmt.Errorf("stat imported path parent %q: %w", current, err)
		}
		if info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("imported path parent %q must be a real directory", current)
		}
	}
	return nil
}

func gitBlobOID(data []byte) string {
	h := sha1.New()
	_, _ = fmt.Fprintf(h, "blob %d\x00", len(data))
	_, _ = h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}
