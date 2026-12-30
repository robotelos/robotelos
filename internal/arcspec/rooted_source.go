// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// openArchitectureRoot anchors subsequent reads to one directory handle so a
// changed parent path cannot redirect an architecture scan outside its root.
func openArchitectureRoot(path string) (*os.Root, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve architecture source root: %w", err)
	}
	if err := rejectSymlinkAncestors(absolute); err != nil {
		return nil, err
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return nil, fmt.Errorf("stat architecture source root: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("architecture source root %s is not a real directory", absolute)
	}
	root, err := os.OpenRoot(absolute)
	if err != nil {
		return nil, fmt.Errorf("open architecture source root: %w", err)
	}
	openedInfo, err := root.Stat(".")
	if err != nil || !os.SameFile(info, openedInfo) {
		_ = root.Close()
		if err != nil {
			return nil, fmt.Errorf("stat opened architecture source root: %w", err)
		}
		return nil, errors.New("architecture source root changed while opening")
	}
	return root, nil
}

func rootedDirectory(root *os.Root, relative string) (bool, error) {
	info, err := root.Lstat(relative)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("stat source directory %s: %w", relative, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("source directory %s is a symlink", relative)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("source path %s is not a real directory", relative)
	}
	directory, err := root.OpenRoot(relative)
	if err != nil {
		return false, fmt.Errorf("open source directory %s: %w", relative, err)
	}
	defer func() { _ = directory.Close() }()
	openedInfo, err := directory.Stat(".")
	if err != nil || !os.SameFile(info, openedInfo) {
		if err != nil {
			return false, fmt.Errorf("stat opened source directory %s: %w", relative, err)
		}
		return false, fmt.Errorf("source directory %s changed while opening", relative)
	}
	return true, nil
}

func rootedDirectoryEntries(root *os.Root, relative string, maxEntries int) ([]os.DirEntry, error) {
	if maxEntries < 0 {
		return nil, errors.New("directory entry limit must not be negative")
	}
	present, err := rootedDirectory(root, relative)
	if err != nil {
		return nil, err
	}
	if !present {
		return nil, fmt.Errorf("source directory %s does not exist", relative)
	}
	directory, err := root.OpenRoot(relative)
	if err != nil {
		return nil, fmt.Errorf("open rooted source directory %s: %w", relative, err)
	}
	defer func() { _ = directory.Close() }()
	openedDirectoryInfo, err := directory.Stat(".")
	if err != nil {
		return nil, fmt.Errorf("stat opened rooted source directory %s: %w", relative, err)
	}
	originalDirectoryInfo, err := root.Lstat(relative)
	if err != nil || !os.SameFile(openedDirectoryInfo, originalDirectoryInfo) {
		if err != nil {
			return nil, fmt.Errorf("restat rooted source directory %s: %w", relative, err)
		}
		return nil, fmt.Errorf("source directory %s changed while opening", relative)
	}
	file, err := directory.Open(".")
	if err != nil {
		return nil, fmt.Errorf("read rooted source directory %s: %w", relative, err)
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.IsDir() {
		if err != nil {
			return nil, fmt.Errorf("stat rooted source directory %s: %w", relative, err)
		}
		return nil, fmt.Errorf("rooted source path %s is no longer a directory", relative)
	}
	entries, err := file.ReadDir(maxEntries + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("enumerate rooted source directory %s: %w", relative, err)
	}
	if len(entries) > maxEntries {
		return nil, fmt.Errorf("source directory %s exceeds %d entries", relative, maxEntries)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	return entries, nil
}

func readRootedRegularFile(root *os.Root, relative string, totalBytes *int64) ([]byte, error) {
	info, err := root.Lstat(relative)
	if err != nil {
		return nil, fmt.Errorf("stat source file %s: %w", relative, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("source file %s is not a regular file", relative)
	}
	if info.Size() > maxMetamodelFileBytes {
		return nil, fmt.Errorf("source file %s exceeds %d bytes", relative, maxMetamodelFileBytes)
	}
	if *totalBytes+info.Size() > maxMetamodelTotalBytes {
		return nil, fmt.Errorf("source files exceed %d bytes", maxMetamodelTotalBytes)
	}
	file, err := openRootedFileForRead(root, relative)
	if err != nil {
		return nil, fmt.Errorf("open source file %s: %w", relative, err)
	}
	defer func() { _ = file.Close() }()
	openedInfo, err := file.Stat()
	if err != nil || !openedInfo.Mode().IsRegular() || !os.SameFile(info, openedInfo) {
		if err != nil {
			return nil, fmt.Errorf("stat opened source file %s: %w", relative, err)
		}
		return nil, fmt.Errorf("source file %s changed or is not a regular file", relative)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxMetamodelFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read source file %s: %w", relative, err)
	}
	if int64(len(data)) > maxMetamodelFileBytes {
		return nil, fmt.Errorf("source file %s exceeds %d bytes", relative, maxMetamodelFileBytes)
	}
	if *totalBytes+int64(len(data)) > maxMetamodelTotalBytes {
		return nil, fmt.Errorf("source files exceed %d bytes", maxMetamodelTotalBytes)
	}
	*totalBytes += int64(len(data))
	return data, nil
}
