// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities

import (
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
	"github.com/robotelos/robotelos/runtime/dataplane/terms"
)

// CheckTerms says whether the terms cover what the capabilities declare (ADR 0062): there is a term for each type of thing that one makes,
// ends or refers to, and the ontology knows each relation that one can give to what it makes. The contracts stay the source for what a
// capability does. This keeps the two from drifting apart.
func CheckTerms(c taskplanner.Catalog, g *terms.Graph) error {
	for _, d := range c.List() {
		var types []string
		if d.Makes != nil {
			types = append(types, d.Makes.Type)
		}
		if d.Ends != nil {
			types = append(types, d.Ends.Type)
		}
		if d.Refers != nil {
			types = append(types, d.Refers.Types...)
		}
		for _, t := range types {
			if !g.Has(t) {
				return fmt.Errorf("capabilities: %s: there is no term for the type %q", d.ID, t)
			}
		}
		if d.Refers == nil || d.Makes == nil {
			continue
		}
		for _, t := range d.Refers.Types {
			if !g.Relates(d.Makes.Type, d.Refers.Relation, t) {
				return fmt.Errorf("capabilities: %s: the ontology has no relation %q from %q to %q", d.ID, d.Refers.Relation, d.Makes.Type, t)
			}
		}
	}
	return nil
}
