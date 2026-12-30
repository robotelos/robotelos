// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package split chooses which release of an agent a new conversation runs, when an environment
// serves a stable release and a candidate, and keeps that choice for the life of the conversation.
//
// The choice is a pure function of the conversation id, the candidate release and the pointer, so
// every node of a cluster makes the same one without counting or coordinating. The share is
// therefore statistical, not exact. The first choice is stored (see Pins), which is what makes it
// final.
package split

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/robotelos/robotelos/releasestore"
	"github.com/robotelos/robotelos/runtime/internal/domain/selector"
)

// Variant says which of the two releases a conversation runs.
type Variant string

// The two variants.
const (
	Stable    Variant = "stable"
	Candidate Variant = "candidate"
)

// Reserved is the label prefix of attributes only the server sets.
const Reserved = "robotelos.io/"

// MaxConversationIDBytes bounds the id used as the hash input and the pin key.
const MaxConversationIDBytes = 256

// Errors of Select.
var (
	// ErrInvalidConversation means the conversation cannot be routed: no id, or labels that are
	// malformed or try to set an attribute the server owns.
	ErrInvalidConversation = errors.New("invalid conversation")
	// ErrInvalidMatch means the candidate's match cannot be read. The stable release is chosen.
	ErrInvalidMatch = errors.New("the candidate's match is not a valid selector")
)

// Attributes are what a match can look at. Channel and CallerClass are set by the server from the
// authenticated request; Labels are set by an authenticated caller when it creates the
// conversation. Nothing a client sends in a header or body reaches here directly.
type Attributes struct {
	Channel     string
	CallerClass string
	Labels      map[string]string
	// Principal is the principal the call comes from. It is not a label: no rollout matches on it.
	Principal string
	// Follows is set by the server for a conversation of a personal agent (ADR 0063 decision 1): it runs the release the
	// rollout makes eligible at each admission, not the one it was first pinned to. It counts only at the first admission,
	// when the pin is written.
	Follows bool
	// Cohort, set by the server only, is what a rollout places in a bucket instead of the conversation id: every conversation
	// of one cohort runs the same variant. A personal agent's conversations have its instance as their cohort (ADR 0063
	// decision 3), so one assistant, on every device and in every segment, is on one release. Empty is the conversation.
	Cohort string
}

// Conversation is what is known about a conversation when it starts.
type Conversation struct {
	ID         string
	Attributes Attributes
}

func (c Conversation) validate() error {
	if c.ID == "" || len(c.ID) > MaxConversationIDBytes {
		return fmt.Errorf("%w: the id must be 1 to %d bytes", ErrInvalidConversation, MaxConversationIDBytes)
	}
	if len(c.Attributes.Cohort) > MaxConversationIDBytes {
		return fmt.Errorf("%w: the cohort must be at most %d bytes", ErrInvalidConversation, MaxConversationIDBytes)
	}
	for k := range c.Attributes.Labels {
		if strings.HasPrefix(k, Reserved) {
			return fmt.Errorf("%w: label %q is reserved", ErrInvalidConversation, k)
		}
	}
	if err := selector.ValidateLabels(c.Attributes.Labels); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidConversation, err)
	}
	return nil
}

// matchLabels is the label set a match is evaluated over.
func (c Conversation) matchLabels() map[string]string {
	set := make(map[string]string, len(c.Attributes.Labels)+2)
	maps.Copy(set, c.Attributes.Labels)
	if c.Attributes.Channel != "" {
		set[Reserved+"channel"] = c.Attributes.Channel
	}
	if c.Attributes.CallerClass != "" {
		set[Reserved+"caller-class"] = c.Attributes.CallerClass
	}
	return set
}

// Choice is the release a conversation runs and why.
type Choice struct {
	Release releasestore.Release
	Variant Variant
	// Follows says that the conversation follows the eligible release: the choice holds for this admission only.
	Follows bool
}

// Bucket places a conversation, or a cohort, in 0 to 99 for a candidate. The candidate's release id is the
// salt, so two candidates do not sample the same conversations, and a rising share only adds
// conversations (a bucket below 10 is also below 30).
func Bucket(candidateReleaseID, key string) int {
	sum := sha256.Sum256([]byte(candidateReleaseID + "\x00" + key))
	return int(binary.BigEndian.Uint64(sum[:8]) % 100)
}

// bucketKey is what the rollout places in a bucket: the cohort when the server set one, else the conversation.
func (c Conversation) bucketKey() string {
	if c.Attributes.Cohort != "" {
		return c.Attributes.Cohort
	}
	return c.ID
}

// Select chooses the release for a new conversation: the candidate when its match holds and the
// bucket of the conversation, or of its cohort, is below its share, otherwise the stable release. With a match that
// cannot be read it returns the stable release together with ErrInvalidMatch, so a caller can
// serve and log it.
func Select(a releasestore.Active, c Conversation) (Choice, error) {
	if err := c.validate(); err != nil {
		return Choice{}, err
	}
	stable := Choice{Release: a.Stable, Variant: Stable}
	cand := a.Candidate
	if cand == nil {
		return stable, nil
	}
	sel, err := selector.Parse(cand.Match)
	if err != nil {
		return stable, fmt.Errorf("%w: %w", ErrInvalidMatch, err)
	}
	if !sel.Matches(c.matchLabels()) || Bucket(cand.ReleaseID, c.bucketKey()) >= cand.Percent {
		return stable, nil
	}
	return Choice{Release: cand.Release, Variant: Candidate}, nil
}
