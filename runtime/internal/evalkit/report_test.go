// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit_test

import (
	"context"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/evalkit"
)

func TestDatasetsAreStrictAndKeepTheTuningAndHeldOutSetsApart(t *testing.T) {
	good := `{"version":1,"cases":[
	  {"id":"a","say":"book it","want":"work","set":"dev"},
	  {"id":"b","say":"hi","want":"chat","set":"held"}]}`
	cs, err := evalkit.DecodeCases([]byte(good))
	if err != nil || len(cs) != 2 {
		t.Fatalf("a good dataset must load: %v %v", cs, err)
	}
	if dev := evalkit.Select(cs, "dev"); len(dev) != 1 || dev[0].ID != "a" {
		t.Errorf("dev: %v", dev)
	}
	if all := evalkit.Select(cs, ""); len(all) != 2 {
		t.Errorf("an empty selection means every case: %v", all)
	}
	for name, bad := range map[string]string{
		"unknown field":     `{"version":1,"cases":[{"id":"a","say":"x","want":"work","tuned":true}]}`,
		"unknown label":     `{"version":1,"cases":[{"id":"a","say":"x","want":"maybe"}]}`,
		"unknown set":       `{"version":1,"cases":[{"id":"a","say":"x","want":"work","set":"test"}]}`,
		"duplicate id":      `{"version":1,"cases":[{"id":"a","say":"x","want":"work"},{"id":"a","say":"y","want":"chat"}]}`,
		"empty text":        `{"version":1,"cases":[{"id":"a","say":" ","want":"work"}]}`,
		"duplicate text":    `{"version":1,"cases":[{"id":"a","say":"x","want":"work"},{"id":"b","say":"x","want":"chat"}]}`,
		"wrong version":     `{"version":2,"cases":[{"id":"a","say":"x","want":"work"}]}`,
		"no cases":          `{"version":1,"cases":[]}`,
		"trailing data":     good + ` {}`,
		"unusable as label": `{"version":1,"cases":[{"id":"a","say":"x","want":"unusable"}]}`,
	} {
		if _, err := evalkit.DecodeCases([]byte(bad)); err == nil {
			t.Errorf("%s: must be refused", name)
		}
	}
}

func TestAReportSurvivesBeingSavedAndRefusesAForeignLayout(t *testing.T) {
	r := evalkit.RunInterpreter(context.Background(), model(), cases(), evalkit.Options{K: 1, Model: "m"})
	raw, err := evalkit.EncodeReport(r)
	if err != nil {
		t.Fatal(err)
	}
	back, err := evalkit.DecodeReport(raw)
	if err != nil {
		t.Fatal(err)
	}
	if back.Metrics.Exact != r.Metrics.Exact || back.Metrics.Work != r.Metrics.Work || len(back.Cases) != len(r.Cases) {
		t.Errorf("the report changed on the way: %+v vs %+v", back.Metrics, r.Metrics)
	}
	if _, err := evalkit.DecodeReport([]byte(strings.Replace(string(raw), evalkit.ReportFormat, "evalkit-report/0", 1))); err == nil {
		t.Error("a report of another layout must be refused")
	}
}

func TestACurrentRunIsComparedWithItsBaseline(t *testing.T) {
	base := evalkit.RunInterpreter(context.Background(), model(), cases(), evalkit.Options{K: 1})
	same := evalkit.RunInterpreter(context.Background(), model(), cases(), evalkit.Options{K: 1})
	if regs := evalkit.Compare(base, same, evalkit.Tolerance{}); len(regs) != 0 {
		t.Errorf("an identical run is no regression: %v", regs)
	}

	// A worse model: it invents work for the chat cases and answers nothing for two others.
	worse := model()
	worse.answers["hi there"] = workJSON
	worse.answers["what can you do"] = workJSON
	delete(worse.answers, "see you, Bob")
	cur := evalkit.RunInterpreter(context.Background(), worse, cases(), evalkit.Options{K: 1})
	regs := evalkit.Compare(base, cur, evalkit.Tolerance{})
	joined := strings.Join(regs, "\n")
	for _, want := range []string{"exact", "false work", "unusable"} {
		if !strings.Contains(joined, want) {
			t.Errorf("a regression in %q must be named:\n%s", want, joined)
		}
	}

	// The tolerance lets small movement pass.
	if regs := evalkit.Compare(base, cur, evalkit.Tolerance{ExactDrop: 1, FalseWork: 10, MissedWork: 10, Unusable: 10}); len(regs) != 0 {
		t.Errorf("within tolerance: %v", regs)
	}

	// A baseline of other cases cannot be compared.
	other := base
	other.Cases = other.Cases[:3]
	if regs := evalkit.Compare(other, cur, evalkit.Tolerance{}); len(regs) == 0 || !strings.Contains(regs[0], "cases") {
		t.Errorf("a different set of cases must be named first: %v", regs)
	}
}
