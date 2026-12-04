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
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/spf13/pflag"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/client/promptpatch"

	"github.com/spf13/cobra"
)

// promptFlags are the flags that state a prompt. Create needs a name and the template; update overlays what
// was given on the stored prompt, and what is not given keeps its stored value.
type promptFlags struct {
	name, description, promptType, scope, content, features, outputMode stringFlag
	contentFile, argsFile, messagesFile, schemaFile, examplesFile       string
	outputEnum                                                          listFlag
	noStrict, strict                                                    bool
	clearArgs, clearMessages, clearFeatures, clearExamples              bool
}

func (p *promptFlags) register(flags *pflag.FlagSet) {
	flags.Var(&p.name, "name", "lower case letters, digits and single hyphens, 1 to 64 characters")
	flags.Var(&p.description, "description", "what the prompt is for")
	flags.Var(&p.promptType, "type", "chat, completion or personality")
	flags.Var(&p.scope, "scope", "team or personal")
	flags.Var(&p.content, "content", "the Handlebars template")
	flags.StringVar(&p.contentFile, "content-file", "", "read the template from this file")
	flags.StringVar(&p.argsFile, "args-file", "", "a JSON file with the arguments: [{name, description, required}]")
	flags.StringVar(&p.messagesFile, "messages-file", "", "a JSON file with structured messages")
	flags.Var(&p.features, "features", "feature flags as a JSON object")
	flags.Var(&p.outputMode, "output-mode", "text, object, array or enum")
	flags.StringVar(&p.schemaFile, "output-schema-file", "", "a JSON file with the JSON Schema of the answer")
	flags.Var(&p.outputEnum, "output-enum", "an allowed answer for enum mode, repeatable")
	flags.StringVar(&p.examplesFile, "output-examples-file", "", "a JSON file with example answers")
	flags.BoolVar(&p.noStrict, "no-strict", false, "do not hold answers to the schema")
	flags.BoolVar(&p.strict, "strict", false, "hold answers to the schema")
	flags.BoolVar(&p.clearArgs, "clear-args", false, "update: remove the arguments")
	flags.BoolVar(&p.clearMessages, "clear-messages", false, "update: remove the messages")
	flags.BoolVar(&p.clearFeatures, "clear-features", false, "update: remove the feature flags")
	flags.BoolVar(&p.clearExamples, "clear-examples", false, "update: remove the examples")
}

// validate checks what needs no I/O, so a usage error never opens a connection.
func (p *promptFlags) validate(create bool) error {
	if create {
		if !p.name.set || strings.TrimSpace(p.name.value) == "" {
			return errors.New("--name is required")
		}
		if !p.content.set && p.contentFile == "" {
			return errors.New("the template is required: give --content or --content-file")
		}
	}
	if p.content.set && p.contentFile != "" {
		return errors.New("give the template with --content or --content-file, not both")
	}
	if p.noStrict && p.strict {
		return errors.New("--strict and --no-strict cannot be used together")
	}
	if p.features.set {
		var object map[string]any
		if err := json.Unmarshal([]byte(p.features.value), &object); err != nil || object == nil {
			return errors.New("--features must be a JSON object")
		}
	}
	for _, c := range []struct {
		clear bool
		given bool
		flag  string
	}{
		{p.clearArgs, p.argsFile != "", "--args-file"},
		{p.clearMessages, p.messagesFile != "", "--messages-file"},
		{p.clearFeatures, p.features.set, "--features"},
		{p.clearExamples, p.examplesFile != "", "--output-examples-file"},
	} {
		if c.clear && c.given {
			return fmt.Errorf("%s cannot be used together with its --clear flag", c.flag)
		}
	}
	return nil
}

func readJSONFile(path string, into any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%s is not valid JSON: %w", path, err)
	}
	return nil
}

// patch reads the files and builds what the flags change.
func (p *promptFlags) patch() (promptpatch.Patch, error) {
	var out promptpatch.Patch
	for _, f := range []struct {
		flag stringFlag
		into **string
	}{{p.name, &out.Name}, {p.description, &out.Description}, {p.promptType, &out.PromptType}, {p.scope, &out.Scope}, {p.content, &out.Content}, {p.outputMode, &out.OutputMode}} {
		if f.flag.set {
			v := f.flag.value
			*f.into = &v
		}
	}
	if p.contentFile != "" {
		raw, err := os.ReadFile(p.contentFile)
		if err != nil {
			return out, fmt.Errorf("read the template: %w", err)
		}
		content := string(raw)
		out.Content = &content
	}
	if p.argsFile != "" {
		if err := readJSONFile(p.argsFile, &out.Args); err != nil {
			return out, err
		}
	}
	if p.messagesFile != "" {
		if err := readJSONFile(p.messagesFile, &out.Messages); err != nil {
			return out, err
		}
	}
	if p.schemaFile != "" {
		if err := readJSONFile(p.schemaFile, &out.OutputSchema); err != nil {
			return out, err
		}
	}
	if p.examplesFile != "" {
		if err := readJSONFile(p.examplesFile, &out.OutputExamples); err != nil {
			return out, err
		}
	}
	if p.features.set {
		_ = json.Unmarshal([]byte(p.features.value), &out.Features) // checked by validate
	}
	if p.outputEnum.set {
		out.OutputEnumValues = p.outputEnum.values
	}
	switch {
	case p.noStrict:
		out.OutputStrict = new(false)
	case p.strict:
		out.OutputStrict = new(true)
	}
	if p.clearArgs {
		out.Args = []map[string]any{}
	}
	if p.clearMessages {
		out.Messages = []any{}
	}
	if p.clearFeatures {
		out.Features = map[string]any{}
	}
	if p.clearExamples {
		out.OutputExamples = []any{}
	}
	return out, nil
}

func promptDetail(w io.Writer, p *controlplanev1.Prompt) error {
	if _, err := fmt.Fprintf(w, "%s  %s\ntype: %s\nscope: %s\nversion: %d of %d\ndescription: %s\noutput: %s\n\n%s\n",
		p.GetId(), p.GetName(), p.GetPromptType(), p.GetScope(), p.GetVersion(), p.GetVersionCount(), p.GetDescription(), p.GetOutputMode(), p.GetContent()); err != nil {
		return fmt.Errorf("write prompt: %w", err)
	}
	return nil
}

func savedDetail(w io.Writer, saved *controlplanev1.SavedPrompt) error {
	if err := promptDetail(w, saved.GetPrompt()); err != nil {
		return err
	}
	for _, warning := range saved.GetWarnings() {
		pointer := warning.GetPointer()
		if pointer == "" {
			pointer = "(root)"
		}
		if _, err := fmt.Fprintf(w, "warning: %s: %s\n", pointer, warning.GetMessage()); err != nil {
			return fmt.Errorf("write warning: %w", err)
		}
	}
	return nil
}

func buildPromptList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var query, scope, promptType stringFlag
	var lf listFlags
	output := commandOutput(cmd, "prompt list <account-id> [--query Q] [--scope team|personal] [--type chat|completion|personality] [--page-size N] [--page-token T] [--order-by O] [--all] [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.Var(&query, "query", "matches the name or the description")
		f.Var(&scope, "scope", "team or personal")
		f.Var(&promptType, "type", "chat, completion or personality")
		lf.register(f, "name, updated_at, created_at, prompt_type or scope")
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
			got, err := readPages(lf.all, lf.token.value, func(token string) (pageResult[*controlplanev1.Prompt], error) {
				list, err := c.Prompts.ListPrompts(ctx, &controlplanev1.ListPromptsRequest{
					AccountId: positional[0], Query: query.value, Scope: scope.value, PromptType: promptType.value, PageSize: size, PageToken: token, OrderBy: lf.orderBy.value,
				})
				return pageResult[*controlplanev1.Prompt]{list.GetPrompts(), list.GetNextPageToken(), list.GetTotalSize()}, err
			})
			if err != nil {
				return err
			}
			list := &controlplanev1.ListPromptsResponse{Prompts: got.rows, NextPageToken: got.next, TotalSize: got.total}
			return emit(stdout, format, list, func(w io.Writer) error {
				table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(table, "ID\tNAME\tTYPE\tSCOPE\tVERSION\tOUTPUT")
				for _, p := range list.GetPrompts() {
					_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%d\t%s\n", p.GetId(), p.GetName(), p.GetPromptType(), p.GetScope(), p.GetVersion(), p.GetOutputMode())
				}
				if err := table.Flush(); err != nil {
					return fmt.Errorf("write table: %w", err)
				}
				return pageFooter(w, len(list.GetPrompts()), list.GetTotalSize(), list.GetNextPageToken())
			})
		}, nil
	}
}

func buildPromptShow(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var version stringFlag
	output := commandOutput(cmd, "prompt show <account-id> <prompt-id> [--version N] [-o text|json]", 2)
	{
		f := cmd.Flags()
		f.Var(&version, "version", "a version number; the current version when empty")
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		var number int32
		if version.set {
			n, err := strconv.ParseInt(version.value, 10, 32)
			if err != nil || n < 0 {
				return nil, fmt.Errorf("--version %q is not a whole number of 0 or more", version.value)
			}
			number = int32(n)
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			p, err := c.Prompts.GetPrompt(ctx, &controlplanev1.GetPromptRequest{AccountId: positional[0], PromptId: positional[1], Version: number})
			if err != nil {
				return err
			}
			return emit(stdout, format, p, func(w io.Writer) error { return promptDetail(w, p) })
		}, nil
	}
}

func buildPromptVersions(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var lf listFlags
	output := commandOutput(cmd, "prompt versions <account-id> <prompt-id> [--page-size N] [--page-token T] [--order-by version[ asc|desc]] [--all] [-o text|json]", 2)
	{
		f := cmd.Flags()
		lf.register(f, "version, the newest first by default")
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
			got, err := readPages(lf.all, lf.token.value, func(token string) (pageResult[*controlplanev1.PromptVersion], error) {
				list, err := c.Prompts.ListPromptVersions(ctx, &controlplanev1.ListPromptVersionsRequest{AccountId: positional[0], PromptId: positional[1], PageSize: size, PageToken: token, OrderBy: lf.orderBy.value})
				return pageResult[*controlplanev1.PromptVersion]{list.GetVersions(), list.GetNextPageToken(), list.GetTotalSize()}, err
			})
			if err != nil {
				return err
			}
			list := &controlplanev1.ListPromptVersionsResponse{Versions: got.rows, NextPageToken: got.next, TotalSize: got.total}
			return emit(stdout, format, list, func(w io.Writer) error {
				table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(table, "ID\tVERSION\tCURRENT\tOUTPUT\tCREATED")
				for _, v := range list.GetVersions() {
					current := ""
					if v.GetIsCurrent() {
						current = "current"
					}
					_, _ = fmt.Fprintf(table, "%s\t%d\t%s\t%s\t%s\n", v.GetId(), v.GetVersion(), current, v.GetOutputMode(), formatTime(v.GetCreatedAt()))
				}
				if err := table.Flush(); err != nil {
					return fmt.Errorf("write table: %w", err)
				}
				return pageFooter(w, len(list.GetVersions()), list.GetTotalSize(), list.GetNextPageToken())
			})
		}, nil
	}
}

func buildPromptCreate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var flags promptFlags
	output := commandOutput(cmd, "prompt create <account-id> --name N (--content TEXT | --content-file PATH) [prompt flags] [-o text|json]", 1)
	flags.register(cmd.Flags())
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if err := flags.validate(true); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			patch, err := flags.patch()
			if err != nil {
				return err
			}
			// A new prompt starts from nothing: no stored contract is inherited, and answers are strict unless said.
			spec, err := promptpatch.Merge(&controlplanev1.Prompt{OutputMode: "text", OutputStrict: true}, patch)
			if err != nil {
				return err
			}
			saved, err := c.Prompts.CreatePrompt(ctx, &controlplanev1.CreatePromptRequest{AccountId: positional[0], Spec: spec})
			if err != nil {
				return err
			}
			return emit(stdout, format, saved, func(w io.Writer) error { return savedDetail(w, saved) })
		}, nil
	}
}

func buildPromptUpdate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var flags promptFlags
	var lock lockFlags
	output := commandOutput(cmd, "prompt update <account-id> <prompt-id> [prompt flags] [--expected-version N | --force] [-o text|json]", 2)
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
		if err := flags.validate(false); err != nil {
			return nil, err
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			patch, err := flags.patch()
			if err != nil {
				return err
			}
			stored, err := c.Prompts.GetPrompt(ctx, &controlplanev1.GetPromptRequest{AccountId: positional[0], PromptId: positional[1]})
			if err != nil {
				return err
			}
			spec, err := promptpatch.Merge(stored, patch)
			if err != nil {
				return err
			}
			// The change is built on the version it just read, unless the caller names another or forces.
			expected := lock.named()
			if expected == nil && !lock.force {
				version := stored.GetVersion()
				expected = &version
			}
			saved, err := c.Prompts.UpdatePrompt(ctx, &controlplanev1.UpdatePromptRequest{
				AccountId: positional[0], PromptId: positional[1], Spec: spec, ExpectedVersion: expected, Force: lock.force,
			})
			if err != nil {
				return err
			}
			return emit(stdout, format, saved, func(w io.Writer) error { return savedDetail(w, saved) })
		}, nil
	}
}

func buildPromptDuplicate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "prompt duplicate <account-id> <prompt-id> [-o text|json]", 2)
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			p, err := c.Prompts.DuplicatePrompt(ctx, &controlplanev1.DuplicatePromptRequest{AccountId: positional[0], PromptId: positional[1]})
			if err != nil {
				return err
			}
			return emit(stdout, format, p, func(w io.Writer) error { return promptDetail(w, p) })
		}, nil
	}
}

func buildPromptDelete(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var yes bool
	var lock lockFlags
	output := commandOutput(cmd, "prompt delete <account-id> <prompt-id> --yes [--expected-version N | --force]", 2)
	{
		f := cmd.Flags()
		f.BoolVar(&yes, "yes", false, "confirm that the prompt and all its versions are deleted for good")
		lock.register(f)
	}
	return func(positional []string) (platformInvocation, error) {
		if _, err := output(); err != nil {
			return nil, err
		}
		if !yes {
			return nil, errors.New("deleting a prompt cannot be undone; repeat the command with --yes")
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			expected := lock.named()
			if expected == nil && !lock.force {
				stored, err := c.Prompts.GetPrompt(ctx, &controlplanev1.GetPromptRequest{AccountId: positional[0], PromptId: positional[1]})
				if err != nil {
					return err
				}
				version := stored.GetVersion()
				expected = &version
			}
			if _, err := c.Prompts.DeletePrompt(ctx, &controlplanev1.DeletePromptRequest{AccountId: positional[0], PromptId: positional[1], ExpectedVersion: expected, Force: lock.force}); err != nil {
				return err
			}
			_, err := fmt.Fprintf(stdout, "deleted prompt %s\n", positional[1])
			return err
		}, nil
	}
}

// readProtoJSONFile reads a protobuf message from a JSON file with the JSON names (displayName) or the proto names
// (display_name). Unlike readJSONFile it refuses a key the message does not have, so a misspelled field is not
// silently dropped.
func readProtoJSONFile(path string, into proto.Message) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := protojson.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%s is not valid %s JSON: %w", path, into.ProtoReflect().Descriptor().Name(), err)
	}
	return nil
}
