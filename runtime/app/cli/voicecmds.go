// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

func voiceRows(w io.Writer, voices []*controlplanev1.VoiceCatalogEntry) error {
	t := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(t, "ID\tPROVIDER\tVOICE\tNAME\tLANGUAGES\tAPPROVED\tAVAILABLE"); err != nil {
		return err
	}
	for _, v := range voices {
		if _, err := fmt.Fprintf(t, "%s\t%s\t%s\t%s\t%s\t%t\t%t\n", v.GetId(), v.GetProvider(), v.GetProviderVoiceId(), v.GetDisplayName(), strings.Join(v.GetLanguages(), ","), v.GetIsCurated(), v.GetIsAvailable()); err != nil {
			return err
		}
	}
	return t.Flush()
}

// buildVoiceList lists the voices an account may pick: approved and still offered.
func buildVoiceList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var language string
	output := commandOutput(cmd, "voice list <account-id> [--language TAG] [-o text|json]", 1)
	cmd.Flags().StringVar(&language, "language", "", "only voices that serve this language (a BCP-47 tag; a region matches its base language)")
	return func(pos []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			got, e := c.Voices.ListSelectableVoices(ctx, &controlplanev1.ListSelectableVoicesRequest{AccountId: pos[0], Language: language})
			if e != nil {
				return e
			}
			return emit(w, format, got, func(w io.Writer) error { return voiceRows(w, got.GetVoices()) })
		}, nil
	}
}

// buildVoiceCatalogList lists the whole catalog, approved or not, and the URL a sync calls. Platform administrators only.
func buildVoiceCatalogList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "voice-catalog list [-o text|json]", 0)
	return func(_ []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			got, e := c.Voices.ListVoiceCatalog(ctx, &controlplanev1.ListVoiceCatalogRequest{})
			if e != nil {
				return e
			}
			return emit(w, format, got, func(w io.Writer) error {
				if err := voiceRows(w, got.GetVoices()); err != nil {
					return err
				}
				synced := got.GetLastSyncedAt()
				if synced == "" {
					synced = "never"
				}
				_, err := fmt.Fprintf(w, "last synced: %s\nsync endpoint: %s\n", synced, got.GetSyncEndpoint())
				return err
			})
		}, nil
	}
}

// buildVoiceCatalogCurate approves or removes the approval of voices. Platform administrators only.
func buildVoiceCatalogCurate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var ids stringFlag
	var approve, remove bool
	output := commandOutput(cmd, "voice-catalog curate --ids ID[,ID...] (--approve | --remove) [-o text|json]", 0)
	{
		f := cmd.Flags()
		f.Var(&ids, "ids", "the voices, by catalog id, separated by commas (as many as 500)")
		f.BoolVar(&approve, "approve", false, "approve the voices: workspaces may pick them")
		f.BoolVar(&remove, "remove", false, "remove the approval")
	}
	return func(_ []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		var voiceIDs []string
		for id := range strings.SplitSeq(ids.value, ",") {
			if id = strings.TrimSpace(id); id != "" {
				voiceIDs = append(voiceIDs, id)
			}
		}
		switch {
		case len(voiceIDs) == 0:
			return nil, errors.New("--ids is required")
		case approve == remove:
			return nil, errors.New("give exactly one of --approve and --remove")
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			got, e := c.Voices.SetVoiceCuration(ctx, &controlplanev1.SetVoiceCurationRequest{VoiceIds: voiceIDs, IsCurated: approve})
			if e != nil {
				return e
			}
			return emit(w, format, got, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "%d voice(s) updated\n", got.GetUpdated())
				return err
			})
		}, nil
	}
}

// buildVoiceCatalogSync pulls the provider's voice list into the catalog. It never approves or removes an approval.
func buildVoiceCatalogSync(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "voice-catalog sync [-o text|json]", 0)
	return func(_ []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			got, e := c.Voices.SyncVoiceCatalog(ctx, &controlplanev1.SyncVoiceCatalogRequest{})
			if e != nil {
				return e
			}
			return emit(w, format, got, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "%s: %d seen, %d written, %d withdrawn (listing %s)\n", got.GetProvider(), got.GetSeen(), got.GetUpserted(), got.GetWithdrawn(), got.GetListingCoverage())
				return err
			})
		}, nil
	}
}
