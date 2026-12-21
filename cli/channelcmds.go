// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"

	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"

	"github.com/spf13/cobra"
)

func channelText(w io.Writer, c *controlplanev1.Channel) error {
	_, e := fmt.Fprintf(w, "channel/%s %s name:%q enabled:%t order:%d version:%d\n", c.GetId(), c.GetChannelKey(), c.GetDisplayName(), c.GetEnabled(), c.GetSortOrder(), c.GetVersion())
	return e
}

func channelMessages(in []*controlplanev1.Channel) []proto.Message {
	out := make([]proto.Message, 0, len(in))
	for _, c := range in {
		out = append(out, c)
	}
	return out
}

func buildChannelList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var query, enabled stringFlag
	var page listFlags
	output := commandOutput(cmd, "channel list <account-id> [--query Q] [--enabled true|false] [paging flags] [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.Var(&query, "query", "match key, display name or description")
		f.Var(&enabled, "enabled", "true lists enabled channels only, false disabled ones only")
		page.register(f, "sort_order, channel_key, display_name, created_at, updated_at")
	}
	return func(pos []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		size, err := page.pageSize()
		if err != nil {
			return nil, err
		}
		var filter *bool
		if enabled.value != "" {
			v, perr := strconv.ParseBool(enabled.value)
			if perr != nil {
				return nil, fmt.Errorf("--enabled must be true or false, got %q", enabled.value)
			}
			filter = &v
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			got, err := readPages(page.all, page.token.value, func(token string) (pageResult[*controlplanev1.Channel], error) {
				r, e := c.Channels.ListChannels(ctx, &controlplanev1.ListChannelsRequest{AccountId: pos[0], Query: query.value, Enabled: filter, PageSize: size, PageToken: token, OrderBy: page.orderBy.value})
				if e != nil {
					return pageResult[*controlplanev1.Channel]{}, e
				}
				return pageResult[*controlplanev1.Channel]{r.GetChannels(), r.GetNextPageToken(), r.GetTotalSize()}, nil
			})
			if err != nil {
				return err
			}
			return emitList(w, format, channelMessages(got.rows), func(w io.Writer) error {
				t := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
				if _, err := fmt.Fprintln(t, "ID\tKEY\tNAME\tENABLED\tORDER\tVERSION"); err != nil {
					return err
				}
				for _, ch := range got.rows {
					if _, err := fmt.Fprintf(t, "%s\t%s\t%s\t%t\t%d\t%d\n", ch.GetId(), ch.GetChannelKey(), ch.GetDisplayName(), ch.GetEnabled(), ch.GetSortOrder(), ch.GetVersion()); err != nil {
						return err
					}
				}
				if e := t.Flush(); e != nil {
					return e
				}
				return pageFooter(w, len(got.rows), got.total, got.next)
			})
		}, nil
	}
}

func buildChannelShow(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "channel show <account-id> <channel-id> [-o text|json]", 2)
	return func(pos []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			ch, e := c.Channels.GetChannel(ctx, &controlplanev1.GetChannelRequest{AccountId: pos[0], ChannelId: pos[1]})
			if e != nil {
				return e
			}
			return emit(w, format, ch, func(w io.Writer) error { return channelText(w, ch) })
		}, nil
	}
}

func buildChannelCreate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var file string
	output := commandOutput(cmd, "channel create <account-id> --spec-file channel.json [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.StringVar(&file, "spec-file", "", "JSON ChannelSpec: channelKey, displayName, description, sortOrder, enabled (proto names such as display_name also work; unknown keys are refused; omitted enabled means false)")
	}
	return func(pos []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if file == "" {
			return nil, errors.New("--spec-file is required")
		}
		var spec controlplanev1.ChannelSpec
		if err := readProtoJSONFile(file, &spec); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			ch, e := c.Channels.CreateChannel(ctx, &controlplanev1.CreateChannelRequest{AccountId: pos[0], Spec: &spec})
			if e != nil {
				return e
			}
			return emit(w, format, ch, func(w io.Writer) error { return channelText(w, ch) })
		}, nil
	}
}

func buildChannelUpdate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var file string
	var lock lockFlags
	output := commandOutput(cmd, "channel update <account-id> <channel-id> --spec-file change.json [--expected-version N|--force] [-o text|json]", 2)
	{
		f := cmd.Flags()
		f.StringVar(&file, "spec-file", "", "complete JSON ChannelChange: displayName, description, sortOrder, enabled; it replaces the whole spec, so an omitted enabled means false (proto names also work; unknown keys are refused)")
		lock.register(f)
	}
	return func(pos []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if file == "" {
			return nil, errors.New("--spec-file is required")
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		var spec controlplanev1.ChannelChange
		if err := readProtoJSONFile(file, &spec); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			expected := lock.named()
			if expected == nil && !lock.force {
				stored, e := c.Channels.GetChannel(ctx, &controlplanev1.GetChannelRequest{AccountId: pos[0], ChannelId: pos[1]})
				if e != nil {
					return e
				}
				v := stored.GetVersion()
				expected = &v
			}
			ch, e := c.Channels.UpdateChannel(ctx, &controlplanev1.UpdateChannelRequest{AccountId: pos[0], ChannelId: pos[1], Spec: &spec, ExpectedVersion: expected, Force: lock.force})
			if e != nil {
				return e
			}
			return emit(w, format, ch, func(w io.Writer) error { return channelText(w, ch) })
		}, nil
	}
}

func buildChannelDelete(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var yes bool
	var lock lockFlags
	output := commandOutput(cmd, "channel delete <account-id> <channel-id> --yes [--expected-version N|--force]", 2)
	{
		f := cmd.Flags()
		f.BoolVar(&yes, "yes", false, "confirm permanent deletion")
		lock.register(f)
	}
	return func(pos []string) (platformInvocation, error) {
		if _, err := output(); err != nil {
			return nil, err
		}
		if !yes {
			return nil, errors.New("deleting a channel cannot be undone; repeat with --yes")
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			expected := lock.named()
			if expected == nil && !lock.force {
				stored, e := c.Channels.GetChannel(ctx, &controlplanev1.GetChannelRequest{AccountId: pos[0], ChannelId: pos[1]})
				if e != nil {
					return e
				}
				v := stored.GetVersion()
				expected = &v
			}
			if _, e := c.Channels.DeleteChannel(ctx, &controlplanev1.DeleteChannelRequest{AccountId: pos[0], ChannelId: pos[1], ExpectedVersion: expected, Force: lock.force}); e != nil {
				return e
			}
			_, e := fmt.Fprintf(w, "deleted channel %s\n", pos[1])
			return e
		}, nil
	}
}
