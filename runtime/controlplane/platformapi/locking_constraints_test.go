// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"sort"
	"strings"
	"testing"

	"buf.build/go/protovalidate"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/dynamicpb"
)

// lockedRequests are the request messages of the Control API that take expected_version, each with the operation of
// the table in locking_parity_integration_test.go that runs it against the database. A message that has the field and
// is not listed fails the test below; the operation that goes with a new entry is a new line of that table.
var lockedRequests = map[string]string{
	"UpdateModelRequest":           "model update",
	"ArchiveModelRequest":          "model archive",
	"UnarchiveModelRequest":        "model unarchive",
	"DeleteModelRequest":           "model delete",
	"UpdatePromptRequest":          "prompt update",
	"DeletePromptRequest":          "prompt delete",
	"UpdateSkillRequest":           "skill update",
	"DeleteSkillRequest":           "skill delete",
	"UpdateMcpServerRequest":       "MCP server update",
	"ArchiveMcpServerRequest":      "MCP server archive",
	"UnarchiveMcpServerRequest":    "MCP server unarchive",
	"DeleteMcpServerRequest":       "MCP server delete",
	"UpdateMcpBindingRequest":      "MCP binding update",
	"DeleteMcpBindingRequest":      "MCP binding delete",
	"UpdatePersonaRequest":         "persona update",
	"DeletePersonaRequest":         "persona delete",
	"UpdateMockUserRequest":        "mock user update",
	"DeleteMockUserRequest":        "mock user delete",
	"UpdateChannelRequest":         "channel update",
	"DeleteChannelRequest":         "channel delete",
	"UpdateAgentRequest":           "agent update",
	"DeleteAgentRequest":           "agent delete",
	"SetPromotionPolicyRequest":    "environment promotion policy",
	"SetEnvironmentEnabledRequest": "environment enabled",
}

// requestsWithAVersion lists the messages of the package that have a field called expected_version.
func requestsWithAVersion(t *testing.T) []protoreflect.MessageDescriptor {
	t.Helper()
	var out []protoreflect.MessageDescriptor
	protoregistry.GlobalFiles.RangeFilesByPackage("robotelos.controlplane.v1", func(f protoreflect.FileDescriptor) bool {
		for i := range f.Messages().Len() {
			m := f.Messages().Get(i)
			if m.Fields().ByName("expected_version") != nil {
				out = append(out, m)
			}
		}
		return true
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

func TestEveryRequestWithAnExpectedVersionIsInTheTableOfLockedOperations(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range requestsWithAVersion(t) {
		seen[string(m.Name())] = true
		if _, ok := lockedRequests[string(m.Name())]; !ok {
			t.Errorf("%s has an expected_version and is not in lockedRequests: add it, and its operation to lockOps in locking_parity_integration_test.go", m.Name())
		}
	}
	for name := range lockedRequests {
		if !seen[name] {
			t.Errorf("lockedRequests lists %s, which has no expected_version (or no longer exists)", name)
		}
	}
}

// Whatever else a request holds, the rule of the version is the same for all of them: it is checked by protovalidate
// before any service runs. The other fields of the message stay empty, so the violations about them are ignored and
// only the ones about the lock count.
func TestEveryRequestWithAnExpectedVersionHasTheSameRuleOfTheVersion(t *testing.T) {
	validator, err := protovalidate.New()
	if err != nil {
		t.Fatal(err)
	}
	lockViolation := func(m protoreflect.MessageDescriptor, version *int32, force bool) bool {
		t.Helper()
		msg := dynamicpb.NewMessage(m)
		if version != nil {
			msg.Set(m.Fields().ByName("expected_version"), protoreflect.ValueOfInt32(*version))
		}
		msg.Set(m.Fields().ByName("force"), protoreflect.ValueOfBool(force))
		err := validator.Validate(msg)
		return err != nil && strings.Contains(err.Error(), "expected_version")
	}
	ptr := func(n int32) *int32 { return &n }
	for _, m := range requestsWithAVersion(t) {
		t.Run(string(m.Name()), func(t *testing.T) {
			if m.Fields().ByName("force") == nil {
				t.Fatalf("%s has an expected_version and no force", m.Name())
			}
			for name, tc := range map[string]struct {
				version *int32
				force   bool
				refused bool
			}{
				"missing":              {nil, false, true},
				"zero":                 {ptr(0), false, true},
				"negative":             {ptr(-1), false, true},
				"zero with force":      {ptr(0), true, true},
				"one":                  {ptr(1), false, false},
				"a later one":          {ptr(7), false, false},
				"a version with force": {ptr(2), true, false},
				"force alone":          {nil, true, false},
			} {
				if got := lockViolation(m, tc.version, tc.force); got != tc.refused {
					t.Errorf("%s: %s: a violation about expected_version = %v, want %v", m.Name(), name, got, tc.refused)
				}
			}
		})
	}
}
