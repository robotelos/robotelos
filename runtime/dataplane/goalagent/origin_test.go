// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package goalagent

import (
	"testing"

	"github.com/robotelos/robotelos/protocol"
)

// The origin of a run carries the subject of the message that triggered it, so the engine can check the owner of a
// personal agent before it runs. The conversation supplies the channel, the caller class and the labels.
func TestOriginOfCarriesTheSubjectOfTheTriggeringMessage(t *testing.T) {
	c := protocol.ConversationContent{HomeAccount: "acct_1", Channel: "api", CallerClass: "robotelos-user", Labels: map[string]string{"team": "a"}}
	o := originOf(c, "par_alice")
	if o.Principal != "par_alice" {
		t.Fatalf("subject = %q, want the sender of the triggering message", o.Principal)
	}
	if o.Channel != "api" || o.CallerClass != "robotelos-user" || o.Labels["team"] != "a" {
		t.Fatalf("origin = %+v, want the channel, class and labels of the conversation", o)
	}
}
