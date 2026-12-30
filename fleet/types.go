// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
)

// SupportedSchemaVersion is the newest release schema this agent can activate in every environment. A release with a
// newer schema is reported Blocked, never guessed at; the one exception is CapabilitySchemaVersion in
// CapabilityEnvironment. A test in the control plane keeps this equal to the version its compiler writes for a release
// without capabilities.
const SupportedSchemaVersion = 4

// ErrUnsupportedSchema means a release does not use the current artifact format.
var ErrUnsupportedSchema = errors.New("unsupported release schema version")

// ErrUnsupportedStrategy means the release selects an unknown execution strategy.
var ErrUnsupportedStrategy = errors.New("unsupported agent strategy")

// StrategySchemaVersion is the first release schema that pins a strategy. A release of an earlier schema pinned none and
// ran as the Goal strategy, the only one there was; it keeps running as that and is never rewritten.
const StrategySchemaVersion = 4

// CapabilitySchemaVersion is the release schema that carries capabilities which tools of the release carry out (ADR 0058).
// The compiler writes it only for such a release.
const CapabilitySchemaVersion = 5

// CapabilityEnvironment is the only environment in which a release of CapabilitySchemaVersion is served: nothing outside
// development executes its capabilities yet, and a release that names one is refused there, never run without it.
const CapabilityEnvironment = "dev"

// ReleaseStrategy is ReleaseStrategyIn for a caller that serves no environment: a release that carries capabilities is refused.
func ReleaseStrategy(schemaVersion int, artifact []byte) (string, error) {
	return ReleaseStrategyIn("", schemaVersion, artifact)
}

// ReleaseStrategyIn returns the strategy a release runs in an environment. A release of the current schema must agree with
// its artifact and pin a known strategy; a release of an earlier schema is read as it always was and runs as goal_task. A
// release that carries capabilities is served in CapabilityEnvironment only. A schema this fleet does not know is refused,
// never guessed at.
func ReleaseStrategyIn(environment string, schemaVersion int, artifact []byte) (string, error) {
	supported := SupportedSchemaVersion
	if environment == CapabilityEnvironment {
		supported = CapabilitySchemaVersion
	}
	if schemaVersion < 1 || schemaVersion > supported {
		return "", fmt.Errorf("%w: release metadata says %d, runtime supports 1 to %d", ErrUnsupportedSchema, schemaVersion, supported)
	}
	var doc struct {
		SchemaVersion int `json:"schemaVersion"`
		Settings      struct {
			Strategy string `json:"strategy"`
		} `json:"settings"`
	}
	err := json.Unmarshal(artifact, &doc)
	if schemaVersion < StrategySchemaVersion {
		// An earlier artifact was never parsed here, so it is not now unless it states its own schema: then the two must agree.
		if err == nil && doc.SchemaVersion != 0 && doc.SchemaVersion != schemaVersion {
			return "", fmt.Errorf("%w: release metadata says %d, artifact says %d", ErrUnsupportedSchema, schemaVersion, doc.SchemaVersion)
		}
		return "goal_task", nil
	}
	if err != nil {
		return "", fmt.Errorf("%w: read release artifact: %w", ErrUnsupportedSchema, err)
	}
	if doc.SchemaVersion != schemaVersion {
		return "", fmt.Errorf("%w: release metadata says %d, artifact says %d", ErrUnsupportedSchema, schemaVersion, doc.SchemaVersion)
	}
	switch doc.Settings.Strategy {
	case "goal_task", "react":
		return doc.Settings.Strategy, nil
	default:
		return "", fmt.Errorf("%w: release has no recognized pinned strategy", ErrUnsupportedStrategy)
	}
}

// Item is one agent release a fleet must serve (or stop serving: State REVOKED).
type Item struct {
	AccountID     string `json:"accountId"`
	AgentID       string `json:"agentId"`
	Environment   string `json:"environment"`
	Generation    int64  `json:"generation"`
	State         string `json:"state"`
	ReleaseID     string `json:"releaseId"`
	Digest        string `json:"digest"`
	SchemaVersion int    `json:"schemaVersion"`
	// Artifact is the exact canonical text the digest covers.
	Artifact string `json:"artifact"`
	// Candidate, when set, is a second release served next to this one to a share of the
	// conversations that match (a canary or a blue/green), at the split the rollout is at now.
	Candidate *Candidate `json:"candidate,omitempty"`
	// ControlEpoch is set by the agent from the snapshot it applies, not by the control plane: it tells
	// the data plane which incarnation of the desired state the generation belongs to.
	ControlEpoch string `json:"-"`
	// Connections are the MCP servers the release calls, each as this environment reaches it (the binding version
	// pinned when the deployment was made). They are covered by the digest of the snapshot. Empty is omitted, so an
	// item without them keeps the digest it had.
	Connections []Connection `json:"connections,omitempty"`
	// AllowedPrincipal is the only principal the engine admits a call from: the owner of a personal agent, "par_" and the
	// owner's user id. Empty for a team agent, which any caller the selector admits may run. Omitted when empty.
	AllowedPrincipal string `json:"allowedSubject,omitempty"` // the name in the digest
	// EffectiveRevision identifies the stable release with the connections it reaches in this environment (ADR 0049).
	// The agent recomputes it before it loads the item and refuses the item when it differs. Omitted when empty, so an
	// item without it keeps the digest it had.
	EffectiveRevision string `json:"effectiveRevision,omitempty"`
}

// Connection is one MCP server of a release as an environment reaches it. SecretRef is a reference into the
// fleet's secret store; a value is never here.
type Connection struct {
	ServerID         string `json:"serverId"`
	ServerName       string `json:"serverName"`
	ServerVersionID  string `json:"serverVersionId"`
	BindingVersionID string `json:"bindingVersionId"`
	TransportType    string `json:"transportType"`
	AuthType         string `json:"authType"`
	URL              string `json:"url"`
	SecretRef        string `json:"secretRef"`
	// Slot is "stable" or "candidate": the release of the item the server belongs to.
	Slot string `json:"slot"`
}

// Candidate is the release a canary or a blue/green serves next to the stable one.
type Candidate struct {
	ReleaseID     string `json:"releaseId"`
	Digest        string `json:"digest"`
	SchemaVersion int    `json:"schemaVersion"`
	// Artifact is the exact canonical text the digest covers.
	Artifact string `json:"artifact"`
	// Percent is the share of matching conversations that get the candidate, 0 to 100.
	Percent int `json:"percent"`
	// Match is a label selector over what the server knows about a conversation; empty matches all.
	Match string `json:"match,omitempty"`
	// Connections of the candidate release (see Item.Connections).
	Connections []Connection `json:"connections,omitempty"`
	// EffectiveRevision of the candidate slot (see Item.EffectiveRevision).
	EffectiveRevision string `json:"effectiveRevision,omitempty"`
}

// Key identifies an item across snapshots.
func (i Item) Key() string { return i.AccountID + "/" + i.AgentID + "/" + i.Environment }

// Pool is the desired shared runtime infrastructure of a fleet.
type Pool struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Generation  int64           `json:"generation"`
	Digest      string          `json:"digest"`
	State       string          `json:"state"`
	ReplicasMin int             `json:"replicasMin"`
	ReplicasMax int             `json:"replicasMax"`
	Profile     json.RawMessage `json:"profile"`
	Placement   json.RawMessage `json:"placement"`
}

// Snapshot is the complete desired state of one fleet at one revision.
type Snapshot struct {
	FleetID  string `json:"fleetId"`
	Revision int64  `json:"revision"`
	// Digest covers Items and Pools, not the revision: the same content has the same digest.
	Digest string `json:"digest"`
	Items  []Item `json:"items"`
	Pools  []Pool `json:"pools"`
	// ControlEpoch is the incarnation of the control plane's desired state. A revision is compared
	// with an accepted one only within the same epoch: after a restore of the control database the
	// epoch changes and the snapshot is taken whatever its revision. Empty before epochs existed.
	ControlEpoch string `json:"controlEpoch,omitempty"`
	// SecretRevocations are the secret versions the fleet must stop opening: a grow-only set. The control plane sends
	// them only to an agent that said it handles them (GetSnapshotRequest.supports_secret_revocations). They are
	// covered by the digest when there are any; empty is omitted, so a snapshot without them keeps the digest it had.
	SecretRevocations []SecretRevocation `json:"secretRevocations,omitempty"`
}

// SecretRevocation names one revoked secret version. It carries no value and no time: the same set has the same
// digest whenever it is sent.
type SecretRevocation struct {
	AccountID   string `json:"accountId"`
	Environment string `json:"environment"`
	SecretRef   string `json:"secretRef"`
	VersionID   string `json:"versionId"`
}

// WithoutSecretRevocations returns the snapshot as an agent that does not handle revocations must receive it: the
// revocations removed first, then the digest computed over what is left, so that agent's Verify, which knows only
// items and pools, matches. The snapshot it is called on is not changed.
func (s Snapshot) WithoutSecretRevocations() Snapshot {
	s.SecretRevocations = nil
	s.Digest = s.ComputeDigest()
	return s
}

// WithoutEffectiveRevisions returns the snapshot as an agent that does not verify effective revisions must receive it:
// the revisions removed from every item and candidate, then the digest computed over what is left. The snapshot it is
// called on is not changed.
func (s Snapshot) WithoutEffectiveRevisions() Snapshot {
	items := make([]Item, len(s.Items))
	for i, it := range s.Items {
		it.EffectiveRevision = ""
		if it.Candidate != nil {
			c := *it.Candidate
			c.EffectiveRevision = ""
			it.Candidate = &c
		}
		items[i] = it
	}
	if s.Items != nil {
		s.Items = items
	}
	s.Digest = s.ComputeDigest()
	return s
}

// ComputeDigest returns the content digest of the snapshot's items and pools, and of its secret revocations when
// there are any. Without revocations the digest is exactly what it was before they existed.
func (s Snapshot) ComputeDigest() string {
	var body []byte
	if len(s.SecretRevocations) == 0 {
		body, _ = json.Marshal(struct {
			Items []Item `json:"items"`
			Pools []Pool `json:"pools"`
		}{s.Items, s.Pools})
	} else {
		body, _ = json.Marshal(struct {
			Items             []Item             `json:"items"`
			Pools             []Pool             `json:"pools"`
			SecretRevocations []SecretRevocation `json:"secretRevocations"`
		}{s.Items, s.Pools, s.SecretRevocations})
	}
	sum := sha256.Sum256(body)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Verify reports whether the snapshot still has the digest it claims.
func (s Snapshot) Verify() error {
	if s.ComputeDigest() != s.Digest {
		return errors.New("snapshot digest mismatch")
	}
	return nil
}

// StatusReport is what a fleet observed about one release it was asked to serve.
type StatusReport struct {
	AccountID   string `json:"accountId"`
	AgentID     string `json:"agentId"`
	Environment string `json:"environment"`
	Generation  int64  `json:"generation"`
	// Phase is Distributed, Applied, Ready, Degraded or Blocked.
	Phase   string `json:"phase"`
	Digest  string `json:"digest"`
	Message string `json:"message"`
	// CandidateDigest and CandidatePercent are the split the fleet applied: the candidate it serves
	// and its share. Both are empty when it serves no candidate.
	CandidateDigest  string `json:"candidateDigest,omitempty"`
	CandidatePercent int    `json:"candidatePercent,omitempty"`
	// EffectiveRevision and CandidateEffectiveRevision are the revisions the fleet's runtime confirmed it stored for the
	// stable and the candidate slot; empty when it confirmed none.
	EffectiveRevision          string `json:"effectiveRevision,omitempty"`
	CandidateEffectiveRevision string `json:"candidateEffectiveRevision,omitempty"`
}

// PoolStatus is what a fleet observed about a shared runtime pool.
type PoolStatus struct {
	PoolID             string          `json:"poolId"`
	ObservedGeneration int64           `json:"observedGeneration"`
	SourceDigest       string          `json:"sourceDigest"`
	ReadyReplicas      int             `json:"readyReplicas"`
	Conditions         json.RawMessage `json:"conditions"`
}

var digestFormat = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ReleaseDigest returns the content address of a release artifact.
func ReleaseDigest(artifact []byte) string {
	sum := sha256.Sum256(artifact)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// VerifyDigest reports whether a release artifact has the digest it was published under.
func VerifyDigest(artifact []byte, digest string) error {
	if !digestFormat.MatchString(digest) || ReleaseDigest(artifact) != digest {
		return errors.New("release digest mismatch")
	}
	return nil
}
