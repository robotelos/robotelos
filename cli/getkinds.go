// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"go.yaml.in/yaml/v3"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// `robotelos get KIND [NAME]` reads the four kinds `apply -f` writes: Prompt, Model, Skill and McpServer. -o yaml writes a
// document that apply reads back as unchanged: the spec holds exactly the keys apply reads, with names and never ids,
// and a status block (version, updatedAt, archived) that apply ignores. A secret reference is never printed.

// resourceKind reads one kind for get.
type resourceKind struct {
	noun   string // what `-o name` and the text output call the kind: prompt, model, skill, mcp-server
	scoped bool   // a prompt and a skill have a scope, so a name may be in two
	header string // the columns of the table of a list
	// find returns the id of the one resource with the exact name, or says it was not found.
	find func(ctx context.Context, c platformClients, acct, name, scope string) (string, error)
	// list reads every page of the resources of the account, in the order of the server.
	list func(ctx context.Context, c platformClients, acct, scope string) ([]resourceItem, error)
	// load reads one resource in full.
	load func(ctx context.Context, c platformClients, acct, id string) (resourceItem, error)
}

// resourceItem is one resource ready to print in any format.
type resourceItem struct {
	id, name string
	// message is the REST JSON shape, without what must not be printed.
	message proto.Message
	row     string   // a line of the table, the columns separated by tabs
	fields  []string // the lines of the text of one resource, after its first line
	// document builds the file; it is nil for a row of a list that was not read in full.
	document func(ctx context.Context) (resourceDoc, error)
}

// resourceDoc is the file get writes.
type resourceDoc struct {
	APIVersion string            `yaml:"apiVersion"`
	Kind       string            `yaml:"kind"`
	Metadata   resourceDocMeta   `yaml:"metadata"`
	Spec       any               `yaml:"spec"`
	Status     resourceDocStatus `yaml:"status"`
}

type resourceDocMeta struct {
	Name  string `yaml:"name"`
	Scope string `yaml:"scope,omitempty"`
}

// resourceDocStatus is what the server stores, for people to read. Apply ignores it.
type resourceDocStatus struct {
	Version   int32  `yaml:"version"`
	UpdatedAt string `yaml:"updatedAt,omitempty"`
	Archived  *bool  `yaml:"archived,omitempty"`
}

func getResource(k *resourceKind, name, scope string) reader {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		if name != "" && format == "name" {
			if _, err := k.find(ctx, c, acct, name, scope); err != nil {
				return err
			}
			_, err := fmt.Fprintf(stdout, "%s/%s\n", k.noun, name)
			return err
		}
		items, err := k.read(ctx, c, acct, name, scope, format == "yaml")
		if err != nil {
			return err
		}
		return writeResources(ctx, k, stdout, format, items, name != "", nil)
	}
}

// writeResources prints what get read: one resource when one is set, else a list, whose text table is followed by footer
// when it is not nil.
func writeResources(ctx context.Context, k *resourceKind, stdout io.Writer, format string, items []resourceItem, one bool, footer func(io.Writer) error) error {
	switch format {
	case "name":
		for _, it := range items {
			if _, err := fmt.Fprintf(stdout, "%s/%s\n", k.noun, it.name); err != nil {
				return err
			}
		}
		return nil
	case "yaml":
		return writeResourceDocs(ctx, stdout, items)
	case "json":
		if one {
			return emit(stdout, format, items[0].message, nil)
		}
		messages := make([]proto.Message, len(items))
		for i, it := range items {
			messages[i] = it.message
		}
		return emitList(stdout, format, messages, nil)
	}
	if one {
		it := items[0]
		_, err := fmt.Fprintf(stdout, "%s/%s\n%s\n", k.noun, it.name, strings.Join(it.fields, "\n"))
		return err
	}
	if err := table(stdout, k.header, func(t *tabwriter.Writer) {
		for _, it := range items {
			_, _ = fmt.Fprintln(t, it.row)
		}
	}); err != nil || footer == nil {
		return err
	}
	return footer(stdout)
}

// read returns the one resource of the name, or every resource of the kind. A list is read in full only when the
// output is a file, because a file needs every field.
func (k *resourceKind) read(ctx context.Context, c platformClients, acct, name, scope string, full bool) ([]resourceItem, error) {
	if name != "" {
		id, err := k.find(ctx, c, acct, name, scope)
		if err != nil {
			return nil, err
		}
		it, err := k.load(ctx, c, acct, id)
		if err != nil {
			return nil, err
		}
		return []resourceItem{it}, nil
	}
	items, err := k.list(ctx, c, acct, scope)
	if err != nil {
		return nil, err
	}
	if full {
		for i, it := range items {
			if items[i], err = k.load(ctx, c, acct, it.id); err != nil {
				return nil, err
			}
		}
	}
	return items, nil
}

// writeResourceDocs writes one document per resource, separated by ---.
func writeResourceDocs(ctx context.Context, stdout io.Writer, items []resourceItem) error {
	docs, names := make([]any, 0, len(items)), make([]string, 0, len(items))
	for _, it := range items {
		doc, err := it.document(ctx)
		if err != nil {
			return err
		}
		docs, names = append(docs, doc), append(names, it.name)
	}
	return writeYAMLDocs(stdout, names, docs)
}

// writeYAMLDocs encodes every document, separated by ---, and writes them only when all of them encoded. names[i] is the
// name of the resource of docs[i], for the error; the document number stands in where no name is given.
func writeYAMLDocs(stdout io.Writer, names []string, docs []any) error {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	for i, doc := range docs {
		if err := enc.Encode(doc); err != nil {
			if i < len(names) && names[i] != "" {
				return fmt.Errorf("encode %q as yaml: %w", names[i], err)
			}
			return fmt.Errorf("encode document %d as yaml: %w", i+1, err)
		}
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("encode yaml: %w", err)
	}
	_, err := stdout.Write(buf.Bytes())
	return err
}

func notFound(noun, name, scope string) error {
	if scope != "" {
		return fmt.Errorf("%s %q was not found in this account (scope %s)", noun, name, scope)
	}
	return fmt.Errorf("%s %q was not found in this account", noun, name)
}

func structMap(s *structpb.Struct) map[string]any {
	if s == nil {
		return nil
	}
	return s.AsMap()
}

func listSlice(l *structpb.ListValue) []any {
	if l == nil {
		return nil
	}
	return l.AsSlice()
}

func updatedAtOf(m interface{ GetUpdatedAt() *timestamppb.Timestamp }) string {
	t := m.GetUpdatedAt()
	if t == nil {
		return ""
	}
	return t.AsTime().UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
}

// ---- Prompt ----------------------------------------------------------------------------------------------

var promptKind = &resourceKind{
	noun: "prompt", scoped: true, header: "NAME\tSCOPE\tTYPE\tVERSION\tUPDATED",
	find: func(ctx context.Context, c platformClients, acct, name, scope string) (string, error) {
		p, err := findPromptHinted(ctx, c, acct, promptMeta{Name: name, Scope: scope}, "--scope")
		if err != nil {
			return "", err
		}
		if p == nil {
			return "", notFound("prompt", name, scope)
		}
		return p.GetId(), nil
	},
	list: func(ctx context.Context, c platformClients, acct, scope string) ([]resourceItem, error) {
		rows, err := allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.Prompt], error) {
			page, err := c.Prompts.ListPrompts(ctx, &controlplanev1.ListPromptsRequest{AccountId: acct, Scope: scope, PageSize: 100, PageToken: token})
			return pageResult[*controlplanev1.Prompt]{page.GetPrompts(), page.GetNextPageToken(), page.GetTotalSize()}, err
		})
		if err != nil {
			return nil, fmt.Errorf("list prompts: %w", err)
		}
		items := make([]resourceItem, len(rows))
		for i, p := range rows {
			items[i] = promptItem(p)
		}
		return items, nil
	},
	load: func(ctx context.Context, c platformClients, acct, id string) (resourceItem, error) {
		p, err := c.Prompts.GetPrompt(ctx, &controlplanev1.GetPromptRequest{AccountId: acct, PromptId: id})
		if err != nil {
			return resourceItem{}, fmt.Errorf("read prompt %s: %w", id, err)
		}
		return promptItem(p), nil
	},
}

// promptDocSpec holds the keys of a Prompt file, with what the file leaves out left out here too. The strict flag is
// always written: a stored false must not become the default true.
type promptDocSpec struct {
	Description    string           `yaml:"description,omitempty"`
	Type           string           `yaml:"type,omitempty"`
	Content        string           `yaml:"content"`
	Args           []map[string]any `yaml:"args,omitempty"`
	Messages       []any            `yaml:"messages,omitempty"`
	Features       map[string]any   `yaml:"features,omitempty"`
	OutputMode     string           `yaml:"outputMode,omitempty"`
	OutputSchema   map[string]any   `yaml:"outputSchema,omitempty"`
	OutputEnum     []string         `yaml:"outputEnum,omitempty"`
	OutputExamples []any            `yaml:"outputExamples,omitempty"`
	OutputStrict   bool             `yaml:"outputStrict"`
}

func promptItem(p *controlplanev1.Prompt) resourceItem {
	updated := formatTime(p.GetUpdatedAt())
	return resourceItem{
		id: p.GetId(), name: p.GetName(), message: p,
		row: fmt.Sprintf("%s\t%s\t%s\t%d\t%s", p.GetName(), p.GetScope(), orDash(p.GetPromptType()), p.GetVersion(), updated),
		fields: []string{
			"scope: " + p.GetScope(), "type: " + orDash(p.GetPromptType()), fmt.Sprintf("version: %d", p.GetVersion()), "updated: " + updated,
			"description: " + orDash(p.GetDescription()),
		},
		document: func(context.Context) (resourceDoc, error) {
			spec := promptDocSpec{
				Description: p.GetDescription(), Type: p.GetPromptType(), Content: p.GetContent(), Messages: listSlice(p.GetMessages()),
				Features: structMap(p.GetFeatures()), OutputMode: p.GetOutputMode(), OutputSchema: structMap(p.GetOutputSchema()),
				OutputEnum: p.GetOutputEnumValues(), OutputExamples: listSlice(p.GetOutputExamples()), OutputStrict: p.GetOutputStrict(),
			}
			for _, a := range p.GetArgs() {
				spec.Args = append(spec.Args, a.AsMap())
			}
			return resourceDoc{
				APIVersion: apiVersion, Kind: "Prompt", Metadata: resourceDocMeta{Name: p.GetName(), Scope: p.GetScope()}, Spec: spec,
				Status: resourceDocStatus{Version: p.GetVersion(), UpdatedAt: updatedAtOf(p)},
			}, nil
		},
	}
}

// ---- Model -----------------------------------------------------------------------------------------------

var modelKind = &resourceKind{
	noun: "model", header: "NAME\tTYPE\tPROVIDER\tMODEL ID\tSTATUS\tVERSION\tUPDATED",
	find: func(ctx context.Context, c platformClients, acct, name, _ string) (string, error) {
		m, err := findModel(ctx, c, acct, name)
		if err != nil {
			return "", err
		}
		if m == nil {
			return "", notFound("model", name, "")
		}
		return m.GetId(), nil
	},
	list: func(ctx context.Context, c platformClients, acct, _ string) ([]resourceItem, error) {
		rows, err := allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.Model], error) {
			page, err := c.Models.ListModels(ctx, &controlplanev1.ListModelsRequest{AccountId: acct, IncludeArchived: true, PageSize: 100, PageToken: token})
			return pageResult[*controlplanev1.Model]{page.GetModels(), page.GetNextPageToken(), page.GetTotalSize()}, err
		})
		if err != nil {
			return nil, fmt.Errorf("list models: %w", err)
		}
		items := make([]resourceItem, len(rows))
		for i, m := range rows {
			items[i] = modelItem(m)
		}
		return items, nil
	},
	load: func(ctx context.Context, c platformClients, acct, id string) (resourceItem, error) {
		m, err := c.Models.GetModel(ctx, &controlplanev1.GetModelRequest{AccountId: acct, ModelId: id})
		if err != nil {
			return resourceItem{}, fmt.Errorf("read model %s: %w", id, err)
		}
		return modelItem(m), nil
	},
}

// modelDocSpec holds the keys of a Model file. The limits are written when stored, as the file's own default is no limit.
type modelDocSpec struct {
	Type            string            `yaml:"type"`
	Provider        string            `yaml:"provider"`
	ProviderModelID string            `yaml:"providerModelId"`
	AuthStrategy    string            `yaml:"authStrategy"`
	AuthConfig      any               `yaml:"authConfig,omitempty"`
	ContextWindow   *int32            `yaml:"contextWindow,omitempty"`
	MaxOutputTokens *int32            `yaml:"maxOutputTokens,omitempty"`
	Labels          map[string]string `yaml:"labels,omitempty"`
	Capabilities    []string          `yaml:"capabilities,omitempty"`
}

func modelItem(m *controlplanev1.Model) resourceItem {
	// The settings and the secret reference never reach the JSON: the server accepts secret-looking keys in the
	// settings. The yaml keeps the settings, because an unchanged apply needs them.
	shown := proto.Clone(m).(*controlplanev1.Model)
	shown.AuthConfig, shown.SecretRef = nil, ""
	state, updated := "active", formatTime(m.GetUpdatedAt())
	if !m.GetIsActive() {
		state = "archived"
	}
	return resourceItem{
		id: m.GetId(), name: m.GetName(), message: shown,
		row: fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%d\t%s", m.GetName(), m.GetModelType(), m.GetProvider(), m.GetProviderModelId(), state, m.GetVersion(), updated),
		fields: []string{
			"type: " + m.GetModelType(), "provider: " + m.GetProvider(), "model id: " + m.GetProviderModelId(), "auth strategy: " + m.GetAuthStrategy(),
			"status: " + state, fmt.Sprintf("version: %d", m.GetVersion()), "updated: " + updated,
		},
		document: func(context.Context) (resourceDoc, error) {
			spec := modelDocSpec{
				Type: m.GetModelType(), Provider: m.GetProvider(), ProviderModelID: m.GetProviderModelId(), AuthStrategy: m.GetAuthStrategy(),
				ContextWindow: m.ContextWindow, MaxOutputTokens: m.MaxOutputTokens, Labels: m.GetLabels(), Capabilities: m.GetCapabilities(),
			}
			if m.GetAuthConfig() != nil {
				spec.AuthConfig = m.GetAuthConfig().AsMap()
			}
			archived := !m.GetIsActive()
			return resourceDoc{
				APIVersion: apiVersion, Kind: "Model", Metadata: resourceDocMeta{Name: m.GetName()}, Spec: spec,
				Status: resourceDocStatus{Version: m.GetVersion(), UpdatedAt: updatedAtOf(m), Archived: &archived},
			}, nil
		},
	}
}

// ---- Skill -----------------------------------------------------------------------------------------------

var skillKind = &resourceKind{
	noun: "skill", scoped: true, header: "NAME\tSCOPE\tMODALITY\tVERSION\tUPDATED",
	find: func(ctx context.Context, c platformClients, acct, name, scope string) (string, error) {
		s, err := findSkillHinted(ctx, c, acct, promptMeta{Name: name, Scope: scope}, "--scope")
		if err != nil {
			return "", err
		}
		if s == nil {
			return "", notFound("skill", name, scope)
		}
		return s.GetId(), nil
	},
	list: func(ctx context.Context, c platformClients, acct, scope string) ([]resourceItem, error) {
		rows, err := allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.Skill], error) {
			page, err := c.Skills.ListSkills(ctx, &controlplanev1.ListSkillsRequest{AccountId: acct, Scope: scope, PageSize: 100, PageToken: token})
			return pageResult[*controlplanev1.Skill]{page.GetSkills(), page.GetNextPageToken(), page.GetTotalSize()}, err
		})
		if err != nil {
			return nil, fmt.Errorf("list skills: %w", err)
		}
		items := make([]resourceItem, len(rows))
		for i, s := range rows {
			items[i] = skillItem(c, acct, s)
		}
		return items, nil
	},
	load: func(ctx context.Context, c platformClients, acct, id string) (resourceItem, error) {
		s, err := c.Skills.GetSkill(ctx, &controlplanev1.GetSkillRequest{AccountId: acct, SkillId: id})
		if err != nil {
			return resourceItem{}, fmt.Errorf("read skill %s: %w", id, err)
		}
		return skillItem(c, acct, s), nil
	},
}

// skillDocSpec holds the keys of a Skill file.
type skillDocSpec struct {
	Description  string         `yaml:"description,omitempty"`
	Instructions string         `yaml:"instructions"`
	Modality     string         `yaml:"modality,omitempty"`
	Channels     []string       `yaml:"channels,omitempty"`
	Examples     []string       `yaml:"examples,omitempty"`
	Features     map[string]any `yaml:"features,omitempty"`
	Tools        []skillTool    `yaml:"tools,omitempty"`
}

func skillItem(c platformClients, acct string, s *controlplanev1.Skill) resourceItem {
	updated := formatTime(s.GetUpdatedAt())
	return resourceItem{
		id: s.GetId(), name: s.GetName(), message: s,
		row: fmt.Sprintf("%s\t%s\t%s\t%d\t%s", s.GetName(), s.GetScope(), s.GetModality(), s.GetVersion(), updated),
		fields: []string{
			"scope: " + s.GetScope(), "modality: " + s.GetModality(), "channels: " + orDash(strings.Join(s.GetChannels(), ", ")),
			fmt.Sprintf("tools: %d", len(s.GetToolIds())), fmt.Sprintf("version: %d", s.GetVersion()), "updated: " + updated,
			"description: " + orDash(s.GetDescription()),
		},
		document: func(ctx context.Context) (resourceDoc, error) {
			tools, err := skillDocTools(ctx, c, acct, s)
			if err != nil {
				return resourceDoc{}, err
			}
			spec := skillDocSpec{
				Description: s.GetDescription(), Instructions: s.GetInstructions(), Modality: s.GetModality(), Channels: s.GetChannels(),
				Examples: s.GetExamples(), Features: structMap(s.GetFeatures()), Tools: tools,
			}
			return resourceDoc{
				APIVersion: apiVersion, Kind: "Skill", Metadata: resourceDocMeta{Name: s.GetName(), Scope: s.GetScope()}, Spec: spec,
				Status: resourceDocStatus{Version: s.GetVersion(), UpdatedAt: updatedAtOf(s)},
			}, nil
		},
	}
}

// skillDocTools names every tool the skill allows by its server and tool name, in the stored order. It reads each id with
// the call apply uses, so a tool whose server is archived or that was removed is still written when the server answers
// for it. A tool it cannot name fails the whole read: a file without it would, when applied, drop the tool.
func skillDocTools(ctx context.Context, c platformClients, acct string, s *controlplanev1.Skill) ([]skillTool, error) {
	var tools []skillTool
	for _, id := range s.GetToolIds() {
		t, err := c.McpServers.GetMcpTool(ctx, &controlplanev1.GetMcpToolRequest{AccountId: acct, ToolId: id})
		switch {
		case isNotFound(err):
			return nil, fmt.Errorf("skill %q allows the tool %s, which was not found, so the file cannot name it; nothing was written: %w", s.GetName(), id, err)
		case err != nil:
			return nil, fmt.Errorf("read the allowed tool %s of skill %q: %w", id, s.GetName(), err)
		}
		tools = append(tools, skillTool{Server: t.GetServerName(), Tool: t.GetName()})
	}
	return tools, nil
}

// ---- McpServer -------------------------------------------------------------------------------------------

var mcpServerKind = &resourceKind{
	noun: "mcp-server", header: "NAME\tTITLE\tTRANSPORT\tSTATUS\tVERSION\tUPDATED",
	find: func(ctx context.Context, c platformClients, acct, name, _ string) (string, error) {
		s, err := findMcpServer(ctx, c, acct, name)
		if err != nil {
			return "", err
		}
		if s == nil {
			return "", notFound("MCP server", name, "")
		}
		return s.GetId(), nil
	},
	list: func(ctx context.Context, c platformClients, acct, _ string) ([]resourceItem, error) {
		rows, err := allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.McpServer], error) {
			page, err := c.McpServers.ListMcpServers(ctx, &controlplanev1.ListMcpServersRequest{AccountId: acct, IncludeArchived: true, PageSize: 100, PageToken: token})
			return pageResult[*controlplanev1.McpServer]{page.GetServers(), page.GetNextPageToken(), page.GetTotalSize()}, err
		})
		if err != nil {
			return nil, fmt.Errorf("list MCP servers: %w", err)
		}
		items := make([]resourceItem, len(rows))
		for i, s := range rows {
			items[i] = mcpServerItem(s, nil)
		}
		return items, nil
	},
	load: func(ctx context.Context, c platformClients, acct, id string) (resourceItem, error) {
		s, err := c.McpServers.GetMcpServer(ctx, &controlplanev1.GetMcpServerRequest{AccountId: acct, ServerId: id})
		if err != nil {
			return resourceItem{}, fmt.Errorf("read MCP server %s: %w", id, err)
		}
		// A server has no address of its own: it is the binding's, one for each environment.
		listed, err := c.McpServers.ListMcpBindings(ctx, &controlplanev1.ListMcpBindingsRequest{AccountId: acct, ServerId: id})
		if err != nil {
			return resourceItem{}, fmt.Errorf("list the bindings of MCP server %q: %w", s.GetName(), err)
		}
		bindings := make([]mcpBindingFile, 0, len(listed.GetBindings()))
		for _, b := range listed.GetBindings() {
			bindings = append(bindings, mcpBindingFile{Environment: b.GetEnvironment(), URL: b.GetUrl()})
		}
		return mcpServerItem(s, bindings), nil
	},
}

// mcpDocSpec holds the keys of an McpServer file. The credential of a binding is not part of it.
type mcpDocSpec struct {
	Title            string            `yaml:"title,omitempty"`
	Description      string            `yaml:"description,omitempty"`
	Transport        string            `yaml:"transport,omitempty"`
	AuthType         string            `yaml:"authType,omitempty"`
	AuthConfig       map[string]string `yaml:"authConfig,omitempty"`
	ForwardUserToken bool              `yaml:"forwardUserToken"`
	Bindings         []mcpBindingFile  `yaml:"bindings"`
}

func mcpServerItem(s *controlplanev1.McpServer, bindings []mcpBindingFile) resourceItem {
	state, updated := "active", formatTime(s.GetUpdatedAt())
	archived := s.GetArchivedAt() != nil
	if archived {
		state = "archived"
	}
	fields := []string{
		"title: " + orDash(s.GetTitle()), "transport: " + orDash(s.GetTransport()), "auth type: " + orDash(s.GetAuthType()),
		"status: " + state, fmt.Sprintf("version: %d", s.GetVersion()), "updated: " + updated,
	}
	for _, b := range bindings {
		fields = append(fields, fmt.Sprintf("binding %s: %s", b.Environment, b.URL))
	}
	return resourceItem{
		id: s.GetId(), name: s.GetName(), message: s,
		row:    fmt.Sprintf("%s\t%s\t%s\t%s\t%d\t%s", s.GetName(), orDash(s.GetTitle()), orDash(s.GetTransport()), state, s.GetVersion(), updated),
		fields: fields,
		document: func(context.Context) (resourceDoc, error) {
			listed := bindings
			if listed == nil {
				listed = []mcpBindingFile{}
			}
			return resourceDoc{
				APIVersion: apiVersion, Kind: "McpServer", Metadata: resourceDocMeta{Name: s.GetName()},
				Spec: mcpDocSpec{
					Title: s.GetTitle(), Description: s.GetDescription(), Transport: s.GetTransport(), AuthType: s.GetAuthType(),
					AuthConfig: s.GetAuthConfig(), ForwardUserToken: s.GetForwardUserToken(), Bindings: listed,
				},
				Status: resourceDocStatus{Version: s.GetVersion(), UpdatedAt: updatedAtOf(s), Archived: &archived},
			}, nil
		},
	}
}
