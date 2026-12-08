// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Command covermerge merges Go text coverage profiles into one: covermerge -o cover.out a.out b.out ...
//
// CI runs the coverage tests in parallel shards (make coverage-tests), each with its own -coverprofile, and the
// gate checks one profile (make coverage-gate). Every shard is built with -coverpkg=./..., so the same block can
// appear in several profiles; its counts are added, as one run would have counted them. A block that only one
// profile names, such as a package without tests that only its own shard lists, is kept. All profiles must have
// the same mode.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("covermerge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("o", "", "the merged profile to write")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *out == "" || fs.NArg() == 0 {
		_, _ = fmt.Fprintln(stderr, "usage: covermerge -o merged.out profile...")
		return 2
	}
	var m merged
	for _, name := range fs.Args() {
		f, err := os.Open(name)
		if err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
		err = m.add(f)
		_ = f.Close()
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", name, err)
			return 1
		}
	}
	f, err := os.Create(*out)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if err := m.write(f); err != nil {
		_ = f.Close()
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if err := f.Close(); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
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
		i := strings.LastIndexByte(line, ' ')
		if i < 0 {
			return fmt.Errorf("malformed line %q", line)
		}
		key := line[:i]
		n, err := strconv.ParseInt(line[i+1:], 10, 64)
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
