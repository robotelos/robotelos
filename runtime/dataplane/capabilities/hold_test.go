// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package capabilities_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/capabilities"
	"github.com/robotelos/robotelos/runtime/dataplane/engine"
	"github.com/robotelos/robotelos/runtime/dataplane/planning/taskplanner"
)

func holdCall(input string) engine.Call {
	return engine.Call{RunID: "run_1", OpKey: "c/x/hold", Capability: capabilities.TestHold, Input: json.RawMessage(input), IdempotencyKey: "run_1/c/x/hold", Attempt: 1}
}

// The product's catalog does not have the test capability: a person's request can never plan it.
// The test catalog adds it, and both are valid catalogs.
func TestTheHoldCapabilityIsOnlyInTheCatalogOfTests(t *testing.T) {
	if slices.Contains(capabilities.IDs(), capabilities.TestHold) {
		t.Error("the product catalog must not offer test.hold")
	}
	reg := capabilities.RegistryWithTest()
	def, ok := reg.Lookup(capabilities.TestHold)
	if !ok {
		t.Fatal("the test catalog offers test.hold")
	}
	if def.Kind != taskplanner.KindQuery || !def.RetrySafe {
		t.Errorf("it has no effect, so stopping it leaves nothing to settle: %+v", def)
	}
	if _, ok := reg.Lookup(capabilities.ReminderCreate); !ok {
		t.Error("the test catalog keeps the product's capabilities")
	}
}

func TestHoldWaitsForTheSecondsItIsGivenAndThenSaysDone(t *testing.T) {
	var waited time.Duration
	h := capabilities.Hold{Sleep: func(_ context.Context, d time.Duration) error { waited = d; return nil }}
	out, err := h.Invoke(context.Background(), holdCall(`{"seconds":7}`))
	if err != nil || string(out) != `{"status":"done"}` || waited != 7*time.Second {
		t.Errorf("%s %v waited %v", out, err, waited)
	}
}

func TestHoldEndsWhenItsCallIsEnded(t *testing.T) {
	h := capabilities.Hold{}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := h.Invoke(ctx, holdCall(`{"seconds":30}`))
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Errorf("a stopped call returns at once, with the reason: %v after %v", err, time.Since(start))
	}
}

func TestHoldRefusesWhatItWasNotAskedProperly(t *testing.T) {
	h := capabilities.Hold{Sleep: func(context.Context, time.Duration) error { t.Error("it must not wait"); return nil }}
	for name, in := range map[string]string{
		"no seconds": `{}`, "negative": `{"seconds":-1}`, "too long": `{"seconds":61}`, "not a number": `{"seconds":"x"}`, "not an object": `7`,
	} {
		if _, err := h.Invoke(context.Background(), holdCall(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestHoldKeepsNoRecordSoThereIsNoEvidenceToFind(t *testing.T) {
	if _, found, err := (capabilities.Hold{}).Lookup(context.Background(), holdCall(`{"seconds":1}`)); found || err != nil {
		t.Errorf("%v %v", found, err)
	}
}

func tripCall(capability, input string) engine.Call {
	return engine.Call{RunID: "run_1", OpKey: "c/x/trip", Capability: capability, Input: json.RawMessage(input), IdempotencyKey: "run_1/c/x/trip", Attempt: 1}
}

// The ride needs the person's yes and the walk does not, and both are for getting somewhere, so the
// planner may offer the walk as the other way when the ride is not wanted.
func TestTheRideNeedsAYesTheWalkDoesNotAndBothServeTransport(t *testing.T) {
	if slices.Contains(capabilities.IDs(), capabilities.TestRide) || slices.Contains(capabilities.IDs(), capabilities.TestWalk) {
		t.Error("the product catalog offers neither")
	}
	reg := capabilities.RegistryWithTest()
	ride, ok := reg.Lookup(capabilities.TestRide)
	if !ok {
		t.Fatal("the test catalog offers test.ride")
	}
	walk, ok := reg.Lookup(capabilities.TestWalk)
	if !ok {
		t.Fatal("the test catalog offers test.walk")
	}
	if !ride.RequiresApproval || walk.RequiresApproval {
		t.Errorf("only the ride waits for a yes: %v %v", ride.RequiresApproval, walk.RequiresApproval)
	}
	if !slices.Equal(ride.Serves, []string{"transport"}) || !slices.Equal(walk.Serves, []string{"transport"}) {
		t.Errorf("both serve transport: %v %v", ride.Serves, walk.Serves)
	}
	if ride.Kind != taskplanner.KindAction || walk.Kind != taskplanner.KindAction {
		t.Errorf("both are actions: %v %v", ride.Kind, walk.Kind)
	}
}

func TestTheRideAndTheWalkReportWhatTheyDid(t *testing.T) {
	for _, c := range []struct{ capability, want string }{
		{capabilities.TestRide, `{"status":"booked"}`},
		{capabilities.TestWalk, `{"status":"planned"}`},
	} {
		out, err := capabilities.Trip{}.Invoke(context.Background(), tripCall(c.capability, `{"to":"the station"}`))
		if err != nil || string(out) != c.want {
			t.Errorf("%s: %s %v", c.capability, out, err)
		}
	}
}

func TestATripWithoutADestinationOrOfAnUnknownKindIsRefused(t *testing.T) {
	for _, in := range []string{`{}`, `{"to":""}`, `not json`} {
		if _, err := (capabilities.Trip{}).Invoke(context.Background(), tripCall(capabilities.TestRide, in)); err == nil {
			t.Errorf("%s was accepted", in)
		}
	}
	if _, err := (capabilities.Trip{}).Invoke(context.Background(), tripCall("test.fly", `{"to":"x"}`)); err == nil {
		t.Error("a capability that is not a trip was accepted")
	}
	if _, found, err := (capabilities.Trip{}).Lookup(context.Background(), tripCall(capabilities.TestRide, `{"to":"x"}`)); found || err != nil {
		t.Error("there is no evidence to look up: nothing happened in the world")
	}
}

// The inspection names the capabilities it always counts. It may name the ones that exist for tests:
// a name is no secret, and the count of a ride that was never booked has to be there to be judged.
func TestTheInspectionCanNameEveryCapabilityIncludingTheOnesForTests(t *testing.T) {
	all := capabilities.IDsWithTest()
	for _, id := range append(capabilities.IDs(), capabilities.TestHold, capabilities.TestRide, capabilities.TestWalk) {
		if !slices.Contains(all, id) {
			t.Errorf("%s is missing", id)
		}
	}
	if !slices.IsSorted(all) {
		t.Errorf("not sorted: %v", all)
	}
}
