// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpcapability

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpconn"
)

// Carrier is the engine.Provider of a capability that a pinned tool carries out, for every release. The engine hands it, with
// each call, the release of the run and the pin of the capability in it (engine.Call.Carried); the Carrier builds the Provider of
// that pin and that connection for this one call. It chooses nothing itself: no release, no server and no tool.
type Carrier struct {
	environment string
	zone        *time.Location
	caller      Caller
}

var (
	_ engine.Provider    = (*Carrier)(nil)
	_ engine.ToolCarried = (*Carrier)(nil)
)

// NewCarrier builds the carrier of one environment. zone is the person's: the day read is a day there.
func NewCarrier(environment string, zone *time.Location, caller Caller) (*Carrier, error) {
	if environment == "" || zone == nil || caller == nil {
		return nil, errors.New("mcpcapability: an environment, a time zone and a caller are required")
	}
	return &Carrier{environment: environment, zone: zone, caller: caller}, nil
}

// CarriedByTool implements engine.ToolCarried.
func (c *Carrier) CarriedByTool() {}

// Invoke implements engine.Provider. A call without a pin, or with a pin that does not fit the contract, is not sent.
func (c *Carrier) Invoke(ctx context.Context, call engine.Call) (json.RawMessage, error) {
	carried := call.Carried
	if carried == nil {
		return nil, failed("the call names no pin", nil, engine.ErrNotSent)
	}
	pin := Pin{
		Capability: carried.Pin.Capability, ContractVersion: carried.Pin.ContractVersion, Tool: carried.Pin.Tool,
		Input: carried.Pin.Input, Output: carried.Pin.Output, Access: carried.Pin.Access, ReadOnlyHint: carried.Pin.ReadOnlyHint,
	}
	key := mcpconn.Key{
		AccountID: call.AccountID, AgentID: carried.AgentID, Environment: c.environment, ReleaseDigest: carried.ReleaseDigest,
		ServerID: carried.Pin.ServerID, EffectiveRevision: carried.EffectiveRevision,
	}
	p, err := New(pin, key, c.zone, c.caller)
	if err != nil {
		// The text of New is fixed and names no value of the pin.
		return nil, failed("the pin of the release cannot be used", nil, engine.ErrNotSent)
	}
	return p.Invoke(ctx, call)
}

// Lookup implements engine.Provider: a read has no effect and no evidence to give.
func (c *Carrier) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}
