// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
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
	writeDeliveryMetamodelFixture(t, root)
	writeCommandFixture(t, root, "architecture/arc/_system/metamodel/relations/relation.primary-actor.md", []byte("---\ntype: metamodel\nconstruct: relation\nname: primary-actor\nfield: primary-actor\nedges:\n  - {from: functional-requirement, to: stakeholder, cardinality: \"1\"}\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/_system/metamodel/relations/relation.scope-building-block.md", []byte("---\ntype: metamodel\nconstruct: relation\nname: scope-building-block\nfield: scope-building-block\nedges:\n  - {from: functional-requirement, to: building-block, cardinality: \"0..1\"}\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/stakeholders/STK-1.md", []byte("---\nid: STK-1\ntype: stakeholder\ntitle: Buyer\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/building-blocks/BB-1.md", []byte("---\nid: BB-1\ntype: building-block\ntitle: Ordering\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/functional-requirements/UC-1.md", []byte("---\nid: UC-1\ntype: functional-requirement\ntitle: Order\nstereotype: use-case\nlevel: sea\nprimary-actor: ['[[STK-1]]']\nscope-building-block: ['[[BB-1]]']\ndelivery: null\ndelivery-checked: null\n---\n\nOrders proceed.\n"))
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

func TestDeliveryCheckStoryReportsUseCasesForRecheckAfterDrift(t *testing.T) {
	root := t.TempDir()
	writeCommandFixture(t, root, "architecture/arc/raw/sources/.gitkeep", nil)
	writeDeliveryMetamodelFixture(t, root)
	writeCommandFixture(t, root, "architecture/arc/_system/metamodel/relations/relation.primary-actor.md", []byte("---\ntype: metamodel\nconstruct: relation\nname: primary-actor\nfield: primary-actor\nedges:\n  - {from: functional-requirement, to: stakeholder, cardinality: \"1\"}\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/_system/metamodel/relations/relation.scope-building-block.md", []byte("---\ntype: metamodel\nconstruct: relation\nname: scope-building-block\nfield: scope-building-block\nedges:\n  - {from: functional-requirement, to: building-block, cardinality: \"0..1\"}\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/stakeholders/STK-1.md", []byte("---\nid: STK-1\ntype: stakeholder\ntitle: Buyer\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/building-blocks/BB-1.md", []byte("---\nid: BB-1\ntype: building-block\ntitle: Ordering\n---\n"))
	useCasePath := "architecture/arc/wiki/functional-requirements/UC-1.md"
	storyPath := "architecture/arc/wiki/functional-requirements/FR-1.md"
	writeCommandFixture(t, root, useCasePath, []byte("---\nid: UC-1\ntype: functional-requirement\ntitle: Order\nstereotype: use-case\nlevel: sea\nprimary-actor: ['[[STK-1]]']\nscope-building-block: ['[[BB-1]]']\ndelivery: null\ndelivery-checked: null\n---\n\nOrders proceed.\n"))
	writeCommandFixture(t, root, storyPath, []byte("---\nid: FR-1\ntype: functional-requirement\ntitle: Ship order\nstereotype: agile\nlevel: story\nparent: ['[[UC-1]]']\ndelivery: null\ndelivery-checked: null\n---\n\nShip it.\n"))
	writeCommandFixture(t, root, "architecture/arc/wiki/functional-requirements/FR-2.md", []byte("---\nid: FR-2\ntype: functional-requirement\ntitle: Retired story\nstereotype: agile\nlevel: story\nstatus: deprecated\nparent: ['[[UC-1]]']\ndelivery: removed\ndelivery-checked: 2026-10-28T10:00:00Z\n---\n\nThis story was retired.\n"))
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Robotelos test")
	fixtureGit(t, root, "config", "user.email", "robotelos-test@example.invalid")
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "add undelivered requirements")

	for _, path := range []string{useCasePath, storyPath} {
		contents, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			t.Fatal(err)
		}
		contents = []byte(strings.ReplaceAll(strings.ReplaceAll(string(contents), "delivery: null", "delivery: implemented"), "delivery-checked: null", "delivery-checked: 2026-10-28T10:00:00Z"))
		writeCommandFixture(t, root, path, contents)
	}
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "record delivery baseline")
	contents, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(storyPath)))
	if err != nil {
		t.Fatal(err)
	}
	writeCommandFixture(t, root, storyPath, []byte(strings.Replace(string(contents), "Ship it.", "Ship it safely.", 1)))
	beforeHead := fixtureGitOutput(t, root, "rev-parse", "HEAD")
	beforeStatus := fixtureGitOutput(t, root, "status", "--porcelain")

	output := new(bytes.Buffer)
	command := newDeliveryCheckCommand(&root)
	command.SetOut(output)
	command.SetArgs([]string{"FR-1", "--ref", "HEAD"})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	var result arcspec.DeliveryHistoryResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.State != arcspec.DeliveryCheckDrift || len(result.RecheckUseCaseIDs) != 1 || result.RecheckUseCaseIDs[0] != "UC-1" {
		t.Fatalf("story drift result = %+v, want drift and use case UC-1 for recheck", result)
	}
	if afterHead := fixtureGitOutput(t, root, "rev-parse", "HEAD"); afterHead != beforeHead {
		t.Fatalf("story check changed HEAD from %s to %s", beforeHead, afterHead)
	}
	if afterStatus := fixtureGitOutput(t, root, "status", "--porcelain"); afterStatus != beforeStatus {
		t.Fatalf("story check changed index/worktree status from %q to %q", beforeStatus, afterStatus)
	}
	deprecatedOutput := new(bytes.Buffer)
	deprecatedCommand := newDeliveryCheckCommand(&root)
	deprecatedCommand.SetOut(deprecatedOutput)
	deprecatedCommand.SetArgs([]string{"FR-2", "--ref", "HEAD"})
	if err := deprecatedCommand.Execute(); err != nil {
		t.Fatal(err)
	}
	var deprecatedResult arcspec.DeliveryHistoryResult
	if err := json.Unmarshal(deprecatedOutput.Bytes(), &deprecatedResult); err != nil {
		t.Fatal(err)
	}
	if deprecatedResult.State != arcspec.DeliveryCheckSkipped || len(deprecatedResult.RecheckUseCaseIDs) != 0 {
		t.Fatalf("deprecated story result = %+v, want skipped with no use-case advisory", deprecatedResult)
	}
}

func TestDeliveryCheckCanReadFromExplicitPinnedOriginCheckout(t *testing.T) {
	root := t.TempDir()
	writeCommandFixture(t, root, "architecture/arc/raw/sources/.gitkeep", nil)
	writeDeliveryMetamodelFixture(t, root)
	currentPath := "architecture/arc/wiki/functional-requirements/FR-1.md"
	current := []byte("---\nid: FR-1\ntype: functional-requirement\ntitle: Ship order\nstereotype: agile\nlevel: story\ndelivery: implemented\ndelivery-checked: 2026-10-28T10:00:00Z\n---\n\nShip it safely.\n")
	writeCommandFixture(t, root, currentPath, current)
	originRoot := t.TempDir()
	originPath := "wiki/functional-requirements/FR-1.md"
	writeCommandFixture(t, originRoot, originPath, []byte(strings.ReplaceAll(strings.ReplaceAll(string(current), "delivery: implemented", "delivery: null"), "delivery-checked: 2026-10-28T10:00:00Z", "delivery-checked: null")))
	fixtureGit(t, originRoot, "init", "-q")
	fixtureGit(t, originRoot, "config", "user.name", "Robotelos test")
	fixtureGit(t, originRoot, "config", "user.email", "robotelos-test@example.invalid")
	fixtureGit(t, originRoot, "add", "-A")
	fixtureGit(t, originRoot, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "add source requirement")
	createdCommit := fixtureGitOutput(t, originRoot, "rev-parse", "HEAD")
	writeCommandFixture(t, originRoot, originPath, []byte(strings.ReplaceAll(strings.ReplaceAll(string(current), "Ship it safely.", "Ship it."), "delivery-checked: 2026-10-28T10:00:00Z", "delivery-checked: 2026-10-28T10:00:00Z")))
	fixtureGit(t, originRoot, "add", "-A")
	fixtureGit(t, originRoot, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "record source delivery")
	originCommit := fixtureGitOutput(t, originRoot, "rev-parse", "HEAD")

	index := "id\tstate\torigin_path\tcreated_commit\tcurrent_path\tretired_commit\n" + "FR-1\tactive\t" + originPath + "\t" + createdCommit + "\t" + originPath + "\t<none>\n"
	writeCommandFixture(t, root, "architecture/arc-history-index.tsv", []byte(index))
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "config", "user.name", "Robotelos test")
	fixtureGit(t, root, "config", "user.email", "robotelos-test@example.invalid")
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "import current requirement and reviewed history index")
	beforeHead := fixtureGitOutput(t, root, "rev-parse", "HEAD")
	beforeStatus := fixtureGitOutput(t, root, "status", "--porcelain")

	output := new(bytes.Buffer)
	command := newDeliveryCheckCommand(&root)
	command.SetOut(output)
	command.SetArgs([]string{"FR-1", "--source", originRoot, "--ref", originCommit})
	if err := command.Execute(); err != nil {
		t.Fatal(err)
	}
	var result arcspec.DeliveryHistoryResult
	if err := json.Unmarshal(output.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.State != arcspec.DeliveryCheckDrift || result.BaselinePath != originPath || result.HistoryAuthority != originRoot {
		t.Fatalf("pinned origin CLI result = %+v, want drift from %s:%s", result, originRoot, originPath)
	}
	if afterHead := fixtureGitOutput(t, root, "rev-parse", "HEAD"); afterHead != beforeHead {
		t.Fatalf("origin CLI check changed monorepo HEAD from %s to %s", beforeHead, afterHead)
	}
	if afterStatus := fixtureGitOutput(t, root, "status", "--porcelain"); afterStatus != beforeStatus {
		t.Fatalf("origin CLI check changed monorepo index/worktree from %q to %q", beforeStatus, afterStatus)
	}
}

func writeDeliveryMetamodelFixture(t *testing.T, root string) {
	t.Helper()
	writeCommandFixture(t, root, "architecture/arc/_system/metamodel/types/type.functional-requirement.md", []byte("---\ntype: metamodel\nconstruct: type\nname: functional-requirement\nfields:\n  - {name: stereotype, kind: scalar}\n  - {name: level, kind: scalar}\n  - {name: parent, kind: link-list, relation: parent}\n  - {name: delivery, kind: enum, values: [partial, implemented, outdated, removed]}\n  - {name: delivery-checked, kind: timestamp}\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/_system/metamodel/stereotypes/stereotype.functional-requirement.agile.md", []byte("---\ntype: metamodel\nconstruct: stereotype\nname: agile\nextends: functional-requirement\nlevels: [story]\nimplementable-levels: [story]\ndelivery-states: [implemented, outdated, removed]\n---\n"))
	writeCommandFixture(t, root, "architecture/arc/_system/metamodel/stereotypes/stereotype.functional-requirement.use-case.md", []byte("---\ntype: metamodel\nconstruct: stereotype\nname: use-case\nextends: functional-requirement\nlevels: [sea]\nimplementable-levels: [sea]\ndelivery-states: [partial, implemented, outdated, removed]\n---\n"))
}

func fixtureGit(t *testing.T, root string, args ...string) {
	t.Helper()
	command := exec.CommandContext(context.Background(), "git", append([]string{"-C", filepath.Clean(root)}, args...)...)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, output)
	}
}

func fixtureGitOutput(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(context.Background(), "git", append([]string{"-C", filepath.Clean(root)}, args...)...)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}
