// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// evidenceFile is the evidence that the grading of an attempt read (e2e.Record). It is optional: an
// attempt of slice S3a has none.
const evidenceFile = "evidence.json"

// ReadEvidence reads evidence.json of an attempt directory. ok is false for an attempt that has none
// (written before the evidence was stored).
func ReadEvidence(attemptDir string) (rec e2e.Record, ok bool, err error) {
	if err := readJSON(filepath.Join(attemptDir, evidenceFile), &rec); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return e2e.Record{}, false, nil
		}
		return e2e.Record{}, false, err
	}
	return rec, true, nil
}

// drivingDigests maps each spec id to the digest of what drives its conversation (e2e.DrivingDigest). It
// is a field of job.json of its own, outside the spec digests that resume compares.
func drivingDigests(specs []evals.Spec) map[string]string {
	out := make(map[string]string, len(specs))
	for _, s := range specs {
		out[s.ID] = e2e.DrivingDigest(s)
	}
	return out
}
