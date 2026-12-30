// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participation

import (
	"fmt"
	"time"

	"github.com/robotelos/robotelos/runtime/dataplane/participationstore"
	"github.com/robotelos/robotelos/runtime/internal/domain/participationgrant"
	"github.com/robotelos/robotelos/voice/participation"
)

// This file is the one mapping from a verified grant to what the store keeps (robotelos/robotelos#532). Nothing in it comes
// from a request body.
//
// An invite is answered in this order (to be built in the endpoint, step C4):
//
//  1. [participationgrant.Verifier.Verify]; the activation of the path is that of the grant; the purpose is invite.
//  2. [StoreRequest] with the key of the grant itself (its account, call and generation), permission 0 and no names, then
//     [participationstore.Store.Compare], which checks only the fields of the digest. So it needs no current call. It writes
//     nothing.
//  3. Only when that is [participationstore.ErrNotFound]: the gate that answers 503 (first search not done, or the process
//     stops), [participationgrant.Claims.InviteUsableAt], the agent list of the operator, [EntryOf] with the key of the call
//     as the call source knows it now (ForCall refuses a grant for another call or generation), the claim of the call, then
//     [Call.Reserve]. The permission is at most what is left until stay_until.

// EntryOf is the request that the invite grant c permits in the call of key. resourceID is the name of the assistant and
// permission how long it may take part. A grant that is no invite, or is for another account, call or generation than key, is
// [participationgrant.ErrInvalid]: [Call.Reserve] stores under its own key, and an [participation.Entry] has no generation.
func EntryOf(c participationgrant.Claims, key participationstore.Key, permission time.Duration, resourceID string) (participation.Entry, error) {
	if err := c.ForCall(key.Account, key.Call, key.Generation); err != nil {
		return participation.Entry{}, fmt.Errorf("entry of a grant: %w", err)
	}
	if c.Purpose != participationgrant.Invite || c.ConsentRevision < 0 {
		return participation.Entry{}, fmt.Errorf("entry of a grant: %w: not an invite", participationgrant.ErrInvalid)
	}
	return participation.Entry{
		ID: c.Activation, ResourceID: resourceID, Grant: c.ID, ConsentRevision: uint64(c.ConsentRevision), Permission: permission,
		// Both people belong to the account of the call: a record has one account.
		Scope: participation.Scope{
			Call: c.Call, Agent: c.Agent, Audience: c.Audience,
			Owner: participation.Subject{Tenant: c.Account, Principal: c.Principal},
			Other: participation.Subject{Tenant: c.Account, Principal: c.Other},
		},
	}, nil
}

// StoreRequest is what [Call.Reserve] stores for the entry of [EntryOf], with the key to store it under.
func StoreRequest(c participationgrant.Claims, key participationstore.Key, permission time.Duration, provider, resourceID string) (
	participationstore.Key, participationstore.Request, error,
) {
	e, err := EntryOf(c, key, permission, resourceID)
	if err != nil {
		return participationstore.Key{}, participationstore.Request{}, err
	}
	return key, storeRequest(e, provider), nil
}

// Holds is nil when the holder of the grant c may see and take out the activation a, which was read under key: account, call,
// generation, activation and both people are those of the invite, and the holder is one of the two.
func Holds(c participationgrant.Claims, a participationstore.Activation, key participationstore.Key) error {
	if err := c.ForCall(key.Account, key.Call, key.Generation); err != nil {
		return fmt.Errorf("holder of a grant: %w", err)
	}
	if c.Activation != a.ID || c.Principal != a.Principal || (c.Holder != c.Principal && c.Holder != c.Other) ||
		!a.InvitedWith(key, otherOf(participation.Subject{Tenant: c.Account, Principal: c.Other})) {
		return fmt.Errorf("holder of a grant: %w: not of this activation", participationgrant.ErrInvalid)
	}
	return nil
}
