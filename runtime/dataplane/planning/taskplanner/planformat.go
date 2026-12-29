// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package taskplanner

import "errors"

// The format of a stored plan (robotelos/robotelos#1056). A plan can live for months, and after an update or a rollback an engine may meet one that
// another release wrote. A field that it does not know would be dropped on reading. So a plan says what it takes to run it (Plan.Needs), and
// an engine takes only runs whose plan it knows; the others wait for an engine that does.

// PlanFormat is the highest format that this code knows.
//
// When a field is added to Plan or to a type in it, testdata/plan_format.json no longer matches, and there is a choice to make. An engine that
// does not know the field must not run a plan that has it: raise PlanFormat and add a line to planFormats that says when a plan uses it.
// Plans that do not use it stay readable for the engines of before.
const PlanFormat = 1

// planFormat is a format and when a plan needs it.
type planFormat struct {
	number int
	usedBy func(Plan) bool
}

// planFormats are the formats after the first. Every field that existed when the numbers were introduced is part of format 1, which a plan
// without a number has.
var planFormats []planFormat

// ErrPlanDigest is returned by Verify for a plan that is not the one that was admitted.
var ErrPlanDigest = errors.New("taskplanner: plan digest mismatch")

// sealed returns the plan with what it needs and its digest worked out again. A number that is there already is never lowered: the plan may
// use something of a format that a later release wrote and this code only passes on.
func sealed(p Plan) (Plan, error) {
	for _, f := range planFormats {
		if f.number > p.Needs && f.usedBy(p) {
			p.Needs = f.number
		}
	}
	var err error
	p.Digest, err = digest(p)
	return p, err
}
