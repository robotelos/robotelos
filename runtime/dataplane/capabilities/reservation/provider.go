// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package reservation adapts the remote provider contract of a capability that books something (a table, a taxi), used by
// the shared text and voice end-to-end scenarios.
package reservation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"

	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/internal/obs"
)

const (
	maxResponseBytes            = 1 << 20
	engineReservationCapability = capabilities.RestaurantReserve
)

// Provider implements the reservation capability using a remote HTTP provider.
// A stable key and unchanged input are required for every attempt.
type Provider struct {
	capability string
	baseURL    string
	client     *http.Client
	source     string
	// requests says that the other side may take a request and answer it later (TakingRequests).
	requests bool
}

var (
	_ engine.Provider        = (*Provider)(nil)
	_ engine.OutcomeProvider = (*Provider)(nil)
	_ engine.Sourced         = (*Provider)(nil)
)

// New creates the reservation provider of the table: NewFor with restaurant.reserve.
func New(endpoint string, client *http.Client) (*Provider, error) {
	return NewFor(engineReservationCapability, endpoint, client)
}

// NewFor creates a provider of the remote contract for one capability that books something (a table, a taxi): a stable key, the input, and a
// receipt that binds both. The endpoint is the remote server root; client defaults to http.DefaultClient. The provider checks every call
// against the capability it was made for.
func NewFor(capability, endpoint string, client *http.Client) (*Provider, error) {
	if strings.TrimSpace(capability) == "" || strings.ContainsAny(capability, "/ ") {
		return nil, errors.New("reservation provider: a capability id is required")
	}
	parsed, err := url.Parse(strings.TrimRight(endpoint, "/"))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("reservation provider: endpoint must be an absolute HTTP URL without query or fragment")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, errors.New("reservation provider: endpoint scheme must be http or https")
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &Provider{
		capability: capability, baseURL: strings.TrimRight(endpoint, "/"), client: client,
		source: strings.ToLower(parsed.Host) + parsed.EscapedPath(),
	}, nil
}

// TakingRequests returns the provider for another side that may take a booking and answer it later (ADR 0061): a result "requested" with the
// reservation is then an outcome. For any other provider such an answer stays unknown.
func (p *Provider) TakingRequests() *Provider {
	q := *p
	q.requests = true
	return &q
}

// Source implements engine.Sourced: the host and the path of the remote server, without the scheme and without a login that the address
// may hold. The capabilities served by one address share it, so a booking and its cancel are of one source. At another address the same
// provider is another source: its earlier bookings stay things of the old one.
func (p *Provider) Source() string { return p.source }

type receipt struct {
	Capability     string          `json:"capability"`
	IdempotencyKey string          `json:"idempotency_key"`
	InputDigest    string          `json:"input_digest"`
	Result         json.RawMessage `json:"result"`
}

// conversationHeader tells the other side which conversation a call belongs to (the provider simulator records it).
const conversationHeader = "X-Robotelos-Conversation"

func (p *Provider) Invoke(ctx context.Context, call engine.Call) (json.RawMessage, error) {
	if err := p.validateCall(call); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/v1/operations/"+p.capability, bytes.NewReader(call.Input))
	if err != nil {
		return nil, fmt.Errorf("reservation provider: build request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", call.IdempotencyKey)
	// Who caused the call: the conversation and the trace, so that an effect can be traced back and told from the effects of other runs.
	if call.ConversationID != "" {
		request.Header.Set(conversationHeader, call.ConversationID)
	}
	if traceparent := obs.TraceparentOf(ctx); traceparent != "" {
		request.Header.Set("Traceparent", traceparent)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("reservation provider: dispatch: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusUnprocessableEntity {
		return nil, fmt.Errorf("reservation provider: %w", engine.ErrRefused)
	}
	if response.StatusCode != http.StatusCreated && response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reservation provider: dispatch returned HTTP %d", response.StatusCode)
	}
	var got receipt
	if err := decodeReceipt(response.Body, &got); err != nil {
		return nil, fmt.Errorf("reservation provider: invalid dispatch receipt: %w", err)
	}
	if err := p.bindReceipt(got, call); err != nil {
		return nil, err
	}
	if !p.valid(got.Result) {
		return nil, errors.New("reservation provider: receipt has no confirmed reservation reference")
	}
	return got.Result, nil
}

// InvokeOutcome preserves the provider receipt's semantic outcome separately
// from the transport result. A decoded and bound receipt remains APPLIED even
// if the caller also observes a transport error after receiving it.
func (p *Provider) InvokeOutcome(ctx context.Context, call engine.Call) (engine.ProviderOutcome, error) {
	result, err := p.Invoke(ctx, call)
	if err != nil {
		if errors.Is(err, engine.ErrRefused) {
			return engine.ProviderOutcome{Status: engine.OutcomeNotApplied, Reason: "provider refused the reservation before creating an effect"}, nil
		}
		return engine.ProviderOutcome{Status: engine.OutcomeUnknown, Reason: err.Error()}, err
	}
	return appliedOutcome(result)
}

func (p *Provider) Lookup(ctx context.Context, call engine.Call) (json.RawMessage, bool, error) {
	if err := p.validateCall(call); err != nil {
		return nil, false, err
	}
	endpoint := p.baseURL + "/v1/operations/" + p.capability + "/" + url.PathEscape(call.IdempotencyKey)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return nil, false, fmt.Errorf("reservation provider: build lookup: %w", err)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return nil, false, fmt.Errorf("reservation provider: lookup: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusNotFound {
		return nil, false, nil
	}
	if response.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("reservation provider: lookup returned HTTP %d", response.StatusCode)
	}
	var got receipt
	if err := decodeReceipt(response.Body, &got); err != nil {
		return nil, false, fmt.Errorf("reservation provider: invalid lookup receipt: %w", err)
	}
	if err := p.bindReceipt(got, call); err != nil {
		return nil, false, err
	}
	if !p.valid(got.Result) {
		return nil, false, errors.New("reservation provider: lookup has no confirmed reservation reference")
	}
	return got.Result, true, nil
}

// LookupOutcome only reports an outcome when the provider returned a receipt.
// A missing receipt is not proof of non-application.
func (p *Provider) LookupOutcome(ctx context.Context, call engine.Call) (engine.ProviderOutcome, bool, error) {
	result, found, err := p.Lookup(ctx, call)
	if err != nil || !found {
		if err != nil {
			return engine.ProviderOutcome{Status: engine.OutcomeUnknown, Reason: err.Error()}, found, err
		}
		return engine.ProviderOutcome{}, false, nil
	}
	outcome, err := appliedOutcome(result)
	return outcome, true, err
}

func appliedOutcome(result json.RawMessage) (engine.ProviderOutcome, error) {
	var decoded struct {
		ReservationID string `json:"reservation_id"`
	}
	if err := json.Unmarshal(result, &decoded); err != nil || strings.TrimSpace(decoded.ReservationID) == "" {
		return engine.ProviderOutcome{Status: engine.OutcomeUnknown, Reason: "reservation receipt has no usable effect reference"}, errors.New("reservation provider: receipt has no usable effect reference")
	}
	return engine.ProviderOutcome{
		Status: engine.OutcomeApplied, Result: result, EvidenceReference: decoded.ReservationID,
	}, nil
}

func (p *Provider) validateCall(call engine.Call) error {
	if call.Capability != p.capability || call.IdempotencyKey == "" || !json.Valid(call.Input) {
		return fmt.Errorf("reservation provider: call needs %s, a stable key, and valid JSON input", p.capability)
	}
	return nil
}

func (p *Provider) bindReceipt(got receipt, call engine.Call) error {
	if got.Capability != p.capability || got.IdempotencyKey != call.IdempotencyKey || got.InputDigest != inputDigest(call.Input) {
		return errors.New("reservation provider: receipt does not match capability, key, and input")
	}
	return nil
}

// validResult is validResultFor a booking.
func validResult(raw json.RawMessage) bool { return validResultFor(engineReservationCapability, raw) }

// validResultFor says whether a result shows what the capability promises: a booking is confirmed, a cancel is cancelled, a reading of a
// booking says one of the ways it can stand, and all name the reservation.
func validResultFor(capability string, raw json.RawMessage) bool {
	switch capability {
	case capabilities.RestaurantCancel, capabilities.TaxiCancel:
		return standsAs(raw, "cancelled")
	case capabilities.RestaurantStatus:
		return standsAs(raw, "requested", "confirmed", "declined", "cancelled", "cancel_requested")
	}
	return standsAs(raw, "confirmed")
}

// valid is validResultFor, and takes a request as an outcome where the other side takes requests.
func (p *Provider) valid(raw json.RawMessage) bool {
	if validResultFor(p.capability, raw) {
		return true
	}
	// A booking is taken as "requested", a cancel as "cancel_requested": the reading of a booking says either.
	taken := "requested"
	if p.capability == capabilities.RestaurantCancel || p.capability == capabilities.TaxiCancel {
		taken = "cancel_requested"
	}
	return p.requests && standsAs(raw, taken)
}

// standsAs says whether the result names a reservation and one of the statuses.
func standsAs(raw json.RawMessage, statuses ...string) bool {
	var result struct {
		Status        string `json:"status"`
		ReservationID string `json:"reservation_id"`
	}
	return json.Unmarshal(raw, &result) == nil && slices.Contains(statuses, result.Status) && strings.TrimSpace(result.ReservationID) != ""
}

func decodeReceipt(reader io.Reader, into *receipt) error {
	data, err := io.ReadAll(io.LimitReader(reader, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read the response: %w", err)
	}
	if len(data) > maxResponseBytes {
		return errors.New("response exceeds size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(into); err != nil {
		return fmt.Errorf("decode the response: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("response contains trailing data")
	}
	return nil
}

func inputDigest(raw json.RawMessage) string {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return ""
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:])
}
