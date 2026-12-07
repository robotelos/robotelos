// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package architecture

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestFleetSecretsIsNeutral keeps the envelope store importable by the control plane, the data plane and the
// fleet intake alike: it imports nothing from either side, no Kubernetes type and no Substrate type.
func TestFleetSecretsIsNeutral(t *testing.T) {
	dir := filepath.Join("..", "..", "runtime", "internal", "fleetsecrets")
	banned := []string{
		modulePath + "runtime/internal/controlplane",
		modulePath + "runtime/internal/dataplane",
		modulePath + "runtime/internal/execution",
		"k8s.io/",
		"sigs.k8s.io/",
		"go.ate.dev/substrate",
	}
	checked := 0
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".go" {
			return nil
		}
		checked++
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("parse %s: %v", path, err)
			return nil
		}
		for _, spec := range f.Imports {
			p, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				continue
			}
			for _, b := range banned {
				if p == strings.TrimSuffix(b, "/") || strings.HasPrefix(p, b) {
					t.Errorf("%s imports %s: fleetsecrets must stay neutral", filepath.ToSlash(path), p)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 3 {
		t.Fatalf("only %d Go files were checked in %s", checked, dir)
	}
}
