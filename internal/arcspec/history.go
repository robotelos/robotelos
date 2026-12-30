// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/robotelos/robotelos/internal/arcspec/metamodel"
)

const historicalIDHeader = "id\tstate\torigin_path\tcreated_commit\tcurrent_path\tretired_commit"

const noHistoricalPath = "<none>"

var gitCommitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// HistoricalID records the origin identity and its current imported location.
type HistoricalID struct {
	ID            string
	State         string
	OriginPath    string
	CreatedCommit string
	CurrentPath   string
	RetiredCommit string
}

// errEmptyHistory reports an index that holds only its header, which is what a
// new specification has.
var errEmptyHistory = errors.New("historical ID index has no records")

// ReadHistoricalIDIndex parses the checked-in origin history index.
func ReadHistoricalIDIndex(reader io.Reader) ([]HistoricalID, error) {
	csvReader := csv.NewReader(reader)
	csvReader.Comma = '\t'
	csvReader.FieldsPerRecord = 6
	csvReader.ReuseRecord = false
	header, err := csvReader.Read()
	if err != nil {
		return nil, fmt.Errorf("read historical ID index header: %w", err)
	}
	if strings.Join(header, "\t") != historicalIDHeader {
		return nil, errors.New("historical ID index has an unexpected header")
	}
	var records []HistoricalID
	seen := make(map[string]struct{})
	for line := 2; ; line++ {
		fields, err := csvReader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("historical ID index line %d: %w", line, err)
		}
		record := HistoricalID{
			ID: fields[0], State: fields[1], OriginPath: fields[2], CreatedCommit: fields[3],
			CurrentPath: fields[4], RetiredCommit: fields[5],
		}
		if record.ID == "" {
			return nil, fmt.Errorf("historical ID index line %d: ID is empty", line)
		}
		if _, ok := seen[record.ID]; ok {
			return nil, fmt.Errorf("historical ID index line %d: duplicate ID %s", line, record.ID)
		}
		seen[record.ID] = struct{}{}
		if !isLocalSlashPath(record.OriginPath) {
			return nil, fmt.Errorf("historical ID index line %d: unsafe origin path %q", line, record.OriginPath)
		}
		if !gitCommitPattern.MatchString(record.CreatedCommit) {
			return nil, fmt.Errorf("historical ID index line %d: invalid creation commit %q", line, record.CreatedCommit)
		}
		switch record.State {
		case "active":
			if !isLocalSlashPath(record.CurrentPath) || record.RetiredCommit != "<none>" {
				return nil, fmt.Errorf("historical ID index line %d: active record needs a current path and no retirement commit", line)
			}
		case "retired":
			if record.CurrentPath != "<none>" || !gitCommitPattern.MatchString(record.RetiredCommit) {
				return nil, fmt.Errorf("historical ID index line %d: retired record needs no current path and a retirement commit", line)
			}
		default:
			return nil, fmt.Errorf("historical ID index line %d: invalid state %q", line, record.State)
		}
		records = append(records, record)
	}
	if len(records) == 0 {
		return nil, errEmptyHistory
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	return records, nil
}

// GenerateHistoricalIDIndex derives the stable ID registry from the first-parent
// history of a pinned source repository ref.
func GenerateHistoricalIDIndex(ctx context.Context, sourceRepo, ref string) ([]HistoricalID, error) {
	if strings.TrimSpace(sourceRepo) == "" {
		return nil, errors.New("source repository is required")
	}
	if strings.TrimSpace(ref) == "" {
		return nil, errors.New("source ref is required")
	}
	resolved, err := runGit(ctx, sourceRepo, "rev-parse", "--verify", "--end-of-options", strings.TrimSpace(ref)+"^{commit}")
	if err != nil {
		return nil, fmt.Errorf("resolve source ref %q: %w", ref, err)
	}
	commitsOutput, err := runGit(ctx, sourceRepo, "rev-list", "--first-parent", "--reverse", strings.TrimSpace(string(resolved)))
	if err != nil {
		return nil, fmt.Errorf("list source history: %w", err)
	}
	commits := strings.Fields(string(commitsOutput))
	if len(commits) == 0 {
		return nil, fmt.Errorf("source ref %q has no commits", ref)
	}
	trees := make([]historicalTree, 0, len(commits))
	blobSet := make(map[string]struct{})
	for _, commit := range commits {
		listing, err := runGit(ctx, sourceRepo, "ls-tree", "-r", "-z", commit, "--", "wiki", "raw")
		if err != nil {
			return nil, fmt.Errorf("list architecture ID sources at %s: %w", commit, err)
		}
		tree := make(map[string]string)
		for _, entry := range bytesSplitNUL(listing) {
			if len(entry) == 0 {
				continue
			}
			metadata, pathBytes, found := bytes.Cut(entry, []byte{'\t'})
			if !found {
				return nil, fmt.Errorf("parse architecture ID tree at %s: entry has no path separator", commit)
			}
			parts := strings.Fields(string(metadata))
			if len(parts) != 3 {
				return nil, fmt.Errorf("parse architecture ID tree at %s: malformed entry %q", commit, entry)
			}
			mode, objectType, oid := parts[0], parts[1], parts[2]
			path := string(pathBytes)
			if path == "wiki" || path == "raw" || path == "raw/sources" {
				if objectType != "tree" {
					return nil, fmt.Errorf("architecture ID source root %s at %s is not a Git tree", path, commit)
				}
				continue
			}
			if path != "wiki" && !strings.HasPrefix(path, "wiki/") && !strings.HasPrefix(path, "raw/sources/") {
				continue
			}
			if !strings.HasSuffix(strings.ToLower(path), ".md") || strings.EqualFold(filepath.Base(path), "README.md") {
				continue
			}
			if !isLocalSlashPath(path) {
				return nil, fmt.Errorf("unsafe architecture ID source path %q", path)
			}
			if objectType != "blob" || mode == "120000" {
				return nil, fmt.Errorf("ID source %s at %s is not a regular Git blob", path, commit)
			}
			tree[path] = oid
			blobSet[oid] = struct{}{}
		}
		trees = append(trees, historicalTree{commit: commit, blobsByPath: tree})
	}
	blobIDs := make([]string, 0, len(blobSet))
	for oid := range blobSet {
		blobIDs = append(blobIDs, oid)
	}
	sort.Strings(blobIDs)
	blobIDsByID, err := readHistoricalBlobs(ctx, sourceRepo, blobIDs)
	if err != nil {
		return nil, err
	}
	known := make(map[string]*HistoricalID)
	previous := make(map[string]string)
	for _, tree := range trees {
		current := make(map[string]string, len(tree.blobsByPath))
		pathsByID := make(map[string]string, len(tree.blobsByPath))
		for path, oid := range tree.blobsByPath {
			id, ok := blobIDsByID[oid]
			if !ok {
				return nil, fmt.Errorf("%s at %s has no frontmatter ID", path, tree.commit)
			}
			if previousPath, duplicate := pathsByID[id]; duplicate {
				return nil, fmt.Errorf("duplicate ID %s in %s and %s at %s", id, previousPath, path, tree.commit)
			}
			current[id] = path
			pathsByID[id] = path
		}
		for id, path := range current {
			record, exists := known[id]
			if !exists {
				record = &HistoricalID{ID: id, State: "active", OriginPath: path, CreatedCommit: tree.commit, CurrentPath: path, RetiredCommit: noHistoricalPath}
				known[id] = record
			} else {
				switch record.State {
				case "retired":
					return nil, fmt.Errorf("ID %s was reused after retirement at %s", id, tree.commit)
				default:
					record.CurrentPath = path
				}
			}
		}
		for id := range previous {
			if _, remains := current[id]; !remains {
				record := known[id]
				record.State = "retired"
				record.CurrentPath = noHistoricalPath
				record.RetiredCommit = tree.commit
			}
		}
		previous = current
	}
	records := make([]HistoricalID, 0, len(known))
	for _, record := range known {
		records = append(records, *record)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	return records, nil
}

type historicalTree struct {
	commit      string
	blobsByPath map[string]string
}

func readHistoricalBlobs(ctx context.Context, sourceRepo string, objectIDs []string) (map[string]string, error) {
	var input bytes.Buffer
	for _, oid := range objectIDs {
		fmt.Fprintln(&input, oid)
	}
	cmd := exec.CommandContext(ctx, "git", "-C", sourceRepo, "cat-file", "--batch")
	cmd.Stdin = &input
	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			return nil, fmt.Errorf("read source ID blobs: %w: %s", err, strings.TrimSpace(string(exitErr.Stderr)))
		}
		return nil, fmt.Errorf("read source ID blobs: %w", err)
	}
	ids := make(map[string]string, len(objectIDs))
	position := 0
	for _, wantedOID := range objectIDs {
		lineEnd := bytes.IndexByte(output[position:], '\n')
		if lineEnd < 0 {
			return nil, fmt.Errorf("parse source blob batch: missing object header for %s", wantedOID)
		}
		header := strings.Fields(string(output[position : position+lineEnd]))
		if len(header) != 3 || header[0] != wantedOID || header[1] != "blob" {
			return nil, fmt.Errorf("parse source blob batch: unexpected object header %q", output[position:position+lineEnd])
		}
		size, err := strconv.Atoi(header[2])
		if err != nil || size < 0 {
			return nil, fmt.Errorf("parse source blob batch: invalid size for %s", wantedOID)
		}
		dataStart := position + lineEnd + 1
		dataEnd := dataStart + size
		if dataEnd >= len(output) || output[dataEnd] != '\n' {
			return nil, fmt.Errorf("parse source blob batch: truncated blob %s", wantedOID)
		}
		id, err := historyIDFromMarkdown(output[dataStart:dataEnd])
		if err != nil {
			return nil, fmt.Errorf("source blob %s: %w", wantedOID, err)
		}
		ids[wantedOID] = id
		position = dataEnd + 1
	}
	return ids, nil
}

var historicalIDLine = regexp.MustCompile(`^id:\s*[\"']?([^\s\"']+)`)

func historyIDFromMarkdown(data []byte) (string, error) {
	frontmatter, _, ok := splitFrontmatter(data)
	if !ok {
		return "", errors.New("missing YAML frontmatter")
	}
	var id string
	for line := range strings.SplitSeq(string(frontmatter), "\n") {
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		match := historicalIDLine.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
		if len(match) == 0 {
			continue
		}
		if id != "" {
			return "", errors.New("duplicate id frontmatter field")
		}
		id = match[1]
	}
	if id == "" {
		return "", errors.New("missing id frontmatter field")
	}
	return id, nil
}

// WriteHistoricalIDIndex writes stable tab-separated history records.
func WriteHistoricalIDIndex(writer io.Writer, records []HistoricalID) error {
	if len(records) == 0 {
		return errors.New("historical ID index has no records")
	}
	ordered := append([]HistoricalID(nil), records...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID < ordered[j].ID })
	csvWriter := csv.NewWriter(writer)
	csvWriter.Comma = '\t'
	if err := csvWriter.Write(strings.Split(historicalIDHeader, "\t")); err != nil {
		return fmt.Errorf("write historical ID index header: %w", err)
	}
	for _, record := range ordered {
		if err := csvWriter.Write([]string{record.ID, record.State, record.OriginPath, record.CreatedCommit, record.CurrentPath, record.RetiredCommit}); err != nil {
			return fmt.Errorf("write historical ID %s: %w", record.ID, err)
		}
	}
	csvWriter.Flush()
	if err := csvWriter.Error(); err != nil {
		return fmt.Errorf("flush historical ID index: %w", err)
	}
	return nil
}

// VerifyHistoricalIDs checks that origin-active records remain in their reviewed paths,
// retired IDs have not been reused, and all current wiki/raw source IDs are unique.
func VerifyHistoricalIDs(root, indexPath string) error {
	indexFile, err := openRegularFileNoSymlinks(indexPath)
	if err != nil {
		return fmt.Errorf("open historical ID index: %w", err)
	}
	records, err := ReadHistoricalIDIndex(indexFile)
	if err != nil {
		_ = indexFile.Close()
		return err
	}
	if err := indexFile.Close(); err != nil {
		return fmt.Errorf("close historical ID index: %w", err)
	}
	current, err := scanCurrentIDs(root)
	if err != nil {
		return err
	}
	registered := make(map[string]bool, len(records))
	for _, record := range records {
		registered[record.ID] = true
		currentID, exists := current[record.ID]
		if record.State == "retired" {
			if exists {
				return fmt.Errorf("retired ID %s was reused at %s", record.ID, currentID.Path)
			}
			continue
		}
		if !exists {
			return fmt.Errorf("historical active ID %s is missing from the current architecture source tree", record.ID)
		}
		if currentID.Path != record.CurrentPath {
			return fmt.Errorf("historical ID %s current path changed from %s to %s; update the reviewed history index", record.ID, record.CurrentPath, currentID.Path)
		}
	}
	unregistered := make([]string, 0)
	for id := range current {
		if !registered[id] {
			unregistered = append(unregistered, id)
		}
	}
	if len(unregistered) == 0 {
		return nil
	}
	sort.Strings(unregistered)
	pages, closePages, err := openMetamodel(root)
	if err != nil {
		return err
	}
	defer closePages()
	for _, id := range unregistered {
		if err := checkLocalDraft(pages, id, current[id]); err != nil {
			return err
		}
	}
	return nil
}

type currentHistoricalID struct {
	Path           string
	Type           string
	Status         string
	LocalAuthoring bool
}

func validLocalAuthoringID(prefix, id string) bool {
	parts := specIDPattern.FindStringSubmatch(id)
	if len(parts) != 3 || parts[1] != prefix {
		return false
	}
	value, err := strconv.Atoi(parts[2])
	return err == nil && value > 0 && value < 1_000_000 && id == fmt.Sprintf("%s-%03d", prefix, value)
}

// checkLocalDraft accepts a page without a historical record only while it is a
// locally authored page in the first status of its type.
func checkLocalDraft(pages *metamodel.Metamodel, id string, page currentHistoricalID) error {
	if !page.LocalAuthoring || page.Status == "" || page.Status != pages.InitialStatus(page.Type) {
		return fmt.Errorf("current ID %s has no historical record; only locally authored drafts may be unregistered", id)
	}
	if pageType, ok := pages.Type(page.Type); !ok || !validLocalAuthoringID(pageType.Prefix, id) {
		return fmt.Errorf("unregistered local draft ID %s does not match locally authored type %s", id, page.Type)
	}
	return nil
}

func scanCurrentIDs(root string) (map[string]currentHistoricalID, error) {
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve architecture root: %w", err)
	}
	if err := rejectSymlinkAncestors(absoluteRoot); err != nil {
		return nil, fmt.Errorf("architecture root: %w", err)
	}
	if err := requireRealDirectory(absoluteRoot); err != nil {
		return nil, fmt.Errorf("architecture root: %w", err)
	}
	current := make(map[string]currentHistoricalID)
	for _, source := range []struct {
		path      string
		rawSource bool
	}{{path: "wiki"}, {path: filepath.Join("raw", "sources"), rawSource: true}} {
		sourceRoot := filepath.Join(absoluteRoot, source.path)
		if source.rawSource {
			rawRoot := filepath.Join(absoluteRoot, "raw")
			if _, err := os.Lstat(rawRoot); os.IsNotExist(err) {
				continue
			} else if err != nil {
				return nil, fmt.Errorf("inspect architecture source root raw: %w", err)
			}
			if err := rejectSymlinkAncestors(rawRoot); err != nil {
				return nil, fmt.Errorf("architecture source root raw: %w", err)
			}
			if err := requireRealDirectory(rawRoot); err != nil {
				return nil, fmt.Errorf("architecture source root raw: %w", err)
			}
			if _, err := os.Lstat(sourceRoot); os.IsNotExist(err) {
				continue
			} else if err != nil {
				return nil, fmt.Errorf("inspect architecture source root %s: %w", source.path, err)
			}
		}
		if err := rejectSymlinkAncestors(sourceRoot); err != nil {
			return nil, fmt.Errorf("architecture ID source root %s: %w", source.path, err)
		}
		if err := requireRealDirectory(sourceRoot); err != nil {
			return nil, fmt.Errorf("architecture ID source root %s: %w", source.path, err)
		}
		err = filepath.WalkDir(sourceRoot, func(filePath string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("%s: symlink entries are not allowed in the architecture source tree", filePath)
			}
			if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".md") || strings.EqualFold(entry.Name(), "README.md") {
				return nil
			}
			data, err := os.ReadFile(filePath)
			if err != nil {
				return fmt.Errorf("read %s: %w", filePath, err)
			}
			relative, err := filepath.Rel(absoluteRoot, filePath)
			if err != nil {
				return fmt.Errorf("relative path %s: %w", filePath, err)
			}
			relative = filepath.ToSlash(relative)
			id := ""
			currentID := currentHistoricalID{Path: relative}
			entity, _, _, parseErr := parseModelPage(relative, data)
			if entity != nil {
				id = entity.ID
				currentID.Type, currentID.Status, currentID.LocalAuthoring = entity.Type, entity.Status, entity.LocalAuthoring
			}
			if source.rawSource {
				id, err = historyIDFromMarkdown(data)
			} else {
				err = parseErr
			}
			if err != nil {
				return err
			}
			if previous, exists := current[id]; exists {
				return fmt.Errorf("duplicate current ID %s in %s and %s", id, previous.Path, relative)
			}
			current[id] = currentID
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("scan historical ID root: %w", err)
		}
	}
	return current, nil
}

func rejectSymlinkAncestors(target string) error {
	absolute, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("resolve path: %w", err)
	}
	volume := filepath.VolumeName(absolute)
	current := volume + string(filepath.Separator)
	remainder := strings.TrimPrefix(absolute, current)
	if volume != "" {
		remainder = strings.TrimPrefix(strings.TrimPrefix(absolute, volume), string(filepath.Separator))
	}
	for component := range strings.SplitSeq(remainder, string(filepath.Separator)) {
		if component == "" {
			continue
		}
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil {
			return fmt.Errorf("inspect %s: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symlink path; symlink ancestors are not allowed", current)
		}
	}
	return nil
}
