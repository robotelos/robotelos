//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"fmt"
	"testing"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/agents"
)

// Every page size a caller may ask for (AIP-158: 0 is 50, more than 100 is 100) returns that many agents and a token while more follow, and
// following the tokens reaches every agent exactly once.
func TestEveryPageSizeOfAnAgentListReturnsThatManyAndTheRest(t *testing.T) {
	a := newAPI(t)
	for i := range 235 {
		if _, _, err := a.s.Agents.CreateAgent(a.s.Env.Ctx(), a.tn.Developer, agents.CreateAgent{
			Name: fmt.Sprintf("agent-%03d", i), Spec: agents.Spec{ModelVersionID: a.tn.Deps.ModelVersionID, PromptVersionID: a.tn.Deps.PromptVersionID},
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, size := range []int32{0, 1, 50, 99, 100, 101, 5000} {
		want := int(size)
		if size == 0 {
			want = 50
		}
		if size > 100 {
			want = 100
		}
		seen := map[string]bool{}
		token, pages := "", 0
		for {
			resp, err := a.agents.ListAgents(as(a.tn.Developer.UserID), &controlplanev1.ListAgentsRequest{AccountId: a.tn.Account.ID, PageSize: size, PageToken: token})
			if err != nil {
				t.Fatal(err)
			}
			pages++
			if resp.GetNextPageToken() != "" && len(resp.GetAgents()) != want {
				t.Fatalf("page size %d: a page of %d with more to come, want %d", size, len(resp.GetAgents()), want)
			}
			for _, ag := range resp.GetAgents() {
				if seen[ag.GetName()] {
					t.Fatalf("page size %d: %s appears twice", size, ag.GetName())
				}
				seen[ag.GetName()] = true
			}
			if token = resp.GetNextPageToken(); token == "" || pages > 1000 {
				break
			}
		}
		if len(seen) != 235 {
			t.Errorf("page size %d reached %d of 235 agents", size, len(seen))
		}
	}
}
