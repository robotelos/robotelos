// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import (
	"encoding/json"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/steps"
)

func TestTheViewCarriesTheFrozenFinalFlagOfModelSteps(t *testing.T) {
	final, _ := json.Marshal(stepInput{Step: 3, Final: true})
	ordinary, _ := json.Marshal(stepInput{Step: 1})
	st := &runState{Ops: map[string]op{
		"m1":    {Key: "m1", Capability: steps.CapModelStep, Input: ordinary},
		"m3":    {Key: "m3", Capability: steps.CapModelStep, Input: final},
		"m4":    {Key: "m4", Capability: steps.CapModelStep, Input: json.RawMessage(`{"final":`)},
		"m5":    {Key: "m5", Capability: steps.CapModelStep},
		"m6":    {Key: "m6", Capability: steps.CapModelStep, Input: json.RawMessage(`{"final":"yes"}`)},
		"m2/t0": {Key: "m2/t0", Capability: steps.ToolKindMCP, Input: final},
	}}
	got := map[string]bool{}
	for _, o := range reactView(st).Ops {
		got[o.Key] = o.Final
	}
	want := map[string]bool{"m1": false, "m3": true, "m4": false, "m5": false, "m6": false, "m2/t0": false}
	for k, w := range want {
		if g, ok := got[k]; !ok || g != w {
			t.Errorf("Final of %s = %v (present %v), want %v", k, g, ok, w)
		}
	}
}
