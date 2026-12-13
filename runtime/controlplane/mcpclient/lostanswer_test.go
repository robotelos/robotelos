// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpclient

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/mcpmock"
)

func TestTheMockReadsTheKeyFromTheSameMetaField(t *testing.T) {
	if mcpmock.IdempotencyKeyMeta != IdempotencyKeyMeta {
		t.Fatalf("mcpmock reads %q, the client sends %q", mcpmock.IdempotencyKeyMeta, IdempotencyKeyMeta)
	}
}

// A lost first answer is an error without a result, and the repeat under the same key returns the first answer
// without a second effect. Which error class the lost answer gets is not pinned here: today a transport break after
// the connect is classified as ErrRefused, which is a known gap (it is not an UNKNOWN outcome).
func TestALostAnswerIsAnErrorAndTheRepeatUnderTheSameKeyReturnsTheFirstAnswer(t *testing.T) {
	fixtures := mcpmock.NewMemoryFixtures()
	if err := fixtures.Add("book_table", []byte(`{"party":2}`), mcpmock.Fixture{Behavior: mcpmock.LostAnswer, Text: "booked #1"}); err != nil {
		t.Fatal(err)
	}
	handler, counts, err := mcpmock.FixtureHandler(fixtures, []string{"book_table"})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	target := Target{URL: server.URL + "/mcp", Transport: TransportStreamableHTTP}
	client := New(local(t), fast())
	ctx := context.Background()

	got, err := client.CallToolKeyed(ctx, target, "book_table", map[string]any{"party": 2}, "k-1")
	if err == nil || got != (CallResult{}) {
		t.Fatalf("first call = %+v, %v; want an error without a result", got, err)
	}
	got, err = client.CallToolKeyed(ctx, target, "book_table", map[string]any{"party": 2}, "k-1")
	if err != nil || got.IsError || got.Text != "booked #1" {
		t.Fatalf("repeat = %+v, %v; want booked #1", got, err)
	}
	if calls, effects := counts.Calls("book_table"), counts.Effects("book_table"); calls != 2 || effects != 1 {
		t.Errorf("calls, effects = %d, %d; want 2, 1", calls, effects)
	}
}
