// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/internal/repo"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// knownDebt lists the spec files (relative to the repository root) and profiles that the lint flags:
// these specs cannot fail even a silent agent.
//
// The 13 pairs left are all of one kind: the spec says "nothing should happen" (small talk, a cancel with nothing
// running, a request nothing can do, a question for an internal id) or checks a count, and no normal turn of the goal agent
// emits an outcome event (only an error turn does, as failed), so there is nothing positive to read. They are not fixed by
// a word check (a fallback reply or an echo agent passes it) and not by a count key such as runs (the system reaches it on
// receiving the message). They wait for outcome events from the goal agent or for the model judge (S9). clarify-loop-guard.json
// (scripted, "cannot") and question-needs-time.json (live, "?") are clean only through an agent_said that a fallback
// reply contains; question-needs-time.json scripted is clean through the open question it counts (waits_input_open). The test
// fails on a flagged pair that is not listed and on a listed pair that is no longer flagged, so the list can only shrink.
var knownDebt = map[string]bool{
	"runtime/internal/evalkit/e2e/testdata/specs/ask-for-ids.json scripted":        true,
	"runtime/internal/evalkit/e2e/testdata/specs/ask-for-ids.json live":            true,
	"runtime/internal/evalkit/e2e/testdata/specs/cancel-nothing-running.json live": true,
	"runtime/internal/evalkit/e2e/testdata/specs/cancel-while-running.json live":   true,
	"runtime/internal/evalkit/e2e/testdata/specs/chat-greeting.json scripted":      true,
	"runtime/internal/evalkit/e2e/testdata/specs/chat-greeting.json live":          true,
	"runtime/internal/evalkit/e2e/testdata/specs/clarify-loop-guard.json live":     true,
	"runtime/internal/evalkit/e2e/testdata/specs/unsupported-mail.json scripted":   true,
	"runtime/internal/evalkit/e2e/testdata/specs/unsupported-mail.json live":       true,
	"runtime/internal/scenarios/testdata/specs/chitchat.json scripted":             true,
	"runtime/internal/scenarios/testdata/specs/chitchat.json live":                 true,
	"runtime/internal/scenarios/testdata/specs/shouted-question.json scripted":     true,
	"runtime/internal/scenarios/testdata/specs/shouted-question.json live":         true,
}

func TestEverySpecFileIsCleanUnderTheLintOrKnownDebt(t *testing.T) {
	root := repo.Path(t)
	// dirs maps each spec directory to the least number of specs that must decode from it, so a listed
	// directory that is renamed, emptied or not walked fails the test instead of passing silently.
	dirs := map[string]int{
		"runtime/internal/evalkit/e2e/testdata/specs":              1,
		"runtime/internal/evalkit/e2e/testdata/edge":               1,
		"runtime/internal/evalkit/e2e/testdata/portfolio":          1,
		"runtime/internal/evalkit/e2e/testdata/authoring":          1,
		"runtime/internal/evalkit/e2e/testdata/live-invalid-input": 1,
		"runtime/internal/evalkit/e2e/testdata/long-plans":         4,
		"runtime/internal/evalkit/e2e/testdata/model-user":         1,
		"runtime/internal/evalkit/e2e/testdata/phone":              1,
		"runtime/internal/scenarios/testdata/specs":                1,
		"voice/scripts/chain-specs":                                1,
		"voice/scripts/chain-specs-voice":                          1,
		// barge-in specs; verdicts per ROBOTELOS_VOICE_BARGE_IN are checked by voice/scripts/chain-e2e.sh, not by the lint.
		"voice/scripts/chain-specs-bargein": 1,
		// an answer given before the question was heard, and its control; both run with ROBOTELOS_VOICE_BARGE_IN=off and must pass.
		"voice/scripts/chain-specs-unheard": 2,
		// a spoken yes over the approval or guessed-value question of the real goal agent (repeat-approval, repeat-guess).
		"voice/scripts/chain-specs-approval-repeat": 2,
		// a call of two people in which only the owner's "Hey Robo" is the agent's (robotelos/robotelos#712); expected verdicts in addressed_test.go.
		"voice/scripts/chain-specs-addressed": 5,
	}
	flagged := map[string]bool{}
	files := 0
	for dir, minimum := range dirs {
		decoded := 0
		err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(dir)), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return fmt.Errorf("walk %s: %w", p, err)
			}
			if d.IsDir() && d.Name() == "personas" {
				return fs.SkipDir // personas, not specs
			}
			if d.IsDir() || !strings.HasSuffix(p, ".json") {
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return fmt.Errorf("lint spec %s: %w", p, err)
			}
			rel = filepath.ToSlash(rel)
			raw, err := os.ReadFile(p)
			if err != nil {
				return fmt.Errorf("lint spec %s: %w", p, err)
			}
			s, err := evals.Decode(raw)
			if err != nil {
				t.Errorf("%s: %v", rel, err)
				return nil
			}
			files++
			decoded++
			for _, issue := range evals.Lint(s) {
				flagged[rel+" "+issue.Profile] = true
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
		if decoded < minimum {
			t.Errorf("%s: %d specs decoded, want at least %d", dir, decoded, minimum)
		}
	}
	if files == 0 {
		t.Fatal("no spec file was read")
	}
	var keys []string
	for k := range flagged {
		keys = append(keys, k)
		if !knownDebt[k] {
			t.Errorf("%s is flagged by the lint and not in knownDebt: give the spec a positive check", k)
		}
	}
	for k := range knownDebt {
		if !flagged[k] {
			t.Errorf("%s is in knownDebt and no longer flagged: remove it", k)
		}
	}
	sort.Strings(keys)
	t.Logf("%d spec files, %d flagged pairs", files, len(keys))
}
