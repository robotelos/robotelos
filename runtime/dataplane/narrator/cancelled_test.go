// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package narrator

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/dataplane/prompts"
)

// A model copies the kinds it is shown in the output format. Found against qwen3:8b: the format listed no CANCELLED, the model wrote
// WORK_STOPPED for a work.cancelled fact, both tries were rejected, and the report of a stop the person had asked for was tried again every
// second for more than two minutes. Every kind the narrator accepts must be in the format the prompt shows.
func TestThePromptShowsEveryKindOfAssertion(t *testing.T) {
	text := prompts.Narrator().Text
	start := strings.Index(text, "<output_format>")
	end := strings.Index(text, "</output_format>")
	if start < 0 || end < start {
		t.Fatal("the prompt has no output format")
	}
	format := text[start:end]
	for kind := range needs {
		if !strings.Contains(format, kind) {
			t.Errorf("the output format of the prompt does not show %s", kind)
		}
	}
}

// A stop the person asked for, with nothing done meanwhile, is told in fixed words when no model can write it. With something done, the
// report must say so and only a model writes it: the person must not be told that nothing happened when something did.
func TestAStopWithNothingDoneHasAFixedSentence(t *testing.T) {
	none := Fact{ID: "f2", Kind: KindWorkCancelled, Data: map[string]any{"objective": "book a table", "effects": []any{}}}
	if text, ok := Fallback(none); !ok || text == "" {
		t.Errorf("no fixed sentence for a stop with nothing done: %q %v", text, ok)
	}
	missing := Fact{ID: "f2", Kind: KindWorkCancelled, Data: map[string]any{"objective": "book a table"}}
	if _, ok := Fallback(missing); !ok {
		t.Error("a stop whose effects are not listed is a stop with nothing listed")
	}
	done := Fact{ID: "f2", Kind: KindWorkCancelled, Data: map[string]any{"objective": "book a table", "effects": []any{map[string]any{"what": "table booked"}}}}
	if text, ok := Fallback(done); ok {
		t.Errorf("a stop after something was done got the fixed sentence %q", text)
	}
}

// A kind must also be explained: the prompt names each one at the start of its own line, with when to use it. A line that was damaged by an
// edit (the one of CANCELLED was, once) left the model with a kind in the format and no word on what it is for.
func TestThePromptExplainsEveryKindOfAssertion(t *testing.T) {
	text := prompts.Narrator().Text
	for kind := range needs {
		if kind == AssertReply {
			continue // explained as "REPLY for ..."
		}
		if !strings.Contains(text, "\n   "+kind+" when ") && !strings.Contains(text, "\n   "+kind+" for ") {
			t.Errorf("the prompt has no line that starts with %s and says when to use it", kind)
		}
	}
	if !strings.Contains(text, "\n   REPLY for ") {
		t.Error("the prompt does not explain REPLY")
	}
}

// A stop of work whose outcome was not known (robotelos/robotelos#291) lists that effect as uncertain: it may have happened, so the
// report is never the fixed sentence that says nothing of it, and the prompt tells the model to say it may have been done.
func TestAStopWithAnUncertainEffectHasNoFixedSentence(t *testing.T) {
	uncertain := Fact{ID: "f2", Kind: KindWorkCancelled, Data: map[string]any{"objective": "book a table", "effects": []any{}, "uncertain": []any{map[string]any{"what": "table booked"}}}}
	if text, ok := Fallback(uncertain); ok {
		t.Errorf("a stop with an uncertain effect got the fixed sentence %q", text)
	}
	typed := Fact{ID: "f2", Kind: KindWorkCancelled, Data: map[string]any{"objective": "book a table", "effects": []map[string]any{}, "uncertain": []map[string]any{{"what": "table booked"}}}}
	if text, ok := Fallback(typed); ok {
		t.Errorf("a stop with an uncertain effect got the fixed sentence %q", text)
	}
	none := Fact{ID: "f2", Kind: KindWorkCancelled, Data: map[string]any{"objective": "book a table", "effects": []any{}, "uncertain": []any{}}}
	if _, ok := Fallback(none); !ok {
		t.Error("a stop with nothing done and nothing uncertain lost its fixed sentence")
	}
	if !strings.Contains(prompts.Narrator().Text, `"uncertain"`) {
		t.Error("the narrator prompt does not say what \"uncertain\" means")
	}
}
