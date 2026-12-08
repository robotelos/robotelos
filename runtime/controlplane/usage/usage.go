// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package usage is the control plane's side of tenant usage (ADR 0041). It forwards the usage rows that the fleets reported to a
// meter that follows OpenMeter's data model, keeps one customer and one entitlement per account, and answers what an account has
// used of its allowance. Only the control plane talks to the meter: the data plane never does, and the meter has no tenant
// isolation of its own, so every read here checks the caller's account first.
//
// The types here are Robotelos's own. The meter's wire types live in the openmeter package and nowhere else.
package usage

import "github.com/robotelos/robotelos/metering"

// The words of the metering service are defined in the public SDK, package metering. They are repeated here as aliases so that the
// control plane's own code reads as it did; they are the same types, values and errors.
const (
	EventType      = metering.EventType
	EventSource    = metering.EventSource
	MeterCredit    = metering.MeterCredit
	FeatureCredits = metering.FeatureCredits
	EventTypeVoice = metering.EventTypeVoice
	MeterVoice     = metering.MeterVoice
	FeatureVoice   = metering.FeatureVoice
)

type (
	Event      = metering.Event
	MeterDef   = metering.MeterDef
	FeatureDef = metering.FeatureDef
	Value      = metering.Value
	Slice      = metering.Slice
	Grant      = metering.Grant
	GrantInfo  = metering.GrantInfo
	Meter      = metering.Meter
)

var (
	ErrNotFound      = metering.ErrNotFound
	ErrRejected      = metering.ErrRejected
	ErrUnavailable   = metering.ErrUnavailable
	ErrManagedByPlan = metering.ErrManagedByPlan

	CreditMeter   = metering.CreditMeter
	CreditFeature = metering.CreditFeature
	VoiceMeter    = metering.VoiceMeter
	VoiceFeature  = metering.VoiceFeature
)

// SubjectKey and CustomerKey are the keys of an account's subject and customer.
func SubjectKey(accountID string) string { return metering.SubjectKey(accountID) }

// CustomerKey is the customer of an account in the meter.
func CustomerKey(accountID string) string { return metering.CustomerKey(accountID) }
