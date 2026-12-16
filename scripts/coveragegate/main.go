// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command coveragegate checks a Go coverage profile against .testcoverage.yml with
// go-test-coverage, in shards.
//
// Why shards: with single-return-error-checks the tool loads every package directory of the
// profile with all of its dependencies, type-checked from source, and keeps each result in memory.
// For this module that is more than 10 GB, and the tool is killed on a CI runner with 7 GB. The
// result of a check does not depend on how the profile is cut: package floors look at one package,
// and the total is a sum of statements. So the profile is cut into shards by package, each shard is
// checked on its own (with the total floor switched off), and the total floor is checked here on
// the sum. A package is never split, so its floor is the one it would have had in a single run.
package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"go.yaml.in/yaml/v3"

	"github.com/robotelos/robotelos/internal/clikit"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// shard is the part of a profile that one run of the tool checks.
type shard struct {
	Packages []string // package directories, relative to the module root
	Lines    []string // the profile lines of those packages, in profile order
}

// packageDir is the directory, relative to the module root, of the file a profile line is about.
func packageDir(line, module string) (string, error) {
	file, _, ok := strings.Cut(line, ":")
	prefix := module + "/"
	if !ok || !strings.HasPrefix(file, prefix) {
		return "", fmt.Errorf("profile line %q is not about a file of module %s", line, module)
	}
	dir := filepath.ToSlash(filepath.Dir(strings.TrimPrefix(file, prefix)))
	return dir, nil
}

// packageDirs lists the package directories of a profile, sorted, without duplicates.
func packageDirs(r io.Reader, module string) ([]string, error) {
	var dirs []string
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 1<<20), 1<<20)
	first := true
	for scanner.Scan() {
		line := scanner.Text()
		if first {
			first = false
			continue // the mode line
		}
		if line == "" {
			continue
		}
		dir, err := packageDir(line, module)
		if err != nil {
			return nil, err
		}
		dirs = append(dirs, dir)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read the profile: %w", err)
	}
	slices.Sort(dirs)
	return slices.Compact(dirs), nil
}

// splitProfile cuts a profile into at most n shards. Packages are dealt out in sorted order, one
// after the other, so that the split is the same on every run and the shards are of equal size.
// Shards without a package are left out.
func splitProfile(r io.Reader, module string, n int) (mode string, shards []shard, err error) {
	if n < 1 {
		return "", nil, errors.New("the number of shards must be at least 1")
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return "", nil, fmt.Errorf("read the profile: %w", err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	header, ok := strings.CutPrefix(lines[0], "mode: ")
	if !ok {
		return "", nil, errors.New("the profile does not start with a mode line")
	}
	dirs, err := packageDirs(bytes.NewReader(raw), module)
	if err != nil {
		return "", nil, err
	}
	if len(dirs) == 0 {
		return "", nil, errors.New("the profile has no coverage lines")
	}
	owner := make(map[string]int, len(dirs))
	all := make([]shard, n)
	for i, d := range dirs {
		owner[d] = i % n
		all[i%n].Packages = append(all[i%n].Packages, d)
	}
	for _, line := range lines[1:] {
		if line == "" {
			continue
		}
		dir, err := packageDir(line, module)
		if err != nil {
			return "", nil, err
		}
		all[owner[dir]].Lines = append(all[owner[dir]].Lines, line)
	}
	for _, s := range all {
		if len(s.Packages) > 0 {
			shards = append(shards, s)
		}
	}
	return header, shards, nil
}

var totalRE = regexp.MustCompile(`(?m)^Total test coverage:\s+[0-9.]+% \((\d+)/(\d+)\)`)

// parseTotal reads the covered and the total statements from the tool's report.
func parseTotal(report string) (covered, total int, err error) {
	m := totalRE.FindStringSubmatch(report)
	if m == nil {
		return 0, 0, errors.New("the tool printed no total")
	}
	covered, _ = strconv.Atoi(m[1])
	total, _ = strconv.Atoi(m[2])
	return covered, total, nil
}

// totalFloor reads threshold.total from the tool's configuration.
func totalFloor(config []byte) (int, error) {
	var c struct {
		Threshold struct {
			Total *int `yaml:"total"`
		} `yaml:"threshold"`
	}
	if err := yaml.Unmarshal(config, &c); err != nil {
		return 0, fmt.Errorf("read the configuration: %w", err)
	}
	if c.Threshold.Total == nil {
		return 0, errors.New("the configuration has no threshold.total")
	}
	return *c.Threshold.Total, nil
}

// moduleName reads the module path from go.mod in the current directory.
func moduleName() (string, error) {
	raw, err := os.ReadFile("go.mod")
	if err != nil {
		return "", fmt.Errorf("read go.mod (run from the module root, or pass --module): %w", err)
	}
	for l := range strings.SplitSeq(string(raw), "\n") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(l), "module "); ok {
			return strings.TrimSpace(name), nil
		}
	}
	return "", errors.New("go.mod has no module line")
}

// run is main with its arguments and streams injected; it returns the exit status: 0 when every shard and the total
// pass, 1 when a check fails or cannot run, 2 for wrong usage.
func run(args []string, stdout, stderr io.Writer) int {
	return clikit.Run(context.Background(), newCommand(), args, stdout, stderr)
}

// newCommand builds the coveragegate command.
func newCommand() *cobra.Command {
	cmd := clikit.New("coveragegate --tool COMMAND [flags]", "Check a coverage profile against its floors, in shards")
	cmd.Long = `Check a Go coverage profile against the floors of a go-test-coverage configuration.

The profile is cut into shards by package, go-test-coverage checks each shard with the total floor switched off,
and coveragegate checks threshold.total of the configuration on the sum of the shards. A package is never split, so
the result is that of a single run, while the memory of one run of the tool stays bounded. Every shard is checked
even when one fails, so one run shows every problem.`
	cmd.Example = `  coveragegate --tool "go-test-coverage" --profile cover.out --config .testcoverage.yml
  coveragegate --tool "go run github.com/vladopajic/go-test-coverage/v2@v2.23.0" --packages-per-shard 4`
	flags := cmd.Flags()
	tool := flags.String("tool", "", "the go-test-coverage command, with its own arguments, split at spaces (required)")
	profile := flags.String("profile", "cover.out", "the coverage profile to check")
	config := flags.String("config", ".testcoverage.yml", "the go-test-coverage configuration with the floors")
	module := flags.String("module", "", "the module path of the profile (default: the module of go.mod in the current directory)")
	shards := flags.Int("shards", 0, "how many shards to cut the profile into (0: as many as --packages-per-shard needs)")
	perShard := flags.Int("packages-per-shard", 8, "at most this many packages in a shard, which bounds the memory of the tool")
	_ = cmd.MarkFlagRequired("tool") // fails only for a flag that does not exist
	cmd.Args = clikit.NoArgs
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		if strings.TrimSpace(*tool) == "" {
			return clikit.Usagef("--tool must name a command")
		}
		return gate(cmd.Context(), *tool, *profile, *config, *module, *shards, *perShard, cmd.OutOrStdout(), cmd.ErrOrStderr())
	}
	return cmd
}

// gate runs the tool on every shard and checks the total floor on the sum.
func gate(ctx context.Context, tool, profilePath, configPath, module string, n, perShard int, stdout, stderr io.Writer) error {
	if module == "" {
		var err error
		if module, err = moduleName(); err != nil {
			return err
		}
	}
	configRaw, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("read the configuration: %w", err)
	}
	floor, err := totalFloor(configRaw)
	if err != nil {
		return err
	}
	if n < 1 {
		dirs, err := packageDirsOf(profilePath, module)
		if err != nil {
			return err
		}
		n = shardCount(len(dirs), perShard)
	}
	f, err := os.Open(profilePath)
	if err != nil {
		return fmt.Errorf("open the profile: %w", err)
	}
	mode, parts, err := splitProfile(f, module, n)
	_ = f.Close()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "coveragegate")
	if err != nil {
		return fmt.Errorf("create a temporary directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	command := strings.Fields(tool)
	failed := 0
	var covered, total int
	for i, part := range parts {
		path := filepath.Join(dir, fmt.Sprintf("shard-%d.out", i+1))
		content := "mode: " + mode + "\n" + strings.Join(part.Lines, "\n") + "\n"
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return fmt.Errorf("write shard %d: %w", i+1, err)
		}
		_, _ = fmt.Fprintf(stdout, "== coverage shard %d of %d: %d packages\n", i+1, len(parts), len(part.Packages))
		var report bytes.Buffer
		cmd := exec.CommandContext(ctx, command[0], append(slices.Clone(command[1:]), "--config", configPath, "--profile", path, "--threshold-total", "0")...) //nolint:gosec // the command is the caller's own
		cmd.Stdout, cmd.Stderr = io.MultiWriter(stdout, &report), io.MultiWriter(stderr, &report)
		runErr := cmd.Run()
		c, t, parseErr := parseTotal(report.String())
		switch {
		case runErr != nil:
			_, _ = fmt.Fprintf(stderr, "coverage shard %d of %d failed: %v\n", i+1, len(parts), runErr)
			failed++
		case parseErr != nil:
			_, _ = fmt.Fprintf(stderr, "coverage shard %d of %d: %v\n", i+1, len(parts), parseErr)
			failed++
		}
		if parseErr == nil {
			covered, total = covered+c, total+t
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d shards failed their package floors or did not complete", failed, len(parts))
	}
	percent := 100 * float64(covered) / float64(total)
	verdict := "PASS"
	if percent < float64(floor) {
		verdict = "FAIL"
	}
	_, _ = fmt.Fprintf(stdout, "Total test coverage (all %d shards): %.1f%% (%d/%d), floor %d%%: %s\n", len(parts), percent, covered, total, floor, verdict)
	if verdict == "FAIL" {
		return fmt.Errorf("the total coverage %.1f%% is below the floor of %d%%", percent, floor)
	}
	return nil
}

// shardCount is how many shards keep at most perShard packages in each. At least one.
func shardCount(packages, perShard int) int {
	if perShard < 1 || packages < 1 {
		return 1
	}
	return (packages + perShard - 1) / perShard
}

// packageDirsOf lists the package directories of a profile file.
func packageDirsOf(path, module string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open the profile: %w", err)
	}
	defer func() { _ = f.Close() }()
	return packageDirs(f, module)
}
