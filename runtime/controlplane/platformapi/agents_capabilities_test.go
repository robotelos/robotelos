// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"reflect"
	"testing"

	"github.com/robotelos/robotelos/runtime/controlplane/agents"
)

func TestAgentCapabilitiesSurviveTheAPIRoundTrip(t *testing.T) {
	spec := agents.Spec{ModelVersionID: "m", Capabilities: []agents.CapabilityPin{{
		Capability: "calendar.busy", ServerID: "s", Tool: "freebusy", Access: "read",
		Input: map[string]string{"from": "start", "to": "end"}, Output: map[string]string{"busy": "events"},
	}}}
	got := specFromProto(specToProto(spec))
	if !reflect.DeepEqual(got.Capabilities, spec.Capabilities) {
		t.Fatalf("capabilities = %+v, want %+v", got.Capabilities, spec.Capabilities)
	}
}
