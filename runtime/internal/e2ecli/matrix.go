// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evals"
	"github.com/robotelos/robotelos/runtime/internal/personas"
	"github.com/robotelos/robotelos/runtime/internal/trials"
)

// personaResolver is what e2e.Options.Persona is.
type personaResolver = func(evals.Spec) (*controlplanev1.PersonaSpec, error)

// personaList splits the value of --persona. list says that it names several personas, a matrix; a value that is itself a file is one
// persona also when its path has a comma, and a list cannot name such a path.
func personaList(value string) (entries []string, list bool) {
	if !strings.Contains(value, ",") {
		return []string{value}, false
	}
	if info, err := os.Stat(value); err == nil && info.Mode().IsRegular() {
		return []string{value}, false
	}
	return strings.Split(value, ","), true
}

// castMatrix loads every persona of every spec of a matrix, before the target is contacted. entries are those of --persona: each
// e2e.AsWritten (the spec's persona_ref, else its inline persona) or a persona file. A resume reads the files the job names; entries,
// when given again, must be the job's. It returns what the job records and, by persona name, the resolver of the runner.
func castMatrix(c Config, specs []evals.Spec, refs map[string]string, entries []string) ([]trials.MatrixPersona, map[string]personaResolver, error) {
	var paths []string // absolute; empty: as written
	for _, e := range entries {
		switch e {
		case "":
			return nil, nil, errors.New("--persona has an empty entry in its list")
		case e2e.AsWritten:
			paths = append(paths, "")
		default:
			abs, err := filepath.Abs(e)
			if err != nil {
				return nil, nil, fmt.Errorf("the persona file: %w", err)
			}
			paths = append(paths, abs)
		}
	}
	if c.resume {
		if len(c.jobMatrix) == 0 {
			return nil, nil, errors.New("the job has no persona matrix: a list of personas cannot be given")
		}
		recorded := make([]string, len(c.jobMatrix))
		for i, m := range c.jobMatrix {
			recorded[i] = m.Path
		}
		if entries != nil && !slices.Equal(paths, recorded) {
			return nil, nil, errors.New("the job has other personas, or another order of them, than --persona names")
		}
		paths = recorded
	}
	loaded := map[string]*controlplanev1.PersonaSpec{} // by path: a file is read once
	load := func(path string) (*controlplanev1.PersonaSpec, error) {
		if p := loaded[path]; p != nil {
			return p, nil
		}
		p, err := personas.Load(path)
		if err != nil {
			return nil, err
		}
		loaded[path] = p
		return p, nil
	}
	out := make([]trials.MatrixPersona, len(paths))
	resolvers := map[string]personaResolver{}
	for i, path := range paths {
		m := trials.MatrixPersona{Name: e2e.AsWritten, Path: path, Specs: map[string]trials.Persona{}}
		if path != "" {
			p, err := load(path)
			if err != nil {
				return nil, nil, err
			}
			if m.Name = p.GetName(); m.Name == e2e.AsWritten {
				return nil, nil, fmt.Errorf("%s: the persona name %q is reserved", path, e2e.AsWritten)
			}
		}
		if c.resume {
			m.Name = c.jobMatrix[i].Name // a renamed persona is a changed one, which the digests show
		}
		if resolvers[m.Name] != nil {
			return nil, nil, fmt.Errorf("--persona names two personas named %q", m.Name)
		}
		bySpec := map[string]*controlplanev1.PersonaSpec{}
		for _, s := range specs {
			file := path
			switch {
			case file != "":
			case c.resume:
				file = c.jobMatrix[i].Specs[s.ID].Path
			default:
				file = refs[s.ID]
			}
			if file == "" {
				continue
			}
			p, err := load(file)
			if err != nil {
				return nil, nil, fmt.Errorf("the persona of spec %s: %w", s.ID, err)
			}
			ref, err := e2e.PersonaRefOf(p)
			if err != nil {
				return nil, nil, err
			}
			m.Specs[s.ID] = trials.Persona{Name: ref.Name, Path: file, Digest: ref.Digest}
			bySpec[s.ID] = p
		}
		out[i] = m
		resolvers[m.Name] = func(s evals.Spec) (*controlplanev1.PersonaSpec, error) { return bySpec[s.ID], nil }
	}
	return out, resolvers, nil
}

// repeatSeed is the seed of a repeat of a job with a user temperature above 0: the first eight bytes, big endian, of
// sha256("robotelos-user-seed/1\n<job seed>\n<repeat>"), modulo 2^31-1; repeat counts from 1. It does not depend on the spec or the
// persona, and a resume computes it again from the job's seed.
func repeatSeed(jobSeed int64, repeat int) int {
	sum := sha256.Sum256(fmt.Appendf(nil, "robotelos-user-seed/1\n%d\n%d", jobSeed, repeat))
	return int(binary.BigEndian.Uint64(sum[:8]) % math.MaxInt32) //nolint:gosec // G115: below 2^31
}

// printPersonas prints the rows of a persona matrix.
func printPersonas(w io.Writer, rows []e2e.PersonaSummary) {
	for _, r := range rows {
		rate := "no graded run"
		if r.Graded > 0 {
			rate = fmt.Sprintf("pass rate %5.1f%%  [%5.1f%% to %5.1f%%]", 100*r.Rate, 100*r.Low, 100*r.High)
		}
		difference := ""
		if r.Difference != nil {
			difference = fmt.Sprintf("  difference from %s %+.1f points", e2e.AsWritten, 100**r.Difference)
		}
		_, _ = fmt.Fprintf(w, "persona %-20s %d of %d graded runs passed (%d runs), %s%s\n", r.Persona, r.Passed, r.Graded, r.Runs, rate, difference)
	}
}
