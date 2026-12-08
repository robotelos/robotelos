// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2e

import (
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/evals"
)

// spoken is a voice report whose utterances carry these stage metrics, in milliseconds, one map per utterance.
func spoken(id string, utterances ...map[string]float64) SpecResult {
	var heard []HeardUtterance
	for _, m := range utterances {
		heard = append(heard, HeardUtterance{Said: "x", Heard: "x", Metrics: m})
	}
	return SpecResult{ID: id, Runs: []RunResult{{Verdict: evals.VerdictPass, Pass: true, Voice: &VoiceResult{Utterances: heard}}}}
}

func stage(first, recog, agent, tts float64) map[string]float64 {
	return map[string]float64{"first_audio_ms": first, "recognition_ms": recog, "turn_wait_ms": 900, "agent_ms": agent, "tts_first_audio_ms": tts, "speak_ms": 1000}
}

// Each stage the system reports has its own percentiles over every utterance of the run, so that a slow call is said to be slow in a stage.
func TestEveryStageHasItsOwnPercentiles(t *testing.T) {
	var us []map[string]float64
	for i := 1; i <= 20; i++ {
		us = append(us, stage(float64(i*100), float64(i*10), float64(i), 50))
	}
	m := measure([]SpecResult{spoken("a", us...)})
	got := m.Stages["recognition_ms"]
	if got.N != 20 || got.P50MS != 100 || got.P95MS != 190 || got.P99MS != 200 {
		t.Errorf("recognition_ms %+v, want 20 values with P50 100, P95 190, P99 200", got)
	}
	if m.Stages["turn_wait_ms"].P95MS != 900 || m.Stages["agent_ms"].P95MS != 19 {
		t.Errorf("stages %+v", m.Stages)
	}
	if text := measure([]SpecResult{{ID: "t", Runs: []RunResult{{Verdict: evals.VerdictPass}}}}); len(text.Stages) != 0 {
		t.Errorf("a run over text has no stages: %+v", text.Stages)
	}
	// A metric that is not a stage (the length of the speech) is not one.
	odd := measure([]SpecResult{spoken("a", map[string]float64{"speech_ms": 3000, "agent_ms": 5})})
	if _, ok := odd.Stages["speech_ms"]; ok || odd.Stages["agent_ms"].N != 1 {
		t.Errorf("stages %+v", odd.Stages)
	}
}

func voiceReport(stages ...map[string]float64) Report {
	r := Report{Format: ReportFormat, K: 1, Specs: []SpecResult{spoken("a", stages...)}}
	r.Metrics = measure(r.Specs)
	return r
}

// The gate compares the P95 of each stage with the baseline's and names the stage that is slower; a stage that moved by less than the noise
// of a measurement (a hundred milliseconds) is not a regression whatever its share.
func TestASlowedStageIsNamedInTheFailingReport(t *testing.T) {
	base := voiceReport(stage(2000, 800, 300, 700), stage(2100, 850, 320, 720))
	slow := voiceReport(stage(2000, 800, 1800, 700), stage(2100, 850, 1900, 720))
	regs := Compare(base, slow, Tolerance{StageP95Pct: 25})
	if len(regs) != 1 || !strings.Contains(regs[0], "agent_ms") {
		t.Fatalf("regressions %v, want exactly the agent stage named", regs)
	}
	if regs := Compare(base, slow, Tolerance{}); len(regs) != 0 {
		t.Errorf("without a stage tolerance nothing is gated on stages: %v", regs)
	}
	tiny := voiceReport(stage(2000, 800, 340, 700), stage(2100, 850, 360, 720)) // agent P95 360 against 320: 12 %
	if regs := Compare(base, tiny, Tolerance{StageP95Pct: 5}); len(regs) != 0 {
		t.Errorf("40 ms is inside the noise of a measurement: %v", regs)
	}
	text := Report{Format: ReportFormat, K: 1, Specs: base.Specs}
	text.Metrics = measure(text.Specs)
	if regs := Compare(base, text, Tolerance{StageP95Pct: 25}); len(regs) != 0 {
		t.Errorf("a report without stages has nothing to compare: %v", regs)
	}
}
