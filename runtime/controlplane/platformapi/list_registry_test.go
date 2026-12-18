// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	_ "github.com/robotelos/robotelos/api/robotelos/controlplane/v1" // registers the descriptors
)

// paginatedLists are the lists of authored resources: every one pages and orders by the convention of
// core/page (AIP-158 and AIP-132) and says how many rows match. A new list RPC of the Control API is either added
// here, with its response field, or to exemptLists with the reason it is not paged.
var paginatedLists = map[string]struct{ rows, orderBy string }{
	"ListModels":         {"models", "name"},
	"ListPrompts":        {"prompts", "name"},
	"ListPromptVersions": {"versions", "version"},
	"ListSkills":         {"skills", "name"},
	"ListSkillVersions":  {"versions", "version"},
	"ListMcpServers":     {"servers", "name"},
	"ListPersonas":       {"personas", "name"},
	"ListMockUsers":      {"mock_users", "name"},
	"ListChannels":       {"channels", "sort_order"},
	"ListMcpTools":       {"tools", "name"},
	"ListAgents":         {"agents", "name"},
	"ListAgentReleases":  {"releases", "number"},
}

// exemptLists are the other lists, each with why it is not paged by the page and order_by of the authored resources.
var exemptLists = map[string]string{
	"ListAccounts":              "the accounts of one user: a handful, read once at sign-in",
	"ListInvoices":              "the bill preview and at most 24 past invoices of one account, newest first: a fixed bound, no cursor",
	"ListMemberBudgets":         "at most one budget per member of one account, and an account has a few dozen members; the same rows come with the usage report",
	"ListPlans":                 "the platform plan catalog, every version of every plan: tens of rows, read by a platform administrator only",
	"ListEnvironments":          "the fixed environments of an account (dev, stg, prod)",
	"ListPermissions":           "the fixed permissions of the roles",
	"ListMcpBindings":           "at most four: one per environment and the default; the response also carries the resolution per environment",
	"ListDeployments":           "the deployments of one agent, one per environment; page_size only (rollout line of the control plane)",
	"ListPromotions":            "the promotions of one agent, newest first; page_size only (rollout line of the control plane)",
	"ListAgentRolloutRevisions": "the history of one rollout, newest first; page_size only (rollout line of the control plane)",
	"ListAuditEvents":           "an event stream: a cursor of its own (page_token), no total",
	"ListFleetEvents":           "an event stream: a cursor of its own (page_token), no total",
	"ListFleetEventsOfFleet":    "an event stream: a cursor of its own (page_token), no total",
	"ListAccountFleets":         "the fleets granted to one account: few, platform-owned",
	"ListFleets":                "the fleets of the platform operator: few, not tenant data",
	"ListRuntimePools":          "the pools of one fleet: few, not tenant data",
	"ListSelectableVoices":      "the approved platform reference set is loaded as a whole so the agent form can filter language matches locally",
	"ListVoiceCatalog":          "the provider catalog is loaded as a whole so admins can filter and bulk curate the shared reference set",
	"ListMcpOAuthClients":       "the MCP clients that registered themselves with the authorization server: a handful, loaded as a whole for the platform administrators' filterable table",
	"ListPlatformAccounts":      "the accounts of every tenant, for platform administrators only; pages by page number as the copied accounts table does",
}

func TestEveryListRPCIsPagedByTheConventionOrSaysWhyItIsNot(t *testing.T) {
	seen := map[string]bool{}
	protoregistry.GlobalFiles.RangeFilesByPackage("robotelos.controlplane.v1", func(fd protoreflect.FileDescriptor) bool {
		for i := range fd.Services().Len() {
			methods := fd.Services().Get(i).Methods()
			for j := range methods.Len() {
				m := methods.Get(j)
				name := string(m.Name())
				if !strings.HasPrefix(name, "List") {
					continue
				}
				seen[name] = true
				if why, ok := exemptLists[name]; ok {
					if strings.TrimSpace(why) == "" {
						t.Errorf("%s is exempt without a reason", name)
					}
					if _, both := paginatedLists[name]; both {
						t.Errorf("%s is both paged and exempt", name)
					}
					continue
				}
				want, ok := paginatedLists[name]
				if !ok {
					t.Errorf("%s is a list of the Control API that is neither in paginatedLists nor in exemptLists: page it with core/page (page_size, page_token, order_by, next_page_token, total_size) or say why not", name)
					continue
				}
				in, out := m.Input(), m.Output()
				for field, kind := range map[string]protoreflect.Kind{"page_size": protoreflect.Int32Kind, "page_token": protoreflect.StringKind, "order_by": protoreflect.StringKind} {
					if f := in.Fields().ByName(protoreflect.Name(field)); f == nil || f.Kind() != kind || f.IsList() {
						t.Errorf("%s: the request %s has no %s of kind %s", name, in.Name(), field, kind)
					}
				}
				for field, kind := range map[string]protoreflect.Kind{"next_page_token": protoreflect.StringKind, "total_size": protoreflect.Int32Kind} {
					if f := out.Fields().ByName(protoreflect.Name(field)); f == nil || f.Kind() != kind || f.IsList() {
						t.Errorf("%s: the response %s has no %s of kind %s", name, out.Name(), field, kind)
					}
				}
				if f := out.Fields().ByName(protoreflect.Name(want.rows)); f == nil || !f.IsList() {
					t.Errorf("%s: the response %s has no repeated %s", name, out.Name(), want.rows)
				}
				for _, gone := range []string{"page", "page_count", "total"} {
					if in.Fields().ByName(protoreflect.Name(gone)) != nil || out.Fields().ByName(protoreflect.Name(gone)) != nil {
						t.Errorf("%s still has the page number field %q of the old convention", name, gone)
					}
				}
			}
		}
		return true
	})
	for name := range paginatedLists {
		if !seen[name] {
			t.Errorf("paginatedLists names %s, which is no RPC any more", name)
		}
	}
	for name := range exemptLists {
		if !seen[name] {
			t.Errorf("exemptLists names %s, which is no RPC any more", name)
		}
	}
}
