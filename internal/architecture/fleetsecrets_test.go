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

// fleetSecretsTree is the envelope store and its test key provider (robotelos/robotelos#690, step 2: it lies below the data
// plane). stale_paths_test.go requires that it exists.
const fleetSecretsTree = "runtime/dataplane/fleetsecrets/"

// TestFleetSecretsIsNeutral keeps the envelope store a leaf below the data plane: it imports nothing of the control plane, no
// other package of the data plane (only its own tree), no Kubernetes type and no Substrate type. Who may import it is
// TestOnlyNamedPackagesImportTheGuardedPackages.
func TestFleetSecretsIsNeutral(t *testing.T) {
	dir := filepath.Join(repoRoot(t), filepath.FromSlash(fleetSecretsTree))
	banned := []string{
		modulePath + "runtime/internal/testsupport/platformtest",
		modulePath + "runtime/controlplane",
		modulePath + "runtime/dataplane",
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
			if fleetSecretsImportBanned(p, banned) {
				t.Errorf("%s imports %s: fleetsecrets must stay neutral", filepath.ToSlash(path), p)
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

// fleetSecretsImportBanned reports whether an import of the store's tree hits a banned prefix. The store's own tree (its
// test package keyprovidertest) is the one exemption from the ban on runtime/dataplane.
func fleetSecretsImportBanned(p string, banned []string) bool {
	own := modulePath + strings.TrimSuffix(fleetSecretsTree, "/")
	if p == own || strings.HasPrefix(p, own+"/") {
		return false
	}
	for _, b := range banned {
		if p == strings.TrimSuffix(b, "/") || strings.HasPrefix(p, b) {
			return true
		}
	}
	return false
}

func TestFleetSecretsBanExemptsOnlyItsOwnTree(t *testing.T) {
	banned, store := []string{modulePath + "runtime/dataplane"}, modulePath+"runtime/dataplane/fleetsecrets"
	for p, want := range map[string]bool{
		store: false,
		modulePath + "runtime/dataplane/fleetsecrets/keyprovidertest": false,
		store + "x": true,
		modulePath + "runtime/dataplane/internal/intake": true,
		modulePath + "runtime/dataplane":                 true,
	} {
		if got := fleetSecretsImportBanned(p, banned); got != want {
			t.Errorf("%s: banned %v, want %v", p, got, want)
		}
	}
}
