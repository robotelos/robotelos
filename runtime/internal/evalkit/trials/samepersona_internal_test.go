// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package trials

import (
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"
)

func TestTwoRecordsOfOnePersonaDifferingOnlyInVersionAreTheSamePersona(t *testing.T) {
	a := &e2e.PersonaRef{Name: "p", Digest: "d", Version: 3}
	for name, c := range map[string]struct {
		b    *e2e.PersonaRef
		want bool
	}{
		"another version": {&e2e.PersonaRef{Name: "p", Digest: "d", Version: 4}, true},
		"an old record":   {&e2e.PersonaRef{Name: "p", Digest: "d"}, true},
		"another digest":  {&e2e.PersonaRef{Name: "p", Digest: "e", Version: 3}, false},
		"another name":    {&e2e.PersonaRef{Name: "q", Digest: "d", Version: 3}, false},
		"none":            {nil, false},
	} {
		if got := samePersona(a, c.b); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if !samePersona(nil, nil) {
		t.Error("two absent records are the same")
	}
}

func TestTheRefOfAJobCarriesTheVersionOfAnAccountPersona(t *testing.T) {
	j := Job{Personas: map[string]Persona{
		"s": {Name: "p", Digest: "d", AccountRef: AccountRef{Source: SourceAccount, Version: 5}},
		"f": {Name: "f", Digest: "e", Path: "/x/f.json"},
	}}
	if r := j.ref("", "s"); r == nil || r.Version != 5 || r.Name != "p" || r.Digest != "d" {
		t.Errorf("%+v", r)
	}
	if r := j.ref("", "f"); r == nil || r.Version != 0 {
		t.Errorf("a file has no version: %+v", r)
	}
}
