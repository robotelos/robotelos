// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

//go:build devtools

package sandbox

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/robotelos/robotelos/faultkit/providerstub"
)

// Refusal is a booking the sandbox refuses although it fits the schema: every call of Capability whose input has Field equal to Value.
// It matches by what is booked, not by the order of the calls, so a measurement can refuse "the table" or "the taxi at 18:30"
// (docs/architecture/design-long-plans.md, M2). Text is compared without regard to case and surrounding space, anything else by its
// JSON text.
type Refusal struct {
	Capability string
	Field      string
	Value      string
}

// ParseRefusals reads rules written "capability:field=value", separated by ";". An empty setting is no rule. A rule that cannot be read
// or names a capability the sandbox does not serve is an error, so that a typo never runs a measurement without its refusal.
func ParseRefusals(s string) ([]Refusal, error) {
	var out []Refusal
	for part := range strings.SplitSeq(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		capability, rest, ok1 := strings.Cut(part, ":")
		field, value, ok2 := strings.Cut(rest, "=")
		r := Refusal{Capability: strings.TrimSpace(capability), Field: strings.TrimSpace(field), Value: strings.TrimSpace(value)}
		if !ok1 || !ok2 || r.Capability == "" || r.Field == "" || r.Value == "" {
			return nil, fmt.Errorf("sandbox: the refusal %q is not written capability:field=value", part)
		}
		if !slices.Contains(Capabilities, r.Capability) {
			return nil, fmt.Errorf("sandbox: the refusal %q names %s, which the sandbox does not serve (%s)", part, r.Capability, strings.Join(Capabilities, ", "))
		}
		out = append(out, r)
	}
	return out, nil
}

// matches says whether the input of a call of capability is one the rule refuses.
func (r Refusal) matches(capability string, input json.RawMessage) bool {
	if capability != r.Capability {
		return false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(input, &fields) != nil {
		return false
	}
	raw, ok := fields[r.Field]
	if !ok {
		return false
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.EqualFold(strings.TrimSpace(text), r.Value)
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) != nil {
		return false
	}
	return compact.String() == r.Value
}

// NewServerRefusing is NewServer that refuses every call a rule matches: the handler fails, which the provider contract answers with
// 422 and no effect. Without rules it is NewServer.
func NewServerRefusing(rules []Refusal) *providerstub.Server {
	if len(rules) == 0 {
		return NewServer()
	}
	rules = slices.Clone(rules)
	return newServer(func(capability string, input json.RawMessage) error {
		for _, r := range rules {
			if r.matches(capability, input) {
				return fmt.Errorf("sandbox: %s refused by the test rule %s=%s", capability, r.Field, r.Value)
			}
		}
		return nil
	})
}
