// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package configprovider

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/robotelos/robotelos/fleet"
	"github.com/robotelos/robotelos/runtime/internal/domain/capabilitycontract"
)

// ErrCapabilityPin means a release holds a capability pin this runtime cannot use. The release is refused as a whole: a
// capability that silently went missing would let the agent run without something its owner released it with.
var ErrCapabilityPin = errors.New("the release holds a capability pin that cannot be used")

// Capability is the frozen mapping of one capability of the product catalog to a tool of the release (ADR 0058 decision 1),
// as the compiler wrote it. Nothing of it is read from a server.
type Capability struct {
	Capability      string            `json:"capability"`
	ContractVersion string            `json:"contractVersion"`
	ServerID        string            `json:"server"`
	Tool            string            `json:"tool"`
	ToolVersionID   string            `json:"toolVersionId"`
	Access          string            `json:"access"`
	ReadOnlyHint    bool              `json:"readOnlyHint"`
	Input           map[string]string `json:"input"`
	Output          map[string]string `json:"output"`
}

// capabilitiesOf reads the capability pins of a release strictly: no unknown field, every pin of a contract this runtime
// has, in the version it has, with a mapping the contract accepts, each capability once, and only in a release whose schema
// and strategy carry capabilities. The error names the position and the rule, never a value of the release.
func capabilitiesOf(schemaVersion int, strategy string, raw json.RawMessage) ([]Capability, error) {
	if len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		if schemaVersion == fleet.CapabilitySchemaVersion {
			return nil, fmt.Errorf("%w: a release of this schema names at least one", ErrCapabilityPin)
		}
		return nil, nil
	}
	if schemaVersion != fleet.CapabilitySchemaVersion || strategy != "goal_task" {
		return nil, fmt.Errorf("%w: capabilities are of another schema or strategy", ErrCapabilityPin)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var pins []Capability
	if err := dec.Decode(&pins); err != nil {
		return nil, fmt.Errorf("%w: the list cannot be read", ErrCapabilityPin)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: data after the list", ErrCapabilityPin)
	}
	if len(pins) == 0 {
		return nil, fmt.Errorf("%w: a release of this schema names at least one", ErrCapabilityPin)
	}
	seen := map[string]bool{}
	for i, p := range pins {
		contract, ok := capabilitycontract.Lookup(p.Capability)
		switch {
		case !ok:
			return nil, fmt.Errorf("%w: capabilities[%d] is of no contract of this runtime", ErrCapabilityPin, i)
		case seen[p.Capability]:
			return nil, fmt.Errorf("%w: capabilities[%d] names a capability twice", ErrCapabilityPin, i)
		case p.ContractVersion != contract.Version:
			return nil, fmt.Errorf("%w: capabilities[%d] is of another version of the contract", ErrCapabilityPin, i)
		case p.ServerID == "" || p.Tool == "" || p.ToolVersionID == "":
			return nil, fmt.Errorf("%w: capabilities[%d] names no server, tool or tool version", ErrCapabilityPin, i)
		case p.Access != string(capabilitycontract.Read) && p.Access != string(capabilitycontract.Write):
			return nil, fmt.Errorf("%w: capabilities[%d] declares no known access", ErrCapabilityPin, i)
		}
		if err := contract.CheckMapping(p.Input, p.Output); err != nil {
			return nil, fmt.Errorf("%w: capabilities[%d] has a mapping the contract refuses", ErrCapabilityPin, i)
		}
		seen[p.Capability] = true
	}
	return pins, nil
}
