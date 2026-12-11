// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpmock

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// eventTools are the tools the base table of eventBase answers.
var eventTools = []string{"book_table", "lookup_booking", "reserve", "check_reservation"}

// eventBase is the base table of the event tests: book_table and lookup_booking answer with results, reserve and
// check_reservation lose their first answer.
func eventBase(t *testing.T) *MemoryFixtures {
	t.Helper()
	return fixtures(t, func(f *MemoryFixtures) error {
		for _, a := range []struct {
			tool, input string
			fixture     Fixture
		}{
			{"book_table", `{"party":2}`, Fixture{Behavior: Result, Text: "booked"}},
			{"book_table", `{"party":3}`, Fixture{Behavior: Result, Text: "booked for 3"}},
			{"lookup_booking", `{"id":1}`, Fixture{Behavior: Result, Text: "confirmed"}},
			{"reserve", `{"party":2}`, Fixture{Behavior: LostAnswer, Text: "reserved"}},
			{"check_reservation", `{"id":1}`, Fixture{Behavior: LostAnswer, Text: "held"}},
		} {
			if err := f.Add(a.tool, json.RawMessage(a.input), a.fixture); err != nil {
				return err
			}
		}
		return nil
	})
}

var cancelled = Fixture{Behavior: Result, Text: "cancelled"}

// eventServer serves the base table decorated with the events over /mcp of FixtureHandler.
func eventServer(t *testing.T, events ...Event) (*mcp.ClientSession, *EventFixtures, *Counts) {
	t.Helper()
	ef, err := NewEventFixtures(eventBase(t), events)
	if err != nil {
		t.Fatal(err)
	}
	handler, counts, err := FixtureHandler(ef, eventTools)
	if err != nil {
		t.Fatal(err)
	}
	return connect(t, handler), ef, counts
}

// answers asserts that a call of the tool with the input answers with the text and no error result.
func answers(t *testing.T, session *mcp.ClientSession, params *mcp.CallToolParams, want string) {
	t.Helper()
	res, err := session.CallTool(context.Background(), params)
	if err != nil {
		t.Fatalf("%s %v: %v", params.Name, params.Arguments, err)
	}
	if got := text(t, res); got != want || res.IsError {
		t.Fatalf("%s %v = %q (error %v), want %q", params.Name, params.Arguments, got, res.IsError, want)
	}
}

func call(tool string, args map[string]any) *mcp.CallToolParams {
	return &mcp.CallToolParams{Name: tool, Arguments: args}
}

var (
	party2 = map[string]any{"party": 2}
	party3 = map[string]any{"party": 3}
	id1    = map[string]any{"id": 1}
)

func TestEventFlipsTheSecondToolAfterTwoCallsOfTheFirst(t *testing.T) {
	session, _, _ := eventServer(t, Event{Name: "cancelled after 2 calls", Tool: "book_table", AfterCalls: 2, Flips: "lookup_booking", To: cancelled})

	// Before the trigger the second tool answers from the base table.
	answers(t, session, call("lookup_booking", id1), "confirmed")
	answers(t, session, call("book_table", party2), "booked")
	answers(t, session, call("lookup_booking", id1), "confirmed")
	answers(t, session, call("book_table", party3), "booked for 3")

	// The event is observable through the second tool and not through the first.
	answers(t, session, call("lookup_booking", id1), "cancelled")
	answers(t, session, call("book_table", party2), "booked")
	answers(t, session, call("book_table", party3), "booked for 3")
	// An input the base table does not know is still not found.
	res, err := session.CallTool(context.Background(), call("lookup_booking", map[string]any{"id": 9}))
	protocolError(t, res, err, "fixture_not_found")
}

func TestAdvanceFiresTheEventEarlyAndIsIdempotent(t *testing.T) {
	session, ef, _ := eventServer(t, Event{Name: "cancelled", Tool: "book_table", AfterCalls: 5, Flips: "lookup_booking", To: cancelled},
		Event{Name: "manual", Tool: "reserve", Flips: "check_reservation", To: Fixture{Behavior: Refusal}})
	answers(t, session, call("lookup_booking", id1), "confirmed")
	for range 2 {
		if err := ef.Advance("cancelled"); err != nil {
			t.Fatalf("Advance: %v", err)
		}
	}
	answers(t, session, call("lookup_booking", id1), "cancelled")
	answers(t, session, call("book_table", party2), "booked")

	// AfterCalls 0 fires only through Advance; the flip may be a refusal.
	if err := ef.Advance("manual"); err != nil {
		t.Fatalf("Advance: %v", err)
	}
	res, err := session.CallTool(context.Background(), keyed("check_reservation", id1, "k-1"))
	if err != nil {
		t.Fatal(err)
	}
	if !res.IsError || text(t, res) != RefusalText {
		t.Errorf("flipped refusal = %v %q, want an error result %q", res.IsError, text(t, res), RefusalText)
	}
}

func TestAdvanceRefusesAnUnknownEvent(t *testing.T) {
	_, ef, _ := eventServer(t, Event{Name: "cancelled", Tool: "book_table", AfterCalls: 1, Flips: "lookup_booking", To: cancelled})
	if err := ef.Advance("no such event"); err == nil || !strings.Contains(err.Error(), "unknown event") {
		t.Fatalf("Advance = %v, want an unknown event error", err)
	}
}

func TestEventWithAnInputCountsOnlyThatInput(t *testing.T) {
	session, _, _ := eventServer(t, Event{Name: "cancelled", Tool: "book_table", Input: json.RawMessage(`{ "party" : 3 }`), AfterCalls: 1, Flips: "lookup_booking", To: cancelled})
	answers(t, session, call("book_table", party2), "booked")
	answers(t, session, call("book_table", party2), "booked")
	answers(t, session, call("lookup_booking", id1), "confirmed")
	answers(t, session, call("book_table", party3), "booked for 3")
	answers(t, session, call("lookup_booking", id1), "cancelled")
}

func TestEventWithEmptyObjectInputMeansNoArguments(t *testing.T) {
	session, _, _ := eventServer(t, Event{Name: "cancelled", Tool: "book_table", Input: json.RawMessage(`{}`), AfterCalls: 1, Flips: "lookup_booking", To: cancelled})
	answers(t, session, call("book_table", party2), "booked")
	answers(t, session, call("lookup_booking", id1), "confirmed")
}

func TestReplayOfALostAnswerDoesNotCount(t *testing.T) {
	session, _, counts := eventServer(t, Event{Name: "cancelled", Tool: "reserve", AfterCalls: 2, Flips: "lookup_booking", To: cancelled})
	ctx := context.Background()
	res, err := session.CallTool(ctx, keyed("reserve", party2, "k-1"))
	lostError(t, res, err)
	answers(t, session, keyed("reserve", party2, "k-1"), "reserved")
	answers(t, session, keyed("reserve", party2, "k-1"), "reserved")
	answers(t, session, call("lookup_booking", id1), "confirmed")
	// A protocol error of the first tool does not count either.
	res, err = session.CallTool(ctx, call("reserve", party2))
	protocolError(t, res, err, "idempotency_key_missing")
	answers(t, session, call("lookup_booking", id1), "confirmed")

	res, err = session.CallTool(ctx, keyed("reserve", party2, "k-2"))
	lostError(t, res, err)
	answers(t, session, call("lookup_booking", id1), "cancelled")
	if got := counts.Effects("reserve"); got != 2 {
		t.Errorf("effects = %d, want 2", got)
	}
}

func TestConcurrentSameKeyCallsCountOnce(t *testing.T) {
	session, _, _ := eventServer(t, Event{Name: "cancelled", Tool: "reserve", AfterCalls: 2, Flips: "lookup_booking", To: cancelled})
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			_, err := session.CallTool(ctx, keyed("reserve", party2, "k-same"))
			var rpc *jsonrpc.Error
			if errors.As(err, &rpc) && rpc.Code == jsonrpc.CodeInvalidParams {
				t.Errorf("protocol error %v", err)
			}
		})
	}
	wg.Wait()
	answers(t, session, call("lookup_booking", id1), "confirmed")
	res, err := session.CallTool(ctx, keyed("reserve", party2, "k-other"))
	lostError(t, res, err)
	answers(t, session, call("lookup_booking", id1), "cancelled")
}

func TestStoredLostAnswerOfTheFlippedToolReplaysThePreFlipAnswer(t *testing.T) {
	session, ef, _ := eventServer(t, Event{Name: "cancelled", Tool: "book_table", AfterCalls: 1, Flips: "check_reservation", To: cancelled})
	res, err := session.CallTool(context.Background(), keyed("check_reservation", id1, "k-1"))
	lostError(t, res, err)
	if err := ef.Advance("cancelled"); err != nil {
		t.Fatal(err)
	}
	answers(t, session, keyed("check_reservation", id1, "k-1"), "held")
	answers(t, session, keyed("check_reservation", id1, "k-2"), "cancelled")
}

func TestAdvanceRacesWithCalls(t *testing.T) {
	session, ef, _ := eventServer(t, Event{Name: "cancelled", Tool: "book_table", AfterCalls: 3, Flips: "lookup_booking", To: cancelled})
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			switch i % 3 {
			case 0:
				if err := ef.Advance("cancelled"); err != nil {
					t.Errorf("Advance: %v", err)
				}
			case 1:
				res, err := session.CallTool(ctx, call("book_table", party2))
				if err != nil || res.IsError {
					t.Errorf("book_table: %v", err)
				}
			default:
				res, err := session.CallTool(ctx, call("lookup_booking", id1))
				if err != nil || res.IsError {
					t.Errorf("lookup_booking: %v", err)
				}
			}
		})
	}
	wg.Wait()
	answers(t, session, call("lookup_booking", id1), "cancelled")
	answers(t, session, call("book_table", party2), "booked")
}

func TestEventFixturesBindToOneHandler(t *testing.T) {
	ef, err := NewEventFixtures(eventBase(t), []Event{{Name: "cancelled", Tool: "book_table", AfterCalls: 1, Flips: "lookup_booking", To: cancelled}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ef.Match(context.Background(), Call{Tool: "lookup_booking", Input: json.RawMessage(`{"id":1}`)}); err == nil || !strings.Contains(err.Error(), "not bound") {
		t.Fatalf("unbound Match = %v, want a not bound error", err)
	}
	// Failed constructors do not use up the binding: a bad tool name, and an event tool that is not declared.
	if _, err := HandlerWith(ef, []string{"book_table", "echo"}); err == nil {
		t.Fatal("default tool name accepted")
	}
	if _, err := HandlerWith(ef, []string{"book_table"}); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Fatalf("undeclared flipped tool = %v, want not declared", err)
	}
	if _, err := HandlerWith(ef, []string{"lookup_booking"}); err == nil || !strings.Contains(err.Error(), "not declared") {
		t.Fatalf("undeclared event tool = %v, want not declared", err)
	}
	session := connect(t, mustHandler(t, ef, eventTools))
	if _, err := NewServerWith(ef, eventTools); err == nil || !strings.Contains(err.Error(), "already bound") {
		t.Fatalf("second binding = %v, want already bound", err)
	}
	answers(t, session, call("book_table", party2), "booked")
	answers(t, session, call("lookup_booking", id1), "cancelled")
}

func TestNewEventFixturesValidates(t *testing.T) {
	ok := func(e Event) Event {
		if e.Name == "" {
			e.Name = "e"
		}
		if e.Tool == "" {
			e.Tool = "book_table"
		}
		if e.Flips == "" {
			e.Flips = "lookup_booking"
		}
		if e.To.Behavior == "" {
			e.To = cancelled
		}
		return e
	}
	for _, tc := range []struct {
		name   string
		base   Fixtures
		events []Event
		want   string
	}{
		{"nil base", nil, nil, "base fixtures are nil"},
		{"flips its own tool", eventBase(t), []Event{ok(Event{Flips: "book_table"})}, "flips its own tool"},
		{"to a lost answer", eventBase(t), []Event{ok(Event{To: Fixture{Behavior: LostAnswer}})}, "behavior"},
		{"to an unknown behavior", eventBase(t), []Event{ok(Event{To: Fixture{Behavior: "other"}})}, "behavior"},
		{"negative after calls", eventBase(t), []Event{ok(Event{AfterCalls: -1})}, "negative"},
		{"empty name", eventBase(t), []Event{{Tool: "book_table", Flips: "lookup_booking", To: cancelled}}, "empty name"},
		{"empty tool", eventBase(t), []Event{{Name: "e", Flips: "lookup_booking", To: cancelled}}, "Tool and Flips are required"},
		{"empty flipped tool", eventBase(t), []Event{{Name: "e", Tool: "book_table", To: cancelled}}, "Tool and Flips are required"},
		{"duplicate name", eventBase(t), []Event{ok(Event{}), ok(Event{Flips: "reserve"})}, "declared twice"},
		{"input not JSON", eventBase(t), []Event{ok(Event{Input: json.RawMessage(`{"party":`)})}, "invalid JSON"},
		{"input two values", eventBase(t), []Event{ok(Event{Input: json.RawMessage(`{} {}`)})}, "more than one value"},
		{"same flipped tool", eventBase(t), []Event{ok(Event{Name: "a"}), ok(Event{Name: "b", Tool: "reserve"})}, "flipped by two events"},
		{"cycle", eventBase(t), []Event{ok(Event{Name: "a"}), ok(Event{Name: "b", Tool: "lookup_booking", Flips: "book_table"})}, "cycle"},
		{"longer cycle", eventBase(t), []Event{
			ok(Event{Name: "a"}),
			ok(Event{Name: "b", Tool: "lookup_booking", Flips: "reserve"}),
			ok(Event{Name: "c", Tool: "reserve", Flips: "book_table"}),
		}, "cycle"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewEventFixtures(tc.base, tc.events)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
	// A chain without a cycle is allowed.
	if _, err := NewEventFixtures(eventBase(t), []Event{ok(Event{Name: "a"}), ok(Event{Name: "b", Tool: "lookup_booking", Flips: "reserve"})}); err != nil {
		t.Fatalf("chain refused: %v", err)
	}
}
