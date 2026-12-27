// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/arcspec"
)

func TestDeliveryCheckRequiresExplicitRef(t *testing.T) {
	root := t.TempDir()
	command := newDeliveryCheckCommand(&root)
	command.SetArgs([]string{"FR-1"})
	if err := command.Execute(); err == nil || !strings.Contains(err.Error(), "--ref is required") {
		t.Fatalf("delivery check error = %v, want explicit-ref error", err)
	}
}

func TestDeliveryCheckUseCaseRefinementFlagKeepsDefaultOutputAndAddsStories(t *testing.T) {
	root := t.TempDir()
	writeCommandFixture(t, root, "architecture/arc/raw/sources/.gitkeep", nil)
	writeCommandFixture(t, root, "architecture/arc/_system/metamodel/relations/relation.primary-actor.md", []byte("---\ntype: metamodel\nconstruct: relation\nname: primary-actor\nfield: primary-actor\nedges:\n  - {from: functional-requirement, to: stakeholder, cardinality: \"1\"}\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/_system/metamodel/relations/relation.scope-building-block.md", []byte("---\ntype: metamodel\nconstruct: relation\nname: scope-building-block\nfield: scope-building-block\nedges:\n  - {from: functional-requirement, to: building-block, cardinality: \"0..1\"}\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/stakeholders/STK-1.md", []byte("---\nid: STK-1\ntype: stakeholder\ntitle: Buyer\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/building-blocks/BB-1.md", []byte("---\nid: BB-1\ntype: building-block\ntitle: Ordering\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/functional-requirements/UC-1.md", []byte("---\nid: UC-1\ntype: functional-requirement\ntitle: Order\nstereotype: use-case\nprimary-actor: ['[[STK-1]]']\nscope-building-block: ['[[BB-1]]']\ndelivery: null\ndelivery-checked: null\n---\n\nOrders proceed.\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/functional-requirements/FR-1.md", []byte("---\nid: FR-1\ntype: functional-requirement\ntitle: Ship order\nstereotype: agile\nlevel: story\nparent: ['[[UC-1]]']\ndelivery: null\ndelivery-checked: null\n---\n\nShip it.\n"))
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Robotelos test")
	fixtureGit(t, root, "config", "user.email", "robotelos-test@example.invalid")
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "delivery CLI fixture")

	defaultOutput := new(bytes.Buffer)
	defaultCommand := newDeliveryCheckCommand(&root)
	defaultCommand.SetOut(defaultOutput)
	defaultCommand.SetArgs([]string{"UC-1", "--ref", "HEAD"})
	if err := defaultCommand.Execute(); err != nil {
		t.Fatal(err)
	}
	var defaultResult arcspec.DeliveryHistoryResult
	if err := json.Unmarshal(defaultOutput.Bytes(), &defaultResult); err != nil {
		t.Fatal(err)
	}
	if defaultResult.RequirementID != "UC-1" || defaultResult.Refinements != nil {
		t.Fatalf("default use-case output = %+v, want parent-only result", defaultResult)
	}

	refinementOutput := new(bytes.Buffer)
	refinementCommand := newDeliveryCheckCommand(&root)
	refinementCommand.SetOut(refinementOutput)
	refinementCommand.SetArgs([]string{"UC-1", "--ref", "HEAD", "--include-refinements"})
	if err := refinementCommand.Execute(); err != nil {
		t.Fatal(err)
	}
	var refinementResult arcspec.DeliveryHistoryResult
	if err := json.Unmarshal(refinementOutput.Bytes(), &refinementResult); err != nil {
		t.Fatal(err)
	}
	if refinementResult.RequirementID != "UC-1" || refinementResult.State != arcspec.DeliveryCheckSkipped ||
		len(refinementResult.Refinements) != 1 || refinementResult.Refinements[0].RequirementID != "FR-1" ||
		refinementResult.Refinements[0].State != arcspec.DeliveryCheckSkipped ||
		refinementResult.HeadCommit == "" || refinementResult.Refinements[0].HeadCommit != refinementResult.HeadCommit {
		t.Fatalf("refinement output = %+v, want parent plus story at one explicit head", refinementResult)
	}
}

func fixtureGit(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.CommandContext(context.Background(), "git", append([]string{"-C", filepath.Clean(root)}, args...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, output)
	}
}
