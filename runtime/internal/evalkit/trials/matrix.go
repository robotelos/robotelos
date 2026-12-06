// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"slices"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
)

// MatrixPersona is one persona of a persona matrix: every spec runs K times with each.
type MatrixPersona struct {
	// Name is the persona's own name, or e2e.AsWritten.
	Name string `json:"name"`
	// Path is the persona file; empty: as-written, or a persona of an account. It is not compared: the digests are.
	Path string `json:"path,omitempty"`
	// AccountRef is set for a persona of an account, whose Name is the name that was asked for. A record with neither a source nor a
	// Path is as-written.
	AccountRef
	// Specs is, by spec id, the persona file a spec is played with; a spec that is not in it is played with its inline persona.
	Specs map[string]Persona `json:"specs,omitempty"`
}

// cell is a spec and a persona of a job; persona is empty without a matrix.
type cell struct{ spec, persona string }

// personaNames are the personas of the matrix in its order; one empty name without a matrix.
func (j Job) personaNames() []string {
	if len(j.Matrix) == 0 {
		return []string{""}
	}
	out := make([]string, len(j.Matrix))
	for i, m := range j.Matrix {
		out[i] = m.Name
	}
	return out
}

// cells are the cells of a job in the order of the plan and of the report.
func (j Job) cells() []cell {
	var out []cell
	for _, s := range j.Specs {
		for _, p := range j.personaNames() {
			out = append(out, cell{s.ID, p})
		}
	}
	return out
}

// personaFiles are the persona files, by spec id, of the persona of that name; of the job itself for the empty name.
func (j Job) personaFiles(persona string) map[string]Persona {
	if persona == "" {
		return j.Personas
	}
	if i := slices.IndexFunc(j.Matrix, func(m MatrixPersona) bool { return m.Name == persona }); i >= 0 {
		return j.Matrix[i].Specs
	}
	return nil
}

// ref is what a run of the spec with the persona records of its persona file; nil when the job has none for it.
func (j Job) ref(persona, specID string) *e2e.PersonaRef {
	p, ok := j.personaFiles(persona)[specID]
	if !ok {
		return nil
	}
	return &e2e.PersonaRef{Name: p.Name, Digest: p.Digest, Version: p.Version}
}

// samePersona compares name and digest only: the version of a stored persona is shown, not compared (the digest is what the run played).
func samePersona(a, b *e2e.PersonaRef) bool {
	return (a == nil) == (b == nil) && (a == nil || (a.Name == b.Name && a.Digest == b.Digest))
}

// ofPersona names the persona of a matrix in a message; empty without a matrix.
func ofPersona(persona string) string {
	if persona == "" {
		return ""
	}
	return " (persona " + persona + ")"
}

// resultsByCell is one result per cell of the job, with the runs of runs.
func (j Job) resultsByCell(runs map[cell][]e2e.RunResult) []e2e.SpecResult {
	cells := j.cells()
	out := make([]e2e.SpecResult, len(cells))
	for i, c := range cells {
		out[i] = e2e.SpecResult{ID: c.spec, Persona: c.persona, Runs: runs[c]}
	}
	return out
}

// withVersion gives a run's persona record the version the job stored for it, when the job's record is the same persona (name and digest).
// A stored result.json of a run holds none: the run knows the persona spec, not the version it was read at.
func (j Job) withVersion(run *e2e.RunResult, persona, specID string) {
	if run.Persona == nil {
		return
	}
	if ref := j.ref(persona, specID); ref != nil && samePersona(run.Persona, ref) {
		run.Persona.Version = ref.Version
	}
}
