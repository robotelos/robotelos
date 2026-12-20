// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const maxInitializationIntentBytes = 16 << 10

// FileInitializationJournal durably records an uncertain plan-comment create
// in the workspace's ignored plan cache directory.
type FileInitializationJournal struct {
	Root string
}

func InitializationIntentPath(repository string, issueNumber int) (string, error) {
	if err := validateRepository(repository); err != nil {
		return "", err
	}
	if issueNumber < 1 {
		return "", errors.New("issue number must be positive")
	}
	identity, err := json.Marshal(struct {
		Repository  string
		IssueNumber int
	}{strings.ToLower(repository), issueNumber})
	if err != nil {
		return "", fmt.Errorf("encode plan initialization journal identity: %w", err)
	}
	sum := sha256.Sum256(identity)
	name := "init-" + hex.EncodeToString(sum[:]) + ".json"
	return filepath.Join(".cache", "robotelos-arc", "plans", name), nil
}

func (journal FileInitializationJournal) Lock(_ context.Context, repository string, issueNumber int) (func(), error) {
	path, err := InitializationIntentPath(repository, issueNumber)
	if err != nil {
		return nil, err
	}
	return LockOfflineCache(journal.Root, path)
}

func (journal FileInitializationJournal) Load(_ context.Context, repository string, issueNumber int) (PendingInitialization, bool, error) {
	repository = strings.ToLower(repository)
	path, err := InitializationIntentPath(repository, issueNumber)
	if err != nil {
		return PendingInitialization{}, false, err
	}
	abs, _, err := safeOfflinePath(journal.Root, path)
	if err != nil {
		return PendingInitialization{}, false, err
	}
	root, err := filepath.Abs(journal.Root)
	if err != nil {
		return PendingInitialization{}, false, fmt.Errorf("resolve initialization journal root: %w", err)
	}
	if err := rejectSymlinkComponents(root, abs, true); err != nil {
		return PendingInitialization{}, false, err
	}
	info, err := os.Lstat(abs)
	if errors.Is(err, os.ErrNotExist) {
		return PendingInitialization{}, false, nil
	}
	if err != nil {
		return PendingInitialization{}, false, fmt.Errorf("open pending plan initialization intent: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return PendingInitialization{}, false, errors.New("pending plan initialization intent is not a regular file")
	}
	if info.Size() > maxInitializationIntentBytes {
		return PendingInitialization{}, false, fmt.Errorf("pending plan initialization intent exceeds %d bytes", maxInitializationIntentBytes)
	}
	file, err := os.Open(abs)
	if err != nil {
		return PendingInitialization{}, false, fmt.Errorf("open pending plan initialization intent: %w", err)
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxInitializationIntentBytes+1))
	if err != nil {
		return PendingInitialization{}, false, fmt.Errorf("read pending plan initialization intent: %w", err)
	}
	if len(data) > maxInitializationIntentBytes {
		return PendingInitialization{}, false, fmt.Errorf("pending plan initialization intent exceeds %d bytes", maxInitializationIntentBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var intent PendingInitialization
	if err := decoder.Decode(&intent); err != nil {
		return PendingInitialization{}, false, fmt.Errorf("decode pending plan initialization intent: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return PendingInitialization{}, false, errors.New("pending plan initialization intent must contain one JSON value")
	}
	if err := validatePendingInitialization(intent); err != nil {
		return PendingInitialization{}, false, err
	}
	if intent.Repository != repository || intent.IssueNumber != issueNumber {
		return PendingInitialization{}, false, errors.New("pending plan initialization intent belongs to a different issue")
	}
	return intent, true, nil
}

func (journal FileInitializationJournal) Save(_ context.Context, intent PendingInitialization) error {
	intent.Repository = strings.ToLower(intent.Repository)
	if err := validatePendingInitialization(intent); err != nil {
		return err
	}
	path, err := InitializationIntentPath(intent.Repository, intent.IssueNumber)
	if err != nil {
		return err
	}
	abs, _, err := safeOfflinePath(journal.Root, path)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(journal.Root)
	if err != nil {
		return fmt.Errorf("resolve initialization journal root: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return fmt.Errorf("create initialization journal directory: %w", err)
	}
	if err := rejectSymlinkComponents(root, abs, false); err != nil {
		return err
	}
	if info, err := os.Lstat(abs); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return errors.New("pending plan initialization intent is not a regular file")
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect pending plan initialization intent: %w", err)
	}
	data, err := json.MarshalIndent(intent, "", "  ")
	if err != nil {
		return fmt.Errorf("encode pending plan initialization intent: %w", err)
	}
	if len(data) > maxInitializationIntentBytes {
		return fmt.Errorf("pending plan initialization intent exceeds %d bytes", maxInitializationIntentBytes)
	}
	temp, err := os.CreateTemp(filepath.Dir(abs), ".robotelos-init-*.tmp")
	if err != nil {
		return fmt.Errorf("create pending plan initialization intent: %w", err)
	}
	tempPath := temp.Name()
	defer func() { _ = os.Remove(tempPath) }()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return fmt.Errorf("restrict pending plan initialization intent permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write pending plan initialization intent: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync pending plan initialization intent: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close pending plan initialization intent: %w", err)
	}
	if err := os.Rename(tempPath, abs); err != nil {
		return fmt.Errorf("replace pending plan initialization intent: %w", err)
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	directory, err := os.Open(filepath.Dir(abs))
	if err != nil {
		return fmt.Errorf("open initialization journal directory: %w", err)
	}
	defer func() { _ = directory.Close() }()
	if err := directory.Sync(); err != nil {
		return fmt.Errorf("sync initialization journal directory: %w", err)
	}
	return nil
}

func (journal FileInitializationJournal) Delete(_ context.Context, repository string, issueNumber int) error {
	repository = strings.ToLower(repository)
	path, err := InitializationIntentPath(repository, issueNumber)
	if err != nil {
		return err
	}
	abs, _, err := safeOfflinePath(journal.Root, path)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(journal.Root)
	if err != nil {
		return fmt.Errorf("resolve initialization journal root: %w", err)
	}
	if err := rejectSymlinkComponents(root, abs, true); err != nil {
		return err
	}
	if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove pending plan initialization intent: %w", err)
	}
	return nil
}

func validatePendingInitialization(intent PendingInitialization) error {
	if err := validateRepository(intent.Repository); err != nil {
		return err
	}
	if intent.IssueNumber < 1 || !sha256Pattern.MatchString(intent.PlanID) || !sha256Pattern.MatchString(intent.DraftDigest) || !sha256Pattern.MatchString(intent.IssueDigest) {
		return errors.New("pending plan initialization intent has invalid identity or digests")
	}
	return nil
}
