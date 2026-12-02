// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"context"
	"fmt"
	"sort"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// Pool is the desired shared runtime pool of a fleet against what the fleet observed.
type Pool struct {
	Name               string
	State              string
	Generation         int64
	ObservedGeneration int64
	ReplicasMin        int32
	ReplicasMax        int32
	ReadyReplicas      int32
	// InSync is true when the fleet observed the generation that is desired now.
	InSync bool
}

// FleetRow is one fleet with its pools.
type FleetRow struct {
	ID    string
	Name  string
	Class string
	// Status is the fleet's registration status.
	Status string
	Pools  []Pool
	// OutOfSync is true when any of its pools is not at the desired generation.
	OutOfSync bool
}

// FleetCounts summarises the fleet overview.
type FleetCounts struct {
	Fleets, Pools, PoolsOutOfSync int
}

// FleetOverview is the platform administrator's view of fleets and their pools.
type FleetOverview struct {
	Fleets []FleetRow
	Counts FleetCounts
}

// FleetOverview lists every fleet and its runtime pools. Only a platform administrator may call
// it; any other caller gets a permission error from the API.
func (c *Client) FleetOverview(ctx context.Context) (FleetOverview, error) {
	list, err := c.Fleets.ListFleets(ctx, &controlplanev1.ListFleetsRequest{})
	if err != nil {
		return FleetOverview{}, fmt.Errorf("list fleets: %w", err)
	}
	var out FleetOverview
	for _, f := range list.GetFleets() {
		row := FleetRow{ID: f.GetId(), Name: f.GetName(), Class: f.GetFleetClass(), Status: f.GetStatus()}
		pools, err := c.Fleets.ListRuntimePools(ctx, &controlplanev1.ListRuntimePoolsRequest{FleetId: f.GetId()})
		if err != nil {
			return FleetOverview{}, fmt.Errorf("list pools of %s: %w", f.GetName(), err)
		}
		for _, p := range pools.GetPools() {
			row.Pools = append(row.Pools, Pool{
				Name: p.GetName(), State: p.GetState(), Generation: p.GetGeneration(), ObservedGeneration: p.GetObservedGeneration(),
				ReplicasMin: p.GetReplicasMin(), ReplicasMax: p.GetReplicasMax(), ReadyReplicas: p.GetReadyReplicas(), InSync: p.GetInSync(),
			})
			out.Counts.Pools++
			if !p.GetInSync() {
				row.OutOfSync = true
				out.Counts.PoolsOutOfSync++
			}
		}
		sort.Slice(row.Pools, func(i, j int) bool { return row.Pools[i].Name < row.Pools[j].Name })
		out.Fleets = append(out.Fleets, row)
	}
	sort.Slice(out.Fleets, func(i, j int) bool { return out.Fleets[i].Name < out.Fleets[j].Name })
	out.Counts.Fleets = len(out.Fleets)
	return out, nil
}
