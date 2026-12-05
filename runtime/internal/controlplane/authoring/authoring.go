// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package authoring is the list of the Control API services through which people author the resources an agent is
// built from: models, prompts, skills, MCP servers and the agents themselves (their draft, versions and record), and the
// platform voice catalog they pick voices from, and the usage of an account and its allowance. A
// service on this list must be reachable from every surface, so the MCP adapter and the CLI each carry a table with one
// entry per RPC of every service here, and a test of each fails when an RPC has no tool or no command. A service that
// is added to the server without being added here fails the test of the platform API.
package authoring

import (
	"google.golang.org/protobuf/reflect/protoreflect"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// Services are the descriptors of the authoring services, in the order they were added.
func Services() []protoreflect.ServiceDescriptor {
	return []protoreflect.ServiceDescriptor{
		controlplanev1.File_robotelos_controlplane_v1_models_proto.Services().ByName("Models"),
		controlplanev1.File_robotelos_controlplane_v1_prompts_proto.Services().ByName("Prompts"),
		controlplanev1.File_robotelos_controlplane_v1_skills_proto.Services().ByName("Skills"),
		controlplanev1.File_robotelos_controlplane_v1_mcp_servers_proto.Services().ByName("McpServers"),
		controlplanev1.File_robotelos_controlplane_v1_platform_proto.Services().ByName("Agents"),
		controlplanev1.File_robotelos_controlplane_v1_test_fixtures_proto.Services().ByName("Personas"),
		controlplanev1.File_robotelos_controlplane_v1_test_fixtures_proto.Services().ByName("MockUsers"),
		controlplanev1.File_robotelos_controlplane_v1_channels_proto.Services().ByName("Channels"),
		controlplanev1.File_robotelos_controlplane_v1_voice_catalog_proto.Services().ByName("VoiceCatalog"),
		controlplanev1.File_robotelos_controlplane_v1_usage_proto.Services().ByName("Usage"),
		controlplanev1.File_robotelos_controlplane_v1_usage_proto.Services().ByName("UsageAdmin"),
		controlplanev1.File_robotelos_controlplane_v1_plans_proto.Services().ByName("PlanAdmin"),
		controlplanev1.File_robotelos_controlplane_v1_billing_proto.Services().ByName("Billing"),
	}
}

// Methods lists every RPC of every authoring service as "Service/Method", the form both tables key by.
func Methods() []string {
	var out []string
	for _, s := range Services() {
		for i := range s.Methods().Len() {
			out = append(out, string(s.Name())+"/"+string(s.Methods().Get(i).Name()))
		}
	}
	return out
}

// Names lists the names of the services, for a check that a server registers no authoring service that is missing here.
func Names() []string {
	var out []string
	for _, s := range Services() {
		out = append(out, string(s.FullName()))
	}
	return out
}
