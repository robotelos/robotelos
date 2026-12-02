// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package platform is the Go client of the Platform API and the read model that every
// management surface (the console, the CLI, an MCP server) shows: which agent runs which version
// in which environment, whether the fleets have it yet (sync), and whether it works (health).
// It depends on the standard library, gRPC and the generated API only.
package platform

import (
	"sort"
	"strconv"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// Sync says whether the fleets run what is desired, as Argo CD's sync status does. It is separate
// from Health: a release can be synced and degraded, or out of date and healthy.
type Sync string

const (
	// Synced: every fleet that reported runs the desired generation and digest.
	Synced Sync = "Synced"
	// OutOfSync: at least one fleet runs another generation or another digest.
	OutOfSync Sync = "OutOfSync"
	// Unknown: nothing is known about what the fleets run, because none has reported.
	Unknown Sync = "Unknown"
	// NotDeployed: the agent has no deployment in the environment.
	NotDeployed Sync = "NotDeployed"
)

// Health says whether what runs works.
type Health string

const (
	Healthy       Health = "Healthy"
	Progressing   Health = "Progressing"
	Degraded      Health = "Degraded"
	Missing       Health = "Missing" // nothing is serving: not deployed or revoked
	UnknownHealth Health = "Unknown"
)

// FleetState is what one fleet reported compared with what is desired.
type FleetState struct {
	FleetID    string
	Generation int64
	Phase      string
	Digest     string
	Message    string
	// InSync is true when the fleet runs exactly the desired generation and digest.
	InSync bool
}

// Comparison is the desired state of one deployment set against what the fleets observed.
type Comparison struct {
	Deployed bool
	Revoked  bool
	Sync     Sync
	Health   Health
	Fleets   []FleetState
	// Reason is a short sentence for a person: why the answer is what it is.
	Reason string
}

// Compare derives sync and health from a deployment status. A nil status means nothing is
// deployed. It does not change its argument and never merges the two answers: sync comes from
// the fleets' reported generations and digests, health from the aggregated phase.
func Compare(st *controlplanev1.DeploymentStatus) Comparison {
	if st == nil {
		return Comparison{Sync: NotDeployed, Health: Missing, Reason: "nothing is deployed to this environment"}
	}
	c := Comparison{Deployed: true, Revoked: st.GetDesiredState() == "REVOKED"}
	behind := 0
	for _, o := range st.GetObservations() {
		f := FleetState{
			FleetID: o.GetFleetId(), Generation: o.GetGeneration(), Phase: o.GetPhase(), Digest: o.GetDigest(), Message: o.GetMessage(),
			InSync: o.GetGeneration() == st.GetDesiredGeneration() && o.GetDigest() == st.GetDigest(),
		}
		if !f.InSync {
			behind++
		}
		c.Fleets = append(c.Fleets, f)
	}
	sort.Slice(c.Fleets, func(i, j int) bool { return c.Fleets[i].FleetID < c.Fleets[j].FleetID })
	switch {
	case len(c.Fleets) == 0:
		c.Sync, c.Reason = Unknown, "no fleet has reported yet"
	case behind > 0:
		c.Sync, c.Reason = OutOfSync, plural(behind, "fleet does not", "fleets do not")+" run the desired release yet"
	default:
		c.Sync = Synced
	}
	switch phase := st.GetPhase(); {
	case c.Revoked:
		c.Health = Missing
		if c.Reason == "" {
			c.Reason = "the deployment was revoked"
		}
	case phase == "Ready":
		c.Health = Healthy
	case phase == "Degraded":
		c.Health = Degraded
		if c.Reason == "" {
			c.Reason = st.GetMessage()
		}
	case phase == "Accepted" || phase == "Progressing" || phase == "Distributed" || phase == "Applied":
		c.Health = Progressing
	default:
		c.Health = UnknownHealth
	}
	return c
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
