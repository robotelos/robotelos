// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleets

import (
	"encoding/json"
	"strings"
	"testing"
)

func spec(profile string, lo, hi int) PoolSpec {
	return PoolSpec{Name: "shared", Profile: json.RawMessage(profile), ReplicasMin: lo, ReplicasMax: hi}
}

func TestPoolDigestIsContentNotFormatting(t *testing.T) {
	a := spec(`{"image":"x","cpu":"1"}`, 1, 3)
	b := spec("{ \"cpu\": \"1\",\n \"image\": \"x\" }", 1, 3)
	if a.digest() != b.digest() {
		t.Fatal("the digest depends on key order or whitespace")
	}
	for name, other := range map[string]PoolSpec{
		"profile": spec(`{"image":"y","cpu":"1"}`, 1, 3), "min": spec(`{"image":"x","cpu":"1"}`, 2, 3), "max": spec(`{"image":"x","cpu":"1"}`, 1, 4),
		"placement": {Name: "shared", Profile: a.Profile, ReplicasMin: 1, ReplicasMax: 3, Placement: json.RawMessage(`{"zone":"a"}`)},
	} {
		if other.digest() == a.digest() {
			t.Errorf("a change of %s did not change the digest", name)
		}
	}
	if !strings.HasPrefix(a.digest(), "sha256:") {
		t.Fatalf("digest = %q", a.digest())
	}
}

func TestPoolSpecValidation(t *testing.T) {
	if err := spec(`{"image":"x"}`, 0, 0).validate(); err != nil {
		t.Fatalf("a pool that scales to zero: %v", err)
	}
	for name, s := range map[string]PoolSpec{
		"empty name": {Profile: json.RawMessage(`{"a":1}`)}, "uppercase": {Name: "Shared", Profile: json.RawMessage(`{"a":1}`)},
		"too long": {Name: strings.Repeat("a", 64), Profile: json.RawMessage(`{"a":1}`)}, "empty profile": spec(`{}`, 1, 1), "array profile": spec(`[1]`, 1, 1),
		"not json": spec(`x`, 1, 1), "max below min": spec(`{"a":1}`, 3, 1), "too many replicas": spec(`{"a":1}`, 1, 1001), "negative": spec(`{"a":1}`, -1, 1),
		"bad placement": {Name: "p", Profile: json.RawMessage(`{"a":1}`), ReplicasMin: 1, ReplicasMax: 1, Placement: json.RawMessage(`[1]`)},
	} {
		if err := s.validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestNewTokenIsRandomAndHashed(t *testing.T) {
	a, ha, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _, _ := newToken()
	if a == b || !strings.HasPrefix(a, "mfl_") || len(a) != len("mfl_")+64 || len(ha) != 64 || strings.Contains(ha, a) {
		t.Fatalf("token %q hash %q", a, ha)
	}
	if _, err := New(nil, nil); err == nil {
		t.Fatal("missing dependencies were accepted")
	}
}
