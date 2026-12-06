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
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/personas"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

// personaResolver is what e2e.Options.Persona is.
type personaResolver = func(evals.Spec) (*controlplanev1.PersonaSpec, error)

// personaList splits the value of --persona. list says that it names several personas, a matrix; a value that is itself a file is one
// persona also when its path has a comma, and a list cannot name such a path. A value that starts with account: is never a path, so the
// file system is not asked, and a list cannot name an account persona whose name has a comma.
func personaList(value string) (entries []string, list bool) {
	if !strings.Contains(value, ",") {
		return []string{value}, false
	}
	if !isAccountEntry(value) {
		if info, err := os.Stat(value); err == nil && info.Mode().IsRegular() {
			return []string{value}, false
		}
	}
	return strings.Split(value, ","), true
}

// castMatrix loads every persona of every spec of a matrix, before the target is contacted. entries are those of --persona: each
// e2e.AsWritten (the spec's persona_ref, else its inline persona), a persona file, or account:<name> as read in acct. A resume reads the
// files the job names and the snapshots of its account personas; entries, when given again, must be the job's. It returns what the job
// records and, by persona name, the resolver of the runner.
func castMatrix(c Config, specs []evals.Spec, refs map[string]string, entries []string, acct *accountSet) ([]trials.MatrixPersona, map[string]personaResolver, error) {
	var keys []string // an absolute path, account:<name>, or empty: as written
	for _, e := range entries {
		switch {
		case e == "":
			return nil, nil, errors.New("--persona has an empty entry in its list")
		case e == e2e.AsWritten:
			keys = append(keys, "")
		case isAccountEntry(e):
			switch name := accountName(e); name {
			case "":
				return nil, nil, fmt.Errorf("%q needs the name of a persona of the account: account:NAME", e)
			case e2e.AsWritten:
				return nil, nil, fmt.Errorf("the persona name %q is reserved", e2e.AsWritten)
			}
			keys = append(keys, e)
		default:
			abs, err := filepath.Abs(e)
			if err != nil {
				return nil, nil, fmt.Errorf("the persona file: %w", err)
			}
			keys = append(keys, abs)
		}
	}
	if c.resume {
		if len(c.jobMatrix) == 0 {
			return nil, nil, errors.New("the job has no persona matrix: a list of personas cannot be given")
		}
		recorded := make([]string, len(c.jobMatrix))
		for i, m := range c.jobMatrix {
			recorded[i] = matrixKey(m)
		}
		if entries != nil && !slices.Equal(keys, recorded) {
			return nil, nil, errors.New("the job has other personas, or another order of them, than --persona names")
		}
		keys = recorded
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
	out := make([]trials.MatrixPersona, len(keys))
	resolvers := map[string]personaResolver{}
	for i, key := range keys {
		m := trials.MatrixPersona{Name: e2e.AsWritten, Specs: map[string]trials.Persona{}}
		var (
			account  *controlplanev1.PersonaSpec // of an account persona
			accRef   *e2e.PersonaRef
			fromJob  = c.resume
			fileSpec = key != "" && !isAccountEntry(key)
		)
		switch {
		case fileSpec:
			m.Path, m.Source = key, trials.SourceFile
			p, err := load(key)
			if err != nil {
				return nil, nil, err
			}
			if m.Name = p.GetName(); m.Name == e2e.AsWritten {
				return nil, nil, fmt.Errorf("%s: the persona name %q is reserved", key, e2e.AsWritten)
			}
		case isAccountEntry(key):
			m.Name = accountName(key)
			if fromJob {
				m.AccountRef = c.jobMatrix[i].AccountRef
			} else {
				a, found := acct.get(m.Name)
				if !found {
					return nil, nil, fmt.Errorf("the persona %s was not read", key)
				}
				account, accRef, m.AccountRef = a.spec, &a.ref, a.account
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
			if isAccountEntry(key) {
				p, ref := account, accRef
				if fromJob {
					var err error
					if p, ref, err = fromSnapshot(m.Name, m.AccountRef, c.jobMatrix[i].Specs[s.ID].Digest); err != nil {
						return nil, nil, fmt.Errorf("the persona of spec %s: %w", s.ID, err)
					}
				}
				rec := trials.Persona{Name: ref.Name, Digest: ref.Digest}
				rec.Source, rec.Version = trials.SourceAccount, m.Version
				m.Specs[s.ID] = rec
				bySpec[s.ID] = p
				continue
			}
			file := key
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
			m.Specs[s.ID] = trials.Persona{Name: ref.Name, Path: file, Digest: ref.Digest, Source: trials.SourceFile}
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
