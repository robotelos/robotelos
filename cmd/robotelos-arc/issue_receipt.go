// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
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

const (
	issueRequestPending  = "pending"
	issueRequestCreated  = "created"
	issueRequestComplete = "complete"
	maxIssueReceiptBytes = 16 << 10
)

type issueRequestReceipt struct {
	SchemaVersion int    `json:"schemaVersion"`
	Repository    string `json:"repository"`
	RequestID     string `json:"requestId"`
	RequestDigest string `json:"requestDigest"`
	State         string `json:"state"`
	IssueID       int64  `json:"issueId,omitempty"`
	IssueNumber   int    `json:"issueNumber,omitempty"`
	IssueURL      string `json:"issueUrl,omitempty"`
	ParentLinked  bool   `json:"parentLinked,omitempty"`
}

type issueRequestLedger interface {
	Load() (issueRequestReceipt, bool, error)
	Save(issueRequestReceipt) error
	Delete() error
}

type fileIssueRequestLedger struct {
	root string
	path string
	repo string
	id   string
}

func newFileIssueRequestLedger(root, repository, requestID string) (*fileIssueRequestLedger, error) {
	repository = normalizeBacklogRepository(repository)
	if !validBacklogRepository(repository) || !issueRequestIDPattern.MatchString(requestID) {
		return nil, errors.New("invalid issue request identity")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve issue receipt workspace: %w", err)
	}
	name := issueRequestFileName(repository, requestID)
	return &fileIssueRequestLedger{
		root: rootAbs,
		path: filepath.Join(rootAbs, ".cache", "robotelos-arc", "plans", "issue-requests", name),
		repo: repository,
		id:   requestID,
	}, nil
}

func (ledger *fileIssueRequestLedger) Path() string { return ledger.path }

func (ledger *fileIssueRequestLedger) Load() (issueRequestReceipt, bool, error) {
	if err := ledger.validatePath(true); err != nil {
		return issueRequestReceipt{}, false, err
	}
	if info, err := os.Lstat(ledger.path); err == nil {
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return issueRequestReceipt{}, false, errors.New("issue request receipt must be a regular file")
		}
	} else if !os.IsNotExist(err) {
		return issueRequestReceipt{}, false, fmt.Errorf("inspect issue request receipt: %w", err)
	}
	file, err := os.Open(ledger.path)
	if os.IsNotExist(err) {
		return issueRequestReceipt{}, false, nil
	}
	if err != nil {
		return issueRequestReceipt{}, false, fmt.Errorf("open issue request receipt: %w", err)
	}
	info, statErr := file.Stat()
	if statErr != nil {
		_ = file.Close()
		return issueRequestReceipt{}, false, fmt.Errorf("stat issue request receipt: %w", statErr)
	}
	if !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0) || info.Size() > maxIssueReceiptBytes {
		_ = file.Close()
		return issueRequestReceipt{}, false, fmt.Errorf("issue request receipt must be a private regular file no larger than %d bytes", maxIssueReceiptBytes)
	}
	decoder := json.NewDecoder(io.LimitReader(file, maxIssueReceiptBytes+1))
	decoder.DisallowUnknownFields()
	var receipt issueRequestReceipt
	decodeErr := decoder.Decode(&receipt)
	if decodeErr == nil {
		var trailing any
		if err := decoder.Decode(&trailing); err != io.EOF {
			decodeErr = errors.New("receipt must contain exactly one JSON value")
		}
	}
	closeErr := file.Close()
	if decodeErr != nil {
		return issueRequestReceipt{}, false, fmt.Errorf("decode issue request receipt: %w", decodeErr)
	}
	if closeErr != nil {
		return issueRequestReceipt{}, false, fmt.Errorf("close issue request receipt: %w", closeErr)
	}
	if err := ledger.validateReceipt(receipt); err != nil {
		return issueRequestReceipt{}, false, err
	}
	return receipt, true, nil
}

func (ledger *fileIssueRequestLedger) Save(receipt issueRequestReceipt) (returnErr error) {
	if err := ledger.validateReceipt(receipt); err != nil {
		return err
	}
	if err := ledger.validatePath(false); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(ledger.path), 0o700); err != nil {
		return fmt.Errorf("create issue request receipt directory: %w", err)
	}
	if err := ledger.validatePath(false); err != nil {
		return err
	}
	if info, err := os.Lstat(ledger.path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return errors.New("issue request receipt target is not a regular file")
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect issue request receipt: %w", err)
	}
	encoded, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return fmt.Errorf("encode issue request receipt: %w", err)
	}
	if len(encoded) > maxIssueReceiptBytes {
		return fmt.Errorf("issue request receipt exceeds %d bytes", maxIssueReceiptBytes)
	}
	temporary, err := os.CreateTemp(filepath.Dir(ledger.path), ".issue-request-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary issue request receipt: %w", err)
	}
	temporaryPath := temporary.Name()
	defer func() {
		if removeErr := os.Remove(temporaryPath); removeErr != nil && !os.IsNotExist(removeErr) {
			err = errors.Join(err, fmt.Errorf("remove temporary issue request receipt: %w", removeErr))
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("set issue request receipt permissions: %w", err)
	}
	if _, err := temporary.Write(encoded); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write issue request receipt: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("sync issue request receipt: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close issue request receipt: %w", err)
	}
	if err := os.Rename(temporaryPath, ledger.path); err != nil {
		return fmt.Errorf("replace issue request receipt atomically: %w", err)
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	directory, err := os.Open(filepath.Dir(ledger.path))
	if err != nil {
		return fmt.Errorf("open issue request receipt directory: %w", err)
	}
	syncErr := directory.Sync()
	closeErr := directory.Close()
	if syncErr != nil || closeErr != nil {
		return fmt.Errorf("sync issue request receipt directory: %w", errors.Join(syncErr, closeErr))
	}
	return nil
}

func (ledger *fileIssueRequestLedger) Delete() error {
	if err := ledger.validatePath(true); err != nil {
		return err
	}
	if err := os.Remove(ledger.path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove issue request receipt: %w", err)
	}
	return nil
}

func (ledger *fileIssueRequestLedger) validateReceipt(receipt issueRequestReceipt) error {
	if receipt.SchemaVersion != 1 || receipt.Repository != ledger.repo || receipt.RequestID != ledger.id || !isSHA256Hex(receipt.RequestDigest) {
		return errors.New("issue request receipt identity or digest does not match the request")
	}
	if receipt.State != issueRequestPending && receipt.State != issueRequestCreated && receipt.State != issueRequestComplete {
		return fmt.Errorf("issue request receipt has unsupported state %q", receipt.State)
	}
	if receipt.IssueNumber < 0 || receipt.IssueID < 0 {
		return errors.New("issue request receipt contains an invalid issue identity")
	}
	if receipt.State != issueRequestPending && (receipt.IssueNumber < 1 || receipt.IssueID < 1 || strings.TrimSpace(receipt.IssueURL) == "") {
		return errors.New("created issue request receipt is missing its issue identity")
	}
	return nil
}

func (ledger *fileIssueRequestLedger) validatePath(includeFile bool) error {
	relative, err := filepath.Rel(ledger.root, ledger.path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return errors.New("issue request receipt escapes its workspace")
	}
	prefix := filepath.Join(".cache", "robotelos-arc", "plans", "issue-requests")
	if !strings.HasPrefix(relative, prefix+string(filepath.Separator)) {
		return errors.New("issue request receipt must stay under .cache/robotelos-arc/plans/issue-requests")
	}
	parts := strings.Split(relative, string(filepath.Separator))
	if !includeFile {
		parts = parts[:len(parts)-1]
	}
	current := ledger.root
	for _, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect issue request receipt path: %w", err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("issue request receipt path contains a symlink")
		}
	}
	return nil
}

func isSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, char := range value {
		if char >= '0' && char <= '9' {
			continue
		}
		if char < 'a' || char > 'f' {
			return false
		}
	}
	return true
}

func normalizeBacklogRepository(repository string) string {
	return strings.ToLower(strings.TrimSpace(repository))
}

func issueRequestFileName(repository, requestID string) string {
	repository = normalizeBacklogRepository(repository)
	identity := sha256.Sum256([]byte(repository + "\x00" + requestID))
	return hex.EncodeToString(identity[:]) + ".json"
}
