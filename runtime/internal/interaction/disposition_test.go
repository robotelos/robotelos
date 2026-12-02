// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package interaction

import "testing"

// A model that reads a turn as something said to the assistant (a greeting, a question) and still writes SILENT or WAIT contradicts itself,
// and the code that obeys the disposition then says nothing to the person. Measured with a real model (qwen3:8b): "Hi, how are you?" came
// back as SILENT with a SOCIAL act, and a question as WAIT with a QUESTION act, and the agent never answered. The act is what the model
// understood; the disposition is the part that cannot be right with it. SILENT and WAIT carry no acts: when there is one, the turn is answered.
func TestADispositionOfSilenceWithAnActIsAnswered(t *testing.T) {
	for name, tc := range map[string]struct {
		json string
		want string
	}{
		"a greeting that was called silent": {`{"format":"interaction-v1","disposition":"SILENT","acts":[{"key":"a","kind":"SOCIAL"}]}`, Respond},
		"a question that was called wait":   {`{"format":"interaction-v1","disposition":"WAIT","acts":[{"key":"a","kind":"QUESTION","question":"What is the id?"}]}`, Respond},
		"silence with no act stays silent":  {`{"format":"interaction-v1","disposition":"SILENT","acts":[]}`, Silent},
		"waiting with no act stays waiting": {`{"format":"interaction-v1","disposition":"WAIT","acts":[]}`, Wait},
		"an answer is answered":             {`{"format":"interaction-v1","disposition":"RESPOND","acts":[{"key":"a","kind":"SOCIAL"}]}`, Respond},
	} {
		in, err := Decode([]byte(tc.json))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if in.Disposition != tc.want {
			t.Errorf("%s: disposition %s, want %s", name, in.Disposition, tc.want)
		}
		if tc.want == Respond && len(Decide(in).Acts) == 0 {
			t.Errorf("%s: the turn would not be answered", name)
		}
	}
	// Work is another matter: a request that was called silent is refused (and asked again), not turned into work nobody asked for.
	if _, err := Decode([]byte(`{"format":"interaction-v1","disposition":"SILENT","acts":[{"key":"a","kind":"REQUEST_WORK","objective":"x"}]}`)); err == nil {
		t.Error("work with a silent disposition was accepted")
	}
}
