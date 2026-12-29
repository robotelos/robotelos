// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package arcspec

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const deliveryHistoryPage = "---\nid: FR-1\ntype: functional-requirement\ntitle: Deliver work\nstereotype: agile\nlevel: story\ndelivery: implemented\ndelivery-checked: 2026-10-28T10:00:00Z\n---\n\n# Deliver work\n\nThe system delivers work.\n"

func TestCheckDeliveryHistoryDetectsDriftAtExplicitRefWithoutWriting(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(deliveryHistoryPage)
	baselineCommit := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	drifted := []byte(strings.ReplaceAll(string(baseline), "delivers work.", "delivers work safely."))
	head := writeDeliveryHistoryCommit(t, root, path, drifted)
	beforeStatus := fixtureDeliveryGit(t, root, "status", "--porcelain")

	result, err := CheckDeliveryHistory(context.Background(), root, path, drifted, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift || result.HeadCommit != head || result.BaselineCommit != baselineCommit || result.BaselinePath != path {
		t.Fatalf("delivery check = %+v, want drift at pinned head with baseline path %s", result, path)
	}
	if result.HistoryAuthority != root {
		t.Fatalf("history authority = %q, want %q", result.HistoryAuthority, root)
	}
	if after := fixtureDeliveryGit(t, root, "status", "--porcelain"); after != beforeStatus {
		t.Fatalf("delivery check modified git status: before=%q after=%q", beforeStatus, after)
	}
	if got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path))); err != nil || !bytes.Equal(got, drifted) {
		t.Fatalf("delivery check changed page bytes: err=%v", err)
	}
	repeated, err := CheckDeliveryHistory(context.Background(), root, path, drifted, head)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(repeated, result) {
		t.Fatalf("repeated delivery check = %+v, want deterministic result %+v", repeated, result)
	}
}

func TestCheckStoryDeliveryHistoryReportsRechecksForDriftAndOutdatedStories(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(deliveryHistoryPage)
	head := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	changed := []byte(strings.ReplaceAll(string(baseline), "delivers work.", "delivers work safely."))
	model := &Model{
		Entities: map[string]*Entity{
			"UC-1":   {ID: "UC-1", Type: "functional-requirement", Stereotype: "use-case", Delivery: "implemented"},
			"UC-2":   {ID: "UC-2", Type: "functional-requirement", Stereotype: "use-case", Delivery: "partial"},
			"UC-3":   {ID: "UC-3", Type: "functional-requirement", Stereotype: "use-case", Delivery: "null"},
			"UC-OLD": {ID: "UC-OLD", Type: "functional-requirement", Stereotype: "use-case", Status: "deprecated", Delivery: "implemented"},
			"FEAT-1": {ID: "FEAT-1", Type: "functional-requirement", Stereotype: "agile", Level: "feature", Parents: []string{"UC-1", "UC-2"}},
			"FR-1":   {ID: "FR-1", Type: "functional-requirement", Stereotype: "agile", Level: "story", Delivery: "implemented", Path: strings.TrimPrefix(path, "architecture/arc/"), Parents: []string{"UC-1", "UC-OLD", "FEAT-1"}},
		},
		sourceSnapshots: map[string][]byte{"FR-1": changed},
	}
	beforeStatus := fixtureDeliveryGit(t, root, "status", "--porcelain")
	result, err := CheckStoryDeliveryHistory(context.Background(), root, model, "FR-1", head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift || !reflect.DeepEqual(result.RecheckUseCaseIDs, []string{"UC-1", "UC-2"}) {
		t.Fatalf("drifted story result = %+v, want drift and sorted active delivered use cases [UC-1 UC-2]", result)
	}

	outdated := []byte(strings.ReplaceAll(string(baseline), "delivery: implemented", "delivery: outdated"))
	model.Entities["UC-1"].Delivery = "partial"
	model.Entities["FR-1"].Delivery = "outdated"
	model.sourceSnapshots["FR-1"] = outdated
	result, err = CheckStoryDeliveryHistory(context.Background(), root, model, "FR-1", head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckClean || !reflect.DeepEqual(result.RecheckUseCaseIDs, []string{"UC-1", "UC-2"}) {
		t.Fatalf("outdated story result = %+v, want clean baseline with the same recheck advisory", result)
	}
	if afterStatus := fixtureDeliveryGit(t, root, "status", "--porcelain"); afterStatus != beforeStatus {
		t.Fatalf("story check modified Git status: before=%q after=%q", beforeStatus, afterStatus)
	}
}

func TestCheckDeliveryHistoryUsesExplicitOriginCheckoutAndPinnedCommit(t *testing.T) {
	originRoot, _ := deliveryHistoryRepo(t)
	sourcePath := "wiki/functional-requirements/FR-1-deliver-work.md"
	initial := []byte(strings.ReplaceAll(strings.ReplaceAll(deliveryHistoryPage, "delivery: implemented", "delivery: null"), "delivery-checked: 2026-10-28T10:00:00Z", "delivery-checked: null"))
	writeDeliveryHistoryCommit(t, originRoot, sourcePath, initial)
	active := []byte(deliveryHistoryPage)
	originBaseline := writeDeliveryHistoryCommit(t, originRoot, sourcePath, active)

	monorepoRoot, monorepoPath := deliveryHistoryRepo(t)
	current := []byte(strings.ReplaceAll(string(active), "delivers work.", "delivers work safely."))
	writeDeliveryHistoryFile(t, monorepoRoot, monorepoPath, current)
	createdCommit := strings.TrimSpace(fixtureDeliveryGit(t, originRoot, "rev-parse", "HEAD~1"))
	architectureRoot := filepath.Join(monorepoRoot, "architecture")
	modelRoot := filepath.Join(architectureRoot, "arc")
	index := "id\tstate\torigin_path\tcreated_commit\tcurrent_path\tretired_commit\n" +
		"FR-1\tactive\t" + sourcePath + "\t" + createdCommit + "\t" + sourcePath + "\t<none>\n"
	if err := os.MkdirAll(modelRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(architectureRoot, "arc-history-index.tsv"), []byte(index), 0o600); err != nil {
		t.Fatal(err)
	}
	model := &Model{
		Entities:        map[string]*Entity{"FR-1": {ID: "FR-1", Type: "functional-requirement", Stereotype: "agile", Level: "story", Delivery: "implemented", Path: sourcePath}},
		sourceSnapshots: map[string][]byte{"FR-1": current},
		root:            modelRoot,
	}
	shallowRoot := filepath.Join(t.TempDir(), "shallow-origin")
	clone := exec.CommandContext(context.Background(), "git", "clone", "--depth", "1", "--no-local", originRoot, shallowRoot)
	if output, err := clone.CombinedOutput(); err != nil {
		t.Fatalf("clone shallow origin: %v: %s", err, output)
	}
	fixtureDeliveryGit(t, monorepoRoot, "add", "-A")
	fixtureDeliveryGit(t, monorepoRoot, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "import current requirement")

	originHeadBefore := strings.TrimSpace(fixtureDeliveryGit(t, originRoot, "rev-parse", "HEAD"))
	originStatusBefore := fixtureDeliveryGit(t, originRoot, "status", "--porcelain")
	monorepoHeadBefore := strings.TrimSpace(fixtureDeliveryGit(t, monorepoRoot, "rev-parse", "HEAD"))
	monorepoStatusBefore := fixtureDeliveryGit(t, monorepoRoot, "status", "--porcelain")
	result, err := CheckDeliveryHistoryFromSource(context.Background(), model, originRoot, "FR-1", originBaseline)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift || result.BaselineCommit != originBaseline || result.BaselinePath != sourcePath || result.HistoryAuthority != originRoot {
		t.Fatalf("origin history result = %+v, want drift from pinned origin %s:%s", result, originBaseline, sourcePath)
	}
	model.sourceSnapshots["FR-1"] = active
	clean, err := CheckDeliveryHistoryFromSource(context.Background(), model, originRoot, "FR-1", originBaseline)
	if err != nil {
		t.Fatal(err)
	}
	if clean.State != DeliveryCheckClean || clean.BaselineCommit != originBaseline || clean.BaselinePath != sourcePath {
		t.Fatalf("matching origin history result = %+v, want clean from pinned origin baseline", clean)
	}
	missingBaseline, err := CheckDeliveryHistoryFromSource(context.Background(), model, originRoot, "FR-1", createdCommit)
	if err != nil || missingBaseline.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("origin commit without delivery record = %+v, err=%v; want baseline-unavailable", missingBaseline, err)
	}
	if _, err := CheckDeliveryHistoryFromSource(context.Background(), model, originRoot, "FR-1", originBaseline[:12]); err == nil {
		t.Fatal("abbreviated origin commit ID was accepted")
	}
	shallow, err := CheckDeliveryHistoryFromSource(context.Background(), model, shallowRoot, "FR-1", originBaseline)
	if err != nil || shallow.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("shallow origin history = %+v, err=%v; want baseline-unavailable", shallow, err)
	}
	unknown, err := CheckDeliveryHistoryFromSource(context.Background(), model, originRoot, "FR-404", originBaseline)
	if err != nil || unknown.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("unknown origin ID = %+v, err=%v; want baseline-unavailable", unknown, err)
	}
	if afterHead := strings.TrimSpace(fixtureDeliveryGit(t, originRoot, "rev-parse", "HEAD")); afterHead != originHeadBefore {
		t.Fatalf("pinned origin checks changed source HEAD from %s to %s", originHeadBefore, afterHead)
	}
	if afterStatus := fixtureDeliveryGit(t, originRoot, "status", "--porcelain"); afterStatus != originStatusBefore {
		t.Fatalf("pinned origin checks changed source status from %q to %q", originStatusBefore, afterStatus)
	}
	wrongID := []byte(strings.Replace(string(active), "id: FR-1", "id: FR-2", 1))
	wrongIDCommit := writeDeliveryHistoryCommit(t, originRoot, sourcePath, wrongID)
	pinnedHistory, err := CheckDeliveryHistoryFromSource(context.Background(), model, originRoot, "FR-1", originBaseline)
	if err != nil || pinnedHistory.State != DeliveryCheckClean || pinnedHistory.HeadCommit != originBaseline {
		t.Fatalf("pinned non-HEAD source commit = %+v, err=%v; want clean at explicit origin OID", pinnedHistory, err)
	}
	wrongHeadBefore := strings.TrimSpace(fixtureDeliveryGit(t, originRoot, "rev-parse", "HEAD"))
	wrongStatusBefore := fixtureDeliveryGit(t, originRoot, "status", "--porcelain")
	wrongPathID, err := CheckDeliveryHistoryFromSource(context.Background(), model, originRoot, "FR-1", wrongIDCommit)
	if err != nil || wrongPathID.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("wrong ID at pinned source path = %+v, err=%v; want baseline-unavailable", wrongPathID, err)
	}
	if afterHead := strings.TrimSpace(fixtureDeliveryGit(t, originRoot, "rev-parse", "HEAD")); afterHead != wrongHeadBefore {
		t.Fatalf("wrong-ID check changed source HEAD from %s to %s", wrongHeadBefore, afterHead)
	}
	if afterStatus := fixtureDeliveryGit(t, originRoot, "status", "--porcelain"); afterStatus != wrongStatusBefore {
		t.Fatalf("wrong-ID check changed source status from %q to %q", wrongStatusBefore, afterStatus)
	}
	deprecated := model.Entities["FR-1"]
	deprecated.Status = "deprecated"
	deprecated.Delivery = "outdated"
	model.sourceSnapshots["FR-1"] = current
	deprecatedResult, err := CheckDeliveryHistoryFromSource(context.Background(), model, originRoot, "FR-1", originBaseline)
	if err != nil || deprecatedResult.State != DeliveryCheckDrift || len(deprecatedResult.RecheckUseCaseIDs) != 0 {
		t.Fatalf("deprecated story origin check = %+v, err=%v; want drift without use-case advisory", deprecatedResult, err)
	}
	model.Entities["FR-1"].Status = ""
	model.Entities["FR-1"].Delivery = "implemented"

	symlink := filepath.Join(originRoot, filepath.FromSlash(sourcePath))
	if err := os.Remove(symlink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target-with-id-FR-1", symlink); err != nil {
		t.Fatal(err)
	}
	fixtureDeliveryGit(t, originRoot, "add", "-A")
	fixtureDeliveryGit(t, originRoot, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "replace requirement with symlink")
	symlinkHead := strings.TrimSpace(fixtureDeliveryGit(t, originRoot, "rev-parse", "HEAD"))
	symlinkStatus := fixtureDeliveryGit(t, originRoot, "status", "--porcelain")
	symlinkResult, err := CheckDeliveryHistoryFromSource(context.Background(), model, originRoot, "FR-1", symlinkHead)
	if err != nil || symlinkResult.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("symlink at reviewed origin path = %+v, err=%v; want baseline-unavailable", symlinkResult, err)
	}
	if afterHead := strings.TrimSpace(fixtureDeliveryGit(t, originRoot, "rev-parse", "HEAD")); afterHead != symlinkHead || fixtureDeliveryGit(t, originRoot, "status", "--porcelain") != symlinkStatus {
		t.Fatal("symlink check changed origin HEAD or worktree")
	}

	unrelatedRoot, _ := deliveryHistoryRepo(t)
	writeDeliveryHistoryCommit(t, unrelatedRoot, "unrelated-origin.txt", []byte("separate origin identity\n"))
	unrelatedHead := writeDeliveryHistoryActiveBaseline(t, unrelatedRoot, sourcePath, active)
	unrelated, err := CheckDeliveryHistoryFromSource(context.Background(), model, unrelatedRoot, "FR-1", unrelatedHead)
	if err != nil || unrelated.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("unrelated source history = %+v, err=%v; want baseline-unavailable", unrelated, err)
	}
	if strings.TrimSpace(fixtureDeliveryGit(t, monorepoRoot, "rev-parse", "HEAD")) != monorepoHeadBefore || fixtureDeliveryGit(t, monorepoRoot, "status", "--porcelain") != monorepoStatusBefore {
		t.Fatal("origin delivery check changed monorepo HEAD or worktree")
	}
}

func TestCheckUseCaseDeliveryHistoryIncludesUniqueDirectAndFeatureStories(t *testing.T) {
	root, _ := deliveryHistoryRepo(t)
	useCasePath := "architecture/arc/wiki/functional-requirements/UC-1-order.md"
	directPath := "architecture/arc/wiki/functional-requirements/FR-2-direct.md"
	featurePath := "architecture/arc/wiki/functional-requirements/FR-3-feature.md"
	otherDirectPath := "architecture/arc/wiki/functional-requirements/FR-5-other-direct.md"
	feature := &Entity{ID: "FEAT-1", Type: "functional-requirement", Stereotype: "agile", Level: "feature", Parents: []string{"UC-1"}}
	useCase := deliveryHistoryPageFor("UC-1", "use-case", "flow", "orders proceed")
	direct := deliveryHistoryPageFor("FR-2", "agile", "story", "the direct story ships")
	throughFeature := deliveryHistoryPageFor("FR-3", "agile", "story", "the feature story ships")
	otherDirect := deliveryHistoryPageFor("FR-5", "agile", "story", "another direct story ships")
	undelivered := []struct {
		path string
		page []byte
	}{
		{useCasePath, withDeliveryState(useCase, "null", "null")},
		{directPath, withDeliveryState(direct, "null", "null")},
		{featurePath, withDeliveryState(throughFeature, "null", "null")},
		{otherDirectPath, withDeliveryState(otherDirect, "null", "null")},
	}
	for _, page := range undelivered {
		writeDeliveryHistoryFile(t, root, page.path, page.page)
	}
	commitDeliveryHistory(t, root, "add use case and refining stories")
	active := make(map[string][]byte, len(undelivered))
	for _, page := range undelivered {
		contents := withDeliveryState(page.page, "implemented", "2026-10-28T10:00:00Z")
		active[page.path] = contents
		writeDeliveryHistoryFile(t, root, page.path, contents)
	}
	baseline := commitDeliveryHistory(t, root, "record use case and story delivery")
	changedFeatureStory := []byte(strings.ReplaceAll(string(active[featurePath]), "the feature story ships", "the feature story ships later"))
	writeDeliveryHistoryFile(t, root, featurePath, changedFeatureStory)
	head := commitDeliveryHistory(t, root, "change a feature story")
	model := &Model{
		Entities: map[string]*Entity{
			"UC-1":     {ID: "UC-1", Type: "functional-requirement", Stereotype: "use-case", Path: strings.TrimPrefix(useCasePath, "architecture/arc/")},
			"FEAT-1":   feature,
			"FR-2":     {ID: "FR-2", Type: "functional-requirement", Stereotype: "agile", Level: "story", Parents: []string{"UC-1", "FEAT-1"}, Path: strings.TrimPrefix(directPath, "architecture/arc/")},
			"FR-3":     {ID: "FR-3", Type: "functional-requirement", Stereotype: "agile", Level: "story", Parents: []string{"FEAT-1"}, Path: strings.TrimPrefix(featurePath, "architecture/arc/")},
			"FR-4":     {ID: "FR-4", Type: "functional-requirement", Stereotype: "agile", Level: "story", Parents: []string{"UC-1"}},
			"FR-5":     {ID: "FR-5", Type: "functional-requirement", Stereotype: "agile", Level: "story", Parents: []string{"UC-1"}, Path: strings.TrimPrefix(otherDirectPath, "architecture/arc/")},
			"FR-6":     {ID: "FR-6", Type: "functional-requirement", Stereotype: "agile", Level: "story", Status: "deprecated", Parents: []string{"UC-1"}},
			"FEAT-2":   {ID: "FEAT-2", Type: "functional-requirement", Stereotype: "agile", Level: "feature", Status: "deprecated", Parents: []string{"UC-1"}},
			"FR-7":     {ID: "FR-7", Type: "functional-requirement", Stereotype: "agile", Level: "story", Parents: []string{"FEAT-2"}},
			"FR-OTHER": {ID: "FR-OTHER", Type: "functional-requirement", Stereotype: "agile", Level: "story", Parents: []string{"UC-OTHER"}},
		},
		sourceSnapshots: map[string][]byte{
			"UC-1": useCase, "FR-2": active[directPath], "FR-3": changedFeatureStory, "FR-4": []byte("broken snapshot"), "FR-5": active[otherDirectPath],
		},
	}
	beforeStatus := fixtureDeliveryGit(t, root, "status", "--porcelain")
	result, err := CheckUseCaseDeliveryHistory(context.Background(), root, model, "UC-1", head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckClean || result.HeadCommit != head || result.BaselineCommit != baseline {
		t.Fatalf("use case result = %+v, want clean baseline %s at head %s", result, baseline, head)
	}
	if len(result.Refinements) != 4 || result.Refinements[0].RequirementID != "FR-2" || result.Refinements[0].State != DeliveryCheckClean ||
		result.Refinements[1].RequirementID != "FR-3" || result.Refinements[1].State != DeliveryCheckDrift ||
		result.Refinements[1].BaselineCommit != baseline || result.Refinements[1].HeadCommit != head ||
		result.Refinements[2].RequirementID != "FR-4" || result.Refinements[2].State != DeliveryCheckBaselineUnavailable ||
		result.Refinements[3].RequirementID != "FR-5" || result.Refinements[3].State != DeliveryCheckClean {
		t.Fatalf("refining story results = %+v, want preserved clean FR-2, drift FR-3, unavailable FR-4 and clean FR-5 from baseline %s", result.Refinements, baseline)
	}
	if afterStatus := fixtureDeliveryGit(t, root, "status", "--porcelain"); afterStatus != beforeStatus {
		t.Fatalf("use case check modified git status: before=%q after=%q", beforeStatus, afterStatus)
	}
}

func TestCheckDeliveryHistoryDetectsUncommittedBodyDeliveryText(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(deliveryHistoryPage + "\ndelivery: next-day\n")
	head := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	current := []byte(strings.ReplaceAll(string(baseline), "delivery: next-day", "delivery: same-day"))
	fullPath := filepath.Join(root, filepath.FromSlash(path))
	if err := os.WriteFile(fullPath, current, 0o600); err != nil {
		t.Fatal(err)
	}
	beforeStatus := fixtureDeliveryGit(t, root, "status", "--porcelain")
	result, err := CheckDeliveryHistory(context.Background(), root, path, current, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift || result.BaselineCommit != head {
		t.Fatalf("body delivery text = %+v, want drift from %s", result, head)
	}
	if after := fixtureDeliveryGit(t, root, "status", "--porcelain"); after != beforeStatus {
		t.Fatalf("delivery check changed index/worktree status: before=%q after=%q", beforeStatus, after)
	}
}

func TestCheckDeliveryHistoryPreservesNestedDeliveryMetadata(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(strings.Replace(deliveryHistoryPage, "delivery-checked: 2026-10-28T10:00:00Z\n---", "delivery-checked: 2026-10-28T10:00:00Z\nmetadata:\n  delivery: approved\n  delivery-checked: by owner\n---", 1))
	head := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	current := []byte(strings.ReplaceAll(string(baseline), "delivery: approved", "delivery: reconsider"))
	result, err := CheckDeliveryHistory(context.Background(), root, path, current, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift {
		t.Fatalf("nested delivery metadata change = %+v, want drift", result)
	}
}

func TestCheckDeliveryHistoryIgnoresRetiredTopLevelReleaseOnlyWhenCurrentOmitsIt(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(strings.Replace(deliveryHistoryPage, "level: story\n", "level: story\nrelease: v1.0\n", 1))
	head := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	current := []byte(strings.Replace(string(baseline), "release: v1.0\n", "", 1))
	result, err := CheckDeliveryHistory(context.Background(), root, path, current, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckClean {
		t.Fatalf("retired release field = %+v, want clean", result)
	}

	currentWithRelease := []byte(strings.Replace(string(current), "level: story\n", "level: story\nrelease: v1.1\n", 1))
	result, err = CheckDeliveryHistory(context.Background(), root, path, currentWithRelease, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift {
		t.Fatalf("changed active release field = %+v, want drift", result)
	}
}

func TestCheckDeliveryHistoryDoesNotRetireReleaseWhenCurrentUsesYAMLMerge(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(strings.Replace(deliveryHistoryPage, "level: story\n", "level: story\nrelease-defaults: &release-defaults\n  release: v1.1\n<<: *release-defaults\nrelease: v1.0\n", 1))
	head := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	current := []byte(strings.Replace(string(baseline), "release: v1.0\n", "", 1))
	result, err := CheckDeliveryHistory(context.Background(), root, path, current, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift {
		t.Fatalf("release supplied by YAML merge = %+v, want drift because effective release remains", result)
	}
}

func TestCheckDeliveryHistoryIgnoresNumericRetiredRelease(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(strings.Replace(deliveryHistoryPage, "level: story\n", "level: story\nrelease: 2026\n", 1))
	head := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	current := []byte(strings.Replace(string(baseline), "release: 2026\n", "", 1))
	result, err := CheckDeliveryHistory(context.Background(), root, path, current, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckClean {
		t.Fatalf("numeric retired release = %+v, want clean", result)
	}
}

func TestCheckDeliveryHistoryIgnoresRetiredFinalReleaseAfterRetainedField(t *testing.T) {
	for _, lineEnding := range []struct {
		name string
		to   string
	}{{name: "LF", to: "\n"}, {name: "CRLF", to: "\r\n"}} {
		t.Run(lineEnding.name, func(t *testing.T) {
			root, path := deliveryHistoryRepo(t)
			baselineText := "---\nid: FR-1\ntype: functional-requirement\ntitle: Before\nstereotype: agile\nlevel: story\ndelivery: implemented\ndelivery-checked: 2026-10-28T10:00:00Z\nnotes: value\nrelease: v1.0\n---\nBody.\n"
			if lineEnding.to != "\n" {
				baselineText = strings.ReplaceAll(baselineText, "\n", lineEnding.to)
			}
			baseline := []byte(baselineText)
			head := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
			current := []byte(strings.Replace(baselineText, "release: v1.0"+lineEnding.to, "", 1))
			result, err := CheckDeliveryHistory(context.Background(), root, path, current, head)
			if err != nil {
				t.Fatal(err)
			}
			if result.State != DeliveryCheckClean {
				t.Fatalf("retired release after retained final field = %+v, want clean", result)
			}
		})
	}
}

func TestCheckDeliveryHistoryIgnoresHistoricalNotationRename(t *testing.T) {
	for _, lineEnding := range []struct {
		name string
		to   string
	}{{name: "LF", to: "\n"}, {name: "CRLF", to: "\r\n"}} {
		t.Run(lineEnding.name, func(t *testing.T) {
			root, path := deliveryHistoryRepo(t)
			baselineText := strings.Replace(deliveryHistoryPage, "stereotype: agile", "notation: agile", 1)
			if lineEnding.to != "\n" {
				baselineText = strings.ReplaceAll(baselineText, "\n", lineEnding.to)
			}
			baseline := []byte(baselineText)
			head := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
			currentText := strings.Replace(baselineText, "notation: agile", "stereotype: agile", 1)
			result, err := CheckDeliveryHistory(context.Background(), root, path, []byte(currentText), head)
			if err != nil {
				t.Fatal(err)
			}
			if result.State != DeliveryCheckClean || result.BaselineCommit != head || result.BaselinePath != path {
				t.Fatalf("historical notation rename = %+v, want clean at baseline %s/%s", result, head, path)
			}

			bodyChanged := strings.Replace(currentText, "The system delivers work.", "The system delivers work safely.", 1)
			result, err = CheckDeliveryHistory(context.Background(), root, path, []byte(bodyChanged), head)
			if err != nil {
				t.Fatal(err)
			}
			if result.State != DeliveryCheckDrift {
				t.Fatalf("body edit after historical notation rename = %+v, want drift", result)
			}

			differentStereotype := strings.Replace(currentText, "stereotype: agile", "stereotype: use-case", 1)
			result, err = CheckDeliveryHistory(context.Background(), root, path, []byte(differentStereotype), head)
			if err != nil {
				t.Fatal(err)
			}
			if result.State != DeliveryCheckDrift {
				t.Fatalf("different current stereotype = %+v, want drift", result)
			}
		})
	}
}

func TestCheckDeliveryHistoryPreservesAmbiguousHistoricalNotation(t *testing.T) {
	for _, variant := range []struct {
		name string
		add  string
	}{{name: "competing stereotype", add: "stereotype: use-case\n"}, {name: "YAML merge", add: "defaults: &defaults\n  owner: team\n<<: *defaults\n"}} {
		t.Run(variant.name, func(t *testing.T) {
			root, path := deliveryHistoryRepo(t)
			baselineText := strings.Replace(deliveryHistoryPage, "stereotype: agile", "notation: use-case\n"+variant.add, 1)
			baseline := []byte(baselineText)
			head := writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
			currentText := strings.Replace(baselineText, "notation: use-case\n", "", 1)
			currentText = strings.Replace(currentText, "stereotype: agile", "stereotype: use-case", 1)
			result, err := CheckDeliveryHistory(context.Background(), root, path, []byte(currentText), head)
			if err != nil {
				t.Fatal(err)
			}
			if result.State != DeliveryCheckDrift {
				t.Fatalf("ambiguous notation migration = %+v, want drift", result)
			}
		})
	}
}

func TestStripDeliveryFrontmatterRejectsSharedFlowMappingLine(t *testing.T) {
	baseline := []byte("---\n{id: FR-1, type: functional-requirement, title: Before, stereotype: agile, level: story, delivery: implemented, delivery-checked: 2026-10-28T10:00:00Z}\n---\n\n# Deliver work\n")
	if _, err := stripDeliveryFrontmatter(baseline); err == nil {
		t.Fatal("flow mapping with non-delivery fields on the delivery line was accepted")
	}
}

func TestCheckDeliveryHistoryRequiresCommittedCheckTimestamp(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	undelivered := []byte(strings.ReplaceAll(strings.ReplaceAll(deliveryHistoryPage, "delivery: implemented", "delivery: null"), "delivery-checked: 2026-10-28T10:00:00Z", "delivery-checked: null"))
	writeDeliveryHistoryCommit(t, root, path, undelivered)
	committed := []byte(strings.ReplaceAll(string(undelivered), "delivery: null", "delivery: implemented"))
	head := writeDeliveryHistoryCommit(t, root, path, committed)
	current := []byte(strings.ReplaceAll(string(committed), "delivery-checked: null", "delivery-checked: 2026-10-29T10:00:00Z"))
	result, err := CheckDeliveryHistory(context.Background(), root, path, current, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("unpaired committed delivery record = %+v, want baseline-unavailable", result)
	}
}

func TestCheckDeliveryHistoryRejectsRenameAndRewriteAsAmbiguousAdd(t *testing.T) {
	root, oldPath := deliveryHistoryRepo(t)
	baseline := []byte(deliveryHistoryPage)
	writeDeliveryHistoryActiveBaseline(t, root, oldPath, baseline)
	newPath := "architecture/arc/wiki/functional-requirements/FR-1-completely-rewritten-title.md"
	current := []byte(strings.ReplaceAll(string(baseline), "The system delivers work.", strings.Repeat("Changed delivery outcome. ", 40)))
	fullPath := filepath.Join(root, filepath.FromSlash(oldPath))
	if err := os.Remove(fullPath); err != nil {
		t.Fatal(err)
	}
	newFullPath := filepath.Join(root, filepath.FromSlash(newPath))
	if err := os.MkdirAll(filepath.Dir(newFullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFullPath, current, 0o600); err != nil {
		t.Fatal(err)
	}
	head := commitDeliveryHistory(t, root, "rename and rewrite requirement")
	result, err := CheckDeliveryHistory(context.Background(), root, newPath, current, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("rename with rewrite = %+v, want baseline-unavailable", result)
	}
}

func TestCheckDeliveryHistoryFailsClosedOnMalformedHistoricalSnapshot(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	valid := []byte(deliveryHistoryPage)
	writeDeliveryHistoryActiveBaseline(t, root, path, valid)
	malformed := []byte("---\nid: FR-1\ntype: functional-requirement\ndelivery: implemented\ndelivery-checked: [invalid\n---\n\n# Broken history\n")
	head := writeDeliveryHistoryCommit(t, root, path, malformed)
	result, err := CheckDeliveryHistory(context.Background(), root, path, valid, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckBaselineUnavailable {
		t.Fatalf("malformed history = %+v, want baseline-unavailable", result)
	}
}

func TestParseDeliveryHistoryLogPreservesNULSeparatedPaths(t *testing.T) {
	first := strings.Repeat("a", 40)
	second := strings.Repeat("b", 40)
	output := []byte("commit " + first + "\x00\nR100\x00old\tname.md\x00new\né.md\x00\ncommit " + second + "\x00\nA\x00new\né.md\x00")
	commits, err := parseDeliveryHistoryLog(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 2 || commits[0].status != "R" || commits[0].before != "old\tname.md" || commits[0].after != "new\né.md" ||
		commits[1].status != "A" || commits[1].after != "new\né.md" {
		t.Fatalf("parsed delivery history = %+v, want exact NUL-separated paths", commits)
	}
}

func TestDeliveryGitEnvironmentDisablesLazyFetchAndOptionalLocks(t *testing.T) {
	environment := deliveryGitEnvironment([]string{"PATH=/bin", "GIT_NO_LAZY_FETCH=0", "GIT_OPTIONAL_LOCKS=1", "GIT_DIR=/tmp/other.git", "GIT_WORK_TREE=/tmp/other", "GIT_INDEX_FILE=/tmp/other.index", "GIT_OBJECT_DIRECTORY=/tmp/objects"})
	joined := strings.Join(environment, "\n")
	if strings.Count(joined, "GIT_NO_LAZY_FETCH=") != 1 || !strings.Contains(joined, "GIT_NO_LAZY_FETCH=1") ||
		strings.Count(joined, "GIT_OPTIONAL_LOCKS=") != 1 || !strings.Contains(joined, "GIT_OPTIONAL_LOCKS=0") {
		t.Fatalf("safe delivery Git environment = %q", joined)
	}
	for _, forbidden := range []string{"GIT_DIR=", "GIT_WORK_TREE=", "GIT_INDEX_FILE=", "GIT_OBJECT_DIRECTORY="} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("Git authority routing variable %q survived sanitization: %q", forbidden, joined)
		}
	}
}

func TestCheckDeliveryHistoryDoesNotTreatEquivalentTimestampSpellingAsNewBaseline(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	baseline := []byte(deliveryHistoryPage)
	writeDeliveryHistoryActiveBaseline(t, root, path, baseline)
	changedBodyAndEquivalentTimestamp := []byte(strings.ReplaceAll(string(baseline), "2026-10-28T10:00:00Z", "2026-10-28T11:00:00+01:00"))
	changedBodyAndEquivalentTimestamp = []byte(strings.ReplaceAll(string(changedBodyAndEquivalentTimestamp), "The system delivers work.", "The system delivers work safely."))
	head := writeDeliveryHistoryCommit(t, root, path, changedBodyAndEquivalentTimestamp)
	result, err := CheckDeliveryHistory(context.Background(), root, path, changedBodyAndEquivalentTimestamp, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift {
		t.Fatalf("equivalent timestamp spelling manufactured a baseline: %+v, want drift", result)
	}
}

func TestCheckDeliveryHistoryUsesTimestampOnlyRecheckAsBaselineAndKeepsItForOutdated(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	initial := []byte(deliveryHistoryPage)
	writeDeliveryHistoryActiveBaseline(t, root, path, initial)
	rechecked := []byte(strings.ReplaceAll(string(initial), "10:00:00Z", "11:00:00Z"))
	recheckCommit := writeDeliveryHistoryCommit(t, root, path, rechecked)
	clean, err := CheckDeliveryHistory(context.Background(), root, path, rechecked, recheckCommit)
	if err != nil {
		t.Fatal(err)
	}
	if clean.State != DeliveryCheckClean || clean.BaselineCommit != recheckCommit {
		t.Fatalf("recheck = %+v, want clean baseline %s", clean, recheckCommit)
	}
	drifted := []byte(strings.ReplaceAll(string(rechecked), "delivers work.", "delivers work safely."))
	outdated := []byte(strings.ReplaceAll(string(drifted), "delivery: implemented", "delivery: outdated"))
	head := writeDeliveryHistoryCommit(t, root, path, outdated)
	result, err := CheckDeliveryHistory(context.Background(), root, path, outdated, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckDrift || result.BaselineCommit != recheckCommit {
		t.Fatalf("outdated record = %+v, want drift from prior active baseline %s", result, recheckCommit)
	}
}

func TestCheckDeliveryHistoryFollowsRenameToOriginalBaselinePath(t *testing.T) {
	root, oldPath := deliveryHistoryRepo(t)
	data := []byte(deliveryHistoryPage)
	baseline := writeDeliveryHistoryActiveBaseline(t, root, oldPath, data)
	newPath := "architecture/arc/wiki/functional-requirements/FR-1-deliver-work-renamed.md"
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, filepath.FromSlash(newPath))), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, filepath.FromSlash(oldPath)), filepath.Join(root, filepath.FromSlash(newPath))); err != nil {
		t.Fatal(err)
	}
	head := commitDeliveryHistory(t, root, "rename requirement")
	result, err := CheckDeliveryHistory(context.Background(), root, newPath, data, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckClean || result.BaselineCommit != baseline || result.BaselinePath != oldPath {
		t.Fatalf("renamed record = %+v, want baseline %s at old path %s", result, baseline, oldPath)
	}
}

func TestCheckDeliveryHistoryDoesNotTreatAddedPathAsDeliveryEvidence(t *testing.T) {
	root, path := deliveryHistoryRepo(t)
	data := []byte(deliveryHistoryPage)
	head := writeDeliveryHistoryCommit(t, root, path, data)
	result, err := CheckDeliveryHistory(context.Background(), root, path, data, head)
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckBaselineUnavailable || result.HeadCommit != head || result.BaselineCommit != "" {
		t.Fatalf("import-only history = %+v, want baseline-unavailable at %s", result, head)
	}
}

func TestCheckDeliveryHistorySkipsUndeliveredRecordsBeforeGitAccess(t *testing.T) {
	root := t.TempDir()
	page := []byte(strings.ReplaceAll(deliveryHistoryPage, "delivery: implemented", "delivery: null"))
	result, err := CheckDeliveryHistory(context.Background(), root, "wiki/FR-1.md", page, "not-a-ref")
	if err != nil {
		t.Fatal(err)
	}
	if result.State != DeliveryCheckSkipped {
		t.Fatalf("undelivered record = %+v, want skipped", result)
	}
}

func deliveryHistoryRepo(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	fixtureDeliveryGit(t, root, "init", "-q")
	fixtureDeliveryGit(t, root, "config", "user.name", "Robotelos test")
	fixtureDeliveryGit(t, root, "config", "user.email", "robotelos-test@example.invalid")
	return root, "architecture/arc/wiki/functional-requirements/FR-1-deliver-work.md"
}

func deliveryHistoryPageFor(id, stereotype, level, body string) []byte {
	return []byte(fmt.Sprintf("---\nid: %s\ntype: functional-requirement\ntitle: %s\nstereotype: %s\nlevel: %s\ndelivery: implemented\ndelivery-checked: 2026-10-28T10:00:00Z\n---\n\n%s\n", id, id, stereotype, level, body))
}

func withDeliveryState(page []byte, state, checked string) []byte {
	text := strings.ReplaceAll(string(page), "delivery: implemented", "delivery: "+state)
	text = strings.ReplaceAll(text, "delivery: null", "delivery: "+state)
	text = strings.ReplaceAll(text, "delivery-checked: 2026-10-28T10:00:00Z", "delivery-checked: "+checked)
	text = strings.ReplaceAll(text, "delivery-checked: null", "delivery-checked: "+checked)
	return []byte(text)
}

func writeDeliveryHistoryFile(t *testing.T, root, path string, contents []byte) {
	t.Helper()
	fullPath := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, contents, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeDeliveryHistoryCommit(t *testing.T, root, path string, contents []byte) string {
	t.Helper()
	fullPath := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fullPath, contents, 0o600); err != nil {
		t.Fatal(err)
	}
	return commitDeliveryHistory(t, root, "update requirement")
}

func writeDeliveryHistoryActiveBaseline(t *testing.T, root, path string, active []byte) string {
	t.Helper()
	undelivered := []byte(strings.ReplaceAll(strings.ReplaceAll(string(active), "delivery: implemented", "delivery: null"), "delivery-checked: 2026-10-28T10:00:00Z", "delivery-checked: null"))
	writeDeliveryHistoryCommit(t, root, path, undelivered)
	return writeDeliveryHistoryCommit(t, root, path, active)
}

func commitDeliveryHistory(t *testing.T, root, message string) string {
	t.Helper()
	fixtureDeliveryGit(t, root, "add", "-A")
	fixtureDeliveryGit(t, root, "-c", "commit.gpgsign=false", "commit", "-q", "-m", message)
	return strings.TrimSpace(fixtureDeliveryGit(t, root, "rev-parse", "HEAD"))
}

func fixtureDeliveryGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	command := exec.CommandContext(context.Background(), "git", append([]string{"-C", root}, args...)...)
	command.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-12-20T10:00:00Z", "GIT_COMMITTER_DATE=2026-12-20T10:00:00Z")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v: %s", strings.Join(args, " "), err, output)
	}
	return string(output)
}
