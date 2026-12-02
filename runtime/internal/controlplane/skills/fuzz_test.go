// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/controlplane/core"
)

// FuzzNormalizeAndFingerprints: the tools of a skill are a set. Over any tool ids, normalizing gives a sorted set
// without empty ids, twice the same; the order of the ids and a repeat do not change the version fingerprint, and a
// rename or a new description does not either (they would store a version). What validateTools lets through is a list
// of ids that parse, within the limit.
func FuzzNormalizeAndFingerprints(f *testing.F) {
	f.Add("n", "d", "Do it", "text", "web,phone", "a,b", "3f2504e0-4f89-11d3-9a0c-0305e82c3301,3f2504e0-4f89-11d3-9a0c-0305e82c3301,")
	f.Add("", "", "", "", "", "", "")
	f.Add("é", "\x00", "\u202e", "both", ",", ",", "not-an-id,also not")
	f.Fuzz(func(t *testing.T, name, description, instructions, modality, channels, examples, tools string) {
		s := Spec{
			Name: name, Description: description, Instructions: instructions, Modality: modality,
			Channels: strings.Split(channels, ","), Examples: strings.Split(examples, ","), ToolIDs: strings.Split(tools, ","),
		}
		n := s.normalize()
		if !slices.IsSorted(n.ToolIDs) || slices.Contains(n.ToolIDs, "") || len(slices.Compact(slices.Clone(n.ToolIDs))) != len(n.ToolIDs) || n.ToolIDs == nil {
			t.Fatalf("the tools are not a sorted set without empty ids: %q", n.ToolIDs)
		}
		if again := n.normalize(); again.versionFingerprint() != n.versionFingerprint() || again.rowFingerprint() != n.rowFingerprint() {
			t.Fatal("normalizing twice changed a fingerprint")
		}
		v, r := s.versionFingerprint(), s.rowFingerprint()
		if v == "" || r == "" || v != n.versionFingerprint() || r != n.rowFingerprint() {
			t.Fatalf("a fingerprint is empty or changes with normalization: %q %q", v, r)
		}
		reversed := s
		reversed.ToolIDs = slices.Clone(s.ToolIDs)
		slices.Reverse(reversed.ToolIDs)
		reversed.ToolIDs = append(reversed.ToolIDs, s.ToolIDs...)
		if reversed.versionFingerprint() != v {
			t.Fatal("the order or a repeat of the tools changed the version fingerprint")
		}
		renamed := s
		renamed.Name, renamed.Description = name+"x", description+"y"
		if renamed.versionFingerprint() != v {
			t.Fatal("a rename or a new description changed the version fingerprint: it would store a version")
		}
		if err := n.validateTools(); err != nil && !errors.Is(err, core.ErrInvalid) {
			t.Fatalf("validateTools must refuse with an invalid argument: %v", err)
		}
	})
}
