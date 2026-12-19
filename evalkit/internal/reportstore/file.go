// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package reportstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// File keeps reports as files under a directory: <dir>/<suite>/<profile>/<channel>/<name>.json.
// A file is written to a temporary name and renamed, so a reader never sees half a report.
type File struct {
	dir string
	now func() time.Time
}

// NewFile makes a store in dir, which is created when it is first written to.
func NewFile(dir string, now func() time.Time) (*File, error) {
	if dir == "" {
		return nil, errors.New("reportstore: a file store needs a directory")
	}
	return &File{dir: dir, now: now}, nil
}

func (f *File) path(id string) string { return filepath.Join(f.dir, filepath.FromSlash(id)) }

// Put implements Store.
func (f *File) Put(ctx context.Context, k Key, report []byte) (Meta, error) {
	if err := ctx.Err(); err != nil {
		return Meta{}, fmt.Errorf("reportstore: put: %w", err)
	}
	meta, err := prepare(k, report, f.now)
	if err != nil {
		return Meta{}, err
	}
	final := f.path(meta.ID)
	if err := os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
		return Meta{}, fmt.Errorf("reportstore: put: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(final), ".put-*")
	if err != nil {
		return Meta{}, fmt.Errorf("reportstore: put: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone after the rename; removes it after a failure
	if _, err := tmp.Write(report); err != nil {
		_ = tmp.Close()
		return Meta{}, fmt.Errorf("reportstore: put: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return Meta{}, fmt.Errorf("reportstore: put: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return Meta{}, fmt.Errorf("reportstore: put: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return Meta{}, fmt.Errorf("reportstore: put: %w", err)
	}
	if err := os.Rename(tmp.Name(), final); err != nil {
		return Meta{}, fmt.Errorf("reportstore: put: %w", err)
	}
	return meta, nil
}

// Get implements Store.
func (f *File) Get(ctx context.Context, id string) ([]byte, Meta, error) {
	if err := ctx.Err(); err != nil {
		return nil, Meta{}, fmt.Errorf("reportstore: get: %w", err)
	}
	if _, _, _, err := parseID(id); err != nil {
		return nil, Meta{}, err
	}
	body, err := os.ReadFile(f.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, Meta{}, ErrNotFound
	}
	if err != nil {
		return nil, Meta{}, fmt.Errorf("reportstore: get: %w", err)
	}
	meta, err := check(id, body)
	if err != nil {
		return nil, Meta{}, err
	}
	return body, meta, nil
}

// List implements Store.
func (f *File) List(ctx context.Context, k Key) ([]Meta, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("reportstore: list: %w", err)
	}
	if err := k.Validate(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(f.dir, k.Suite, k.Profile, k.Channel))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reportstore: list: %w", err)
	}
	var ids []string
	for _, e := range entries {
		id := k.prefix() + e.Name()
		if _, _, _, err := parseID(id); err == nil && !e.IsDir() { // temporary and foreign files are not reports
			ids = append(ids, id)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	out := make([]Meta, 0, len(ids))
	for _, id := range ids {
		_, meta, err := f.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, meta)
	}
	return out, nil
}

// Latest implements Store.
func (f *File) Latest(ctx context.Context, k Key) (Meta, []byte, error) { return latest(ctx, f, k) }
