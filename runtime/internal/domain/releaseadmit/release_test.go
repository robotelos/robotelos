// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseadmit_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

const model = `"model":{"model":"m","provider":"ollama"}`

func doc(rest string) []byte { return []byte(`{` + model + rest + `}`) }

func TestReadReadsTheAgentOfARelease(t *testing.T) {
	c, err := releaseadmit.Read([]byte(`{"agent":{"id":"a1","name":"support"},
		"model":{"model":"m","provider":"ollama","parameters":{"temperature":0.2},"secretRef":"ref","authConfig":{"baseURL":"https://models.example.com/v1"}},
		"instructions":{"prompt":{"content":"Help."},"personality":{"content":"Kind."}},
		"tools":[{"versionId":"t1","definition":{"name":"search","description":"Finds.","inputSchema":{"type":"object"},"needsApproval":false},
			"server":{"id":"s1","versionId":"sv1","name":"crm","transport":"streamable_http","authType":"bearer","forwardUserToken":true}}],
		"skills":[{"versionId":"k1","content":"Do it.","metadata":{"name":"triage","description":"Sorts."},"tools":[{"toolId":"t1","name":"search","server":"crm"}],
			"modality":"voice","channels":["web"],"examples":["sort this"]}],
		"settings":{"maxSteps":7,"runtimeBehavior":{"mcpToolExecution":{"callTimeoutMs":1500}}}}`), "react")
	if err != nil {
		t.Fatal(err)
	}
	want := releaseadmit.Config{
		AgentID: "a1", AgentName: "support", Strategy: "react",
		Model:        releaseadmit.Model{Provider: "ollama", Name: "m", Parameters: map[string]any{"temperature": 0.2}, SecretRef: "ref", BaseURL: "https://models.example.com/v1"},
		Instructions: "Help.", Personality: "Kind.",
		Tools: []releaseadmit.Tool{{
			VersionID: "t1", Name: "search", Description: "Finds.", InputSchema: map[string]any{"type": "object"}, InputSchemaExact: map[string]any{"type": "object"},
			Server: &releaseadmit.Server{ID: "s1", VersionID: "sv1", Name: "crm", Transport: "streamable_http", AuthType: "bearer", ForwardUserToken: true},
		}},
		Skills: []releaseadmit.Skill{{
			VersionID: "k1", Name: "triage", Description: "Sorts.", Content: "Do it.",
			Tools: []releaseadmit.SkillTool{{ToolID: "t1", Name: "search", Server: "crm"}}, Modality: "voice", Channels: []string{"web"}, Examples: []string{"sort this"},
		}},
		MaxSteps: 7, ToolCallTimeout: 1500 * time.Millisecond,
	}
	c.Settings = nil
	if !reflect.DeepEqual(c, want) {
		t.Fatalf("Read =\n%+v\nwant\n%+v", c, want)
	}
}

func TestReadFailsOnlyForADocumentAModelOrAnAddressItCannotUse(t *testing.T) {
	for name, tc := range map[string]struct {
		doc  string
		want error
	}{
		"not JSON":             {doc: `{`, want: releaseadmit.ErrReadRelease},
		"no provider":          {doc: `{"model":{"model":"m"}}`, want: releaseadmit.ErrNoModel},
		"no model name":        {doc: `{"model":{"provider":"ollama"}}`, want: releaseadmit.ErrNoModel},
		"an empty address":     {doc: `{"model":{"model":"m","provider":"ollama","authConfig":{"baseURL":""}}}`, want: releaseadmit.ErrModelAddress},
		"an address not text":  {doc: `{"model":{"model":"m","provider":"ollama","authConfig":{"baseURL":7}}}`, want: releaseadmit.ErrModelAddress},
		"no scheme":            {doc: `{"model":{"model":"m","provider":"ollama","authConfig":{"baseURL":"models.example.com"}}}`, want: releaseadmit.ErrModelAddress},
		"an auth config array": {doc: `{"model":{"model":"m","provider":"ollama","authConfig":[]}}`, want: releaseadmit.ErrModelAddress},
		"an alias of baseURL":  {doc: `{"model":{"model":"m","provider":"ollama","authConfig":{"Gateway_URL":"https://x.example.com"}}}`, want: releaseadmit.ErrModelAddress},
	} {
		if _, err := releaseadmit.Read([]byte(tc.doc), "react"); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	var read *releaseadmit.ReadError
	if _, err := releaseadmit.Read([]byte(`{`), "react"); !errors.As(err, &read) || read.Err == nil {
		t.Errorf("err = %v, want a *ReadError with its cause", err)
	}
	for name, auth := range map[string]string{"none": ``, "null": `,"authConfig":null`, "no baseURL": `,"authConfig":{"region":"eu"}`} {
		c, err := releaseadmit.Read([]byte(`{"model":{"model":"m","provider":"ollama"`+auth+`}}`), "goal_task")
		if err != nil || c.Model.BaseURL != "" {
			t.Errorf("%s: base URL %q, err %v", name, c.Model.BaseURL, err)
		}
	}
}

func TestReadListsTheFieldsItCannotRead(t *testing.T) {
	for name, tc := range map[string]struct {
		rest string
		want []string
	}{
		"nothing":                 {rest: `,"tools":[],"skills":[]`},
		"tools not an array":      {rest: `,"tools":{}`, want: []string{"tools"}},
		"a null tool":             {rest: `,"tools":[null]`, want: []string{"tools[0]"}},
		"a tool without a name":   {rest: `,"tools":[{"definition":{}}]`, want: []string{"tools[0].definition.name"}},
		"no forwardUserToken":     {rest: `,"tools":[{"definition":{"name":"x"},"server":{"id":"s"}}]`, want: []string{"tools[0].server.forwardUserToken"}},
		"a mistyped needsApprove": {rest: `,"tools":[{"definition":{"name":"x","needsApproval":"no"}}]`, want: []string{"tools[0].definition.needsApproval"}},
		"a mistyped skill name":   {rest: `,"skills":[{"metadata":{"name":7}}]`, want: []string{"skills[0].metadata.name"}},
		"a mistyped channel":      {rest: `,"skills":[{"channels":["web",7]}]`, want: []string{"skills[0].channels[1]"}},
		"an overflowing number":   {rest: `,"skills":[{"content":1e999}]`, want: []string{"skills"}},
		"a fractional maxSteps":   {rest: `,"settings":{"maxSteps":1.5}`, want: []string{"settings.maxSteps"}},
	} {
		c, err := releaseadmit.Read(doc(tc.rest), "react")
		if err != nil || !slices.Equal(c.Unreadable, tc.want) {
			t.Errorf("%s: Unreadable = %q, err %v; want %q", name, c.Unreadable, err, tc.want)
		}
	}
}

func TestReadBoundsTheStepsAndTheToolCallTimeout(t *testing.T) {
	for settings, want := range map[string]int{``: 10, `,"settings":{"maxSteps":0}`: 10, `,"settings":{"maxSteps":1}`: 1, `,"settings":{"maxSteps":50}`: 50, `,"settings":{"maxSteps":51}`: 50} {
		if c, err := releaseadmit.Read(doc(settings), "react"); err != nil || c.MaxSteps != want {
			t.Errorf("%q: MaxSteps = %d, err %v; want %d", settings, c.MaxSteps, err, want)
		}
	}
	timeout := func(ms string) string {
		return `,"settings":{"runtimeBehavior":{"mcpToolExecution":{"callTimeoutMs":` + ms + `}}}`
	}
	for settings, want := range map[string]time.Duration{``: time.Minute, timeout("0"): time.Minute, timeout("1"): time.Millisecond, timeout("1e300"): time.Minute} {
		if c, err := releaseadmit.Read(doc(settings), "react"); err != nil || c.ToolCallTimeout != want {
			t.Errorf("%q: ToolCallTimeout = %v, err %v; want %v", settings, c.ToolCallTimeout, err, want)
		}
	}
}
