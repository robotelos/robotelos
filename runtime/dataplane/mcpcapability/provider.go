// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcpcapability carries out a product capability with one MCP tool that a release pins (ADR 0058,
// robotelos/robotelos#954). Today that is calendar.busy: the provider turns the planner's time into the from and to of the
// tool, sends only the fields the owner mapped, and reads only the structured content of the answer. It holds no credential
// and sends nothing of the person's but what the pin maps.
//
// Every error text is fixed: no text of the server, no content of its answer and no part of the input is in an error. Only the
// sentinels of this package and of package engine, and the errors of a context, can be matched with errors.Is.
package mcpcapability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/mcpconn"
	"github.com/robotelos/robotelos/runtime/internal/domain/capabilitycontract"
	"github.com/robotelos/robotelos/runtime/internal/mcpclient"
)

// ErrUnreadable means the tool answered, and the answer is not one the contract can use. The call was sent, so the outcome of
// a capability with an effect would be unknown; it is never a refusal.
var ErrUnreadable = engine.ErrUnreadable

// Pin is what a release freezes about the tool that carries a capability out.
type Pin struct {
	Capability      string
	ContractVersion string
	Tool            string
	// Input and Output map the fields of the contract to the fields of the tool.
	Input  map[string]string
	Output map[string]string
	// Access is what the owner declared the tool does; ReadOnlyHint is what the server said.
	Access       string
	ReadOnlyHint bool
}

// Caller performs one call of a tool. *mcpconn.Runner is one.
type Caller interface {
	CallTool(ctx context.Context, key mcpconn.Key, tool string, arguments map[string]any, idempotencyKey string) (mcpclient.CallResult, error)
}

// localDateTime is the form of the input on, as in package research.
const localDateTime = "2006-01-02T15:04:05"

// Provider is the engine.Provider of calendar.busy over a pinned tool.
type Provider struct {
	pin    Pin
	key    mcpconn.Key
	zone   *time.Location
	caller Caller
}

var _ engine.Provider = (*Provider)(nil)

// New builds the provider. It refuses a pin that does not fit the contract, a tool that is not declared and stated as one that
// only reads, and an incomplete key.
func New(pin Pin, key mcpconn.Key, zone *time.Location, caller Caller) (*Provider, error) {
	contract, ok := capabilitycontract.Lookup(pin.Capability)
	switch {
	case !ok || pin.Capability != capabilities.CalendarBusy:
		return nil, errors.New("mcpcapability: the capability is not one a tool carries out")
	case pin.ContractVersion != contract.Version:
		return nil, errors.New("mcpcapability: the pin is of another version of the contract")
	case pin.Tool == "":
		return nil, errors.New("mcpcapability: the pin names no tool")
	case contract.Kind != capabilitycontract.Read || pin.Access != string(capabilitycontract.Read):
		return nil, errors.New("mcpcapability: a read capability needs a tool declared as read")
	case !pin.ReadOnlyHint:
		return nil, errors.New("mcpcapability: the server does not say that the tool only reads")
	case zone == nil || caller == nil:
		return nil, errors.New("mcpcapability: a time zone and a caller are required")
	}
	if err := contract.CheckMapping(pin.Input, pin.Output); err != nil {
		return nil, fmt.Errorf("mcpcapability: the mappings do not fit the contract: %w", err)
	}
	if err := key.Validate(); err != nil {
		return nil, errors.New("mcpcapability: the key of the connection is incomplete")
	}
	return &Provider{pin: pin, key: key, zone: zone, caller: caller}, nil
}

func refused(text string) error {
	return fmt.Errorf("mcpcapability: %s: %w", text, engine.ErrRefused)
}

// failed is an error of fixed text. Only the errors of the context of the call are kept from err.
func failed(text string, err error, also ...error) error {
	sentinels := also
	for _, s := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, s) {
			sentinels = append(sentinels, s)
		}
	}
	if len(sentinels) == 0 {
		return fmt.Errorf("mcpcapability: %s", text)
	}
	return fmt.Errorf("mcpcapability: %s: %w", text, errors.Join(sentinels...))
}

// Invoke implements engine.Provider. It reads the whole day of the time it is given.
func (p *Provider) Invoke(ctx context.Context, c engine.Call) (json.RawMessage, error) {
	switch {
	case c.Capability != p.pin.Capability:
		return nil, refused("the call is of another capability")
	case c.AccountID == "" || c.AccountID != p.key.AccountID:
		return nil, refused("the call is of another account")
	case c.Subject == "":
		// The connection carries no end user identity yet, so the capability must not be wired or offered until it
		// does (ADR 0060, proposed, robotelos/robotelos#942). This only refuses a call that names no person.
		return nil, refused("the call names no person")
	}
	var in struct {
		On string `json:"on"`
	}
	if err := json.Unmarshal(c.Input, &in); err != nil {
		return nil, refused("the input cannot be read")
	}
	on, err := time.ParseInLocation(localDateTime, in.On, p.zone)
	if err != nil {
		return nil, refused("the time of the day to read cannot be read")
	}
	from := time.Date(on.Year(), on.Month(), on.Day(), 0, 0, 0, 0, p.zone)
	to := from.AddDate(0, 0, 1)
	arguments := map[string]any{p.pin.Input["from"]: from.Format(time.RFC3339), p.pin.Input["to"]: to.Format(time.RFC3339)}
	result, err := p.caller.CallTool(ctx, p.key, p.pin.Tool, arguments, mcpconn.WireKey(c.AccountID, c.IdempotencyKey))
	if err != nil {
		if errors.Is(err, mcpconn.ErrNotSent) {
			return nil, failed("the call of the tool was not sent", err, engine.ErrNotSent)
		}
		return nil, failed("the call of the tool failed and its outcome is not known", err)
	}
	spans, err := p.readBusy(result)
	if err != nil {
		return nil, err
	}
	day := capabilities.BusyOfTheDay(spans, from, to)
	busy := make([]map[string]string, 0, len(day))
	for _, s := range day {
		busy = append(busy, map[string]string{"start": s.Start.In(p.zone).Format(time.RFC3339), "end": s.End.In(p.zone).Format(time.RFC3339)})
	}
	out, err := json.Marshal(map[string]any{"busy": busy, "day": from.Format(time.DateOnly)})
	if err != nil {
		return nil, failed("the answer cannot be encoded", err, ErrUnreadable)
	}
	return out, nil
}

// readBusy reads the structured content of the answer, and nothing else of it.
func (p *Provider) readBusy(result mcpclient.CallResult) ([]capabilities.BusySpan, error) {
	unreadable := func(text string) error { return fmt.Errorf("mcpcapability: %s: %w", text, ErrUnreadable) }
	if result.IsError {
		return nil, unreadable("the tool answered with an error")
	}
	root, ok := result.Structured.(map[string]any)
	if !ok {
		return nil, unreadable("the answer has no structured content")
	}
	list, ok := fieldAt(root, p.pin.Output["busy"]).([]any)
	if !ok {
		return nil, unreadable("the busy times are not a list")
	}
	listPath := p.pin.Output["busy"] + "."
	startPath := p.pin.Output["busy.start"][len(listPath):]
	endPath := p.pin.Output["busy.end"][len(listPath):]
	spans := make([]capabilities.BusySpan, 0, len(list))
	for _, item := range list {
		element, ok := item.(map[string]any)
		if !ok {
			return nil, unreadable("a busy time is not an object")
		}
		start, ok1 := timeAt(element, startPath)
		end, ok2 := timeAt(element, endPath)
		if !ok1 || !ok2 || !end.After(start) {
			return nil, unreadable("a busy time cannot be read")
		}
		spans = append(spans, capabilities.BusySpan{Start: start, End: end})
	}
	return spans, nil
}

// CarriedByTool implements engine.ToolCarried.
func (p *Provider) CarriedByTool() {}

// Lookup implements engine.Provider: a read has no effect and no evidence to give.
func (p *Provider) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}
