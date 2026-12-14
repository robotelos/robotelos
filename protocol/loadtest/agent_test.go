// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package loadtest

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAMissingAgentReadsAsMock(t *testing.T) {
	for in, want := range map[string]string{"": "mock", "mock": "mock", "concierge": "concierge"} {
		if got := AgentOrMock(in); got != want {
			t.Errorf("AgentOrMock(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAnAgentNameMustBeOnePathSegment(t *testing.T) {
	for _, ok := range []string{"mock", "concierge", "a", "A_b-1", "a.b", "a..b", "_a", "-a", strings.Repeat("a", 64), "com10", "lpt", "console", "comd", "nul_x"} {
		if !ValidAgentName(ok) {
			t.Errorf("%q was refused", ok)
		}
	}
	for _, bad := range []string{
		"", ".", "..", ".a", "a.", "a/b", `a\b`, "a b", "ä", "a:b",
		"x.json", "x.JSON", "x.Json", strings.Repeat("a", 65), "con", "NUL.x",
		"com1", "LPT9", "com0", "com1.txt",
	} {
		if ValidAgentName(bad) {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestAnAgentThatIsNotMockedHasNoBaselineOfItsOwnYet(t *testing.T) {
	got := judgeCase(t, agentRun("concierge"), judgeAnswers(t), nil)
	wantVerdict(t, got, VerdictIncomplete, "no baseline for agent concierge in environment local")
	for _, agent := range []string{"", "mock"} {
		got := judgeCase(t, agentRun(agent), judgeAnswers(t), nil)
		if q := result(t, got, "events", ""); q.Reason != "no baseline for environment local" {
			t.Errorf("agent %q: %q", agent, q.Reason)
		}
	}
}

func TestMockAndAMissingAgentAreTheSameLoad(t *testing.T) {
	for _, c := range [][2]string{{"", "mock"}, {"mock", ""}, {"mock", "mock"}, {"concierge", "concierge"}} {
		b := judgeBaseline()
		b.Load.Agent = c[1]
		wantVerdict(t, judgeCase(t, onlyQueries(agentRun(c[0])), judgeAnswers(t), b), VerdictPass)
	}
}

// A baseline accepted before runs named their agent has no agent key at all. It is of the mock
// and is still compared with a run of the mock (Acceptance 7).
func TestABaselineFileWithoutAnAgentIsComparedWithAMockRun(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "baselines", "local", "fanout")
	if err := os.MkdirAll(path, 0o750); err != nil {
		t.Fatal(err)
	}
	q := judgeQueries()
	old := `{"environment":"local","load":{"scenario":"fanout","params":{"events":"200","followers":"10"},"warmup":20,"runs":1,"transport":"ws"},` +
		`"queries":{"lag-p99":{"hash":"` + q.Queries[0].Hash() + `","commit":"0ld","series":{` +
		`"robotelos_transport=\"ws\"":{"median":0.3,"min":0.2,"max":0.4,"n":6},"robotelos_transport=\"sse\"":{"median":0.15,"min":0.12,"max":0.2,"n":6}}},` +
		`"events":{"hash":"` + q.Queries[1].Hash() + `","commit":"0ld","series":{"":{"median":120,"min":120,"max":120,"n":6}}}}}`
	if strings.Contains(old, "agent") {
		t.Fatal("the old file names an agent")
	}
	if err := os.WriteFile(filepath.Join(path, "fanout.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := ReadBaselineOf(dir, BaselineID{Environment: "local", Suite: "fanout", Case: "fanout", Agent: "mock"})
	if err != nil || b == nil || b.Load == nil || b.Load.Agent != "" {
		t.Fatalf("%+v %v", b, err)
	}
	got := judgeCase(t, onlyQueries(agentRun("mock")), judgeAnswers(t), b)
	wantVerdict(t, got, VerdictPass)
	if q := result(t, got, "events", ""); q.Status != StatusPass || q.Baseline == nil {
		t.Errorf("not compared: %+v", q)
	}
}

func TestTheBaselinePathHasAnAgentSegmentOnlyForAnAgentThatIsNotMocked(t *testing.T) {
	dir := t.TempDir()
	for agent, want := range map[string]string{
		"":          filepath.Join(dir, "baselines", "local", "fanout", "case-1.json"),
		"mock":      filepath.Join(dir, "baselines", "local", "fanout", "case-1.json"),
		"concierge": filepath.Join(dir, "baselines", "local", "fanout", "concierge", "case-1.json"),
	} {
		got, err := baselinePath(dir, BaselineID{Environment: "local", Suite: "fanout", Case: "case-1", Agent: agent})
		if err != nil || got != want {
			t.Errorf("agent %q: %q %v, want %q", agent, got, err, want)
		}
	}
	b := judgeBaseline()
	for _, agent := range []string{"x.json", "..", "a/b"} {
		id := BaselineID{Environment: "local", Suite: "fanout", Case: "c", Agent: agent}
		if _, err := WriteBaselines(dir, map[BaselineID]Baseline{id: *b}); err == nil {
			t.Errorf("agent %q was written", agent)
		}
		if _, err := ReadBaselineOf(dir, id); err == nil {
			t.Errorf("agent %q was read", agent)
		}
	}
	// Mock named and mock left out are one file: both at once is refused.
	ids := map[BaselineID]Baseline{{Environment: "local", Suite: "fanout", Case: "c"}: *b, {Environment: "local", Suite: "fanout", Case: "c", Agent: "mock"}: *b}
	if _, err := WriteBaselines(dir, ids); err == nil {
		t.Error("two baselines were written to one file")
	}
	if files := filesBelow(t, dir); len(files) != 0 {
		t.Errorf("files written: %v", files)
	}
}

// agentRuns are six storedRuns of the agent.
func agentRuns(t *testing.T, agent string) []StoredRun {
	t.Helper()
	runs := storedRuns(t, 6)
	for i := range runs {
		runs[i].Record.Load.Agent = agent
	}
	return runs
}

func TestEachAgentGetsItsOwnBaseline(t *testing.T) {
	runs := slices.Concat(agentRuns(t, "mock"), agentRuns(t, "concierge"))
	for i := range 6 {
		runs[6+i].Path, runs[6+i].Record.RunID = "c"+runs[6+i].Path, "c"+runs[6+i].Record.RunID
	}
	got, err := AcceptBaselines(runs, judgeQueries())
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"mock", "concierge"} {
		b, ok := got[BaselineID{Environment: "local", Suite: "fanout", Case: "fanout", Agent: agent}]
		if !ok || b.Load == nil || b.Load.Agent != agent || b.Queries["events"].Series[""].N != 6 {
			t.Errorf("%s: %+v", agent, b)
		}
	}
	if len(got) != 2 {
		t.Errorf("%d baselines", len(got))
	}
}

func TestARecordOfAnAgentThatCannotBeAPathSegmentIsRefused(t *testing.T) {
	runs := agentRuns(t, "concierge")
	runs[3].Record.Load.Agent = "x.json"
	got, err := AcceptBaselines(runs, judgeQueries())
	if got != nil || err == nil || !strings.Contains(err.Error(), "dir-3/run.json") || !strings.Contains(err.Error(), `the agent "x.json" cannot be a path segment`) {
		t.Errorf("%+v %v", got, err)
	}
}

// Accepting runs of another agent leaves the baseline of the mock as it is (Acceptance 10).
func TestAcceptingAnotherAgentLeavesTheMockBaselineUntouched(t *testing.T) {
	dir := t.TempDir()
	mock, err := AcceptBaselines(agentRuns(t, "mock"), judgeQueries())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WriteBaselines(dir, mock); err != nil {
		t.Fatal(err)
	}
	mockFile := filepath.Join(dir, "baselines", "local", "fanout", "fanout.json")
	before := readFile(t, mockFile)
	runs := agentRuns(t, "concierge")
	setEvents(runs, 1, 2, 3, 4, 5, 6)
	concierge, err := AcceptBaselines(runs, judgeQueries())
	if err != nil {
		t.Fatal(err)
	}
	paths, err := WriteBaselines(dir, concierge)
	want := filepath.Join(dir, "baselines", "local", "fanout", "concierge", "fanout.json")
	if err != nil || !slices.Equal(paths, []string{want}) {
		t.Fatalf("%q %v", paths, err)
	}
	if after := readFile(t, mockFile); after != before {
		t.Errorf("the mock baseline changed:\n%s\n%s", before, after)
	}
	b, err := ReadBaselineOf(dir, BaselineID{Environment: "local", Suite: "fanout", Case: "fanout", Agent: "concierge"})
	if err != nil || b == nil || b.Load.Agent != "concierge" || b.Queries["events"].Series[""].Max != 6 {
		t.Errorf("%+v %v", b, err)
	}
	m, err := ReadBaselineOf(dir, BaselineID{Environment: "local", Suite: "fanout", Case: "fanout"})
	if err != nil || m == nil || m.Load.Agent != "mock" {
		t.Errorf("%+v %v", m, err)
	}
}
