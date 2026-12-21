// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package releaseadmit_test

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/robotelos/robotelos/runtime/internal/domain/releaseadmit"
)

func server() *releaseadmit.Server {
	return &releaseadmit.Server{ID: "s1", VersionID: "sv1", Name: "crm"}
}

func tool(name string) releaseadmit.Tool {
	return releaseadmit.Tool{VersionID: "t1", Name: name, Server: server(), InputSchema: map[string]any{"type": "object"}}
}

func skill(name string) releaseadmit.Skill {
	return releaseadmit.Skill{VersionID: "v-" + name, Name: name}
}

func skills(n int) []releaseadmit.Skill {
	out := make([]releaseadmit.Skill, n)
	for i := range out {
		out[i] = skill(fmt.Sprintf("skill-%d", i))
	}
	return out
}

func TestCheckReactAdmitsAReleaseThatKeepsEveryRule(t *testing.T) {
	c := releaseadmit.Config{
		Model: releaseadmit.Model{Parameters: map[string]any{"temperature": 0.5}},
		Tools: []releaseadmit.Tool{{VersionID: "t1", Name: "search", Description: "Finds.", InputSchema: map[string]any{"type": "object"}, Server: server()}},
		Skills: []releaseadmit.Skill{
			{VersionID: "v0", Name: "triage", Description: "Sorts.", Content: "Do it.", Examples: []string{"e1"}, Tools: []releaseadmit.SkillTool{{ToolID: "t1", Name: "search", Server: "crm"}}},
			{VersionID: "v1", Name: "TRIAGE", Modality: "voice"},
		},
	}
	got, err := releaseadmit.CheckReact(c)
	if err != nil {
		t.Fatal(err)
	}
	want := releaseadmit.React{
		Tools: []releaseadmit.ReactTool{{ServerID: "s1", ServerVersionID: "sv1", Server: "crm", Name: "search", VersionID: "t1", Description: "Finds.", InputSchema: []byte(`{"type":"object"}`)}},
		Skills: []releaseadmit.ReactSkill{
			{VersionID: "v0", Name: "triage", Description: "Sorts.", Content: "Do it.", Examples: []string{"e1"}, Modality: "text", Permits: []releaseadmit.SkillTool{{ToolID: "t1", Name: "search", Server: "crm"}}},
			{VersionID: "v1", Name: "TRIAGE", Modality: "voice"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("CheckReact =\n%+v\nwant\n%+v", got, want)
	}
}

// Every rule of the react admission, at its limit where it has one and one over it.
func TestCheckReactRefusesEachRule(t *testing.T) {
	long := func(n int) string { return strings.Repeat("é", n) } // characters, not bytes
	for name, tc := range map[string]struct {
		config releaseadmit.Config
		refuse string // "" admits
	}{
		"an unreadable field":                     {config: releaseadmit.Config{Unreadable: []string{"tools[0]"}}, refuse: "holds fields this runtime cannot read: tools[0]"},
		"a parameter other than temperature":      {config: releaseadmit.Config{Model: releaseadmit.Model{Parameters: map[string]any{"seed": 7.0}}}, refuse: "model parameters"},
		"temperature 2":                           {config: releaseadmit.Config{Model: releaseadmit.Model{Parameters: map[string]any{"temperature": 2.0}}}},
		"temperature over 2":                      {config: releaseadmit.Config{Model: releaseadmit.Model{Parameters: map[string]any{"temperature": 2.01}}}, refuse: "model parameter"},
		"a tool named fetch_skill":                {config: releaseadmit.Config{Tools: []releaseadmit.Tool{tool("Fetch_Skill")}}, refuse: "tools[0] takes the reserved name fetch_skill"},
		"a tool named fetch_skills":               {config: releaseadmit.Config{Tools: []releaseadmit.Tool{tool("fetch_skills")}}},
		"two tools of one name":                   {config: releaseadmit.Config{Tools: []releaseadmit.Tool{tool("search"), tool("find"), tool("search")}}, refuse: "tools[0] and tools[2] share a name"},
		"two tools of one name on two servers":    {config: releaseadmit.Config{Tools: []releaseadmit.Tool{tool("search"), {VersionID: "t2", Name: "search", Server: &releaseadmit.Server{ID: "s2", VersionID: "sv2", Name: "wiki"}, InputSchema: map[string]any{"type": "object"}}}}, refuse: "tools[0] and tools[1] share a name"},
		"two tools whose names differ in case":    {config: releaseadmit.Config{Tools: []releaseadmit.Tool{tool("search"), tool("Search")}}},
		"a tool without a server":                 {config: releaseadmit.Config{Tools: []releaseadmit.Tool{{VersionID: "t1", Name: "x"}}}, refuse: "tools[0] names no server"},
		"a server without an id":                  {config: releaseadmit.Config{Tools: []releaseadmit.Tool{{VersionID: "t1", Name: "x", Server: &releaseadmit.Server{Name: "crm"}}}}, refuse: "tools[0] names a server without an id or a name"},
		"a server without a name":                 {config: releaseadmit.Config{Tools: []releaseadmit.Tool{{VersionID: "t1", Name: "x", Server: &releaseadmit.Server{ID: "s1"}}}}, refuse: "tools[0] names a server without an id or a name"},
		"a tool without a version":                {config: releaseadmit.Config{Tools: []releaseadmit.Tool{{Name: "x", Server: server()}}}, refuse: "tools[0] has no versionId"},
		"an input schema it cannot write":         {config: releaseadmit.Config{Tools: []releaseadmit.Tool{{VersionID: "t1", Name: "x", Server: server(), InputSchema: map[string]any{"n": math.Inf(1)}}}}, refuse: "tools[0] input schema"},
		"a tool without an input schema":          {config: releaseadmit.Config{Tools: []releaseadmit.Tool{{VersionID: "t1", Name: "x", Server: server()}}}, refuse: "tools[0] has no input schema"},
		"an input schema with an unknown keyword": {config: releaseadmit.Config{Tools: []releaseadmit.Tool{{VersionID: "t1", Name: "x", Server: server(), InputSchema: map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"contentEncoding": "base64"}}}}}}},
		"a recursive input schema":                {config: releaseadmit.Config{Tools: []releaseadmit.Tool{{VersionID: "t1", Name: "x", Server: server(), InputSchema: map[string]any{"type": "object", "properties": map[string]any{"self": map[string]any{"$ref": "#"}}}}}}, refuse: "tools[0] input schema: the input schema cannot be used: it has a reference cycle"},
		"an input schema with a remote $ref":      {config: releaseadmit.Config{Tools: []releaseadmit.Tool{{VersionID: "t1", Name: "x", Server: server(), InputSchema: map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"$ref": "https://example.com/s"}}}}}}, refuse: "tools[0] input schema"},
		"an input schema that is no object":       {config: releaseadmit.Config{Tools: []releaseadmit.Tool{{VersionID: "t1", Name: "x", Server: server(), InputSchema: map[string]any{"type": "string"}}}}, refuse: "tools[0] input schema"},
		"an OpenAPI input schema":                 {config: releaseadmit.Config{Tools: []releaseadmit.Tool{{VersionID: "t1", Name: "x", Server: server(), InputSchema: map[string]any{"type": "object", "x-origin": "openapi", "properties": map[string]any{"n": map[string]any{"type": "integer", "format": "int64", "nullable": true}}}}}}},
		"32 skills":                               {config: releaseadmit.Config{Skills: skills(32)}},
		"33 skills":                               {config: releaseadmit.Config{Skills: skills(33)}, refuse: "the release has 33 skills, more than 32"},
		"a nameless skill":                        {config: releaseadmit.Config{Skills: []releaseadmit.Skill{skill("")}}, refuse: "skills[0] has no name"},
		"a skill without a version":               {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{Name: "a"}}}, refuse: "skills[0] has no versionId"},
		"a name of 1":                             {config: releaseadmit.Config{Skills: []releaseadmit.Skill{skill("a")}}},
		"a name of 64":                            {config: releaseadmit.Config{Skills: []releaseadmit.Skill{skill(long(64))}}},
		"a name of 65":                            {config: releaseadmit.Config{Skills: []releaseadmit.Skill{skill(long(65))}}, refuse: "skills[0] has a name longer than 64 characters"},
		"a description of 512":                    {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a", Description: long(512)}}}},
		"a description of 513":                    {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a", Description: long(513)}}}, refuse: "skills[0] has a description longer than 512 characters"},
		"content of 32 KiB":                       {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a", Content: strings.Repeat("x", 32*1024)}}}},
		"content of 32 KiB and a byte":            {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a", Content: strings.Repeat("x", 32*1024+1)}}}, refuse: "skills[0] has content larger than 32768 bytes"},
		"content and examples of 32 KiB":          {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a", Content: strings.Repeat("x", 32*1024-2), Examples: []string{"y", "z"}}}}},
		"content and examples one byte over":      {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a", Content: strings.Repeat("x", 32*1024-2), Examples: []string{"y", "zz"}}}}, refuse: "skills[0] has content and examples larger than 32768 bytes together"},
		"examples alone over 32 KiB":              {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a", Examples: []string{strings.Repeat("x", 32*1024+1)}}}}, refuse: "skills[0] has content and examples larger than 32768 bytes together"},
		"an unknown modality":                     {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a", Modality: "video"}}}, refuse: "skills[0] has an unknown modality"},
		"one name in text and voice":              {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a"}, {VersionID: "v1", Name: "A", Modality: "voice"}}}},
		"one name in text twice":                  {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a"}, {VersionID: "v1", Name: "A", Modality: "text"}}}, refuse: "skills[0] and skills[1] share a name in the same modality"},
		"one name in both and voice":              {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a", Modality: "both"}, {VersionID: "v1", Name: "a", Modality: "voice"}}}, refuse: "skills[0] and skills[1] share a name in the same modality"},
		"a permit without a tool id":              {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a", Tools: []releaseadmit.SkillTool{{Name: "x", Server: "crm"}}}}}, refuse: "skills[0].tools[0] has no toolId, name or server"},
		"a permit without a server":               {config: releaseadmit.Config{Skills: []releaseadmit.Skill{{VersionID: "v0", Name: "a", Tools: []releaseadmit.SkillTool{{ToolID: "t", Name: "x"}}}}}, refuse: "skills[0].tools[0] has no toolId, name or server"},
	} {
		_, err := releaseadmit.CheckReact(tc.config)
		switch {
		case tc.refuse == "" && err != nil:
			t.Errorf("%s: err = %v, want admitted", name, err)
		case tc.refuse != "" && (!errors.Is(err, releaseadmit.ErrReactRule) || !strings.HasPrefix(err.Error(), tc.refuse)):
			t.Errorf("%s: err = %v, want a rule error starting %q", name, err, tc.refuse)
		}
	}
}

// No refusal of a skill repeats its text.
func TestASkillRefusalNeverQuotesTheSkill(t *testing.T) {
	secret := "do-not-repeat-this"
	for _, s := range []releaseadmit.Skill{
		{Name: secret + strings.Repeat("x", 64)},
		{Name: "a", Description: secret + strings.Repeat("x", 512)},
		{Name: "a", Content: secret + strings.Repeat("x", 32*1024)},
		{Name: "a", Modality: secret},
	} {
		_, err := releaseadmit.CheckReact(releaseadmit.Config{Skills: []releaseadmit.Skill{s}})
		if err == nil || strings.Contains(err.Error(), secret) {
			t.Errorf("err = %v, want a refusal that does not quote the skill", err)
		}
	}
}

func TestAdmitChecksAReactReleaseAndOnlyReadsAnother(t *testing.T) {
	bad := doc(`,"tools":[{"definition":{"name":"fetch_skill"},"versionId":"t1","server":{"id":"s1","name":"crm","forwardUserToken":false}}]`)
	if _, _, err := releaseadmit.Admit(bad, releaseadmit.StrategyReact); !errors.Is(err, releaseadmit.ErrReactRule) {
		t.Errorf("react: err = %v, want a rule error", err)
	}
	if c, r, err := releaseadmit.Admit(bad, "goal_task"); err != nil || len(c.Tools) != 1 || r.Tools != nil {
		t.Errorf("goal_task: %+v, %+v, %v; want read and not checked", c, r, err)
	}
	if _, _, err := releaseadmit.Admit([]byte(`{`), releaseadmit.StrategyReact); !errors.Is(err, releaseadmit.ErrReadRelease) {
		t.Errorf("unreadable: err = %v", err)
	}
	good := doc(`,"tools":[{"definition":{"name":"search","inputSchema":{"type":"object"}},"versionId":"t1","server":{"id":"s1","name":"crm","forwardUserToken":false}}]`)
	if c, r, err := releaseadmit.Admit(good, releaseadmit.StrategyReact); err != nil || c.Strategy != "react" || len(r.Tools) != 1 {
		t.Errorf("good: %+v, %+v, %v", c, r, err)
	}
}

// A schema number reaches toolschema.Check and the run exactly as published, never rounded through float64.
func TestAdmitKeepsSchemaNumbersExact(t *testing.T) {
	const n = "9007199254740993" // 2^53 + 1, which float64 rounds to 2^53
	good := doc(`,"tools":[{"definition":{"name":"search","inputSchema":{"type":"object","properties":{"a":{"type":"integer","maximum":` + n + `,"multipleOf":0.1}}}},"versionId":"t1","server":{"id":"s1","name":"crm","forwardUserToken":false}}]`)
	_, r, err := releaseadmit.Admit(good, releaseadmit.StrategyReact)
	if err != nil || len(r.Tools) != 1 {
		t.Fatalf("%+v, %v", r, err)
	}
	if s := string(r.Tools[0].InputSchema); !strings.Contains(s, `"maximum":`+n) || !strings.Contains(s, `"multipleOf":0.1`) {
		t.Errorf("input schema %s does not hold the published numbers", s)
	}
}
