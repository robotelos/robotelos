// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"fmt"
	"path/filepath"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/personas"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/trials"
)

// flagPersona names a persona file, or account:<name>, that replaces the persona of every spec of the run.
const flagPersona = "persona"

// castPersonas loads the persona of every spec that has one, before the target is contacted: of --persona (a file, or account:<name> as
// read in acct), else of the spec's persona_ref (refs, by spec id). A resume reads the files the job names, or the snapshot of an account
// persona, and takes no other. It returns what the job records and the resolver of the runner; both are nil when no spec has a persona.
func castPersonas(c Config, specs []evals.Spec, refs map[string]string, flagged string, acct *accountSet) (map[string]trials.Persona, func(evals.Spec) (*controlplanev1.PersonaSpec, error), error) {
	if flagged != "" && !isAccountEntry(flagged) { // an account entry is no path: it is not made absolute
		abs, err := filepath.Abs(flagged)
		if err != nil {
			return nil, nil, fmt.Errorf("the persona file: %w", err)
		}
		flagged = abs
	}
	files := map[string]*controlplanev1.PersonaSpec{} // by path: a file is read once
	record := map[string]trials.Persona{}
	bySpec := map[string]*controlplanev1.PersonaSpec{}
	for _, s := range specs {
		key := refs[s.ID] // the path of a file, or account:<name>
		recorded, ok := c.jobPersonas[s.ID]
		switch {
		case c.resume:
			if flagged != "" && flagged != personaKey(recorded) {
				return nil, nil, fmt.Errorf("the job has the persona %q for spec %s, not %q", personaKey(recorded), s.ID, flagged)
			}
			if ok {
				key = personaKey(recorded)
			}
		case flagged != "":
			key = flagged
		}
		if key == "" {
			continue
		}
		if isAccountEntry(key) {
			name := accountName(key)
			var (
				p    *controlplanev1.PersonaSpec
				ref  *e2e.PersonaRef
				from trials.AccountRef
			)
			if c.resume {
				var err error
				if p, ref, err = fromSnapshot(name, recorded.AccountRef, recorded.Digest); err != nil {
					return nil, nil, fmt.Errorf("the persona of spec %s: %w", s.ID, err)
				}
				from = recorded.AccountRef
			} else {
				a, found := acct.get(name)
				if !found {
					return nil, nil, fmt.Errorf("the persona of spec %s: account:%s was not read", s.ID, name)
				}
				p, ref, from = a.spec, &a.ref, a.account
			}
			record[s.ID] = trials.Persona{Name: ref.Name, Digest: ref.Digest, AccountRef: from}
			bySpec[s.ID] = p
			continue
		}
		path := key
		p := files[path]
		if p == nil {
			var err error
			if p, err = personas.Load(path); err != nil {
				return nil, nil, fmt.Errorf("the persona of spec %s: %w", s.ID, err)
			}
			files[path] = p
		}
		ref, err := e2e.PersonaRefOf(p)
		if err != nil {
			return nil, nil, err
		}
		record[s.ID] = trials.Persona{Name: ref.Name, Path: path, Digest: ref.Digest, Source: trials.SourceFile}
		bySpec[s.ID] = p
	}
	if len(record) == 0 {
		return nil, nil, nil
	}
	return record, func(s evals.Spec) (*controlplanev1.PersonaSpec, error) { return bySpec[s.ID], nil }, nil
}
