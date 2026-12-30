// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

// TypeGoal is the state event of one goal of the person (ADR 0064): what an agent does for them and how it stands. The state key is the
// goal's handle, a random name that grants nothing. It is published only into a conversation whose one person is the goal's owner, is for
// showing only, and a client that does not show goals ignores it.
const TypeGoal = "robotelos.goal"

// The kinds of a goal.
const (
	GoalKindWork     = "work"     // one piece of work
	GoalKindStanding = "standing" // work that repeats
)

// GoalStateGone is the state of a goal that is not listed anymore and that was told as open before: the client takes it away.
const GoalStateGone = "GONE"

// GoalContent is the content of a robotelos.goal state event. State and Reason are codes; the client words them.
type GoalContent struct {
	// Revision grows with every change of the goals of the owner; a later revision of a key is newer.
	Revision int64  `json:"revision"`
	Kind     string `json:"kind"` // work or standing
	State    string `json:"state"`
	Reason   string `json:"reason,omitempty"`
	// Name is the goal in the person's words, as it was planned. It is data: never a key.
	Name string `json:"name"`
	// Done, Left and Uncertain count the steps that succeeded, that are still to come, and whose outcome is not known.
	Done      int `json:"done,omitempty"`
	Left      int `json:"left,omitempty"`
	Uncertain int `json:"uncertain,omitempty"`
	// Questions are the handles of the questions the goal waits for the person to answer.
	Questions []string `json:"questions,omitempty"`
	// Next and Until are times in RFC 3339: when a standing goal falls due next, and when a wait or watch is over. When a watch looks
	// again is not told: it moves with every look.
	Next  string `json:"next,omitempty"`
	Until string `json:"until,omitempty"`
	// Round is the latest round of a standing goal.
	Round *GoalRound `json:"round,omitempty"`
}

// GoalRound is the latest round of a standing goal.
type GoalRound struct {
	State     string   `json:"state"`
	Reason    string   `json:"reason,omitempty"`
	Questions []string `json:"questions,omitempty"`
}
