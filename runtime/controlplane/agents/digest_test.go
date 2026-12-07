// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package agents

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
)

// A stored CreateAgent receipt holds the digest of the command. A retry of the same command must give the same digest
// after a Go field is renamed, or it is refused as a different payload. The expected values are fixed history.
func TestCreateAgentDigestKeepsTheDigestsOfStoredReceipts(t *testing.T) {
	temperature, steps, tokens := 0.5, 7, 512
	for name, tc := range map[string]struct {
		in   CreateAgent
		want string
	}{
		"without sub-agents": {
			in:   CreateAgent{Name: "support", Scope: "team", Spec: Spec{ModelVersionID: "11111111-1111-1111-1111-111111111111", Strategy: "goal_task"}},
			want: "sha256:ffd755a41bf23eb13cb10ced80178a28e266c32e533f8b0e3e1d65bffb5d69f1",
		},
		"every field, with a sub-agent": {
			in: CreateAgent{Name: "support", Description: "answers billing", Category: "billing", Scope: "personal", CommandID: "99999999-9999-9999-9999-999999999999", Spec: Spec{
				ModelVersionID: "11111111-1111-1111-1111-111111111111", PromptVersionID: "22222222-2222-2222-2222-222222222222", PersonalityVersionID: "33333333-3333-3333-3333-333333333333",
				Strategy: "react", Temperature: &temperature, MaxSteps: &steps, MaxOutputTokens: &tokens, ExecutionType: "standard",
				InterruptOn: map[string]any{"tool": true}, RuntimeBehavior: map[string]any{"b": 2, "a": 1}, VoiceSettings: map[string]any{"voice": "x"},
				GuardrailsInput: []any{"in"}, GuardrailsOutput: []any{"out"}, SkillVersionIDs: []string{"44444444-4444-4444-4444-444444444444"},
				Servers:            []ServerPin{{ServerID: "55555555-5555-5555-5555-555555555555", ServerVersionID: "66666666-6666-6666-6666-666666666666", Tools: []string{"search"}, ServerName: "docs", ServerVersion: 2}},
				SubAgentReleaseIDs: []string{"77777777-7777-7777-7777-777777777777"},
			}},
			want: "sha256:697e66034fdb7049a1b3e3c45ef2d4152bc9bb0ea594130a9d739e352ba65c61",
		},
	} {
		got, err := createAgentDigest(tc.in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != tc.want {
			t.Errorf("%s: digest = %s, want %s", name, got, tc.want)
		}
	}
}

// createAgentDigest spells out the fields it digests, so a field added to a Go type and not to the digest would let a
// retry with a different payload be answered with the first receipt.
func TestCreateAgentDigestCoversEveryField(t *testing.T) {
	missing, err := fieldsMissingFromDigest(createAgentDigest)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range missing {
		t.Errorf("%s does not change the digest", path)
	}
}

// The check above must also see a digest that lists only some fields of a nested type.
func TestFieldsMissingFromDigestSeesANestedSubset(t *testing.T) {
	missing, err := fieldsMissingFromDigest(func(in CreateAgent) (string, error) {
		in.Spec.Servers = slices.Clone(in.Spec.Servers)
		for i := range in.Spec.Servers {
			in.Spec.Servers[i].Tools = nil
		}
		return createAgentDigest(in)
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"CreateAgent.Spec.Servers[0].Tools", "CreateAgent.Spec.Servers[0].Tools[0]"}
	if !slices.Equal(missing, want) {
		t.Errorf("missing = %v, want %v", missing, want)
	}
}

// fieldsMissingFromDigest sets every exported field of CreateAgent, one at a time, and returns the paths of those whose
// value does not change the digest. CommandID names the receipt and is not part of the payload.
func fieldsMissingFromDigest(digest func(CreateAgent) (string, error)) ([]string, error) {
	var in CreateAgent
	var missing []string
	var walk func(v reflect.Value, path string, sum func() (string, error)) error
	walk = func(v reflect.Value, path string, sum func() (string, error)) error {
		if path == "CreateAgent.CommandID" {
			return nil
		}
		if v.Kind() == reflect.Struct {
			exported := 0
			for i := range v.NumField() {
				field := v.Type().Field(i)
				if !field.IsExported() {
					continue
				}
				exported++
				if err := walk(v.Field(i), path+"."+field.Name, sum); err != nil {
					return err
				}
			}
			if exported == 0 {
				return fmt.Errorf("%s: cannot populate %s, it has no exported field", path, v.Type())
			}
			return nil
		}
		before, err := sum()
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		zero := reflect.Zero(v.Type())
		defer v.Set(zero)
		// inner walks what a pointer, slice or map holds, from a baseline that already holds a zero element: otherwise
		// the mere presence of the element would change the digest, whichever of its fields were digested.
		var inner func() error
		switch v.Kind() {
		case reflect.String:
			v.SetString("x")
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			v.SetInt(1)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			v.SetUint(1)
		case reflect.Float32, reflect.Float64:
			v.SetFloat(0.5)
		case reflect.Bool:
			v.SetBool(true)
		case reflect.Interface:
			if v.NumMethod() != 0 {
				return fmt.Errorf("%s: cannot populate %s", path, v.Type())
			}
			v.Set(reflect.ValueOf("x"))
		case reflect.Pointer:
			v.Set(reflect.New(v.Type().Elem()))
			inner = func() error { return walk(v.Elem(), path, sum) }
		case reflect.Slice:
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
			inner = func() error { return walk(v.Index(0), path+"[0]", sum) }
		case reflect.Map:
			if v.Type().Key().Kind() != reflect.String {
				return fmt.Errorf("%s: cannot populate %s", path, v.Type())
			}
			key := reflect.ValueOf("k").Convert(v.Type().Key())
			element := reflect.New(v.Type().Elem()).Elem()
			v.Set(reflect.MakeMap(v.Type()))
			v.SetMapIndex(key, element)
			inner = func() error {
				return walk(element, path+"[k]", func() (string, error) {
					v.SetMapIndex(key, element)
					return sum()
				})
			}
		default:
			return fmt.Errorf("%s: cannot populate %s", path, v.Type())
		}
		after, err := sum()
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if after == before {
			missing = append(missing, path)
		}
		if inner != nil {
			return inner()
		}
		return nil
	}
	err := walk(reflect.ValueOf(&in).Elem(), "CreateAgent", func() (string, error) { return digest(in) })
	return missing, err
}
