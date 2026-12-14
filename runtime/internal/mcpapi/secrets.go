// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package mcpapi

import (
	"context"
	"log/slog"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// SecretsToolForMethod maps the RPCs of the Secrets service that have an MCP tool: reading the state of a secret's
// versions and revoking one version (docs/architecture/design-secrets.md, section 5). IssueSecretIntakeGrant has no tool
// on purpose: its result is a credential, and a value must never pass through a model. No tool takes or returns a value;
// the service has none to give. The parity test holds this map to the service.
var SecretsToolForMethod = map[string]string{
	"Secrets/GetSecret":           "get_secret",
	"Secrets/RevokeSecretVersion": "revoke_secret",
}

// secretIDUsage says which form the id of a secret takes, the same form the CLI's `get secret ID` takes.
const secretIDUsage = "the id of the secret: the id segment of its reference, for example the model id of secret://models/{id} or the binding id of secret://mcp-bindings/{id}"

type getSecretInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	ID        string `json:"id" jsonschema:"the id of the secret: the id segment of its reference, for example the model id of secret://models/{id} or the binding id of secret://mcp-bindings/{id}"`
}

type revokeSecretInput struct {
	AccountID string `json:"account_id" jsonschema:"the account ID"`
	ID        string `json:"id" jsonschema:"the id of the secret: the id segment of its reference, for example the model id of secret://models/{id} or the binding id of secret://mcp-bindings/{id}"`
	VersionID string `json:"version_id" jsonschema:"the id of the version to revoke, as get_secret lists it"`
}

// checkSecretID refuses a whole reference or a kind/id path before the service is reached, with the form to use. The
// message never repeats the input: a person may have pasted a secret value into the field.
func checkSecretID(id string) error {
	if id == "" || strings.Contains(id, "/") {
		return status.Error(codes.InvalidArgument, "the id is not the id of a secret; pass the id segment without a slash: "+secretIDUsage)
	}
	return nil
}

func addSecretTools(server *mcp.Server, client controlplanev1.SecretsClient, logger *slog.Logger) {
	add(server, client, logger, SecretsToolForMethod["Secrets/GetSecret"],
		"Show the versions of a secret that were granted to fleets, with the state of each per environment: GRANTED, PENDING (revoked, not every fleet has confirmed), REVOKED (every fleet confirmed) or UNRESOLVED (a fleet could not apply the revocation). It never shows a value.", &mcp.ToolAnnotations{ReadOnlyHint: true},
		func(ctx context.Context, c controlplanev1.SecretsClient, in getSecretInput) (*controlplanev1.Secret, error) {
			if err := checkSecretID(in.ID); err != nil {
				return nil, err
			}
			return c.GetSecret(ctx, &controlplanev1.GetSecretRequest{AccountId: in.AccountID, Id: in.ID})
		})
	destructive := true
	add(server, client, logger, SecretsToolForMethod["Secrets/RevokeSecretVersion"],
		"Revoke one version of a secret: every fleet that holds it stops opening it after its next snapshot. It cannot be undone; a new value is a new version. Revoking a revoked version changes nothing. It needs the permission that manages the model or binding the secret belongs to. The result is the version's environment and state, never a value.", &mcp.ToolAnnotations{DestructiveHint: &destructive},
		func(ctx context.Context, c controlplanev1.SecretsClient, in revokeSecretInput) (*controlplanev1.SecretVersion, error) {
			if err := checkSecretID(in.ID); err != nil {
				return nil, err
			}
			return c.RevokeSecretVersion(ctx, &controlplanev1.RevokeSecretVersionRequest{AccountId: in.AccountID, Id: in.ID, VersionId: in.VersionID})
		})
}
