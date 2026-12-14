// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package mcpservers owns the MCP servers of an account, their tools, their bindings to the environments and the calls the
// control plane makes to them (docs/architecture/mcp-servers-slice.md). A server version is the contract of a server and
// the catalog of its tools; a binding holds the address and the credential reference of the server in one environment. Every call out goes through the mcpclient seam; this package never dials.
// It decides what a valid server is; the database repeats the same limits as constraints and enforces who may change
// one. The rules of single fields are declared in mcp_servers.proto and enforced before a request reaches this package.
// The value of a credential is never part of this package's input or output: it is written at the credential intake,
// which asks CredentialKind to judge it, and read here only to authenticate one call.
package mcpservers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/robotelos/robotelos/runtime/controlplane/core"
	"github.com/robotelos/robotelos/runtime/controlplane/mcpclient"
)

// ErrApprovalRequired means the tool needs an explicit confirmation that the caller did not give.
var ErrApprovalRequired = fmt.Errorf("%w: the tool needs an explicit confirmation", core.ErrFailedPrecondition)

// ErrArchived means the server is archived and is not called.
var ErrArchived = fmt.Errorf("%w: the MCP server is archived", core.ErrFailedPrecondition)

// maxCredentialBytes is the largest credential the intake accepts for a server: an api key or a password.
const maxCredentialBytes = 4096

// SecretRefPrefix starts the reference of every binding's credential.
const SecretRefPrefix = "secret://mcp-bindings/"

// SecretRefOf is the reference of a binding's credential.
func SecretRefOf(bindingID string) string { return SecretRefPrefix + bindingID }

// Environments are the names of the environments of an account.
var Environments = []string{"dev", "stg", "prod"}

// DefaultEnvironment is where a call goes when the caller does not say.
const DefaultEnvironment = "dev"

// AllEnvironments names the default binding of a server: it applies to every environment without a binding of its own.
const AllEnvironments = "all"

const maxURLBytes = 2048

// Client is what the service needs from the network. mcpclient.Client satisfies it.
type Client interface {
	Discover(ctx context.Context, target mcpclient.Target) (mcpclient.Discovery, error)
	CheckHealth(ctx context.Context, target mcpclient.Target) (time.Duration, error)
	CallTool(ctx context.Context, target mcpclient.Target, name string, arguments map[string]any) (mcpclient.CallResult, error)
}

// Credentials is what the service asks of the secret store: whether a value exists, the value to authenticate one call,
// and to remove it with its server. secretstore.Store satisfies it.
type Credentials interface {
	Has(ctx context.Context, accountID, ref string) (bool, error)
	Get(ctx context.Context, accountID, ref string) ([]byte, error)
	Delete(ctx context.Context, accountID, ref string) error
}

// Spec is what a caller states about a server: its name and its contract. It carries no address and no credential.
type Spec struct {
	Name             string
	Title            string
	Description      string
	Transport        string // streamable_http or sse; empty is sse
	AuthType         string // none, api_key or basic_auth; empty is none
	AuthConfig       map[string]string
	ForwardUserToken bool
}

// BindingSpec is what a caller states about the connection of a server in one environment: where it is. The credential
// of a binding is written at the credential intake, never here.
type BindingSpec struct {
	Environment string // dev, stg, prod or all (the default binding); required
	URL         string
}

// Server is a server with the state of its current version.
type Server struct {
	ID               string
	Name             string
	Title            string
	Description      string
	Transport        string
	AuthType         string
	AuthConfig       map[string]string
	ForwardUserToken bool
	// Version is the number of the current version, which moves only when what a version holds changes: the contract
	// (transport, authentication, forwarding) or the catalog of tools. It is the number a change names as expected_version.
	Version   int32
	VersionID string
	ToolCount int32
	// Environments are the environments the server is bound in.
	Environments []string
	ArchivedAt   *time.Time
	// LastSyncedAt is when the tools were last asked for.
	LastSyncedAt *time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Binding is the connection of a server in one environment, with the state of its current version.
type Binding struct {
	ID          string
	ServerID    string
	Environment string
	URL         string
	// SecretRef is the logical name of the credential (secret://mcp-bindings/<id>), the same for every version, so a
	// rotation changes the value behind it and no version.
	SecretRef string
	// HasCredential says whether the credential intake holds a value for SecretRef. The value is never read here.
	HasCredential    bool
	Status           string
	HealthPercentage *int32
	// Version is the number of the current version: the number a change names as expected_version.
	Version   int32
	VersionID string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Tool is a tool of a server with its current version.
type Tool struct {
	ID            string
	ServerID      string
	ServerName    string
	Name          string
	Title         string
	Description   string
	InputSchema   map[string]any
	OutputSchema  map[string]any
	Annotations   map[string]any
	NeedsApproval bool
	NeedsAuth     bool
	Version       int32
	VersionID     string // the id of the current version, which an agent release pins
	RemovedAt     *time.Time
}

// Attempt is one test call of a tool. A status of UNKNOWN means the outcome is not known.
type Attempt struct {
	ID          string
	ToolID      string
	Environment string
	// ServerVersionID and BindingVersionID are the versions the call was made against.
	ServerVersionID  string
	BindingVersionID string
	Status           string // PENDING, SUCCEEDED, FAILED or UNKNOWN
	Approved         bool
	Arguments        map[string]any
	Result           map[string]any
	Error            string
	CreatedAt        time.Time
	FinishedAt       *time.Time
}

var headerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

// normalize applies the defaults and the rules that read more than one field: what the authentication type needs in
// its settings, and nothing else in them.
func (s Spec) normalize() (Spec, error) {
	// A name shaped like an id is read as an id (issue #230); every kind refuses it on create and rename.
	if err := core.CheckNameIsNoID(s.Name); err != nil {
		return Spec{}, err
	}
	if s.Transport == "" {
		s.Transport = mcpclient.TransportSSE
	}
	if s.AuthType == "" {
		s.AuthType = "none"
	}
	cfg := make(map[string]string, len(s.AuthConfig))
	maps.Copy(cfg, s.AuthConfig)
	switch s.AuthType {
	case "none":
		// Settings of an authentication the server does not use are dropped, so a form that kept them stores the same server.
		cfg = map[string]string{}
	case "api_key":
		for k := range cfg {
			if k != "header" {
				return Spec{}, core.Errorf(core.ErrInvalid, "an api_key server takes only a header in its auth config, not %q", k)
			}
		}
		if h, ok := cfg["header"]; ok && !headerName.MatchString(h) {
			return Spec{}, core.Errorf(core.ErrInvalid, "the header of an api_key server is a header name of letters, digits and hyphens")
		}
	case "basic_auth":
		for k := range cfg {
			if k != "username" {
				return Spec{}, core.Errorf(core.ErrInvalid, "a basic_auth server takes only a username in its auth config, not %q", k)
			}
		}
		if strings.TrimSpace(cfg["username"]) == "" {
			return Spec{}, core.Errorf(core.ErrInvalid, "basic_auth needs a username in the auth config")
		}
	}
	s.AuthConfig = cfg
	return s, nil
}

// normalize checks the environment, which a binding always names, and the limits of an address.
func (b BindingSpec) normalize() (BindingSpec, error) {
	if b.Environment != AllEnvironments && !slices.Contains(Environments, b.Environment) {
		return BindingSpec{}, core.Errorf(core.ErrInvalid, "the environment of a binding is dev, stg, prod or all (the default binding)")
	}
	if b.URL == "" || len(b.URL) > maxURLBytes {
		return BindingSpec{}, core.Errorf(core.ErrInvalid, "the address of a binding is 1 to %d characters", maxURLBytes)
	}
	return b, nil
}

// pinned is what a version holds of the contract: the fields whose change makes a new version. A name, a title and a
// description are not part of it. The address and the credential are not the server's: they are the binding's.
func (s Spec) pinned() string {
	b, _ := json.Marshal([]any{s.Transport, s.AuthType, s.AuthConfig, s.ForwardUserToken})
	return string(b)
}

func (sv Server) spec() Spec {
	return Spec{
		Name: sv.Name, Title: sv.Title, Description: sv.Description, Transport: sv.Transport,
		AuthType: sv.AuthType, AuthConfig: sv.AuthConfig, ForwardUserToken: sv.ForwardUserToken,
	}
}

// definitionHash identifies a tool definition as the server gave it, with the approval it was given here.
func definitionHash(t mcpclient.Tool, needsApproval bool) string {
	b, _ := json.Marshal([]any{t.Title, t.Description, t.InputSchema, t.OutputSchema, t.ReadOnly, t.Destructive, needsApproval})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// authHeaders builds the headers that carry the authentication of a server.
func authHeaders(authType string, cfg map[string]string, secret string) map[string]string {
	headers := map[string]string{}
	switch authType {
	case "api_key":
		header := cfg["header"]
		if header == "" {
			header = "X-API-Key"
		}
		headers[header] = secret
	case "basic_auth":
		headers["Authorization"] = "Basic " + base64.StdEncoding.EncodeToString([]byte(cfg["username"]+":"+secret))
	}
	return headers
}

// applyOutcome sets the status of an attempt from what the call returned. Only an answer of the server that says the
// tool did not run is a failure; a timeout or a broken connection says nothing about whether the tool ran, so it is
// UNKNOWN: never a success and never a failure.
func (a *Attempt) applyOutcome(res mcpclient.CallResult, callErr error) {
	switch {
	case errors.Is(callErr, mcpclient.ErrRefused), errors.Is(callErr, mcpclient.ErrUnauthorized):
		a.Status, a.Error = "FAILED", callErr.Error()
	case errors.Is(callErr, mcpclient.ErrOutcomeUnknown):
		a.Status, a.Error = "UNKNOWN", callErr.Error()
	case callErr != nil:
		a.Status, a.Error = "UNKNOWN", callErr.Error()
	case res.IsError:
		a.Status, a.Error = "FAILED", strings.TrimSpace(res.Text)
		a.Result = map[string]any{"text": res.Text, "structured": res.Structured}
	default:
		a.Status = "SUCCEEDED"
		a.Result = map[string]any{"text": res.Text, "structured": res.Structured}
	}
}

// CheckCredential judges a value for a server: the api key or the password itself, one line of text. It runs at the
// credential intake, where the value arrives. A refusal says what is wrong and never repeats the value.
func CheckCredential(value []byte) error {
	value = bytes.TrimSpace(value)
	switch {
	case len(value) == 0:
		return core.Errorf(core.ErrInvalid, "the credential is empty")
	case len(value) > maxCredentialBytes:
		return core.Errorf(core.ErrInvalid, "the credential is longer than %d bytes", maxCredentialBytes)
	case !utf8.Valid(value) || bytes.IndexByte(value, 0) >= 0:
		return core.Errorf(core.ErrInvalid, "the credential is not text")
	case bytes.ContainsAny(value, "\r\n"):
		return core.Errorf(core.ErrInvalid, "an api key or a password is one line")
	}
	return nil
}

// CredentialKind is what the credential intake knows of the references of MCP server bindings: which references are
// theirs, which permission writes them, and whether a value fits the server it is for. It holds no state.
type CredentialKind struct{}

// Prefix is the start of every reference of an MCP server binding.
func (CredentialKind) Prefix() string { return SecretRefPrefix }

// Permission is what writing or deleting a binding's credential needs.
func (CredentialKind) Permission() core.Permission { return core.PermMcpManage }

// ReadPermission is what reading the state of the credential's versions needs.
func (CredentialKind) ReadPermission() core.Permission { return core.PermMcpRead }

// Describe says what the credential of a binding reaches: the default binding has one credential for every environment
// that has no binding of its own, a binding of an environment is used for that environment only.
func (CredentialKind) Describe(ctx context.Context, tx pgx.Tx, accountID, ref string) (string, error) {
	id := strings.TrimPrefix(ref, SecretRefPrefix)
	if !core.IsUUID(id) {
		return "", nil
	}
	var environment string
	err := tx.QueryRow(ctx, `SELECT COALESCE(e.environment_name::text, 'all') FROM mcp_server_bindings b
		LEFT JOIN environments e ON e.id = b.environment_id AND e.account_id = b.account_id
		WHERE b.id = $1 AND b.account_id = $2`, id, accountID).Scan(&environment)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("look up the MCP server binding of a credential: %w", err)
	}
	if environment == AllEnvironments {
		return "This is the credential of the DEFAULT binding of an MCP server: one credential shared by every environment that has no binding of its own", nil
	}
	return "This credential is used for the " + environment + " environment of an MCP server only", nil
}

// Check runs inside the intake's transaction, after the permission was checked. The reference must be that of a binding
// of the account; a value (nil when the credential is being deleted) must be a value for a server that authenticates.
func (CredentialKind) Check(ctx context.Context, tx pgx.Tx, accountID, ref string, value []byte) error {
	id := strings.TrimPrefix(ref, SecretRefPrefix)
	if !core.IsUUID(id) || SecretRefOf(id) != ref {
		return core.Errorf(core.ErrNotFound, "no MCP server binding has this credential reference")
	}
	var authType string
	err := tx.QueryRow(ctx, `SELECT v.auth_type FROM mcp_server_bindings b
		JOIN mcp_servers s ON s.id = b.server_id AND s.account_id = b.account_id
		JOIN mcp_server_versions v ON v.id = s.current_version_id AND v.account_id = s.account_id
		WHERE b.id = $1 AND b.account_id = $2`, id, accountID).Scan(&authType)
	if errors.Is(err, pgx.ErrNoRows) {
		return core.Errorf(core.ErrNotFound, "no MCP server binding has this credential reference")
	}
	if err != nil {
		return fmt.Errorf("look up the MCP server binding of a credential: %w", err)
	}
	if value == nil {
		return nil
	}
	if authType == "none" {
		return core.Errorf(core.ErrFailedPrecondition, "this MCP server does not authenticate: choose api_key or basic_auth before setting a credential")
	}
	return CheckCredential(value)
}
