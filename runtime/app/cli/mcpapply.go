// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// mcpBindingFile is one binding of an McpServer file: where it applies and the address of the server there. A
// credential is never part of a file.
type mcpBindingFile struct {
	Environment string `yaml:"environment"`
	URL         string `yaml:"url"`
}

// mcpServerFile is what an McpServer file states, with the defaults of the server applied to the contract.
type mcpServerFile struct {
	name       string
	generation *int64
	spec       *controlplanev1.McpServerSpec
	transport  string // normalised: empty is sse
	authType   string // normalised: empty is none
	authConfig map[string]string
	bindings   []mcpBindingFile // the order of creation: specific environments in file order, all last
}

// normalisedMcpContract applies what the server applies before it compares or stores a spec: an empty transport is
// sse, an empty auth type is none, and the auth config of none is dropped.
func normalisedMcpContract(transport, authType string, authConfig map[string]string) (string, string, map[string]string) {
	if transport == "" {
		transport = "sse"
	}
	if authType == "" {
		authType = "none"
	}
	cfg := map[string]string{}
	if authType != "none" {
		maps.Copy(cfg, authConfig)
	}
	return transport, authType, cfg
}

func buildApplyMcpServer(label string, raw []byte) (applier, error) {
	var doc struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
		Metadata   struct {
			Name       string `yaml:"name"`
			Generation *int64 `yaml:"generation"`
		} `yaml:"metadata"`
		Status any `yaml:"status"` // written by get, ignored by apply
		Spec   struct {
			Title            string            `yaml:"title"`
			Description      string            `yaml:"description"`
			Transport        string            `yaml:"transport"`
			AuthType         string            `yaml:"authType"`
			AuthConfig       map[string]string `yaml:"authConfig"`
			ForwardUserToken bool              `yaml:"forwardUserToken"`
			Bindings         []mcpBindingFile  `yaml:"bindings"`
		} `yaml:"spec"`
	}
	if err := decodeStrict(label, raw, &doc); err != nil {
		return nil, err
	}
	meta, s := doc.Metadata, doc.Spec
	if meta.Name == "" {
		return nil, fmt.Errorf("%s: metadata.name is required", label)
	}
	if g := meta.Generation; g != nil && (*g < 1 || *g > math.MaxInt32) {
		return nil, fmt.Errorf("%s: metadata.generation must be an MCP server version between 1 and %d, got %d", label, math.MaxInt32, *g)
	}
	if len(s.Bindings) == 0 {
		return nil, fmt.Errorf("%s: spec.bindings needs at least one binding: a server is created with its first binding, and its address is the binding's", label)
	}
	seen := map[string]bool{}
	var specific, all []mcpBindingFile
	for i, b := range s.Bindings {
		switch b.Environment {
		case "dev", "stg", "prod", "all":
		default:
			return nil, fmt.Errorf("%s: spec.bindings[%d].environment must be dev, stg, prod or all, got %q", label, i, b.Environment)
		}
		if strings.TrimSpace(b.URL) == "" {
			return nil, fmt.Errorf("%s: spec.bindings[%d] (%s) needs a url", label, i, b.Environment)
		}
		if seen[b.Environment] {
			return nil, fmt.Errorf("%s: spec.bindings lists environment %s twice", label, b.Environment)
		}
		seen[b.Environment] = true
		if b.Environment == "all" {
			all = append(all, b)
		} else {
			specific = append(specific, b)
		}
	}
	f := &mcpServerFile{name: meta.Name, generation: meta.Generation, bindings: append(specific, all...)}
	f.transport, f.authType, f.authConfig = normalisedMcpContract(s.Transport, s.AuthType, s.AuthConfig)
	f.spec = &controlplanev1.McpServerSpec{
		Name: meta.Name, Title: s.Title, Description: s.Description, Transport: s.Transport, AuthType: s.AuthType,
		AuthConfig: s.AuthConfig, ForwardUserToken: s.ForwardUserToken,
	}
	return func(ctx context.Context, c platformClients, acct string) (applyResult, error) {
		return applyStoredMcpServer(ctx, c, acct, f)
	}, nil
}

// mcpProgress collects what an apply did, so that a failure part way can say what stays and what remains.
type mcpProgress struct {
	name  string
	lines []string
	more  []proto.Message
}

func (p *mcpProgress) binding(env, outcome string, b *controlplanev1.McpBinding) {
	p.lines = append(p.lines, fmt.Sprintf("binding %s/%s %s", p.name, env, outcome))
	if b != nil {
		p.more = append(p.more, withoutSecretRef(b))
	}
}

// withoutSecretRef copies a binding without its secret reference: apply output never carries one.
func withoutSecretRef(b *controlplanev1.McpBinding) *controlplanev1.McpBinding {
	out := proto.Clone(b).(*controlplanev1.McpBinding)
	out.SecretRef = ""
	return out
}

// createBindings creates the bindings of the file that the server does not have, in order.
func createMcpBindings(ctx context.Context, c platformClients, acct, serverID string, p *mcpProgress, todo []mcpBindingFile) error {
	for i, b := range todo {
		created, err := c.McpServers.CreateMcpBinding(ctx, &controlplanev1.CreateMcpBindingRequest{
			AccountId: acct, ServerId: serverID, Binding: &controlplanev1.McpBindingSpec{Environment: b.Environment, Url: b.URL},
		})
		if err != nil {
			remaining := make([]string, 0, len(todo)-i)
			for _, r := range todo[i:] {
				remaining = append(remaining, p.name+"/"+r.Environment)
			}
			return fmt.Errorf("create binding %s/%s: %w; done and kept: %s; remaining: %s; apply again completes the rest",
				p.name, b.Environment, err, strings.Join(p.lines, ", "), strings.Join(remaining, ", "))
		}
		p.binding(b.Environment, "created", created)
	}
	return nil
}

func (p *mcpProgress) result(server *controlplanev1.McpServer) applyResult {
	return applyResult{line: strings.Join(p.lines, "\n"), message: server, more: p.more}
}

func applyStoredMcpServer(ctx context.Context, c platformClients, acct string, f *mcpServerFile) (applyResult, error) {
	stored, err := findMcpServer(ctx, c, acct, f.name)
	if err != nil {
		return applyResult{}, err
	}
	p := &mcpProgress{name: f.name}
	if stored == nil {
		if f.generation != nil {
			return applyResult{}, fmt.Errorf("metadata.generation is %d, but no MCP server %q exists to be at that version; remove the generation to create it", *f.generation, f.name)
		}
		first := f.bindings[0]
		saved, err := c.McpServers.CreateMcpServer(ctx, &controlplanev1.CreateMcpServerRequest{
			AccountId: acct, Spec: f.spec, InitialBinding: &controlplanev1.McpBindingSpec{Environment: first.Environment, Url: first.URL},
		})
		if err != nil {
			return applyResult{}, fmt.Errorf("create MCP server %q: %w", f.name, err)
		}
		p.lines = append(p.lines, fmt.Sprintf("mcp-server/%s created version %d", f.name, saved.GetVersion()))
		p.binding(first.Environment, "created", nil)
		if err := createMcpBindings(ctx, c, acct, saved.GetId(), p, f.bindings[1:]); err != nil {
			return applyResult{}, err
		}
		return p.result(saved), nil
	}

	// The version and the stored spec are read once; everything is checked before the first write.
	current, err := c.McpServers.GetMcpServer(ctx, &controlplanev1.GetMcpServerRequest{AccountId: acct, ServerId: stored.GetId()})
	if err != nil {
		return applyResult{}, fmt.Errorf("read MCP server %q: %w", f.name, err)
	}
	version := current.GetVersion()
	if g := f.generation; g != nil && *g != int64(version) {
		return applyResult{}, fmt.Errorf("metadata.generation is %d, but the stored MCP server %q is at version %d; nothing was written", *g, f.name, version)
	}
	listed, err := c.McpServers.ListMcpBindings(ctx, &controlplanev1.ListMcpBindingsRequest{AccountId: acct, ServerId: current.GetId()})
	if err != nil {
		return applyResult{}, fmt.Errorf("list the bindings of MCP server %q: %w", f.name, err)
	}
	byEnv := map[string]*controlplanev1.McpBinding{}
	for _, b := range listed.GetBindings() {
		byEnv[b.GetEnvironment()] = b
	}
	refusals := planMcpBindings(f, current, byEnv)
	refusals = append(mcpContractRefusals(f, current), refusals...)
	if len(refusals) > 0 {
		return applyResult{}, fmt.Errorf("MCP server %q is not changed: apply never changes how an existing connection is reached; nothing was written:\n  - %s", f.name, strings.Join(refusals, "\n  - "))
	}

	server := current
	archived := ""
	if current.GetArchivedAt() != nil {
		archived = " (archived)"
	}
	if current.GetTitle() != f.spec.GetTitle() || current.GetDescription() != f.spec.GetDescription() {
		spec := mcpServerSpecOf(current) // the update replaces the whole spec: only title and description are the file's
		spec.Title, spec.Description = f.spec.GetTitle(), f.spec.GetDescription()
		server, err = c.McpServers.UpdateMcpServer(ctx, &controlplanev1.UpdateMcpServerRequest{AccountId: acct, ServerId: current.GetId(), Spec: spec, ExpectedVersion: &version})
		if err != nil {
			return applyResult{}, mcpServerConflict(err, f.name, version)
		}
		p.lines = append(p.lines, fmt.Sprintf("mcp-server/%s changed: was version %d (updated_at %s), now version %d%s", f.name, version, formatTime(current.GetUpdatedAt()), server.GetVersion(), archived))
	} else {
		p.lines = append(p.lines, fmt.Sprintf("mcp-server/%s unchanged version %d%s", f.name, version, archived))
	}
	// Report the bindings of the file in order; the ones the server lacks are created.
	var missing []mcpBindingFile
	for _, b := range f.bindings {
		if have := byEnv[b.Environment]; have != nil {
			p.binding(b.Environment, "unchanged", have)
		} else {
			missing = append(missing, b)
		}
	}
	if err := createMcpBindings(ctx, c, acct, current.GetId(), p, missing); err != nil {
		return applyResult{}, err
	}
	return p.result(server), nil
}

// mcpContractRefusals names every field of the connection contract that the file would change on a stored server.
func mcpContractRefusals(f *mcpServerFile, current *controlplanev1.McpServer) []string {
	transport, authType, cfg := normalisedMcpContract(current.GetTransport(), current.GetAuthType(), current.GetAuthConfig())
	var out []string
	refuse := func(field string, stored, file any) {
		out = append(out, fmt.Sprintf("spec.%s is %v in the stored server and %v in the file; change it with \"robotelos mcp-server update\"", field, stored, file))
	}
	if transport != f.transport {
		refuse("transport", fmt.Sprintf("%q", transport), fmt.Sprintf("%q", f.transport))
	}
	if authType != f.authType {
		refuse("authType", fmt.Sprintf("%q", authType), fmt.Sprintf("%q", f.authType))
	}
	if !maps.Equal(cfg, f.authConfig) {
		refuse("authConfig", cfg, f.authConfig)
	}
	if current.GetForwardUserToken() != f.spec.GetForwardUserToken() {
		refuse("forwardUserToken", current.GetForwardUserToken(), f.spec.GetForwardUserToken())
	}
	return out
}

// planMcpBindings checks each binding of the file against the stored ones, against the stored bindings only, and
// returns what is refused.
func planMcpBindings(f *mcpServerFile, current *controlplanev1.McpServer, byEnv map[string]*controlplanev1.McpBinding) []string {
	var refusals []string
	all := byEnv["all"]
	for _, b := range f.bindings {
		have := byEnv[b.Environment]
		switch {
		case have != nil && have.GetUrl() != b.URL:
			refusals = append(refusals, fmt.Sprintf("binding %s: the address is %q in the stored server and %q in the file; change it with \"robotelos mcp-server binding update\"", b.Environment, have.GetUrl(), b.URL))
		case have != nil:
		case current.GetArchivedAt() != nil:
			refusals = append(refusals, fmt.Sprintf("binding %s: MCP server %q is archived, so a binding cannot be added; unarchive it first or leave the binding out", b.Environment, f.name))
		case all != nil && b.Environment != "all":
			refusals = append(refusals, fmt.Sprintf("binding %s: the stored \"all\" binding (%s) serves environment %s today; a new %s binding would take it over at once with an address that has no credential; add it with \"robotelos mcp-server binding create\" and set its credential", b.Environment, all.GetUrl(), b.Environment, b.Environment))
		}
	}
	return refusals
}

// findMcpServer looks the server up by its exact name, archived servers included, over all pages.
func findMcpServer(ctx context.Context, c platformClients, acct, name string) (*controlplanev1.McpServer, error) {
	rows, err := allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.McpServer], error) {
		page, err := c.McpServers.ListMcpServers(ctx, &controlplanev1.ListMcpServersRequest{AccountId: acct, Query: name, IncludeArchived: true, PageSize: 100, PageToken: token})
		return pageResult[*controlplanev1.McpServer]{page.GetServers(), page.GetNextPageToken(), page.GetTotalSize()}, err
	})
	if err != nil {
		return nil, fmt.Errorf("look up MCP server %q: %w", name, err)
	}
	i := slices.IndexFunc(rows, func(s *controlplanev1.McpServer) bool { return s.GetName() == name })
	if i < 0 {
		return nil, nil
	}
	return rows[i], nil
}

// mcpServerConflict names the stored version when the server moved on between the read and the write.
func mcpServerConflict(err error, name string, read int32) error {
	if status.Code(err) != codes.Aborted {
		return fmt.Errorf("update MCP server %q: %w", name, err)
	}
	for _, d := range status.Convert(err).Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetReason() == "VERSION_CONFLICT" {
			if current := info.GetMetadata()["current_version"]; current != "" {
				return fmt.Errorf("MCP server %q changed while it was applied (read version %d, stored version %s); nothing was written, apply again: %w", name, read, current, err)
			}
		}
	}
	return fmt.Errorf("update MCP server %q: %w", name, err)
}
