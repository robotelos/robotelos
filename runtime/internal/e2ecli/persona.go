// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"fmt"
	"path/filepath"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evals"
	"github.com/robotelos/robotelos/runtime/internal/personas"
	"github.com/robotelos/robotelos/runtime/internal/trials"
)

// flagPersona names a persona file that replaces the persona of every spec of the run.
const flagPersona = "persona"

// castPersonas loads the persona of every spec that has one, before the target is contacted: of the file of --persona, else of the spec's
// persona_ref (refs, by spec id). A resume reads the files the job names and takes no other. It returns what the job records and the
// resolver of the runner; both are nil when no spec has a persona.
func castPersonas(c Config, specs []evals.Spec, refs map[string]string, flagged string) (map[string]trials.Persona, func(evals.Spec) (*controlplanev1.PersonaSpec, error), error) {
	if flagged != "" {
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
		path := refs[s.ID]
		switch {
		case c.resume:
			recorded, ok := c.jobPersonas[s.ID]
			if flagged != "" && flagged != recorded.Path {
				return nil, nil, fmt.Errorf("the job has the persona file %q for spec %s, not %q", recorded.Path, s.ID, flagged)
			}
			if ok {
				path = recorded.Path
			}
		case flagged != "":
			path = flagged
		}
		if path == "" {
			continue
		}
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
		record[s.ID] = trials.Persona{Name: ref.Name, Path: path, Digest: ref.Digest}
		bySpec[s.ID] = p
	}
	if len(record) == 0 {
		return nil, nil, nil
	}
	return record, func(s evals.Spec) (*controlplanev1.PersonaSpec, error) { return bySpec[s.ID], nil }, nil
}
