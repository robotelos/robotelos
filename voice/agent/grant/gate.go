// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package grant

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/robotelos/robotelos/voice/agent"
)

// Gate is the worker's request function with a grant check: a job is accepted only when its
// dispatch metadata carries a valid grant ({"grant": "<token>"}). The claims are kept for the job,
// so that the agent that runs it takes them once without verifying again (a second check would
// find the grant used).
type Gate struct {
	v *Verifier

	mu     sync.Mutex
	claims map[string]Claims
}

// NewGate returns a gate that verifies with v.
func NewGate(v *Verifier) *Gate { return &Gate{v: v, claims: map[string]Claims{}} }

// Request is an agent.Options.Request.
func (g *Gate) Request(_ context.Context, req *agent.JobRequest) error {
	var md struct {
		Grant string `json:"grant"`
	}
	if err := json.Unmarshal([]byte(req.Info.GetMetadata()), &md); err != nil || md.Grant == "" {
		req.Reject()
		return errors.New("grant: the job carries no grant")
	}
	c, err := g.v.Verify(md.Grant)
	if err != nil {
		req.Reject()
		return err
	}
	g.mu.Lock()
	g.claims[req.Info.GetId()] = c
	g.mu.Unlock()
	req.Accept(agent.AcceptArgs{
		Name:       "Robotelos agent",
		Identity:   "robotelos-" + c.Conversation,
		Attributes: map[string]string{"robotelos_role": "agent"},
	})
	return nil
}

// ClaimsFor returns the claims of an accepted job once.
func (g *Gate) ClaimsFor(jobID string) (Claims, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	c, ok := g.claims[jobID]
	delete(g.claims, jobID)
	return c, ok
}
