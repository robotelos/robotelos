// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/pflag"

	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"

	"github.com/spf13/cobra"
)

// stringFlag is a string flag that knows whether it was given, so an update can
// tell "leave it" from "set it to empty".
type stringFlag struct {
	value string
	set   bool
}

func (*stringFlag) Type() string     { return "string" }
func (f *stringFlag) String() string { return f.value }
func (f *stringFlag) Set(v string) error {
	f.value, f.set = v, true
	return nil
}

// listFlag collects a repeatable flag and knows whether it was given at all.
type listFlag struct {
	values []string
	set    bool
}

func (*listFlag) Type() string     { return "value" }
func (f *listFlag) String() string { return strings.Join(f.values, ",") }
func (f *listFlag) Set(v string) error {
	f.values, f.set = append(f.values, v), true
	return nil
}

// lockFlags are the two ways a change names what it is built on: the version it saw, or force.
type lockFlags struct {
	expected stringFlag
	force    bool
}

func (l *lockFlags) register(flags *pflag.FlagSet) {
	flags.Var(&l.expected, "expected-version", "the version of the resource the change was decided on; default: the version just read")
	flags.BoolVar(&l.force, "force", false, "store the change on top of the resource as it is now, whatever its version (after a VERSION_CONFLICT)")
}

// named returns the version the caller gave with --expected-version, or nil.
func (l *lockFlags) named() *int32 {
	if !l.expected.set {
		return nil
	}
	n, _ := strconv.ParseInt(l.expected.value, 10, 32) // checked by validate
	v := int32(n)
	return &v
}

func (l *lockFlags) validate() error {
	if l.expected.set {
		if n, err := strconv.ParseInt(l.expected.value, 10, 32); err != nil || n < 0 {
			return fmt.Errorf("--expected-version %q is not a version number", l.expected.value)
		}
	}
	return nil
}

// version returns the version a change names, or nil for force alone. When neither flag was given it reads the model
// now, so that the change is built on what the command just saw (an update merges onto that read anyway).
func (l *lockFlags) version(ctx context.Context, c platformClients, account, model string) (*int32, error) {
	if l.expected.set {
		n, _ := strconv.ParseInt(l.expected.value, 10, 32)
		v := int32(n)
		return &v, nil
	}
	if l.force {
		return nil, nil
	}
	stored, err := c.Models.GetModel(ctx, &controlplanev1.GetModelRequest{AccountId: account, ModelId: model})
	if err != nil {
		return nil, err
	}
	v := stored.GetVersion()
	return &v, nil
}

// modelFlags are the flags that state a model. Create requires the core ones;
// update overlays whatever was given on the stored model. There is no flag for the credential: its value goes to the
// credential intake with `model set-credential`, and never through the Control API.
type modelFlags struct {
	name, modelType, provider, providerModelID, authStrategy, authConfig stringFlag
	contextWindow, maxOutputTokens                                       stringFlag
	labels, capabilities                                                 listFlag
	clearLabels, clearCapabilities                                       bool
}

func (m *modelFlags) register(flags *pflag.FlagSet) {
	flags.Var(&m.name, "name", "the model name, unique within the account")
	flags.Var(&m.modelType, "type", "chat, embedding or image")
	flags.Var(&m.provider, "provider", "openai, azure, anthropic, google, aws, huggingface, cohere or ollama (ollama goes with --auth-strategy none)")
	flags.Var(&m.providerModelID, "provider-model-id", "the provider's own model identifier")
	flags.Var(&m.authStrategy, "auth-strategy", "api_key, iam, service_account, oauth or none (none goes with --provider ollama and takes no credential)")
	flags.Var(&m.authConfig, "auth-config", "non-secret settings as a JSON object")
	flags.Var(&m.contextWindow, "context-window", "the context window in tokens; 0 clears the limit")
	flags.Var(&m.maxOutputTokens, "max-output-tokens", "the largest output in tokens; 0 clears the limit")
	flags.BoolVar(&m.clearLabels, "clear-labels", false, "remove all labels")
	flags.BoolVar(&m.clearCapabilities, "clear-capabilities", false, "remove all capabilities")
	flags.Var(&m.labels, "label", "key=value, repeatable; replaces the stored labels when given")
	flags.Var(&m.capabilities, "capability", "repeatable; replaces the stored capabilities when given")
}

// validate checks everything that needs no I/O, so a usage error never opens a connection.
func (m *modelFlags) validate() error {
	for _, v := range []stringFlag{m.contextWindow, m.maxOutputTokens} {
		if v.set {
			if n, err := strconv.ParseInt(v.value, 10, 32); err != nil || n < 0 {
				return fmt.Errorf("%q is not a whole number of 0 or more (0 clears the limit)", v.value)
			}
		}
	}
	if m.authConfig.set {
		var object map[string]any
		if err := json.Unmarshal([]byte(m.authConfig.value), &object); err != nil || object == nil {
			return errors.New("--auth-config must be a JSON object")
		}
	}
	if m.clearLabels && m.labels.set {
		return errors.New("--clear-labels and --label cannot be used together")
	}
	if m.clearCapabilities && m.capabilities.set {
		return errors.New("--clear-capabilities and --capability cannot be used together")
	}
	for _, l := range m.labels.values {
		if k, _, ok := strings.Cut(l, "="); !ok || k == "" {
			return fmt.Errorf("label %q must be key=value", l)
		}
	}
	return nil
}

// overlay writes the flags that were given onto spec.
func (m *modelFlags) overlay(spec *controlplanev1.ModelSpec) error {
	if m.name.set {
		spec.Name = m.name.value
	}
	if m.modelType.set {
		spec.ModelType = m.modelType.value
	}
	if m.provider.set {
		spec.Provider = m.provider.value
	}
	if m.providerModelID.set {
		spec.ProviderModelId = m.providerModelID.value
	}
	if m.authStrategy.set {
		spec.AuthStrategy = m.authStrategy.value
	}
	if m.authConfig.set {
		var object map[string]any
		if err := json.Unmarshal([]byte(m.authConfig.value), &object); err != nil {
			return fmt.Errorf("--auth-config: %w", err)
		}
		cfg, err := structpb.NewStruct(object)
		if err != nil {
			return fmt.Errorf("--auth-config: %w", err)
		}
		spec.AuthConfig = cfg
	}
	// A limit of 0 is no limit.
	for _, limit := range []struct {
		flag stringFlag
		into **int32
	}{{m.contextWindow, &spec.ContextWindow}, {m.maxOutputTokens, &spec.MaxOutputTokens}} {
		if !limit.flag.set {
			continue
		}
		n, _ := strconv.ParseInt(limit.flag.value, 10, 32)
		if n == 0 {
			*limit.into = nil
			continue
		}
		v := int32(n)
		*limit.into = &v
	}
	if m.clearLabels {
		spec.Labels = map[string]string{}
	}
	if m.clearCapabilities {
		spec.Capabilities = nil
	}
	if m.labels.set {
		spec.Labels = map[string]string{}
		for _, l := range m.labels.values {
			k, v, _ := strings.Cut(l, "=")
			spec.Labels[k] = v
		}
	}
	if m.capabilities.set {
		spec.Capabilities = m.capabilities.values
	}
	return nil
}

// specOf copies a stored model into the spec that would store it again.
func specOf(m *controlplanev1.Model) *controlplanev1.ModelSpec {
	return &controlplanev1.ModelSpec{
		Name: m.GetName(), ModelType: m.GetModelType(), Provider: m.GetProvider(), ProviderModelId: m.GetProviderModelId(),
		AuthStrategy: m.GetAuthStrategy(), AuthConfig: m.GetAuthConfig(), Labels: m.GetLabels(),
		ContextWindow: m.ContextWindow, MaxOutputTokens: m.MaxOutputTokens, Capabilities: m.GetCapabilities(),
	}
}

func modelDetail(w io.Writer, m *controlplanev1.Model) error {
	credential := "none"
	if m.GetHasCredential() {
		credential = "stored"
	}
	labels := make([]string, 0, len(m.GetLabels()))
	for k, v := range m.GetLabels() {
		labels = append(labels, k+"="+v)
	}
	sort.Strings(labels)
	_, err := fmt.Fprintf(w, "%s  %s\ntype: %s\nprovider: %s\nmodel: %s\nauth: %s\nactive: %t\nversion: %d\ncontext window: %d\nmax output tokens: %d\ncapabilities: %s\nlabels: %s\nsecret ref: %s\ncredential: %s\n",
		m.GetId(), m.GetName(), m.GetModelType(), m.GetProvider(), m.GetProviderModelId(), m.GetAuthStrategy(), m.GetIsActive(), m.GetVersion(),
		m.GetContextWindow(), m.GetMaxOutputTokens(), strings.Join(m.GetCapabilities(), ","), strings.Join(labels, ","), m.GetSecretRef(), credential)
	return err
}

func buildModelList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var archived bool
	var query stringFlag
	var lf listFlags
	output := commandOutput(cmd, "model list <account-id> [--archived] [--query Q] [--page-size N] [--page-token T] [--order-by O] [--all] [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.BoolVar(&archived, "archived", false, "also list archived models")
		f.Var(&query, "query", "matches the name, the provider or the provider's model id")
		lf.register(f, "name, provider, updated_at or created_at")
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		size, err := lf.pageSize()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			got, err := readPages(lf.all, lf.token.value, func(token string) (pageResult[*controlplanev1.Model], error) {
				list, err := c.Models.ListModels(ctx, &controlplanev1.ListModelsRequest{AccountId: positional[0], IncludeArchived: archived, Query: query.value, PageSize: size, PageToken: token, OrderBy: lf.orderBy.value})
				return pageResult[*controlplanev1.Model]{list.GetModels(), list.GetNextPageToken(), list.GetTotalSize()}, err
			})
			if err != nil {
				return err
			}
			list := &controlplanev1.ListModelsResponse{Models: got.rows, NextPageToken: got.next, TotalSize: got.total}
			return emit(stdout, format, list, func(w io.Writer) error {
				table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(table, "ID\tNAME\tTYPE\tPROVIDER\tMODEL\tVERSION\tACTIVE\tCREDENTIAL")
				for _, m := range list.GetModels() {
					_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\t%d\t%t\t%t\n", m.GetId(), m.GetName(), m.GetModelType(), m.GetProvider(), m.GetProviderModelId(), m.GetVersion(), m.GetIsActive(), m.GetHasCredential())
				}
				if err := table.Flush(); err != nil {
					return fmt.Errorf("write table: %w", err)
				}
				return pageFooter(w, len(list.GetModels()), list.GetTotalSize(), list.GetNextPageToken())
			})
		}, nil
	}
}

func buildModelShow(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "model show <account-id> <model-id> [-o text|json]", 2)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			m, err := c.Models.GetModel(ctx, &controlplanev1.GetModelRequest{AccountId: positional[0], ModelId: positional[1]})
			if err != nil {
				return err
			}
			return emit(stdout, format, m, func(w io.Writer) error { return modelDetail(w, m) })
		}, nil
	}
}

func buildModelCreate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var flags modelFlags
	output := commandOutput(cmd, "model create <account-id> --name N --provider P --provider-model-id ID --auth-strategy S [-o text|json]   (then: model set-credential)", 1)
	flags.register(cmd.Flags())
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		for name, v := range map[string]stringFlag{"--name": flags.name, "--provider": flags.provider, "--provider-model-id": flags.providerModelID, "--auth-strategy": flags.authStrategy} {
			if !v.set || strings.TrimSpace(v.value) == "" {
				return nil, fmt.Errorf("%s is required", name)
			}
		}
		if err := flags.validate(); err != nil {
			return nil, err
		}
		if (flags.authStrategy.value == "none") != (flags.provider.value == "ollama") {
			return nil, errors.New("--auth-strategy none goes with --provider ollama and no other: an Ollama server takes no credential")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			spec := &controlplanev1.ModelSpec{}
			if err := flags.overlay(spec); err != nil {
				return err
			}
			m, err := c.Models.CreateModel(ctx, &controlplanev1.CreateModelRequest{AccountId: positional[0], Spec: spec})
			if err != nil {
				return err
			}
			return emit(stdout, format, m, func(w io.Writer) error { return modelDetail(w, m) })
		}, nil
	}
}

func buildModelUpdate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var flags modelFlags
	var lock lockFlags
	output := commandOutput(cmd, "model update <account-id> <model-id> [model flags] [--expected-version N | --force] [-o text|json]", 2)
	{
		f := cmd.Flags()
		flags.register(f)
		lock.register(f)
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if err := flags.validate(); err != nil {
			return nil, err
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			stored, err := c.Models.GetModel(ctx, &controlplanev1.GetModelRequest{AccountId: positional[0], ModelId: positional[1]})
			if err != nil {
				return err
			}
			spec := specOf(stored)
			if err := flags.overlay(spec); err != nil {
				return err
			}
			// The change was built on the model just read, unless the caller says on which version it was decided.
			expected := new(stored.GetVersion())
			if lock.expected.set {
				n, _ := strconv.ParseInt(lock.expected.value, 10, 32)
				expected = new(int32(n))
			} else if lock.force {
				expected = nil
			}
			m, err := c.Models.UpdateModel(ctx, &controlplanev1.UpdateModelRequest{AccountId: positional[0], ModelId: positional[1], Spec: spec, ExpectedVersion: expected, Force: lock.force})
			if err != nil {
				return err
			}
			return emit(stdout, format, m, func(w io.Writer) error { return modelDetail(w, m) })
		}, nil
	}
}

func archiveModel(ctx context.Context, c platformClients, account, model string, expected *int32, force bool) (*controlplanev1.Model, error) {
	return c.Models.ArchiveModel(ctx, &controlplanev1.ArchiveModelRequest{AccountId: account, ModelId: model, ExpectedVersion: expected, Force: force})
}

func unarchiveModel(ctx context.Context, c platformClients, account, model string, expected *int32, force bool) (*controlplanev1.Model, error) {
	return c.Models.UnarchiveModel(ctx, &controlplanev1.UnarchiveModelRequest{AccountId: account, ModelId: model, ExpectedVersion: expected, Force: force})
}

func buildModelState(path string, call func(context.Context, platformClients, string, string, *int32, bool) (*controlplanev1.Model, error)) commandBuilder[platformInvocation] {
	return func(cmd *cobra.Command) argumentBuilder[platformInvocation] {
		var lock lockFlags
		output := commandOutput(cmd, path+" <account-id> <model-id> [--expected-version N | --force] [-o text|json]", 2)
		lock.register(cmd.Flags())
		return func(positional []string) (platformInvocation, error) {
			format, err := output()
			if err != nil {
				return nil, err
			}
			if err := lock.validate(); err != nil {
				return nil, err
			}
			return func(ctx context.Context, c platformClients, stdout io.Writer) error {
				expected, err := lock.version(ctx, c, positional[0], positional[1])
				if err != nil {
					return err
				}
				m, err := call(ctx, c, positional[0], positional[1], expected, lock.force)
				if err != nil {
					return err
				}
				return emit(stdout, format, m, func(w io.Writer) error { return modelDetail(w, m) })
			}, nil
		}
	}
}

func buildModelDelete(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var yes bool
	var lock lockFlags
	output := commandOutput(cmd, "model delete <account-id> <model-id> --yes [--expected-version N | --force]", 2)
	{
		f := cmd.Flags()
		f.BoolVar(&yes, "yes", false, "confirm that the model, all its versions and its credential are deleted for good")
		lock.register(f)
	}
	return func(positional []string) (platformInvocation, error) {
		if _, err := output(); err != nil {
			return nil, err
		}
		if !yes {
			return nil, errors.New("deleting a model cannot be undone; repeat the command with --yes, or archive the model instead")
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			expected, err := lock.version(ctx, c, positional[0], positional[1])
			if err != nil {
				return err
			}
			if _, err := c.Models.DeleteModel(ctx, &controlplanev1.DeleteModelRequest{AccountId: positional[0], ModelId: positional[1], ExpectedVersion: expected, Force: lock.force}); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "deleted model %s\n", positional[1])
			return err
		}, nil
	}
}

// buildModelCredentialLink asks for a one-time link; the address alone goes to standard output, so a script or a person
// can pass it on, and the rest to standard error.
func buildModelCredentialLink(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "model credential-link <account-id> <model-id> [-o text|json]", 2)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			link, err := c.Models.CreateModelCredentialLink(ctx, &controlplanev1.CreateModelCredentialLinkRequest{AccountId: positional[0], ModelId: positional[1]})
			if err != nil {
				return err
			}
			return emit(stdout, format, link, func(w io.Writer) error {
				if _, err := fmt.Fprintln(w, link.GetUrl()); err != nil {
					return err
				}
				_, err := fmt.Fprintf(cmd.ErrOrStderr(), "credential for %s: the link works once and expires at %s; a person opens it and types the value\n", link.GetSecretRef(), formatTime(link.GetExpiresAt()))
				return err
			})
		}, nil
	}
}

// credentialSource names where the value is read from. It is never an argument: that would keep it in the shell history.
type credentialSource struct{ env, file string }

func (s *credentialSource) register(flags *pflag.FlagSet) {
	flags.StringVar(&s.env, "credential-env", "", "read the credential from this environment variable")
	flags.StringVar(&s.file, "credential-file", "", "read the credential from this file")
}

func (s credentialSource) validate() error {
	if (s.env == "") == (s.file == "") {
		return errors.New("give the credential with exactly one of --credential-env or --credential-file; it is never an argument, which would be kept in the shell history")
	}
	return nil
}

func (s credentialSource) read(getenv func(string) string) ([]byte, error) {
	var raw string
	if s.env != "" {
		raw = getenv(s.env)
		if strings.TrimSpace(raw) == "" {
			return nil, fmt.Errorf("environment variable %s is not set or empty", s.env)
		}
	} else {
		b, err := os.ReadFile(s.file)
		if err != nil {
			return nil, fmt.Errorf("read the credential file: %w", err)
		}
		raw = string(b)
		if strings.TrimSpace(raw) == "" {
			return nil, fmt.Errorf("credential file %s is empty", s.file)
		}
	}
	return []byte(strings.TrimRight(raw, "\r\n")), nil
}

// buildModelSetCredential reads the model for its reference, and sends the value to the credential intake. It is the
// CLI's way to set or rotate a credential; the model, its versions and its releases do not change.
func buildModelSetCredential(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var source credentialSource
	output := commandOutput(cmd, "model set-credential <account-id> <model-id> (--credential-env VAR | --credential-file PATH)", 2)
	source.register(cmd.Flags())
	return func(positional []string) (platformInvocation, error) {
		if _, err := output(); err != nil {
			return nil, err
		}
		if err := source.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			value, err := source.read(c.Getenv)
			if err != nil {
				return err
			}
			m, err := c.Models.GetModel(ctx, &controlplanev1.GetModelRequest{AccountId: positional[0], ModelId: positional[1]})
			if err != nil {
				return err
			}
			if m.GetAuthStrategy() == "none" {
				return fmt.Errorf("model %s takes no credential (auth strategy none): there is nothing to set", m.GetName())
			}
			if err := c.Intake.Put(ctx, positional[0], m.GetSecretRef(), value); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "credential stored for model %s at %s\n", m.GetName(), m.GetSecretRef())
			return err
		}, nil
	}
}

func buildModelRemoveCredential(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var yes bool
	output := commandOutput(cmd, "model remove-credential <account-id> <model-id> --yes", 2)
	{
		f := cmd.Flags()
		f.BoolVar(&yes, "yes", false, "confirm that the stored credential is removed")
	}
	return func(positional []string) (platformInvocation, error) {
		if _, err := output(); err != nil {
			return nil, err
		}
		if !yes {
			return nil, errors.New("removing a credential cannot be undone; repeat the command with --yes")
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			m, err := c.Models.GetModel(ctx, &controlplanev1.GetModelRequest{AccountId: positional[0], ModelId: positional[1]})
			if err != nil {
				return err
			}
			if err := c.Intake.Delete(ctx, positional[0], m.GetSecretRef()); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "credential removed for model %s\n", m.GetName())
			return err
		}, nil
	}
}
