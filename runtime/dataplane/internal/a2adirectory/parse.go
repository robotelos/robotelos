// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package a2adirectory answers the question of the A2A binding, which agents of an account are
// public, from the data plane's own release store. It reads only the data database: the compiled
// release carries everything a card shows (ADR 0043), and no control plane database is asked.
package a2adirectory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/robotelos/robotelos/runtime/dataplane/internal/a2abinding"
)

// shortDigest is how many hex digits of the release digest make the card's version.
const shortDigest = 12

type releaseDoc struct {
	Agent struct {
		Name        string `json:"name"`
		Visibility  string `json:"visibility"`
		Description string `json:"description"`
	} `json:"agent"`
	Instructions struct {
		Prompt *struct {
			Args   []json.RawMessage `json:"args"`
			Output *struct {
				Mode       string          `json:"mode"`
				Strict     bool            `json:"strict"`
				Schema     json.RawMessage `json:"schema"`
				EnumValues []string        `json:"enumValues"`
			} `json:"output"`
		} `json:"prompt"`
	} `json:"instructions"`
}

// Parse reads the card data out of a compiled release. The digest is checked first, so what is
// returned is what the digest names. A release that is not public is ErrAgentNotFound: the caller
// must not be able to tell it from one that does not exist. The template text is never read.
func Parse(artifact, digest string) (a2abinding.Agent, error) {
	sum := sha256.Sum256([]byte(artifact))
	if digest != "sha256:"+hex.EncodeToString(sum[:]) {
		return a2abinding.Agent{}, errors.New("a2adirectory: the release artifact does not match its digest")
	}
	var d releaseDoc
	if err := json.Unmarshal([]byte(artifact), &d); err != nil {
		return a2abinding.Agent{}, fmt.Errorf("a2adirectory: read the release: %w", err)
	}
	if d.Agent.Visibility != "public" || d.Agent.Name == "" {
		return a2abinding.Agent{}, a2abinding.ErrAgentNotFound
	}
	out := a2abinding.Agent{
		Name: d.Agent.Name, Description: d.Agent.Description,
		Version: digest[:len("sha256:")+shortDigest],
		Output:  a2abinding.Output{Mode: a2abinding.OutputText},
	}
	p := d.Instructions.Prompt
	if p == nil {
		return out, nil
	}
	for _, raw := range p.Args {
		var a struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Required    bool   `json:"required"`
		}
		if json.Unmarshal(raw, &a) != nil || a.Name == "" {
			continue // an entry that is not an argument is not shown
		}
		out.Args = append(out.Args, a2abinding.Arg{Name: a.Name, Description: a.Description, Required: a.Required})
	}
	if o := p.Output; o != nil && o.Mode != "" {
		mode := a2abinding.OutputMode(o.Mode)
		switch mode {
		case a2abinding.OutputText, a2abinding.OutputObject, a2abinding.OutputArray, a2abinding.OutputEnum:
		default:
			return a2abinding.Agent{}, fmt.Errorf("a2adirectory: unknown output mode %q", o.Mode)
		}
		out.Output = a2abinding.Output{Mode: mode, Strict: o.Strict, Schema: o.Schema, EnumValues: o.EnumValues}
	}
	return out, nil
}
