// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package skillpatch

import (
	"errors"
	"slices"
	"strings"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// FuzzMerge: what the patch does not name keeps its stored value; what it names replaces it, an empty list clears it;
// nothing panics and a refusal wraps ErrPatch.
func FuzzMerge(f *testing.F) {
	f.Add("new", "voice", "a,b", "t1,t2", true, true)
	f.Add("", "", "", "", false, false)
	f.Add("\x00", "é", ",", ",", true, false)
	f.Fuzz(func(t *testing.T, name, modality, channels, tools string, nameGiven, listsGiven bool) {
		stored := &controlplanev1.Skill{
			Name: "n", Description: "d", Scope: "team", Instructions: "i", Modality: "text",
			Channels: []string{"web"}, Examples: []string{"e"}, ToolIds: []string{"x"},
		}
		p := Patch{}
		if nameGiven {
			p.Name, p.Modality = new(name), new(modality)
		}
		if listsGiven {
			p.Channels, p.ToolIDs = strings.Split(channels, ","), strings.Split(tools, ",")
		}
		spec, err := Merge(stored, p)
		if err != nil {
			if !errors.Is(err, ErrPatch) {
				t.Fatalf("a refused patch must wrap ErrPatch: %v", err)
			}
			return
		}
		if spec.GetDescription() != "d" || spec.GetInstructions() != "i" || !slices.Equal(spec.GetExamples(), []string{"e"}) || spec.GetScope() != "team" {
			t.Fatalf("a patch changed what it does not name: %+v", spec)
		}
		wantName, wantChannels, wantTools := "n", []string{"web"}, []string{"x"}
		if nameGiven {
			wantName = name
		}
		if listsGiven {
			wantChannels, wantTools = strings.Split(channels, ","), strings.Split(tools, ",")
		}
		if spec.GetName() != wantName || !slices.Equal(spec.GetChannels(), wantChannels) || !slices.Equal(spec.GetToolIds(), wantTools) {
			t.Fatalf("a patch did not apply what it names: %+v", spec)
		}
	})
}
