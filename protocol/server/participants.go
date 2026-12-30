// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"slices"
	"sort"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

// Roles a member can have. An agent's role is "participant".
const (
	roleOwner    = "owner"
	roleMember   = "member"
	roleGuest    = "guest"
	roleObserver = "observer"
)

func validRole(r string) bool {
	switch r {
	case roleOwner, roleMember, roleGuest, roleObserver:
		return true
	}
	return false
}

// conversationKind reads the kind ("direct" or "group") from the conversation state.
func conversationKind(r store.Reader) string {
	st, ok := r.Latest(protocol.TypeConversation, "")
	if !ok {
		return ""
	}
	var cc protocol.ConversationContent
	if json.Unmarshal(st.Event.Content, &cc) != nil {
		return ""
	}
	return cc.Kind
}

func isOwner(m store.Member) bool { return m.Membership == "join" && m.Role == roleOwner }

// joinedOwners counts the joined owners, optionally ignoring one participant.
func joinedOwners(r store.Reader, except string) int {
	n := 0
	for id, m := range r.Members() {
		if id != except && m.Kind == "member" && isOwner(m) {
			n++
		}
	}
	return n
}

// updateParticipant handles robotelos.update_participant. The rules:
//
//   - only a group conversation changes its participants (a direct one is one user
//     and one agent);
//   - an owner invites members, adds agents, changes roles and removes others;
//   - an invitee accepts for themself; anyone may leave;
//   - the last owner cannot leave or be demoted, so a conversation is never left
//     without someone who can run it;
//   - an agent belongs to the owner who added it and leaves with that owner.
func (s *Server) updateParticipant(ctx context.Context, tx store.Tx, p Principal, cmd protocol.Command) (protocol.Receipt, error) {
	var in protocol.UpdateParticipantContent
	if err := unmarshal(cmd.Content, &in); err != nil {
		return reject(cmd, protocol.CodeInvalidCommand, "content: "+err.Error()), nil
	}
	var target protocol.UpdateParticipantTarget
	if len(cmd.Target) > 0 {
		if err := unmarshal(cmd.Target, &target); err != nil {
			return reject(cmd, protocol.CodeInvalidCommand, "target: "+err.Error()), nil
		}
	}
	if in.Membership != "invite" && in.Membership != "join" && in.Membership != "leave" {
		return reject(cmd, protocol.CodeInvalidCommand, "membership must be invite, join or leave"), nil
	}
	if in.Role != "" && !validRole(in.Role) {
		return reject(cmd, protocol.CodeInvalidCommand, "role must be owner, member, guest or observer"), nil
	}
	self, _ := tx.Member(p.ID)
	deny := func(msg string) (protocol.Receipt, error) {
		return reject(cmd, protocol.CodeNotAuthorized, msg), nil
	}
	invalid := func(msg string) (protocol.Receipt, error) {
		return reject(cmd, protocol.CodeInvalidCommand, msg), nil
	}
	leaving := in.Membership == "leave"
	if conversationKind(tx) != "group" && (!leaving || target.ParticipantID != "") {
		return invalid("participants can only be changed in a group conversation")
	}

	var drafts []draft
	switch {
	case in.AgentID != "": // add an agent
		if target.ParticipantID != "" || in.Membership != "join" || in.Role != "" {
			return invalid("an agent is added with membership join, an agent_id and no target or role")
		}
		if !isOwner(self) {
			return deny("only an owner may add an agent")
		}
		if p.Via == "" {
			return deny(unknownPath)
		}
		spec, ok := s.agent(in.AgentID)
		if !ok {
			return reject(cmd, protocol.CodeUnknownTarget, "unknown agent"), nil
		}
		drafts = append(drafts, draft{
			typ: protocol.TypeParticipant, stateKey: new(protocol.NewID("par")),
			content: protocol.ParticipantContent{
				Kind: "agent", Role: "participant", Membership: "join", Display: spec.Display, Owner: p.ID, OwnerVia: p.Via,
				Agent: &protocol.AgentRef{AgentID: spec.ID, Version: spec.Version}, Verification: "authenticated",
			},
		})

	default:
		id := target.ParticipantID
		if id == "" {
			id = p.ID
		}
		cur, known := tx.Member(id)
		prev := currentParticipant(tx, id)
		switch in.Membership {
		case "invite":
			if !isOwner(self) {
				return deny("only an owner may invite")
			}
			if id == p.ID || (known && cur.Membership == "join") {
				return invalid("that participant has already joined")
			}
			if cur.Kind == "agent" {
				return invalid("agents are added with agent_id, not invited")
			}
			role := in.Role
			if role == "" {
				role = roleMember
			}
			drafts = append(drafts, draft{
				typ: protocol.TypeParticipant, stateKey: new(id),
				content: protocol.ParticipantContent{
					Kind: "member", Role: role, Membership: "invite", Display: in.Display, Verification: "unverified",
				},
			})

		case "join":
			switch {
			case !known:
				return reject(cmd, protocol.CodeNotParticipant, "you were not invited"), nil
			case cur.Membership == "invite" && id == p.ID: // accept an invitation
				if in.Role != "" && in.Role != cur.Role {
					return deny("you cannot choose your own role")
				}
				prev.Membership, prev.Display, prev.Verification = "join", p.Display, "authenticated"
				drafts = append(drafts, draft{typ: protocol.TypeParticipant, stateKey: new(id), content: prev})
			case cur.Membership == "join" && in.Role != "" && cur.Kind == "member": // change a role
				if !isOwner(self) {
					return deny("only an owner may change a role")
				}
				if cur.Role == roleOwner && in.Role != roleOwner && joinedOwners(tx, id) == 0 {
					return invalid("a conversation needs at least one owner")
				}
				prev.Role = in.Role
				drafts = append(drafts, draft{typ: protocol.TypeParticipant, stateKey: new(id), content: prev})
			default:
				return invalid("nothing to change")
			}

		case "leave":
			if !known || cur.Membership == "leave" {
				return reject(cmd, protocol.CodeNotParticipant, "that participant is not in the conversation"), nil
			}
			if id != p.ID && !isOwner(self) {
				return deny("only an owner may remove another participant")
			}
			if cur.Kind == "member" && isOwner(cur) && joinedOwners(tx, id) == 0 {
				return invalid("the last owner cannot leave; make someone else an owner first")
			}
			prev.Membership = "leave"
			drafts = append(drafts, draft{typ: protocol.TypeParticipant, stateKey: new(id), content: prev})
			// The agents a member added leave with them.
			members := tx.Members()
			ids := make([]string, 0, len(members))
			for aid := range members {
				ids = append(ids, aid)
			}
			sort.Strings(ids)
			for _, aid := range ids {
				if m := members[aid]; m.Kind == "agent" && m.Membership == "join" && m.Owner == id {
					a := currentParticipant(tx, aid)
					a.Membership = "leave"
					drafts = append(drafts, draft{typ: protocol.TypeParticipant, stateKey: new(aid), content: a})
				}
			}
		}
	}

	evs, err := s.appendAs(tx, cmd.ConversationID, p, cmd.CommandID, drafts)
	if err != nil {
		return protocol.Receipt{}, err
	}
	for _, d := range drafts {
		if pc, ok := d.content.(protocol.ParticipantContent); ok {
			s.metrics.Count(ctx, s.metrics.ParticipantChanges, 1, attr(telemetry.KeyMembership, pc.Membership), attr(telemetry.KeyKind, pc.Kind))
		}
	}
	return receiptFor(cmd.ConversationID, cmd, evs), nil
}

// unknownPath refuses to add an agent on a connection whose principal has no Via: who may answer the agent later depends
// on the path by which it was added.
const unknownPath = "an agent is added only on a connection whose sign-in path is known"

// currentParticipant returns the latest state of a participant, to carry over
// what a change does not touch.
func currentParticipant(r store.Reader, id string) protocol.ParticipantContent {
	var pc protocol.ParticipantContent
	if st, ok := r.Latest(protocol.TypeParticipant, id); ok {
		_ = json.Unmarshal(st.Event.Content, &pc)
	}
	return pc
}

// shouldReply says whether an agent answers a message. In a direct conversation
// it always does. In a group it answers only when it is mentioned, so people can
// talk to each other without the agents joining in.
func shouldReply(kind, agentParticipant string, mentions []string) bool {
	if kind != "group" {
		return true
	}
	return slices.Contains(mentions, agentParticipant)
}
