// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package metering_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/metering"
)

func TestAnAccountIsOneCustomerWithOneSubjectOfTheSameKey(t *testing.T) {
	if got := metering.SubjectKey("a1"); got != "acct:a1" {
		t.Fatalf("SubjectKey = %q", got)
	}
	if metering.CustomerKey("a1") != metering.SubjectKey("a1") {
		t.Fatal("a customer owns exactly one subject, so the keys are the same")
	}
}

func TestErrorfWrapsTheKindAndKeepsTheText(t *testing.T) {
	err := metering.Errorf(metering.ErrConflict, "the plan is at version %d", 3)
	if !errors.Is(err, metering.ErrConflict) || errors.Is(err, metering.ErrNotFound) {
		t.Fatalf("kind lost: %v", err)
	}
	if !strings.Contains(err.Error(), "the plan is at version 3") {
		t.Fatalf("text lost: %v", err)
	}
}

func TestEveryKindIsDistinct(t *testing.T) {
	kinds := []error{metering.ErrNotFound, metering.ErrInvalid, metering.ErrConflict, metering.ErrFailedPrecondition, metering.ErrUnavailable, metering.ErrRejected, metering.ErrManagedByPlan}
	for i, a := range kinds {
		for j, b := range kinds {
			if (i == j) != errors.Is(a, b) {
				t.Errorf("kinds %d and %d: errors.Is = %v", i, j, errors.Is(a, b))
			}
		}
	}
}

func TestValidKey(t *testing.T) {
	for key, want := range map[string]bool{
		"pro": true, "team_2": true, "a-b": true, "0day": true, strings.Repeat("a", 63): true,
		"": false, "Pro": false, "-pro": false, "_pro": false, "pro!": false, "pro key": false, strings.Repeat("a", 64): false,
	} {
		if got := metering.ValidKey(key); got != want {
			t.Errorf("ValidKey(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestAPlanIsValidatedBeforeAnythingIsSent(t *testing.T) {
	ok := metering.Plan{Key: "pro", Name: "Pro", Currency: "EUR", BaseFee: "49.90", IncludedCredits: 100, CreditPrice: "0.0002"}
	if err := ok.Validate(); err != nil {
		t.Fatalf("a valid plan = %v", err)
	}
	for name, mutate := range map[string]func(*metering.Plan){
		"no key":            func(p *metering.Plan) { p.Key = "" },
		"capital key":       func(p *metering.Plan) { p.Key = "Pro" },
		"no name":           func(p *metering.Plan) { p.Name = "" },
		"no currency":       func(p *metering.Plan) { p.Currency = "" },
		"lower currency":    func(p *metering.Plan) { p.Currency = "eur" },
		"long currency":     func(p *metering.Plan) { p.Currency = "EURO" },
		"negative credits":  func(p *metering.Plan) { p.IncludedCredits = -1 },
		"negative fee":      func(p *metering.Plan) { p.BaseFee = "-1" },
		"exponent fee":      func(p *metering.Plan) { p.BaseFee = "1e3" },
		"comma fee":         func(p *metering.Plan) { p.BaseFee = "49,90" },
		"too many decimals": func(p *metering.Plan) { p.CreditPrice = "0.12345678901" },
		"too many digits":   func(p *metering.Plan) { p.BaseFee = "1234567890123" },
	} {
		p := ok
		mutate(&p)
		if err := p.Validate(); !errors.Is(err, metering.ErrInvalid) {
			t.Errorf("%s: Validate = %v, want ErrInvalid", name, err)
		}
	}
	for _, empty := range []metering.Plan{{Key: "a", Name: "A", Currency: "EUR"}, {Key: "a", Name: "A", Currency: "EUR", BaseFee: "0", CreditPrice: "0"}} {
		if err := empty.Validate(); err != nil {
			t.Errorf("a free plan without a price per credit must be valid: %v", err)
		}
	}
}

func TestTheCreditMeterAndFeatureAgreeWithEachOther(t *testing.T) {
	if metering.CreditFeature.MeterSlug != metering.CreditMeter.Slug || metering.CreditFeature.Key != metering.FeatureCredits {
		t.Fatalf("feature %+v does not measure meter %+v", metering.CreditFeature, metering.CreditMeter)
	}
	if metering.CreditMeter.EventType != metering.EventType || metering.CreditMeter.ValueProperty != "$.credits" {
		t.Fatalf("meter = %+v", metering.CreditMeter)
	}
	for _, g := range []string{"provider", "model", "traffic_class", "status", "member", "agent", "environment", "fleet"} {
		if metering.CreditMeter.GroupBy[g] != "$."+g {
			t.Errorf("group by %q = %q", g, metering.CreditMeter.GroupBy[g])
		}
	}
}

func TestTheVoiceMeterAndFeatureAgreeWithEachOtherAndSumMinutes(t *testing.T) {
	if metering.VoiceFeature.MeterSlug != metering.VoiceMeter.Slug || metering.VoiceFeature.Key != metering.FeatureVoice {
		t.Fatalf("feature %+v does not measure meter %+v", metering.VoiceFeature, metering.VoiceMeter)
	}
	if metering.VoiceMeter.EventType != metering.EventTypeVoice || metering.VoiceMeter.ValueProperty != "$.minutes" {
		t.Fatalf("meter = %+v", metering.VoiceMeter)
	}
	if metering.EventTypeVoice == metering.EventType || metering.MeterVoice == metering.MeterCredit {
		t.Fatal("a voice call must not share the event type or the meter of a model call")
	}
}

func TestAnEventIsAModelCallUnlessItSaysOtherwise(t *testing.T) {
	if got := (metering.Event{}).CloudEventType(); got != metering.EventType {
		t.Errorf("an event without a type is %q, want the model call", got)
	}
	if got := (metering.Event{Type: metering.EventTypeVoice}).CloudEventType(); got != metering.EventTypeVoice {
		t.Errorf("a voice event is %q", got)
	}
}
