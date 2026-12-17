// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit/e2e"

	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/transport/websocket"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/catalog"
)

func startTarget(t *testing.T) string {
	t.Helper()
	srv, err := server.New(server.Config{
		MaxConnectionsPerPrincipal: -1, MaxSubscriptionsPerConnection: -1, CommandRate: -1,
		Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	auth := func(r *http.Request) (server.Principal, bool) {
		if strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") != "secret-token" {
			return server.Principal{}, false
		}
		return server.Principal{ID: "par_e2e", Account: "acct_e2e", Display: "E2E"}, true
	}
	ts := httptest.NewServer(websocket.Handler(srv, auth))
	t.Cleanup(ts.Close)
	return "ws" + strings.TrimPrefix(ts.URL, "http")
}

func specDir(t *testing.T, never string) string {
	t.Helper()
	dir := t.TempDir()
	body := `{"id":"echo","version":1,"use_case":"echo","goal":"g","persona":{"name":"P"},
	  "start":{"say":"hello","intent":"chat"},
	  "success_criteria":[{"kind":"agent_messages_at_least","n":1},{"kind":"agent_never_said","value":"` + never + `"}],
	  "stop_conditions":{"max_turns":1,"max_seconds":10}}`
	if err := os.WriteFile(filepath.Join(dir, "echo.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func exec(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := Run(context.Background(), args, &out, &errb, Config{Name: "robotelos-e2e", Codes: LegacyCodes})
	return code, out.String() + errb.String()
}

func TestACheckRunsTheSpecsAgainstATargetAndAnEvaluationIsComparedWithItsBaseline(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	base := filepath.Join(t.TempDir(), "base.json")
	common := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms"}

	code, out := exec(t, append(common, "--specs", specDir(t, "zzz"), "--out", base)...)
	if code != 0 || !strings.Contains(out, "echo") || !strings.Contains(out, "1 of 1") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if strings.Contains(out, "secret-token") {
		t.Error("the token must never be printed")
	}
	if b, err := os.ReadFile(base); err != nil || strings.Contains(string(b), "secret-token") || len(b) == 0 {
		t.Errorf("the report is written without the token: %v", err)
	}
	if code, out = exec(t, append(common, "--specs", specDir(t, "zzz"), "--k", "2", "--baseline", base)...); code != 1 || !strings.Contains(out, "not comparable") && !strings.Contains(out, "different") {
		t.Errorf("a baseline of another run count is not comparable, exit %d:\n%s", code, out)
	}
	if code, out = exec(t, append(common, "--specs", specDir(t, "zzz"), "--baseline", base)...); code != 0 || !strings.Contains(out, "no regression") {
		t.Errorf("the same system against its own baseline: exit %d:\n%s", code, out)
	}
	code, out = exec(t, append(common, "--specs", specDir(t, "You said"), "--baseline", base)...)
	if code != 1 || !strings.Contains(out, "REGRESSION") || !strings.Contains(out, "echo") {
		t.Errorf("a failing spec against a passing baseline: exit %d:\n%s", code, out)
	}
}

func TestACheckThatFindsAFailingSpecExitsWithOne(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	code, out := exec(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specDir(t, "You said"))
	if code != 1 || !strings.Contains(out, "FAIL") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}

func TestUsageMistakesAreExitCodeTwoAndTheTokenComesOnlyFromTheEnvironment(t *testing.T) {
	url := startTarget(t)
	dir := specDir(t, "zzz")
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	t.Setenv("EMPTY_TOKEN", "")
	for name, args := range map[string][]string{
		"no url":             {"--agent", "mock", "--specs", dir},
		"no agent":           {"--url", url, "--specs", dir},
		"no specs":           {"--url", url, "--agent", "mock"},
		"unreadable specs":   {"--url", url, "--agent", "mock", "--specs", "nope"},
		"unknown profile":    {"--url", url, "--agent", "mock", "--specs", dir, "--profile", "prod"},
		"token on the line":  {"--url", url, "--agent", "mock", "--specs", dir, "--token", "secret-token"},
		"empty token":        {"--url", url, "--agent", "mock", "--specs", dir, "--token-env", "EMPTY_TOKEN"},
		"unreadable base":    {"--url", url, "--agent", "mock", "--specs", dir, "--baseline", "nope.json"},
		"refuses production": {"--url", "wss://robotelos.example.com", "--environment", "prod", "--agent", "mock", "--specs", dir, "--k", "3"},
	} {
		if code, out := exec(t, args...); code != 2 {
			t.Errorf("%s: exit %d, want 2:\n%s", name, code, out)
		}
	}
}

// fakeCaller is the voice caller service as the runner sees it. It records the calls it is asked
// for and never delivers the words to the conversation, as a call in which nothing is heard.
func fakeCaller(t *testing.T, calls *[]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer caller-secret" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/calls":
			*calls = append(*calls, "start")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":"c1"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/say"):
			*calls = append(*calls, "say")
			_, _ = w.Write([]byte(`{"speech_ms":900}`))
		case r.Method == http.MethodDelete:
			*calls = append(*calls, "hangup")
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAVoiceRunNeedsACallerAndSpeaksThroughIt(t *testing.T) {
	url := startTarget(t)
	dir := specDir(t, "zzz")
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	t.Setenv("CALLER_TOKEN", "caller-secret")
	common := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", dir, "--first-wait", "500ms"}

	for name, args := range map[string][]string{
		"voice without a caller": {"--channel", "voice"},
		"unknown channel":        {"--channel", "smoke"},
		"caller on text":         {"--caller-url", "http://127.0.0.1:1"},
		"bad caller url":         {"--channel", "voice", "--caller-url", "nope"},
		"empty caller token":     {"--channel", "voice", "--caller-url", "http://127.0.0.1:1", "--caller-token-env", "UNSET_CALLER_TOKEN"},
	} {
		if code, out := exec(t, append(append([]string{}, common...), args...)...); code != 2 {
			t.Errorf("%s: exit %d, want 2:\n%s", name, code, out)
		}
	}

	var calls []string
	caller := fakeCaller(t, &calls)
	// The fake caller never delivers the words to the conversation, so the agent is never spoken
	// to: the run fails, but it went over the voice channel and says so in its report.
	out := filepath.Join(t.TempDir(), "voice.json")
	code, text := exec(t, append(append([]string{}, common...), "--channel", "voice", "--caller-url", caller.URL, "--caller-token-env", "CALLER_TOKEN", "--out", out)...)
	if code != 1 {
		t.Fatalf("exit %d, want 1 (nothing was heard):\n%s", code, text)
	}
	if want := []string{"start", "say", "hangup"}; strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Errorf("the caller was asked %v, want %v", calls, want)
	}
	if !strings.Contains(text, "failed voice runs: 0 put down to the recognizer, 0 to the agent, 1 unattributed") {
		t.Errorf("the report does not say who the failures are put down to:\n%s", text)
	}
	if !strings.Contains(text, "channel voice") || !strings.Contains(text, "mean word error rate") {
		t.Errorf("the report does not say it ran over voice:\n%s", text)
	}
	for _, secret := range []string{"secret-token", "caller-secret"} {
		if strings.Contains(text, secret) {
			t.Errorf("a token was printed:\n%s", text)
		}
		if b, _ := os.ReadFile(out); strings.Contains(string(b), secret) {
			t.Error("a token was written to the report")
		}
	}
}

// catalogFor writes a manifest whose smoke tier is one spec in root, and returns its path.
func catalogFor(t *testing.T, specFile string) string {
	t.Helper()
	var es []catalog.Entry
	for _, id := range catalog.ScenarioIDs() {
		es = append(es, catalog.Entry{ID: id, Mechanism: "walking-skeleton", Status: catalog.Pending})
	}
	es[0] = catalog.Entry{ID: "S1", Mechanism: "walking-skeleton", Status: catalog.Built, Tiers: []string{"smoke"}, Specs: []string{specFile}}
	raw, err := catalog.Encode(catalog.Catalog{Entries: es})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestATierOfTheCatalogSelectsTheSpecsToRun(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	root := specDir(t, "zzz")
	cat := catalogFor(t, "echo.json")
	common := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms"}

	code, out := exec(t, append(common, "--catalog", cat, "--catalog-root", root, "--tier", "smoke")...)
	if code != 0 || !strings.Contains(out, "echo") || !strings.Contains(out, "1 of 1") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	// A tier that selects nothing is a mistake, not a pass.
	if code, out = exec(t, append(common, "--catalog", cat, "--catalog-root", root, "--tier", "full")...); code != 2 || !strings.Contains(out, "selects no spec") {
		t.Errorf("an empty tier: exit %d:\n%s", code, out)
	}
	// A spec the manifest names but the tree lacks is a mistake too.
	if code, out = exec(t, append(common, "--catalog", catalogFor(t, "gone.json"), "--catalog-root", root, "--tier", "smoke")...); code != 2 || !strings.Contains(out, "gone.json") {
		t.Errorf("a missing spec: exit %d:\n%s", code, out)
	}
	for _, args := range [][]string{
		{"--catalog", cat, "--tier", "smoke", "--specs", root}, // both ways to choose
		{"--catalog", cat},  // no tier
		{"--tier", "smoke"}, // no catalog
		{"--catalog", cat, "--tier", "nightly", "--catalog-root", root}, // unknown tier
	} {
		if code, out = exec(t, append(common, args...)...); code != 2 {
			t.Errorf("%v: exit %d:\n%s", args, code, out)
		}
	}
}

func TestARunIsKeptInTheStoreAndTheNextRunIsComparedWithTheLatest(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	store := t.TempDir()
	common := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--store", store, "--suite", "echo-suite"}

	// The first run has nothing to compare with; it says so, and is kept.
	code, out := exec(t, append(common, "--specs", specDir(t, "zzz"), "--baseline-latest")...)
	if code != 0 || !strings.Contains(out, "no earlier report") || !strings.Contains(out, "kept as echo-suite/none-local/text/") {
		t.Fatalf("first run: exit %d:\n%s", code, out)
	}
	// The second is compared with the first and kept after the comparison.
	code, out = exec(t, append(common, "--specs", specDir(t, "zzz"), "--baseline-latest")...)
	if code != 0 || !strings.Contains(out, "no regression") {
		t.Fatalf("second run: exit %d:\n%s", code, out)
	}
	// A failing spec against the passing latest is a regression, and the store keeps it too.
	code, out = exec(t, append(common, "--specs", specDir(t, "You said"), "--baseline-latest")...)
	if code != 1 || !strings.Contains(out, "REGRESSION") {
		t.Fatalf("regression: exit %d:\n%s", code, out)
	}
	n := 0
	_ = filepath.WalkDir(store, func(_ string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			n++
		}
		return nil
	})
	if n != 3 {
		t.Errorf("the store holds %d reports, want 3", n)
	}
	// Mistakes in usage.
	for _, args := range [][]string{
		{"--suite", "s", "--specs", "x"},                           // a suite without a store
		{"--store", store, "--specs", "x"},                         // a store without a suite
		{"--baseline-latest", "--specs", "x"},                      // latest without a store
		{"--store", store, "--suite", "Bad Suite", "--specs", "x"}, // a suite that is no key
		{"--store", store, "--suite", "s", "--baseline-latest", "--baseline", "b.json", "--specs", "x"},
	} {
		if code, out := exec(t, append([]string{"--url", url, "--agent", "mock"}, args...)...); code != 2 {
			t.Errorf("%v: exit %d:\n%s", args, code, out)
		}
	}
}

// --sweep runs the specs as they are and again with each perturbation, prints the pass rate of each with its interval and the fall against
// the unperturbed run, and writes the sweep report. It is a measurement, not a gate: it exits 1 only when the unperturbed run itself fails.
func TestASweepReportsThePassRateOfEveryPerturbation(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	reportFile := filepath.Join(t.TempDir(), "sweep.json")
	code, out := exec(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specDir(t, "zzz"), "--k", "2",
		"--sweep", "--sweep-out", reportFile)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	for _, want := range []string{"unperturbed", "typos", "drop words", "no punctuation", "pass rate"} {
		if !strings.Contains(out, want) {
			t.Errorf("the sweep did not print %q:\n%s", want, out)
		}
	}
	b, err := os.ReadFile(reportFile)
	if err != nil || !strings.Contains(string(b), "robotelos-e2e-sweep-v1") || strings.Contains(string(b), "secret-token") {
		t.Errorf("the sweep report: %v\n%s", err, b)
	}
	if code, out = exec(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specDir(t, "You said"), "--sweep"); code != 1 {
		t.Errorf("a failing unperturbed run exits %d, want 1:\n%s", code, out)
	}
	if code, _ = exec(t, "--url", url, "--agent", "mock", "--specs", specDir(t, "zzz"), "--sweep", "--baseline", reportFile); code != 2 {
		t.Errorf("--sweep with --baseline exits %d, want 2: they are two different measurements", code)
	}
}

// The report says, for a call, how long each stage took, so that a slow call is seen to be slow somewhere.
func TestAReportOfACallPrintsThePercentilesOfEveryStage(t *testing.T) {
	var out bytes.Buffer
	printReport(&out, e2e.Report{Channel: "voice", Metrics: e2e.Metrics{Stages: map[string]e2e.StageStat{
		"agent_ms":       {N: 6, P50MS: 300, P95MS: 900, P99MS: 900},
		"recognition_ms": {N: 6, P50MS: 1600, P95MS: 2100, P99MS: 2100},
	}}})
	text := out.String()
	for _, want := range []string{"recognition_ms", "agent_ms", "P95 2100 ms", "over 6"} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q:\n%s", want, text)
		}
	}
	if strings.Index(text, "recognition_ms") > strings.Index(text, "agent_ms") {
		t.Errorf("the stages are listed in the order the call goes through them:\n%s", text)
	}
}

func TestTheStageToleranceIsAFlagOfTheComparison(t *testing.T) {
	if code, out := exec(t, "--url", "ws://x", "--agent", "a", "--specs", "d", "--tol-stage-pct", "x"); code != 2 {
		t.Errorf("a share that is not a number exits %d, want 2:\n%s", code, out)
	}
}

// A report says which environment it measured, and reports of different environments are kept apart: the numbers of a laptop on a CPU and
// of a cloud staging are not one series, and a comparison across them would blame the hardware on the change.
func TestReportsOfDifferentEnvironmentsAreKeptApartAndSaySoThemselves(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	store := t.TempDir()
	out1 := filepath.Join(t.TempDir(), "dev.json")
	common := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--store", store, "--suite", "echo-suite", "--specs", specDir(t, "zzz"), "--baseline-latest"}

	if code, out := exec(t, append(common, "--environment", "local")...); code != 0 || !strings.Contains(out, "echo-suite/none-local/text/") {
		t.Fatalf("local: exit %d:\n%s", code, out)
	}
	// The first run of another environment has nothing to compare with, though a run of "local" is in the store.
	code, out := exec(t, append(common, "--environment", "dev", "--out", out1)...)
	if code != 0 || !strings.Contains(out, "no earlier report of echo-suite/none-dev/text") || !strings.Contains(out, "echo-suite/none-dev/text/") {
		t.Fatalf("dev: exit %d:\n%s", code, out)
	}
	if b, err := os.ReadFile(out1); err != nil || !strings.Contains(string(b), `"environment": "dev"`) {
		t.Errorf("the report does not name its environment: %v\n%s", err, b)
	}
	// Compared with a baseline file of another environment, the run refuses.
	code, out = exec(t, "--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", specDir(t, "zzz"), "--environment", "stg", "--baseline", out1)
	if code != 1 || !strings.Contains(out, "different environments") {
		t.Errorf("stg against a dev baseline: exit %d:\n%s", code, out)
	}
}

// --budgets names a file of thresholds per environment. A run is checked against the entry of the environment it ran in, and a run over a
// ceiling fails with the number and the ceiling said, whatever the baseline was.
func TestARunIsCheckedAgainstTheBudgetsOfItsEnvironment(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	file := filepath.Join(t.TempDir(), "budgets.json")
	if err := os.WriteFile(file, []byte(`{"environments":{"local":{"min_pass_rate":1},"stg":{"reply_p95_ms":100000}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	common := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--budgets", file}

	if code, out := exec(t, append(common, "--specs", specDir(t, "zzz"), "--environment", "local")...); code != 0 || !strings.Contains(out, "within the budget of local") {
		t.Errorf("a passing run inside its budget: exit %d:\n%s", code, out)
	}
	code, out := exec(t, append(common, "--specs", specDir(t, "You said"), "--environment", "local")...)
	if code != 1 || !strings.Contains(out, "BUDGET (local):") || !strings.Contains(out, "pass rate is 0 %") {
		t.Errorf("a failing run over its budget: exit %d:\n%s", code, out)
	}
	if code, out := exec(t, append(common, "--specs", specDir(t, "zzz"), "--environment", "dev")...); code != 0 || !strings.Contains(out, "no budget for dev") {
		t.Errorf("an environment without an entry: exit %d:\n%s", code, out)
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	_ = os.WriteFile(bad, []byte(`{"environments":{"qa":{}}}`), 0o600)
	if code, out := exec(t, "--url", url, "--agent", "mock", "--specs", specDir(t, "zzz"), "--budgets", bad); code != 2 || !strings.Contains(out, "qa") {
		t.Errorf("a budget file with a mistake: exit %d:\n%s", code, out)
	}
	if code, _ := exec(t, "--url", url, "--agent", "mock", "--specs", specDir(t, "zzz"), "--budgets", filepath.Join(t.TempDir(), "missing.json")); code != 2 {
		t.Errorf("a budget file that is not there: exit %d, want 2", code)
	}
}

// --effects-url is where the provider's own record of what it did is read, independently of the system under test (GET /v1/effects). A
// spec that says what must have been booked (or that nothing was) is judged on it; without the flag such a spec cannot be run and says why.
func TestAnEffectsUrlLetsASpecBeJudgedOnWhatTheProviderHolds(t *testing.T) {
	url := startTarget(t)
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	// The runner reads the provider before the run and after it: what is new in between is what the run booked.
	held, reads := `[]`, 0 // reads: those of the current run; the runner reads again until the record is still
	providers := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/effects" {
			http.NotFound(w, r)
			return
		}
		reads++
		if reads > 1 {
			_, _ = w.Write([]byte(held)) // every read after the one before the run
			return
		}
		_, _ = w.Write([]byte(`[]`)) // the read before it
	}))
	t.Cleanup(providers.Close)
	dir := t.TempDir()
	spec := `{"id":"nothing-booked","version":1,"use_case":"nothing is booked","goal":"g","persona":{"name":"P"},
	  "start":{"say":"hello","intent":"chat"},
	  "success_criteria":[{"kind":"agent_messages_at_least","n":1}],
	  "expected_effects":[{"capability":"restaurant.reserve","count":0}],
	  "stop_conditions":{"max_turns":1,"max_seconds":10}}`
	if err := os.WriteFile(filepath.Join(dir, "s.json"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}
	common := []string{"--url", url, "--transport", "ws", "--agent", "mock", "--quiet", "150ms", "--specs", dir}

	if code, out := exec(t, common...); code == 0 || !strings.Contains(out, "EffectURL") {
		t.Errorf("without the flag the spec cannot be judged and says so: exit %d:\n%s", code, out)
	}
	reads = 0
	if code, out := exec(t, append(common, "--effects-url", providers.URL)...); code != 0 || !strings.Contains(out, "1 of 1") {
		t.Errorf("nothing was booked, as the spec says: exit %d:\n%s", code, out)
	}
	reads = 0
	held = `[{"capability":"restaurant.reserve","idempotency_key":"k","input":{"party_size":2,"time":"19:00"}}]`
	if code, out := exec(t, append(common, "--effects-url", providers.URL)...); code != 1 || !strings.Contains(out, "provider stored 1 new restaurant.reserve") {
		t.Errorf("a table was booked and the spec says none: exit %d:\n%s", code, out)
	}
	for _, bad := range []string{"not a url", "ftp://x"} {
		if code, _ := exec(t, append(common, "--effects-url", bad)...); code != 2 {
			t.Errorf("--effects-url %q exits %d, want 2", bad, code)
		}
	}
}

// A sweep of a spec with a simulated user says why it cannot be made.
func TestASweepOfAUserSpecIsRefused(t *testing.T) {
	dir := t.TempDir()
	body := `{"id":"sim","version":1,"use_case":"c","goal":"g","persona":{"name":"P"},"start":{"say":"hello","intent":"chat"},
	  "user":{"mode":"model"},"success_criteria":[{"kind":"agent_messages_at_least","n":1}],"stop_conditions":{"max_turns":1,"max_seconds":10}}`
	if err := os.WriteFile(filepath.Join(dir, "sim.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ROBOTELOS_E2E_TOKEN", "secret-token")
	code, out := exec(t, "--url", startTarget(t), "--transport", "ws", "--agent", "mock", "--specs", dir, "--sweep")
	if code != 2 || !strings.Contains(out, "has a user block") || strings.Contains(out, "pass rate") {
		t.Errorf("exit %d:\n%s", code, out)
	}
}
