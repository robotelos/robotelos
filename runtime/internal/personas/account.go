// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package personas

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"buf.build/go/protovalidate"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// FromAccount is the PersonaSpec a run plays for a persona stored in an account. It keeps the fields a persona file has and drops what the
// store adds (id, owner, version, timestamps). The scope is cleared: it says who may read the persona, not how it speaks, and the digest
// of a run must not depend on it. An empty speech block is none. The result is checked like a file.
func FromAccount(p *controlplanev1.Persona) (*controlplanev1.PersonaSpec, error) {
	if p == nil {
		return nil, errors.New("no persona")
	}
	spec := &controlplanev1.PersonaSpec{
		Name: p.GetName(), Description: p.GetDescription(), Language: p.GetLanguage(), Tone: p.GetTone(),
		KnowledgeLevel: p.GetKnowledgeLevel(), EmotionalState: p.GetEmotionalState(),
		BehaviorModifiers: append([]string(nil), p.GetBehaviorModifiers()...),
		TtsVoice:          p.GetTtsVoice(), SpokenLanguage: p.GetSpokenLanguage(), Traits: append([]string(nil), p.GetTraits()...),
	}
	if s := p.GetSpeech(); s != nil && proto.Size(s) > 0 {
		spec.Speech = proto.Clone(s).(*controlplanev1.PersonaSpeech) //nolint:forcetypeassert // Clone of a PersonaSpeech
	}
	if err := protovalidate.Validate(spec); err != nil {
		return nil, fmt.Errorf("invalid persona: %w", err)
	}
	return spec, nil
}

// Snapshot is the compact JSON of a persona, which a job keeps so that a resume plays the same persona without the account. The field
// order is that of the proto and the output has no space, so one persona has one snapshot.
func Snapshot(spec *controlplanev1.PersonaSpec) (json.RawMessage, error) {
	raw, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("encode the persona: %w", err)
	}
	var out bytes.Buffer
	if err := json.Compact(&out, raw); err != nil {
		return nil, fmt.Errorf("encode the persona: %w", err)
	}
	return out.Bytes(), nil
}

// FromSnapshot reads a snapshot with the rules of Read.
func FromSnapshot(raw []byte) (*controlplanev1.PersonaSpec, error) {
	return Read(bytes.NewReader(raw))
}
