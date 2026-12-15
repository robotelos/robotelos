// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleet

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"unicode/utf8"
)

// ErrRevisionInput means the input of an effective revision cannot be encoded canonically: a required field is empty,
// a string is not valid UTF-8, or a server appears twice.
var ErrRevisionInput = errors.New("effective revision input refused")

// RevisionSchema is the version of the revision document. A different document gets a different number.
const RevisionSchema = 1

// RevisionInput is what an effective revision covers: one release of one agent in one environment and the MCP
// connections it reaches there (ADR 0049).
type RevisionInput struct {
	AccountID     string
	AgentID       string
	Environment   string
	ReleaseDigest string
	Connections   []Connection
}

// revisionConnection is one connection in the revision document. The server name and the slot are not part of it.
type revisionConnection struct {
	Server         string `json:"server"`
	ServerVersion  string `json:"serverVersion"`
	BindingVersion string `json:"bindingVersion"`
	Transport      string `json:"transport"`
	AuthType       string `json:"authType"`
	URL            string `json:"url"`
	SecretRef      string `json:"secretRef"`
}

type revisionDocument struct {
	Schema        int                  `json:"schema"`
	Account       string               `json:"account"`
	Agent         string               `json:"agent"`
	Environment   string               `json:"environment"`
	ReleaseDigest string               `json:"releaseDigest"`
	Connections   []revisionConnection `json:"connections"`
}

// RevisionDocument returns the canonical bytes an effective revision hashes: JSON of strings and integers in a fixed
// field order, connections sorted by server id, no HTML escaping, no trailing newline, [] when there are none.
func RevisionDocument(in RevisionInput) ([]byte, error) {
	for name, v := range map[string]string{"account": in.AccountID, "agent": in.AgentID, "environment": in.Environment, "release digest": in.ReleaseDigest} {
		if v == "" || !utf8.ValidString(v) {
			return nil, fmt.Errorf("%w: %s is empty or not UTF-8", ErrRevisionInput, name)
		}
	}
	doc := revisionDocument{
		Schema: RevisionSchema, Account: in.AccountID, Agent: in.AgentID, Environment: in.Environment,
		ReleaseDigest: in.ReleaseDigest, Connections: make([]revisionConnection, 0, len(in.Connections)),
	}
	seen := make(map[string]bool, len(in.Connections))
	for _, c := range in.Connections {
		rc := revisionConnection{
			Server: c.ServerID, ServerVersion: c.ServerVersionID, BindingVersion: c.BindingVersionID,
			Transport: c.TransportType, AuthType: c.AuthType, URL: c.URL, SecretRef: c.SecretRef,
		}
		if rc.Server == "" {
			return nil, fmt.Errorf("%w: a connection has no server id", ErrRevisionInput)
		}
		if seen[rc.Server] {
			return nil, fmt.Errorf("%w: server %q appears twice", ErrRevisionInput, rc.Server)
		}
		seen[rc.Server] = true
		for _, v := range []string{rc.Server, rc.ServerVersion, rc.BindingVersion, rc.Transport, rc.AuthType, rc.URL, rc.SecretRef} {
			if !utf8.ValidString(v) {
				return nil, fmt.Errorf("%w: a field of server %q is not UTF-8", ErrRevisionInput, c.ServerID)
			}
		}
		doc.Connections = append(doc.Connections, rc)
	}
	sort.Slice(doc.Connections, func(i, j int) bool { return doc.Connections[i].Server < doc.Connections[j].Server })
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRevisionInput, err)
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// EffectiveRevision returns "sha256:" and the hex SHA-256 of the revision document.
func EffectiveRevision(in RevisionInput) (string, error) {
	doc, err := RevisionDocument(in)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(doc)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// StableRevision is the effective revision of the item's stable slot: its release and its connections.
func (i Item) StableRevision() (string, error) {
	return EffectiveRevision(RevisionInput{
		AccountID: i.AccountID, AgentID: i.AgentID, Environment: i.Environment,
		ReleaseDigest: i.Digest, Connections: i.Connections,
	})
}

// CandidateRevision is the effective revision of the item's candidate slot. An item without a candidate has none.
func (i Item) CandidateRevision() (string, error) {
	if i.Candidate == nil {
		return "", fmt.Errorf("%w: the item has no candidate", ErrRevisionInput)
	}
	return EffectiveRevision(RevisionInput{
		AccountID: i.AccountID, AgentID: i.AgentID, Environment: i.Environment,
		ReleaseDigest: i.Candidate.Digest, Connections: i.Candidate.Connections,
	})
}

// candidateRevision is the revision the candidate carries, or "" without a candidate.
func (i Item) candidateRevision() string {
	if i.Candidate == nil {
		return ""
	}
	return i.Candidate.EffectiveRevision
}

// SetEffectiveRevisions sets the revision of every slot of the item, or of none: when one slot cannot be encoded both
// are cleared and the error is returned, so the item is sent without revisions. A revoke carries none.
func (i *Item) SetEffectiveRevisions() error {
	i.EffectiveRevision = ""
	if i.Candidate != nil {
		i.Candidate.EffectiveRevision = ""
	}
	if i.State == "REVOKED" {
		return nil
	}
	stable, err := i.StableRevision()
	if err != nil {
		return err
	}
	var candidate string
	if i.Candidate != nil {
		if candidate, err = i.CandidateRevision(); err != nil {
			return err
		}
		i.Candidate.EffectiveRevision = candidate
	}
	i.EffectiveRevision = stable
	return nil
}
