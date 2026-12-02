// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The rules of an MCP server are declared on the messages in mcp_servers.proto and enforced by protovalidate on every transport.

func validMcpServer() *controlplanev1.McpServerSpec {
	return &controlplanev1.McpServerSpec{Name: "weather"}
}

func firstBinding() *controlplanev1.McpBindingSpec {
	return &controlplanev1.McpBindingSpec{Environment: "dev", Url: "https://mcp.example.test/mcp"}
}

func TestAnMcpServerThatIsWellFormedPasses(t *testing.T) {
	full := validMcpServer()
	full.Title, full.Description, full.Transport, full.AuthType = "Weather", "forecasts", "streamable_http", "api_key"
	full.AuthConfig, full.ForwardUserToken = map[string]string{"header": "X-Key"}, true
	for name, message := range map[string]proto.Message{
		"create a bare server":            &controlplanev1.CreateMcpServerRequest{AccountId: "a", Spec: validMcpServer(), InitialBinding: firstBinding()},
		"create a full server":            &controlplanev1.CreateMcpServerRequest{AccountId: "a", Spec: full, InitialBinding: firstBinding()},
		"update with a version":           &controlplanev1.UpdateMcpServerRequest{AccountId: "a", ServerId: "s", Spec: validMcpServer(), ExpectedVersion: new(int32(1))},
		"update forced":                   &controlplanev1.UpdateMcpServerRequest{AccountId: "a", ServerId: "s", Spec: validMcpServer(), Force: true},
		"archive with a version":          &controlplanev1.ArchiveMcpServerRequest{AccountId: "a", ServerId: "s", ExpectedVersion: new(int32(3))},
		"unarchive forced":                &controlplanev1.UnarchiveMcpServerRequest{AccountId: "a", ServerId: "s", Force: true},
		"delete with a version":           &controlplanev1.DeleteMcpServerRequest{AccountId: "a", ServerId: "s", ExpectedVersion: new(int32(3))},
		"create with the default binding": &controlplanev1.CreateMcpServerRequest{AccountId: "a", Spec: validMcpServer(), InitialBinding: &controlplanev1.McpBindingSpec{Environment: "all", Url: "https://mcp.example.test/mcp"}},
		"a binding for all environments":  &controlplanev1.CreateMcpBindingRequest{AccountId: "a", ServerId: "s", Binding: &controlplanev1.McpBindingSpec{Environment: "all", Url: "https://mcp.example.test/mcp"}},
		"a read of the default binding":   &controlplanev1.GetMcpBindingRequest{AccountId: "a", ServerId: "s", Environment: "all"},
		"create bound in stg":             &controlplanev1.CreateMcpServerRequest{AccountId: "a", Spec: validMcpServer(), InitialBinding: &controlplanev1.McpBindingSpec{Environment: "stg", Url: "https://mcp.example.test/mcp"}},
		"sync":                            &controlplanev1.SyncMcpServerToolsRequest{AccountId: "a", ServerId: "s"},
		"sync through prod":               &controlplanev1.SyncMcpServerToolsRequest{AccountId: "a", ServerId: "s", Environment: "prod"},
		"a credential link":               &controlplanev1.CreateMcpBindingCredentialLinkRequest{AccountId: "a", ServerId: "s", Environment: "dev"},
		"a call":                          &controlplanev1.CallMcpToolRequest{AccountId: "a", ToolId: "t"},
		"a binding":                       &controlplanev1.CreateMcpBindingRequest{AccountId: "a", ServerId: "s", Binding: &controlplanev1.McpBindingSpec{Environment: "dev", Url: "https://mcp.example.test/mcp"}},
		"a binding read":                  &controlplanev1.GetMcpBindingRequest{AccountId: "a", ServerId: "s", Environment: "dev"},
		"a binding change":                &controlplanev1.UpdateMcpBindingRequest{AccountId: "a", ServerId: "s", Environment: "stg", Url: "https://mcp.example.test/mcp", ExpectedVersion: new(int32(2))},
		"a forced binding":                &controlplanev1.UpdateMcpBindingRequest{AccountId: "a", ServerId: "s", Environment: "stg", Url: "https://mcp.example.test/mcp", Force: true},
		"a binding delete":                &controlplanev1.DeleteMcpBindingRequest{AccountId: "a", ServerId: "s", Environment: "prod", ExpectedVersion: new(int32(1))},
	} {
		if err := validate(t, message); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAChangeToAnMcpServerThatNamesNoVersionAndDoesNotForceIsRefusedNamingTheRule(t *testing.T) {
	for name, message := range map[string]proto.Message{
		"update":         &controlplanev1.UpdateMcpServerRequest{AccountId: "a", ServerId: "s", Spec: validMcpServer()},
		"archive":        &controlplanev1.ArchiveMcpServerRequest{AccountId: "a", ServerId: "s"},
		"unarchive":      &controlplanev1.UnarchiveMcpServerRequest{AccountId: "a", ServerId: "s"},
		"delete":         &controlplanev1.DeleteMcpServerRequest{AccountId: "a", ServerId: "s"},
		"binding update": &controlplanev1.UpdateMcpBindingRequest{AccountId: "a", ServerId: "s", Environment: "dev", Url: "https://mcp.example.test/mcp"},
		"binding delete": &controlplanev1.DeleteMcpBindingRequest{AccountId: "a", ServerId: "s", Environment: "dev"},
		"update at 0":    &controlplanev1.UpdateMcpBindingRequest{AccountId: "a", ServerId: "s", Environment: "dev", Url: "https://mcp.example.test/mcp", ExpectedVersion: new(int32(0))},
	} {
		err := validate(t, message)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if !strings.Contains(err.Error(), "expected_version must be at least 1 unless force is set") {
			t.Errorf("%s: the error does not name the rule: %v", name, err)
		}
	}
}

func TestTheFieldsOfAnMcpServerAreChecked(t *testing.T) {
	with := func(change func(*controlplanev1.McpServerSpec)) *controlplanev1.CreateMcpServerRequest {
		s := validMcpServer()
		change(s)
		return &controlplanev1.CreateMcpServerRequest{AccountId: "a", Spec: s, InitialBinding: firstBinding()}
	}
	for name, message := range map[string]proto.Message{
		"no spec":                                &controlplanev1.CreateMcpServerRequest{AccountId: "a", InitialBinding: firstBinding()},
		"no first binding":                       &controlplanev1.CreateMcpServerRequest{AccountId: "a", Spec: validMcpServer()},
		"a first binding without an environment": &controlplanev1.CreateMcpServerRequest{AccountId: "a", Spec: validMcpServer(), InitialBinding: &controlplanev1.McpBindingSpec{Url: "https://x.test"}},
		"a call made in all":                     &controlplanev1.SyncMcpServerToolsRequest{AccountId: "a", ServerId: "s", Environment: "all"},
		"a call without a binding spec":          &controlplanev1.CreateMcpBindingRequest{AccountId: "a", ServerId: "s", Binding: &controlplanev1.McpBindingSpec{Environment: "", Url: "https://x.test"}},
		"no account":                             &controlplanev1.CreateMcpServerRequest{Spec: validMcpServer(), InitialBinding: firstBinding()},
		"an empty name":                          with(func(s *controlplanev1.McpServerSpec) { s.Name = "" }),
		"a name of 65":                           with(func(s *controlplanev1.McpServerSpec) { s.Name = strings.Repeat("n", 65) }),
		"a name with a space":                    with(func(s *controlplanev1.McpServerSpec) { s.Name = "my server" }),
		"a name that starts a dash":              with(func(s *controlplanev1.McpServerSpec) { s.Name = "-weather" }),
		"a title of 201":                         with(func(s *controlplanev1.McpServerSpec) { s.Title = strings.Repeat("t", 201) }),
		"a description of 2001":                  with(func(s *controlplanev1.McpServerSpec) { s.Description = strings.Repeat("d", 2001) }),
		"no address on a binding":                &controlplanev1.CreateMcpBindingRequest{AccountId: "a", ServerId: "s", Binding: &controlplanev1.McpBindingSpec{}},
		"an address that is no URL":              &controlplanev1.CreateMcpBindingRequest{AccountId: "a", ServerId: "s", Binding: &controlplanev1.McpBindingSpec{Environment: "dev", Url: "not a url"}},
		"an address of 2049":                     &controlplanev1.CreateMcpBindingRequest{AccountId: "a", ServerId: "s", Binding: &controlplanev1.McpBindingSpec{Environment: "dev", Url: "https://x.test/" + strings.Repeat("a", 2040)}},
		"an unknown environment":                 &controlplanev1.CreateMcpServerRequest{AccountId: "a", Spec: validMcpServer(), InitialBinding: &controlplanev1.McpBindingSpec{Environment: "qa", Url: "https://x.test"}},
		"an environment on a read":               &controlplanev1.GetMcpBindingRequest{AccountId: "a", ServerId: "s"},
		"an environment on a sync":               &controlplanev1.SyncMcpServerToolsRequest{AccountId: "a", ServerId: "s", Environment: "production"},
		"no binding":                             &controlplanev1.CreateMcpBindingRequest{AccountId: "a", ServerId: "s"},
		"an unknown transport":                   with(func(s *controlplanev1.McpServerSpec) { s.Transport = "carrier-pigeon" }),
		"an unknown auth type":                   with(func(s *controlplanev1.McpServerSpec) { s.AuthType = "oauth2" }),
		"an empty auth config key":               with(func(s *controlplanev1.McpServerSpec) { s.AuthConfig = map[string]string{"": "x"} }),
		"a negative version":                     &controlplanev1.UpdateMcpServerRequest{AccountId: "a", ServerId: "s", Spec: validMcpServer(), ExpectedVersion: new(int32(-1))},
		"no server on a link":                    &controlplanev1.CreateMcpBindingCredentialLinkRequest{AccountId: "a", Environment: "dev"},
		"no tool on a call":                      &controlplanev1.CallMcpToolRequest{AccountId: "a"},
	} {
		if err := validate(t, message); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
