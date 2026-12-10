// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command covermerge merges Go text coverage profiles into one: covermerge --output cover.out a.out b.out ...
//
// CI runs the coverage tests in parallel shards (make coverage-tests), each with its own -coverprofile, and the
// gate checks one profile (make coverage-gate). Every shard is built with -coverpkg=./..., so the same block can
// appear in several profiles; its counts are added, as one run would have counted them. A block that only one
// profile names, such as a package without tests that only its own shard lists, is kept. All profiles must have
// the same mode.
//
// Exit status: 0 on success, 1 when a profile cannot be read or merged or the output cannot be written, 2 for wrong
// usage.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/robotelos/robotelos/internal/clikit"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is main with its arguments and streams injected; it returns the exit status.
func run(args []string, stdout, stderr io.Writer) int {
	return clikit.Run(context.Background(), newCommand(), args, stdout, stderr)
}

// newCommand builds the covermerge command.
func newCommand() *cobra.Command {
	cmd := clikit.New("covermerge --output FILE PROFILE...", "Merge Go coverage profiles into one")
	cmd.Long = `Merge Go text coverage profiles into one profile.

The counts of a block that several profiles name are added, as one run would have counted them (in set mode a
block is covered when any profile covered it). A block that only one profile names is kept. All profiles must have
the same mode. make coverage uses it to join the profiles of its parallel test shards before the coverage gate.`
	cmd.Example = "  covermerge --output cover.out shard-1/cover.out shard-2/cover.out"
	output := cmd.Flags().String("output", "", "the merged profile to write (required)")
	_ = cmd.MarkFlagRequired("output") // fails only for a flag that does not exist
	cmd.Args = clikit.MinimumArgs(1, "profile")
	cmd.RunE = func(_ *cobra.Command, profiles []string) error {
		if *output == "" {
			return clikit.Usagef("--output must not be empty")
		}
		return merge(*output, profiles)
	}
	return cmd
}

// merge reads the profiles and writes their merge to output.
func merge(output string, profiles []string) error {
	var m merged
	for _, name := range profiles {
		f, err := os.Open(name)
		if err != nil {
			return fmt.Errorf("read a profile: %w", err)
		}
		err = m.add(f)
		_ = f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	f, err := os.Create(output)
	if err != nil {
		return fmt.Errorf("create the merged profile: %w", err)
	}
	if err := m.write(f); err != nil {
		_ = f.Close()
		return fmt.Errorf("write %s: %w", output, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write %s: %w", output, err)
	}
	return nil
}

// merged holds the blocks of all profiles read so far, in the order they were first seen.
type merged struct {
	mode   string
	order  []string         // block keys: "file:start,end statements"
	counts map[string]int64 // block key to the summed count
}

// add reads one text profile.
func (m *merged) add(r io.Reader) error {
	if m.counts == nil {
		m.counts = map[string]int64{}
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 1<<20), 1<<20)
	first := true
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			mode, ok := strings.CutPrefix(line, "mode: ")
			if !ok {
				return errors.New("the first line is not a mode line")
			}
			if m.mode != "" && m.mode != mode {
				return fmt.Errorf("mode %s differs from %s", mode, m.mode)
			}
			m.mode = mode
			continue
		}
		key, count, ok := strings.CutLast(line, " ")
		if !ok {
			return fmt.Errorf("malformed line %q", line)
		}
		n, err := strconv.ParseInt(count, 10, 64)
		if err != nil || n < 0 || strings.Count(key, " ") != 1 || !strings.Contains(key, ":") {
			return fmt.Errorf("malformed line %q", line)
		}
		if _, seen := m.counts[key]; !seen {
			m.order = append(m.order, key)
		}
		if m.mode == "set" {
			if n > 0 {
				m.counts[key] = 1
			} else if _, seen := m.counts[key]; !seen {
				m.counts[key] = 0
			}
			continue
		}
		m.counts[key] += n
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if first {
		return errors.New("empty profile")
	}
	return nil
}

// write writes the merged profile.
func (m *merged) write(w io.Writer) error {
	bw := bufio.NewWriter(w)
	if _, err := fmt.Fprintf(bw, "mode: %s\n", m.mode); err != nil {
		return err
	}
	for _, key := range m.order {
		if _, err := fmt.Fprintf(bw, "%s %d\n", key, m.counts[key]); err != nil {
			return err
		}
	}
	return bw.Flush()
}
