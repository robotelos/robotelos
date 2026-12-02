// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package personas loads persona files and applies their speech effects to what a test user says (DESIGN-PERSONAS-AND-MODEL-USER.md,
// section 2). A persona file has the shape of the control plane's PersonaSpec. The package holds no word of any language.
package personas

import (
	"fmt"
	"io"
	"os"

	"buf.build/go/protovalidate"
	"google.golang.org/protobuf/encoding/protojson"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// MaxBytes is the largest persona file that is read.
const MaxBytes = 1 << 20

// Load reads the persona file at path, with the rules of Read.
func Load(path string) (*controlplanev1.PersonaSpec, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open persona: %w", err)
	}
	defer func() { _ = f.Close() }()
	spec, err := Read(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return spec, nil
}

// Read reads a PersonaSpec in JSON with the proto or the JSON names. It refuses a key the proto does not have, a value outside
// the proto's constraints and more than MaxBytes.
func Read(r io.Reader) (*controlplanev1.PersonaSpec, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read persona: %w", err)
	}
	if len(raw) > MaxBytes {
		return nil, fmt.Errorf("persona is larger than %d bytes", MaxBytes)
	}
	spec := &controlplanev1.PersonaSpec{}
	if err := protojson.Unmarshal(raw, spec); err != nil {
		return nil, fmt.Errorf("not a PersonaSpec in JSON: %w", err)
	}
	if err := protovalidate.Validate(spec); err != nil {
		return nil, fmt.Errorf("invalid persona: %w", err)
	}
	return spec, nil
}
