// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const testModule = "example.test/mod"

// profile is a small coverage profile: a root file and two packages, one with two blocks.
const profile = `mode: atomic
example.test/mod/runtime/internal/a/a.go:10.2,12.3 2 1
example.test/mod/runtime/internal/a/a.go:14.2,15.3 1 0
example.test/mod/runtime/internal/b/b.go:5.1,6.2 3 4
example.test/mod/root.go:1.1,2.2 1 1
example.test/mod/runtime/internal/c/c.go:7.1,8.2 4 0
`

func TestPackageDirsAreSortedUniqueAndRelativeToTheModule(t *testing.T) {
	got, err := packageDirs(strings.NewReader(profile), testModule)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".", "runtime/internal/a", "runtime/internal/b", "runtime/internal/c"}
	if !slices.Equal(got, want) {
		t.Fatalf("package dirs = %v, want %v", got, want)
	}
}

func TestSplitProfileGivesEveryPackageToExactlyOneShard(t *testing.T) {
	mode, shards, err := splitProfile(strings.NewReader(profile), testModule, 3)
	if err != nil {
		t.Fatal(err)
	}
	if mode != "atomic" {
		t.Fatalf("mode = %q, want atomic", mode)
	}
	if len(shards) != 3 {
		t.Fatalf("%d shards, want 3", len(shards))
	}
	owner := map[string]int{}
	var lines []string
	for i, s := range shards {
		for _, p := range s.Packages {
			if prev, dup := owner[p]; dup {
				t.Fatalf("package %s is in shards %d and %d", p, prev, i)
			}
			owner[p] = i
		}
		lines = append(lines, s.Lines...)
	}
	if len(owner) != 4 {
		t.Fatalf("%d packages were assigned, want 4: %v", len(owner), owner)
	}
	// Nothing is lost or duplicated: the shards hold exactly the profile's lines.
	want := strings.Split(strings.TrimSpace(profile), "\n")[1:]
	slices.Sort(lines)
	slices.Sort(want)
	if !slices.Equal(lines, want) {
		t.Fatalf("shard lines differ from the profile:\n got %v\nwant %v", lines, want)
	}
	// All blocks of one package stay together: a package is checked against its floor as a whole.
	for _, s := range shards {
		for _, l := range s.Lines {
			file, _, _ := strings.Cut(l, ":")
			pkg := strings.TrimPrefix(file, testModule+"/")
			dir, _ := filepath.Split(pkg)
			dir = strings.TrimSuffix(dir, "/")
			if dir == "" {
				dir = "."
			}
			if !slices.Contains(s.Packages, dir) {
				t.Fatalf("line %q is in a shard that does not own %s", l, dir)
			}
		}
	}
}

func TestSplitProfileIsDeterministicAndBalanced(t *testing.T) {
	var b strings.Builder
	b.WriteString("mode: set\n")
	for i := range 10 {
		fmt.Fprintf(&b, "%s/p%02d/f.go:1.1,2.2 1 1\n", testModule, i)
	}
	_, first, err := splitProfile(strings.NewReader(b.String()), testModule, 4)
	if err != nil {
		t.Fatal(err)
	}
	_, second, _ := splitProfile(strings.NewReader(b.String()), testModule, 4)
	for i := range first {
		if !slices.Equal(first[i].Packages, second[i].Packages) {
			t.Fatalf("shard %d differs between two runs", i)
		}
	}
	lo, hi := 99, 0
	for _, s := range first {
		lo, hi = min(lo, len(s.Packages)), max(hi, len(s.Packages))
	}
	if hi-lo > 1 {
		t.Fatalf("shards hold between %d and %d packages: not balanced", lo, hi)
	}
}

func TestSplitProfileDropsEmptyShardsAndRejectsBadInput(t *testing.T) {
	_, shards, err := splitProfile(strings.NewReader(profile), testModule, 10)
	if err != nil || len(shards) != 4 {
		t.Fatalf("with more shards than packages: %d shards, err %v; want 4 shards", len(shards), err)
	}
	if _, _, err := splitProfile(strings.NewReader(profile), testModule, 0); err == nil {
		t.Error("zero shards were accepted")
	}
	if _, _, err := splitProfile(strings.NewReader(""), testModule, 2); err == nil {
		t.Error("an empty profile was accepted")
	}
	if _, _, err := splitProfile(strings.NewReader("not a profile\n"), testModule, 2); err == nil {
		t.Error("a profile without a mode line was accepted")
	}
	if _, _, err := splitProfile(strings.NewReader("mode: set\nother.test/x/f.go:1.1,2.2 1 1\n"), testModule, 2); err == nil {
		t.Error("a line from another module was accepted")
	}
}

func TestParseTotal(t *testing.T) {
	out := "Package coverage threshold (50%) satisfied:\tPASS\nTotal test coverage: 76.3% (7459/9779)\n"
	covered, total, err := parseTotal(out)
	if err != nil || covered != 7459 || total != 9779 {
		t.Fatalf("parseTotal = %d/%d, %v", covered, total, err)
	}
	if _, _, err := parseTotal("the tool failed\n"); err == nil {
		t.Error("output without a total was accepted")
	}
}

// The tool pads the percentage to a width of four, so a shard below 10% (a shard of generated
// packages, say) prints two spaces. That is a valid total, not a missing one.
func TestParseTotalAcceptsAPaddedSingleDigitPercentage(t *testing.T) {
	covered, total, err := parseTotal("Package coverage threshold (50%) satisfied:\tPASS\nTotal test coverage:  8.8% (36/410)\n")
	if err != nil || covered != 36 || total != 410 {
		t.Fatalf("parseTotal = %d/%d, %v", covered, total, err)
	}
	covered, total, err = parseTotal("Total test coverage:   0.0% (0/12)\n")
	if err != nil || covered != 0 || total != 12 {
		t.Fatalf("parseTotal of an empty shard = %d/%d, %v", covered, total, err)
	}
}

func TestTotalFloorIsReadFromTheConfig(t *testing.T) {
	got, err := totalFloor([]byte("profile: cover.out\nthreshold:\n  file: 0\n  package: 50\n  total: 75\n"))
	if err != nil || got != 75 {
		t.Fatalf("totalFloor = %v, %v; want 75", got, err)
	}
	if _, err := totalFloor([]byte("threshold:\n  package: 50\n")); err == nil {
		t.Error("a config without a total threshold was accepted")
	}
}

// fakeTool stands in for go-test-coverage: the test binary runs itself. It reads the profile it is
// given and reports the statements in it as the real tool does: additive over files.
func TestFakeTool(t *testing.T) {
	if os.Getenv("COVERAGEGATE_FAKE_TOOL") != "1" {
		t.Skip("only runs as the stand-in for go-test-coverage")
	}
	var profilePath, config, totalFlag string
	args := os.Args
	for i, a := range args {
		switch a {
		case "--profile":
			profilePath = args[i+1]
		case "--config":
			config = args[i+1]
		case "--threshold-total":
			totalFlag = args[i+1]
		}
	}
	raw, err := os.ReadFile(profilePath)
	if err != nil {
		fmt.Println("cannot read the profile:", err)
		os.Exit(2)
	}
	if config == "" || totalFlag != "0" {
		fmt.Printf("unexpected flags: config=%q threshold-total=%q\n", config, totalFlag)
		os.Exit(2)
	}
	if os.Getenv("COVERAGEGATE_FAKE_CRASH") != "" && strings.Contains(string(raw), os.Getenv("COVERAGEGATE_FAKE_CRASH")) {
		fmt.Println("loading package failed")
		os.Exit(1)
	}
	covered, total := 0, 0
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		f := strings.Fields(l)
		stmts, _ := strconv.Atoi(f[1])
		count, _ := strconv.Atoi(f[2])
		total += stmts
		if count > 0 {
			covered += stmts
		}
	}
	status := 0
	if m := os.Getenv("COVERAGEGATE_FAKE_FAIL"); m != "" && strings.Contains(string(raw), m) {
		fmt.Println("Package coverage threshold (50%) satisfied:\tFAIL")
		status = 1
	}
	fmt.Printf("Total test coverage: %.1f%% (%d/%d)\n", 100*float64(covered)/float64(total), covered, total)
	os.Exit(status)
}

// gateEnv writes a profile and a config and returns the arguments that run the gate against the fake tool.
func gateEnv(t *testing.T, floor int) []string {
	t.Helper()
	dir := t.TempDir()
	profilePath := filepath.Join(dir, "cover.out")
	configPath := filepath.Join(dir, "testcoverage.yml")
	if err := os.WriteFile(profilePath, []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, []byte(fmt.Sprintf("threshold:\n  package: 50\n  total: %d\n", floor)), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COVERAGEGATE_FAKE_TOOL", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return []string{
		"--tool", exe + " -test.run=^TestFakeTool$ --",
		"--profile", profilePath, "--config", configPath, "--module", testModule, "--shards", "3",
	}
}

func runGate(args []string) (status int, stdout string) {
	var out, errOut bytes.Buffer
	status = run(args, &out, &errOut)
	return status, out.String() + errOut.String()
}

var totalLine = regexp.MustCompile(`Total test coverage \(all (\d+) shards\): ([0-9.]+)% \((\d+)/(\d+)\)`)

// The profile has 11 statements, of which 6 are covered: 54.5%.
func TestRunPassesWhenEveryShardAndTheTotalPass(t *testing.T) {
	status, out := runGate(gateEnv(t, 50))
	if status != 0 {
		t.Fatalf("status %d, want 0:\n%s", status, out)
	}
	m := totalLine.FindStringSubmatch(out)
	if len(m) < 5 || m[3] != "6" || m[4] != "11" {
		t.Fatalf("aggregate line = %v in:\n%s", m, out)
	}
}

// Every shard passes its own check, but the whole is below the floor: the gate must fail. A
// shard cannot see the total, so it is only the sum that can catch this.
func TestRunFailsWhenTheSumIsBelowTheFloorAlthoughEveryShardPasses(t *testing.T) {
	status, out := runGate(gateEnv(t, 90))
	if status == 0 {
		t.Fatalf("status 0, want a failure: the total is below 90%%:\n%s", out)
	}
	if !strings.Contains(out, "FAIL") || !strings.Contains(out, "floor 90%") {
		t.Fatalf("the output does not say why:\n%s", out)
	}
}

// A shard that fails its package floors fails the gate, and the other shards are still checked so
// that one run shows every problem.
func TestRunFailsOnAFailedShardButStillChecksTheOthers(t *testing.T) {
	t.Setenv("COVERAGEGATE_FAKE_FAIL", "internal/b/b.go")
	status, out := runGate(gateEnv(t, 10))
	if status == 0 {
		t.Fatalf("status 0, want a failure:\n%s", out)
	}
	if got := strings.Count(out, "Total test coverage:"); got != 3 {
		t.Fatalf("%d shard reports in the output, want all 3:\n%s", got, out)
	}
}

// A tool that dies before it prints a total must not read as a pass.
func TestRunFailsWhenTheToolProducesNoTotal(t *testing.T) {
	t.Setenv("COVERAGEGATE_FAKE_CRASH", "internal/c/c.go")
	status, out := runGate(gateEnv(t, 10))
	if status == 0 {
		t.Fatalf("status 0 although a shard crashed:\n%s", out)
	}
}

// With one shard the gate is the plain tool run: the same numbers.
func TestRunWithOneShardMatchesTheWholeProfile(t *testing.T) {
	args := gateEnv(t, 50)
	args = append(args, "--shards", "1") // the last flag wins
	status, out := runGate(args)
	m := totalLine.FindStringSubmatch(out)
	if status != 0 || m == nil || m[1] != "1" || m[3] != "6" || m[4] != "11" {
		t.Fatalf("status %d, aggregate %v in:\n%s", status, m, out)
	}
}

func TestRunRejectsBadArguments(t *testing.T) {
	for name, tt := range map[string]struct {
		args []string
		want int
	}{
		"no tool":            {[]string{"--profile", "x", "--config", "y"}, 2},
		"a blank tool":       {[]string{"--tool", " ", "--profile", "x"}, 2},
		"unknown flag":       {[]string{"--nope"}, 2},
		"old single dash":    {[]string{"-tool", "true"}, 2},
		"a positional":       {[]string{"--tool", "true", "extra"}, 2},
		"a non-number shard": {[]string{"--tool", "true", "--shards", "many"}, 2},
		"missing profile":    {[]string{"--tool", "true", "--profile", filepath.Join(t.TempDir(), "missing"), "--config", "y", "--module", testModule}, 1},
	} {
		if status, out := runGate(tt.args); status != tt.want || !strings.Contains(out, "coveragegate: ") {
			t.Errorf("%s: status %d, want %d:\n%s", name, status, tt.want, out)
		}
	}
	var out, errOut bytes.Buffer
	if status := run([]string{"--help"}, &out, &errOut); status != 0 || errOut.Len() != 0 || !strings.Contains(out.String(), "--packages-per-shard int") {
		t.Fatalf("--help: status %d stdout %q stderr %q", status, out.String(), errOut.String())
	}
}

// The memory of a shard grows with its packages, so the size of a shard is what is bounded: the
// number of shards follows the number of packages and the module can grow without a shard growing.
func TestShardCountBoundsThePackagesPerShard(t *testing.T) {
	for _, c := range []struct{ packages, perShard, want int }{
		{86, 8, 11}, {88, 8, 11}, {89, 8, 12}, {8, 8, 1}, {9, 8, 2}, {1, 8, 1}, {0, 8, 1}, {5, 0, 1},
	} {
		if got := shardCount(c.packages, c.perShard); got != c.want {
			t.Errorf("shardCount(%d, %d) = %d, want %d", c.packages, c.perShard, got, c.want)
		}
	}
}

func TestRunCutsShardsBySizeWhenNoCountIsGiven(t *testing.T) {
	args := gateEnv(t, 50)
	args = append(args, "--shards", "0", "--packages-per-shard", "2") // 4 packages, 2 per shard
	status, out := runGate(args)
	m := totalLine.FindStringSubmatch(out)
	if status != 0 || len(m) < 5 || m[1] != "2" || m[3] != "6" || m[4] != "11" {
		t.Fatalf("status %d, aggregate %v; want 2 shards and the same totals:\n%s", status, m, out)
	}
}
