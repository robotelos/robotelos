// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// `robotelos delete KIND NAME` deletes a Prompt, Model, Skill, McpServer or Agent (with its draft and releases). It
// finds the resource by its exact name as get does, reads the stored version and sends it as the precondition, so a
// resource that moved in between is refused by the server. A deletion cannot be undone: the command asks
// first and reads the answer from standard input, a terminal or a pipe, unless --yes is given.

const deleteUsage = "usage: robotelos delete KIND NAME [--yes] [--ignore-not-found] [--scope S] [--account ID]"

// deleteKind deletes one kind.
type deleteKind struct {
	noun   string // what the output calls the kind: prompt, model, skill, mcp-server
	scoped bool
	// lookup returns the id and the stored version of the one resource with the exact name; found is false when there
	// is none.
	lookup func(ctx context.Context, c platformClients, acct, name, scope string) (id string, version int32, found bool, err error)
	// remove deletes the resource if the version is still the stored one.
	remove func(ctx context.Context, c platformClients, acct, id string, version int32) error
	// showID adds the id the name resolved to to the output line.
	showID bool
}

func found[T interface {
	GetId() string
	GetVersion() int32
}](r T, ok bool, err error) (string, int32, bool, error) {
	if err != nil || !ok {
		return "", 0, false, err
	}
	return r.GetId(), r.GetVersion(), true, nil
}

var (
	promptDelete = &deleteKind{
		noun: "prompt", scoped: true,
		lookup: func(ctx context.Context, c platformClients, acct, name, scope string) (string, int32, bool, error) {
			p, err := findPromptHinted(ctx, c, acct, promptMeta{Name: name, Scope: scope}, "--scope")
			return found(p, p != nil, err)
		},
		remove: func(ctx context.Context, c platformClients, acct, id string, version int32) error {
			_, err := c.Prompts.DeletePrompt(ctx, &controlplanev1.DeletePromptRequest{AccountId: acct, PromptId: id, ExpectedVersion: &version})
			return err //nolint:wrapcheck // deleteRequest.deleteFailed adds the operation
		},
	}
	modelDelete = &deleteKind{
		noun: "model",
		lookup: func(ctx context.Context, c platformClients, acct, name, _ string) (string, int32, bool, error) {
			m, err := findModel(ctx, c, acct, name)
			return found(m, m != nil, err)
		},
		remove: func(ctx context.Context, c platformClients, acct, id string, version int32) error {
			_, err := c.Models.DeleteModel(ctx, &controlplanev1.DeleteModelRequest{AccountId: acct, ModelId: id, ExpectedVersion: &version})
			return err //nolint:wrapcheck // deleteRequest.deleteFailed adds the operation
		},
	}
	skillDelete = &deleteKind{
		noun: "skill", scoped: true,
		lookup: func(ctx context.Context, c platformClients, acct, name, scope string) (string, int32, bool, error) {
			s, err := findSkillHinted(ctx, c, acct, promptMeta{Name: name, Scope: scope}, "--scope")
			return found(s, s != nil, err)
		},
		remove: func(ctx context.Context, c platformClients, acct, id string, version int32) error {
			_, err := c.Skills.DeleteSkill(ctx, &controlplanev1.DeleteSkillRequest{AccountId: acct, SkillId: id, ExpectedVersion: &version})
			return err //nolint:wrapcheck // deleteRequest.deleteFailed adds the operation
		},
	}
	mcpServerDelete = &deleteKind{
		noun: "mcp-server",
		lookup: func(ctx context.Context, c platformClients, acct, name, _ string) (string, int32, bool, error) {
			s, err := findMcpServer(ctx, c, acct, name)
			return found(s, s != nil, err)
		},
		remove: func(ctx context.Context, c platformClients, acct, id string, version int32) error {
			_, err := c.McpServers.DeleteMcpServer(ctx, &controlplanev1.DeleteMcpServerRequest{AccountId: acct, ServerId: id, ExpectedVersion: &version})
			return err //nolint:wrapcheck // deleteRequest.deleteFailed adds the operation
		},
	}
	// A persona name is unique in the account, team and personal alike (#675), so there is no --scope.
	personaDelete = &deleteKind{
		noun: "persona", showID: true,
		lookup: func(ctx context.Context, c platformClients, acct, name, _ string) (string, int32, bool, error) {
			p, err := findPersona(ctx, c, acct, name)
			return found(p, p != nil, err)
		},
		remove: func(ctx context.Context, c platformClients, acct, id string, version int32) error {
			_, err := c.Personas.DeletePersona(ctx, &controlplanev1.DeletePersonaRequest{AccountId: acct, PersonaId: id, ExpectedVersion: &version})
			return err //nolint:wrapcheck // deleteRequest.deleteFailed adds the operation
		},
	}
	// An agent goes with its draft and its releases. Its name is unique in the account, so there is no --scope, and a
	// name is never taken as an id.
	agentDelete = &deleteKind{
		noun: "agent",
		lookup: func(ctx context.Context, c platformClients, acct, name, _ string) (string, int32, bool, error) {
			a, err := agentByName(ctx, c, acct, name)
			if errors.Is(err, errAgentNotFound) {
				return "", 0, false, nil
			}
			return found(a, a != nil, err)
		},
		remove: func(ctx context.Context, c platformClients, acct, id string, version int32) error {
			_, err := c.Agents.DeleteAgent(ctx, &controlplanev1.DeleteAgentRequest{AccountId: acct, AgentId: id, ExpectedVersion: &version})
			return err //nolint:wrapcheck // deleteRequest.deleteFailed adds the operation
		},
	}
)

// deleteKinds are the kinds delete knows, under the names get uses for them.
var deleteKinds = map[string]*deleteKind{
	"prompt": promptDelete, "prompts": promptDelete,
	"model": modelDelete, "models": modelDelete,
	"skill": skillDelete, "skills": skillDelete,
	"mcp-server": mcpServerDelete, "mcp-servers": mcpServerDelete,
	"agent": agentDelete, "agents": agentDelete,
	"persona": personaDelete, "personas": personaDelete,
}

func deleteKindNames() []string {
	names := make([]string, 0, len(deleteKinds))
	for name := range deleteKinds {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// deleteFlags are the flags of delete, registered once on the command.
type deleteFlags struct {
	yes, ignoreNotFound bool
	account, scope      string
	cmd                 *cobra.Command
}

func newDeleteFlags(cmd *cobra.Command) *deleteFlags {
	setCommandUsage(cmd, "delete KIND NAME [--yes] [--ignore-not-found] [--scope S] [--account ID]")
	cmd.Short = "Delete a prompt, model, skill, MCP server, agent or persona by name"
	cmd.Long = cmd.Short + ".\n\nA deletion cannot be undone. It asks first and reads the answer from standard input (a terminal or a pipe); --yes skips the question.\n" +
		"An agent goes with its draft and its releases. Archive a model or an MCP server instead to keep it. KIND is prompt, model, skill, mcp-server, agent or persona."
	f := &deleteFlags{cmd: cmd}
	flags := cmd.Flags()
	flags.BoolVar(&f.yes, "yes", false, "delete without asking")
	flags.BoolVar(&f.ignoreNotFound, "ignore-not-found", false, "a name that does not exist is not an error: nothing is deleted")
	flags.StringVar(&f.account, "account", "", accountUsage)
	flags.StringVar(&f.scope, "scope", "", "the scope of a prompt or skill: team or personal; needed when a name is in both")
	return f
}

// deleteRequest is one validated delete.
type deleteRequest struct {
	kind                 *deleteKind
	name, account, scope string
	yes, ignoreNotFound  bool
}

func (f *deleteFlags) parse(positional []string) (*deleteRequest, error) {
	if len(positional) != 2 {
		return nil, errors.New(deleteUsage)
	}
	k, ok := deleteKinds[positional[0]]
	if !ok {
		return nil, fmt.Errorf("unknown kind %q; delete knows %s", positional[0], strings.Join(deleteKindNames(), ", "))
	}
	if f.cmd.Flags().Changed("scope") {
		if !k.scoped {
			return nil, fmt.Errorf("delete %s does not take --scope: it is for prompt and skill", positional[0])
		}
		if f.scope != "team" && f.scope != "personal" {
			return nil, fmt.Errorf("--scope must be team or personal, got %q", f.scope)
		}
	}
	return &deleteRequest{kind: k, name: positional[1], account: f.account, scope: f.scope, yes: f.yes, ignoreNotFound: f.ignoreNotFound}, nil
}

// pendingDelete is a resource that was found and is about to be deleted.
type pendingDelete struct {
	acct, id string
	version  int32
}

func (r *deleteRequest) ref() string { return r.kind.noun + "/" + r.name }

// lookup finds the resource and keeps it in into. A missing name is an error, or with --ignore-not-found a line on
// stdout and no pending delete.
func (r *deleteRequest) lookup(into **pendingDelete) platformInvocation {
	return func(ctx context.Context, c platformClients, stdout io.Writer) error {
		acct, err := accountOf(ctx, c, r.account)
		if err != nil {
			return err
		}
		id, version, ok, err := r.kind.lookup(ctx, c, acct, r.name, r.scope)
		if err != nil {
			return err
		}
		if !ok {
			if r.ignoreNotFound {
				_, err := fmt.Fprintf(stdout, "%s not found; nothing was deleted\n", r.ref())
				return err
			}
			return notFound(r.kind.noun, r.name, r.scope)
		}
		*into = &pendingDelete{acct: acct, id: id, version: version}
		return nil
	}
}

// remove deletes what lookup found, with the version it read as the precondition.
func (r *deleteRequest) remove(p *pendingDelete) platformInvocation {
	return func(ctx context.Context, c platformClients, stdout io.Writer) error {
		if err := r.kind.remove(ctx, c, p.acct, p.id, p.version); err != nil {
			return r.deleteFailed(err, p.version)
		}
		if r.kind.showID {
			_, err := fmt.Fprintf(stdout, "%s deleted (id %s)\n", r.ref(), p.id)
			return err
		}
		_, err := fmt.Fprintf(stdout, "%s deleted\n", r.ref())
		return err
	}
}

// both is lookup and remove in one invocation, for --yes.
func (r *deleteRequest) both() platformInvocation {
	return func(ctx context.Context, c platformClients, stdout io.Writer) error {
		var p *pendingDelete
		if err := r.lookup(&p)(ctx, c, stdout); err != nil || p == nil {
			return err
		}
		return r.remove(p)(ctx, c, stdout)
	}
}

// deleteFailed names the stored version when the resource moved on between the read and the delete; any other refusal
// of the server keeps its code and message, with the operation in front.
func (r *deleteRequest) deleteFailed(err error, read int32) error {
	if status.Code(err) == codes.Aborted {
		for _, d := range status.Convert(err).Details() {
			if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetReason() == "VERSION_CONFLICT" {
				if current := info.GetMetadata()["current_version"]; current != "" {
					return fmt.Errorf("%s changed after it was read (read version %d, stored version %s); nothing was deleted: %w", r.ref(), read, current, err)
				}
			}
		}
	}
	return fmt.Errorf("delete %s: %w", r.ref(), err)
}

// errDeleteNeedsYes is a delete without --yes in an invocation that cannot ask.
func errDeleteNeedsYes(ref string) error {
	return fmt.Errorf("deleting %s cannot be undone and this invocation cannot ask; repeat the command with --yes", ref)
}

// buildDelete is the delete of the command table, one invocation in one session. It has nobody to ask, so it refuses
// without --yes; the command line asks through bindDelete.
func buildDelete(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	flags := newDeleteFlags(cmd)
	return func(positional []string) (platformInvocation, error) {
		r, err := flags.parse(positional)
		if err != nil {
			return nil, err
		}
		if !r.yes {
			return nil, errDeleteNeedsYes(r.ref())
		}
		return r.both(), nil
	}
}

// bindDelete runs delete on the command line. Without --yes the lookup and the deletion are two sessions, and the
// question is asked between them, so the time a person takes to answer is not part of a command's time limit.
func bindDelete(cmd *cobra.Command, getenv func(string) string, explicit *string, d deps) {
	flags := newDeleteFlags(cmd)
	bindCommand(cmd, "delete", getenv, func(ctx context.Context, args []string, out, errOut io.Writer) error {
		r, err := flags.parse(args)
		if err != nil {
			return err
		}
		if r.yes {
			return runPlatformCommand(ctx, r.both(), out, getenv, *explicit, d)
		}
		var p *pendingDelete
		if err := runPlatformCommand(ctx, r.lookup(&p), out, getenv, *explicit, d); err != nil || p == nil {
			return err
		}
		yes, err := confirm(ctx, cmd.InOrStdin(), errOut, "delete "+r.ref()+"? This cannot be undone. [y/N] ")
		if err != nil {
			return fmt.Errorf("%s: nothing was deleted: %w", r.ref(), err)
		}
		if !yes {
			_, err := fmt.Fprintf(out, "%s not deleted\n", r.ref())
			return err
		}
		return runPlatformCommand(ctx, r.remove(p), out, getenv, *explicit, d)
	})
}

// errNoAnswer is a question that got an empty line or the end of the input: nothing was said, so nothing is deleted,
// and the command fails so that a script with a closed standard input does not look successful.
var errNoAnswer = errors.New("no answer was given; repeat with --yes to skip the question")

// confirm asks the question on errOut and reads one line. Only y or yes, in any case, is a yes; any other text is a
// no. An empty line or the end of the input without text is no answer at all and gives errNoAnswer. The read runs
// aside, so the end of ctx (Ctrl-C) ends the wait even while the read blocks; the reader then stays blocked until the
// process exits, which is harmless for a command that is about to end. A script whose standard input stays open and
// silent waits here until Ctrl-C.
func confirm(ctx context.Context, in io.Reader, errOut io.Writer, question string) (bool, error) {
	if _, err := io.WriteString(errOut, question); err != nil {
		return false, fmt.Errorf("ask: %w", err)
	}
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(in).ReadString('\n') // a read error is the end of the input
		answer <- line
	}()
	select {
	case <-ctx.Done():
		return false, fmt.Errorf("no answer: %w", ctx.Err())
	case line := <-answer:
		switch text := strings.ToLower(strings.TrimSpace(line)); text {
		case "":
			return false, errNoAnswer
		case "y", "yes":
			return true, nil
		}
		return false, nil
	}
}
