// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"

	"github.com/spf13/cobra"
)

// The commands of an agent beyond `apply Agent` (its draft), `apply AgentRelease` and `get`: its record (name, description,
// category), a copy, and removal. They go through the same Control API as the pages and the MCP tools.

func agentDetail(w io.Writer, a *controlplanev1.Agent) error {
	_, err := fmt.Fprintf(w, "%s  %s  scope: %s  visibility: %s  category: %s  version: %d  current release: %s\n",
		a.GetId(), a.GetName(), a.GetScope(), orDash(a.GetVisibility()), orDash(a.GetCategory()), a.GetVersion(), orDash(a.GetCurrentReleaseId()))
	return err
}

func buildAgentUpdate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var name, description, category, visibility stringFlag
	var lock lockFlags
	output := commandOutput(cmd, "agent update <account-id> <agent> [--name N] [--description D] [--category C] [--visibility internal|public] [--expected-version N | --force] [-o text|json]", 2)
	{
		f := cmd.Flags()
		f.Var(&name, "name", "lower case letters, digits and single hyphens, 1 to 64 characters")
		f.Var(&description, "description", "what the agent is for")
		f.Var(&category, "category", "a label to group agents by")
		f.Var(&visibility, "visibility", "internal (the default) or public; a public team agent is offered through A2A from its next release")
		lock.register(f)
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if !name.set && !description.set && !category.set && !visibility.set {
			return nil, errors.New("name what changes: --name, --description, --category or --visibility")
		}
		if visibility.set {
			switch strings.TrimSpace(visibility.value) {
			case "internal", "public":
			default:
				return nil, errors.New("--visibility is internal or public")
			}
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			id, err := agentOf(ctx, c, positional[0], positional[1])
			if err != nil {
				return err
			}
			stored, err := c.Agents.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: positional[0], AgentId: id})
			if err != nil {
				return err
			}
			req := &controlplanev1.UpdateAgentRequest{
				AccountId: positional[0], AgentId: id, Name: stored.GetName(), Description: stored.GetDescription(), Category: stored.GetCategory(),
				Force: lock.force,
			}
			// The change is built on the version it just read, unless the caller names another or forces.
			if v := lock.named(); v != nil {
				req.ExpectedVersion = v
			} else if !lock.force {
				version := stored.GetVersion()
				req.ExpectedVersion = &version
			}
			for _, f := range []struct {
				flag stringFlag
				into *string
			}{{name, &req.Name}, {description, &req.Description}, {category, &req.Category}, {visibility, &req.Visibility}} {
				if f.flag.set {
					*f.into = strings.TrimSpace(f.flag.value)
				}
			}
			a, err := c.Agents.UpdateAgent(ctx, req)
			if err != nil {
				return err
			}
			return emit(stdout, format, a, func(w io.Writer) error { return agentDetail(w, a) })
		}, nil
	}
}

func buildAgentDuplicate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var personal bool
	output := commandOutput(cmd, "agent duplicate <account-id> <agent> [--personal] [-o text|json]", 2)
	{
		f := cmd.Flags()
		f.BoolVar(&personal, "personal", false, "make the copy a personal agent of the signed-in user")
	}
	return func(positional []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			id, err := agentOf(ctx, c, positional[0], positional[1])
			if err != nil {
				return err
			}
			copied, err := c.Agents.DuplicateAgent(ctx, &controlplanev1.DuplicateAgentRequest{AccountId: positional[0], AgentId: id, Personal: personal})
			if err != nil {
				return err
			}
			return emit(stdout, format, copied, func(w io.Writer) error { return agentDetail(w, copied.GetAgent()) })
		}, nil
	}
}

func buildAgentDelete(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var yes bool
	var lock lockFlags
	output := commandOutput(cmd, "agent delete <account-id> <agent> --yes [--expected-version N | --force]", 2)
	{
		f := cmd.Flags()
		f.BoolVar(&yes, "yes", false, "confirm that the agent with its draft and releases is deleted for good")
		lock.register(f)
	}
	return func(positional []string) (platformInvocation, error) {
		if _, err := output(); err != nil {
			return nil, err
		}
		if !yes {
			return nil, errors.New("deleting an agent cannot be undone; repeat the command with --yes")
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, stdout io.Writer) error {
			id, err := agentOf(ctx, c, positional[0], positional[1])
			if err != nil {
				return err
			}
			req := &controlplanev1.DeleteAgentRequest{AccountId: positional[0], AgentId: id, Force: lock.force}
			if v := lock.named(); v != nil {
				req.ExpectedVersion = v
			} else if !lock.force {
				stored, err := c.Agents.GetAgent(ctx, &controlplanev1.GetAgentRequest{AccountId: positional[0], AgentId: id})
				if err != nil {
					return err
				}
				version := stored.GetVersion()
				req.ExpectedVersion = &version
			}
			if _, err := c.Agents.DeleteAgent(ctx, req); err != nil {
				return err
			}
			_, err = fmt.Fprintf(stdout, "deleted agent %s\n", positional[1])
			return err
		}, nil
	}
}
