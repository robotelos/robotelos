// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// Environment is one deployment target of an account.
type Environment struct {
	Name    string
	Type    string
	Label   string
	Enabled bool
}

// Cell is one agent in one environment: what is desired and what the fleets observed.
type Cell struct {
	Environment string
	Enabled     bool
	// Version, Generation and Digest are the desired release; zero when nothing is deployed.
	Version    int32
	Generation int64
	Digest     string
	// Phase is the aggregated deployment phase, as the control plane reports it.
	Phase   string
	Message string
	Comparison
}

// Row is one agent across the environments.
type Row struct {
	AgentID       string
	Name          string
	Description   string
	LatestVersion int32
	Cells         []Cell
	// OutOfDate is true when a deployed environment runs an older version than the latest one,
	// or a fleet has not yet applied what is desired.
	OutOfDate bool
}

// Counts summarises the cells of the overview.
type Counts struct {
	Deployed, NotDeployed      int
	Synced, OutOfSync, Unknown int
	Healthy, Progressing       int
	Degraded                   int
	AgentsOutOfDate, AgentsAll int
}

// Overview is the dashboard of an account: every agent against every environment.
type Overview struct {
	AccountID    string
	Environments []Environment
	Agents       []Row
	Counts       Counts
	At           time.Time
}

// concurrency bounds the calls in flight for one overview.
const concurrency = 8

// Overview reads the account's agents, environments and deployment statuses and compares
// desired with observed state for each. It reads only; any caller who may read the account may
// call it.
func (c *Client) Overview(ctx context.Context, accountID string) (Overview, error) {
	envs, err := c.Deployments.ListEnvironments(ctx, &controlplanev1.ListEnvironmentsRequest{AccountId: accountID})
	if err != nil {
		return Overview{}, fmt.Errorf("list environments: %w", err)
	}
	out := Overview{AccountID: accountID, At: time.Now()}
	for _, e := range envs.GetEnvironments() {
		out.Environments = append(out.Environments, Environment{Name: e.GetName(), Type: e.GetType(), Label: e.GetLabel(), Enabled: e.GetEnabled()})
	}
	var agents []*controlplanev1.Agent
	for token := ""; ; {
		page, err := c.Agents.ListAgents(ctx, &controlplanev1.ListAgentsRequest{AccountId: accountID, PageSize: 100, PageToken: token})
		if err != nil {
			return Overview{}, fmt.Errorf("list agents: %w", err)
		}
		agents = append(agents, page.GetAgents()...)
		if token = page.GetNextPageToken(); token == "" {
			break
		}
	}
	rows := make([]Row, len(agents))
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		slots    = make(chan struct{}, concurrency)
	)
	fail := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
		}
		mu.Unlock()
	}
	for i, a := range agents {
		rows[i] = Row{AgentID: a.GetId(), Name: a.GetName(), Description: a.GetDescription(), Cells: make([]Cell, len(out.Environments))}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			releases, err := c.Agents.ListAgentReleases(ctx, &controlplanev1.ListAgentReleasesRequest{AccountId: accountID, AgentId: a.GetId()})
			if err != nil {
				fail(fmt.Errorf("list releases of %s: %w", a.GetName(), err))
				return
			}
			for _, v := range releases.GetReleases() {
				rows[i].LatestVersion = max(rows[i].LatestVersion, v.GetNumber())
			}
			for j, e := range out.Environments {
				st, err := c.Deployments.GetDeploymentStatus(ctx, &controlplanev1.GetDeploymentStatusRequest{AccountId: accountID, AgentId: a.GetId(), Environment: e.Name})
				if status.Code(err) == codes.NotFound {
					st, err = nil, nil
				}
				if err != nil {
					fail(fmt.Errorf("status of %s in %s: %w", a.GetName(), e.Name, err))
					return
				}
				rows[i].Cells[j] = newCell(e, st)
			}
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return Overview{}, firstErr
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	for i := range rows {
		rows[i].OutOfDate = outOfDate(rows[i])
	}
	out.Agents = rows
	out.Counts = count(rows)
	return out, nil
}

func newCell(e Environment, st *controlplanev1.DeploymentStatus) Cell {
	c := Cell{Environment: e.Name, Enabled: e.Enabled, Comparison: Compare(st)}
	if st != nil {
		c.Version, c.Generation, c.Digest, c.Phase, c.Message = st.GetVersion(), st.GetDesiredGeneration(), st.GetDigest(), st.GetPhase(), st.GetMessage()
	}
	return c
}

func outOfDate(r Row) bool {
	for _, c := range r.Cells {
		if !c.Deployed || c.Revoked {
			continue
		}
		if c.Version < r.LatestVersion || c.Sync == OutOfSync {
			return true
		}
	}
	return false
}

func count(rows []Row) Counts {
	var n Counts
	n.AgentsAll = len(rows)
	for _, r := range rows {
		if r.OutOfDate {
			n.AgentsOutOfDate++
		}
		for _, c := range r.Cells {
			if !c.Enabled && !c.Deployed {
				continue
			}
			if !c.Deployed {
				n.NotDeployed++
				continue
			}
			n.Deployed++
			switch c.Sync {
			case Synced:
				n.Synced++
			case OutOfSync:
				n.OutOfSync++
			case Unknown:
				n.Unknown++
			}
			switch c.Health {
			case Healthy:
				n.Healthy++
			case Progressing:
				n.Progressing++
			case Degraded:
				n.Degraded++
			}
		}
	}
	return n
}
