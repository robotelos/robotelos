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
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"

	"github.com/spf13/cobra"
)

// commandForMethod maps every RPC of the Accounts service to its CLI command.
// The parity test fails when an RPC is missing here or a command is not
// registered, so an operation cannot ship without its CLI surface.
var commandForMethod = map[string]string{
	"GetCurrentUser":          "whoami",
	"SetActiveAccount":        "account use",
	"ListAccounts":            "account list",
	"CreateAccount":           "account create",
	"GetAccountMembers":       "account members",
	"CreateAccountInvitation": "account invite",
	"RevokeAccountInvitation": "account revoke-invite",
	"GetInvitation":           "invitation show",
	"AcceptInvitation":        "invitation accept",
	"IssueConversationToken":  "account conversation-token",
	"IssueApiToken":           "account api-token",
	"UpdatePersonalAccount":   "account profile set",
	"DeletePersonalAccount":   "account profile delete",
}

// apiRuntime is what a validated command runs with: the clients of the Control API
// services and the environment, for commands that read a secret from it.
type apiRuntime struct {
	Accounts controlplanev1.AccountsClient
	Getenv   func(string) string
}

// invocation performs one validated command against the API.
type invocation func(ctx context.Context, rt apiRuntime, stdout io.Writer) error

// apiCommand is one CLI command. build validates the arguments without any I/O.
type apiCommand struct {
	path  string
	build commandBuilder[invocation]
}

var apiCommands = []apiCommand{
	{"whoami", buildWhoami},
	{"account list", buildAccountList},
	{"account create", buildAccountCreate},
	{"account use", buildAccountUse},
	{"account members", buildAccountMembers},
	{"account invite", buildAccountInvite},
	{"account revoke-invite", buildAccountRevokeInvite},
	{"account conversation-token", buildConversationToken},
	{"account api-token", buildAPIToken},
	{"invitation show", buildInvitationShow},
	{"invitation accept", buildInvitationAccept},
	{"account profile set", buildAccountProfileSet},
	{"account profile delete", buildAccountProfileDelete},
}

// emit prints the response as the REST JSON shape, or as text.
func emit(stdout io.Writer, format string, message proto.Message, text func(io.Writer) error) error {
	if format == "json" {
		raw, err := protojson.MarshalOptions{EmitUnpopulated: true, Multiline: true, Indent: "  "}.Marshal(message)
		if err != nil {
			return fmt.Errorf("encode JSON: %w", err)
		}
		_, err = fmt.Fprintln(stdout, string(raw))
		return err
	}
	return text(stdout)
}

func formatTime(t *timestamppb.Timestamp) string {
	if t == nil {
		return ""
	}
	return t.AsTime().UTC().Format(time.RFC3339)
}

func accountLine(w io.Writer, a *controlplanev1.Account) error {
	detail := a.GetSlug() + ", " + a.GetAccountRole()
	if a.GetKind() == "customers" { // members is the usual case and stays unsaid
		detail += ", customers"
	}
	_, err := fmt.Fprintf(w, "%s  %s  (%s)\n", a.GetId(), a.GetName(), detail)
	return err
}

func buildWhoami(cmd *cobra.Command) argumentBuilder[invocation] {
	output := commandOutput(cmd, "whoami [-o text|json]", 0)
	return func(_ []string) (invocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			c := rt.Accounts
			user, err := c.GetCurrentUser(ctx, &controlplanev1.GetCurrentUserRequest{})
			if err != nil {
				return err
			}
			return emit(stdout, format, user, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "%s (%s)\nuser id: %s\nactive account: %s\n", user.GetEmail(), user.GetDisplayName(), user.GetUserId(), user.GetActiveAccountId())
				return err
			})
		}, nil
	}
}

func buildAccountList(cmd *cobra.Command) argumentBuilder[invocation] {
	output := commandOutput(cmd, "account list [-o text|json]", 0)
	return func(_ []string) (invocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			c := rt.Accounts
			list, err := c.ListAccounts(ctx, &controlplanev1.ListAccountsRequest{})
			if err != nil {
				return err
			}
			return emit(stdout, format, list, func(w io.Writer) error {
				table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(table, "ID\tNAME\tSLUG\tROLE\tPERSONAL")
				for _, a := range list.GetAccounts() {
					_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%t\n", a.GetId(), a.GetName(), a.GetSlug(), a.GetAccountRole(), a.GetIsPersonalAccount())
				}
				return table.Flush()
			})
		}, nil
	}
}

func buildAccountProfileSet(cmd *cobra.Command) argumentBuilder[invocation] {
	var name, pictureURL string
	flags := cmd.Flags()
	var format string
	flags.StringVarP(&format, "o", "o", "text", "output format: text or json")
	flags.StringVar(&name, "name", "", "display name for the personal account")
	flags.StringVar(&pictureURL, "picture-url", "", "avatar image URL for the personal account")
	return func(args []string) (invocation, error) {
		if len(args) != 0 {
			return nil, errors.New("usage: robotelos account profile set [--name NAME] [--picture-url URL]")
		}
		if strings.TrimSpace(name) == "" && strings.TrimSpace(pictureURL) == "" {
			return nil, errors.New("at least one of --name or --picture-url is required")
		}
		request := &controlplanev1.UpdatePersonalAccountRequest{}
		if strings.TrimSpace(name) != "" {
			trimmed := strings.TrimSpace(name)
			request.Name = &trimmed
		}
		if strings.TrimSpace(pictureURL) != "" {
			trimmed := strings.TrimSpace(pictureURL)
			request.PictureUrl = &trimmed
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			account, err := rt.Accounts.UpdatePersonalAccount(ctx, request)
			if err != nil {
				return err
			}
			return emit(stdout, format, account, func(w io.Writer) error { return accountLine(w, account) })
		}, nil
	}
}

func buildAccountProfileDelete(cmd *cobra.Command) argumentBuilder[invocation] {
	var confirmEmail string
	flags := cmd.Flags()
	flags.StringVar(&confirmEmail, "confirm-email", "", "must match the signed-in user's email")
	return func(args []string) (invocation, error) {
		if len(args) != 0 || strings.TrimSpace(confirmEmail) == "" {
			return nil, errors.New("usage: robotelos account profile delete --confirm-email <email>")
		}
		return func(ctx context.Context, rt apiRuntime, _ io.Writer) error {
			_, err := rt.Accounts.DeletePersonalAccount(ctx, &controlplanev1.DeletePersonalAccountRequest{
				ConfirmEmail: strings.TrimSpace(confirmEmail),
			})
			return err
		}, nil
	}
}

func buildAccountCreate(cmd *cobra.Command) argumentBuilder[invocation] {
	var kind string
	output := commandOutput(cmd, "account create <name> [--kind members|customers] [-o text|json]", 1)
	cmd.Flags().StringVar(&kind, "kind", "", "who uses the workspace's agents: members (the default) or customers; it cannot change later")
	return func(positional []string) (invocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if kind != "" && kind != "members" && kind != "customers" {
			return nil, errors.New("usage: --kind is members or customers")
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			c := rt.Accounts
			account, err := c.CreateAccount(ctx, &controlplanev1.CreateAccountRequest{Name: positional[0], Kind: kind})
			if err != nil {
				return err
			}
			return emit(stdout, format, account, func(w io.Writer) error { return accountLine(w, account) })
		}, nil
	}
}

func buildAccountUse(cmd *cobra.Command) argumentBuilder[invocation] {
	output := commandOutput(cmd, "account use <account-id> [-o text|json]", 1)
	return func(positional []string) (invocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			c := rt.Accounts
			selected, err := c.SetActiveAccount(ctx, &controlplanev1.SetActiveAccountRequest{AccountId: positional[0]})
			if err != nil {
				return err
			}
			return emit(stdout, format, selected, func(w io.Writer) error {
				_, _ = fmt.Fprint(w, "active account: ")
				return accountLine(w, selected.GetAccount())
			})
		}, nil
	}
}

func buildAccountMembers(cmd *cobra.Command) argumentBuilder[invocation] {
	output := commandOutput(cmd, "account members <account-id> [-o text|json]", 1)
	return func(positional []string) (invocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			c := rt.Accounts
			members, err := c.GetAccountMembers(ctx, &controlplanev1.GetAccountMembersRequest{AccountId: positional[0]})
			if err != nil {
				return err
			}
			return emit(stdout, format, members, func(w io.Writer) error {
				if err := accountLine(w, members.GetAccount()); err != nil {
					return err
				}
				table := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				_, _ = fmt.Fprintln(table, "\nMEMBER\tNAME\tROLE\tPRIMARY OWNER")
				for _, m := range members.GetMembers() {
					_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%t\n", m.GetEmail(), m.GetDisplayName(), m.GetAccountRole(), m.GetIsPrimaryOwner())
				}
				if len(members.GetInvitations()) > 0 {
					_, _ = fmt.Fprintln(table, "\nINVITATION\tEMAIL\tROLE\tEXPIRES")
					for _, i := range members.GetInvitations() {
						_, _ = fmt.Fprintf(table, "%s\t%s\t%s\t%s\n", i.GetId(), i.GetEmail(), i.GetAccountRole(), formatTime(i.GetExpiresAt()))
					}
				}
				return table.Flush()
			})
		}, nil
	}
}

func buildAccountInvite(cmd *cobra.Command) argumentBuilder[invocation] {
	const usage = "account invite <account-id> --email ADDRESS --role ROLE [-o text|json]"
	var email, role *string
	output := commandOutput(cmd, usage, 1)
	{
		flags := cmd.Flags()
		email = flags.String("email", "", "email address to invite")
		role = flags.String("role", "", "account role to grant, for example developer")
	}
	return func(positional []string) (invocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(*email) == "" || strings.TrimSpace(*role) == "" {
			return nil, errors.New("usage: robotelos " + usage)
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			c := rt.Accounts
			created, err := c.CreateAccountInvitation(ctx, &controlplanev1.CreateAccountInvitationRequest{AccountId: positional[0], Email: *email, AccountRole: *role})
			if err != nil {
				return err
			}
			return emit(stdout, format, created, func(w io.Writer) error {
				i := created.GetInvitation()
				_, err := fmt.Fprintf(w, "invited %s as %s (invitation %s)\ninvitation token (shown once, give it only to the invitee): %s\n", i.GetEmail(), i.GetAccountRole(), i.GetId(), i.GetToken())
				return err
			})
		}, nil
	}
}

func buildAccountRevokeInvite(cmd *cobra.Command) argumentBuilder[invocation] {
	output := commandOutput(cmd, "account revoke-invite <account-id> <invitation-id> [-o text|json]", 2)
	return func(positional []string) (invocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			c := rt.Accounts
			revoked, err := c.RevokeAccountInvitation(ctx, &controlplanev1.RevokeAccountInvitationRequest{AccountId: positional[0], InvitationId: positional[1]})
			if err != nil {
				return err
			}
			return emit(stdout, format, revoked, func(w io.Writer) error {
				_, err := fmt.Fprintf(w, "revoked invitation %s\n", positional[1])
				return err
			})
		}, nil
	}
}

// buildConversationToken asks for a token for the gateway of one environment of one fleet. The environment is required; the
// fleet may be left out when only one fleet of the account serves the environment.
func buildConversationToken(cmd *cobra.Command) argumentBuilder[invocation] {
	const usage = "account conversation-token <account-id> --environment dev|stg|prod [--fleet FLEET-ID] [-o text|json]"
	var environment, fleet string
	output := commandOutput(cmd, usage, 1)
	{
		flags := cmd.Flags()
		flags.StringVar(&environment, "environment", "", "the environment of the gateway: dev, stg or prod (required)")
		flags.StringVar(&fleet, "fleet", "", "the id of the fleet whose gateway verifies the token; needed when more than one fleet serves the environment")
	}
	return func(positional []string) (invocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if environment == "" {
			return nil, errors.New("usage: robotelos " + usage)
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			c := rt.Accounts
			token, err := c.IssueConversationToken(ctx, &controlplanev1.IssueConversationTokenRequest{AccountId: positional[0], Environment: environment, FleetId: fleet})
			if err != nil {
				return err
			}
			// Text mode prints only the token, so a script can capture it: TOKEN=$(robotelos ...).
			return emit(stdout, format, token, func(w io.Writer) error {
				_, err := fmt.Fprintln(w, token.GetAccessToken())
				return err
			})
		}, nil
	}
}

func buildInvitationShow(cmd *cobra.Command) argumentBuilder[invocation] {
	output := commandOutput(cmd, "invitation show <token> [-o text|json]", 1)
	return func(positional []string) (invocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			c := rt.Accounts
			invitation, err := c.GetInvitation(ctx, &controlplanev1.GetInvitationRequest{Token: positional[0]})
			if err != nil {
				return err
			}
			return emit(stdout, format, invitation, func(w io.Writer) error {
				subject := "Invitation for " + invitation.GetEmail()
				if invitation.GetInviterName() != "" {
					subject = fmt.Sprintf("%s invited %s", invitation.GetInviterName(), invitation.GetEmail())
				}
				if _, err := fmt.Fprintf(w, "%s to %s as %s\n", subject, invitation.GetAccountName(), invitation.GetAccountRole()); err != nil {
					return err
				}
				if invitation.GetExpiresAt() == nil {
					return nil
				}
				_, err := fmt.Fprintf(w, "expires: %s (expired: %t)\n", formatTime(invitation.GetExpiresAt()), invitation.GetIsExpired())
				return err
			})
		}, nil
	}
}

func buildInvitationAccept(cmd *cobra.Command) argumentBuilder[invocation] {
	output := commandOutput(cmd, "invitation accept <token> [-o text|json]", 1)
	return func(positional []string) (invocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			c := rt.Accounts
			account, err := c.AcceptInvitation(ctx, &controlplanev1.AcceptInvitationRequest{Token: positional[0]})
			if err != nil {
				return err
			}
			return emit(stdout, format, account, func(w io.Writer) error {
				_, _ = fmt.Fprint(w, "joined: ")
				return accountLine(w, account)
			})
		}, nil
	}
}

// scopeFlags collects every --scope of a command.
type scopeFlags []string

func (*scopeFlags) Type() string         { return "scope" }
func (s *scopeFlags) String() string     { return strings.Join(*s, ",") }
func (s *scopeFlags) Set(v string) error { *s = append(*s, strings.TrimSpace(v)); return nil }

// buildAPIToken asks the token endpoint for a short-lived token of the scopes given, for automation that should hold less
// than the signed-in user's whole authority. The CLI's own commands do this by themselves for the methods that have a scope.
func buildAPIToken(cmd *cobra.Command) argumentBuilder[invocation] {
	const usage = "account api-token <account-id> --scope SCOPE [--scope SCOPE ...] [-o text|json]"
	var scopes scopeFlags
	output := commandOutput(cmd, usage, 1)
	{
		flags := cmd.Flags()
		flags.Var(&scopes, "scope", "a scope the token carries, resource:action, for example agents:read (repeatable, no wildcard)")
	}
	return func(positional []string) (invocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if len(scopes) == 0 {
			return nil, errors.New("usage: robotelos " + usage)
		}
		return func(ctx context.Context, rt apiRuntime, stdout io.Writer) error {
			token, err := rt.Accounts.IssueApiToken(ctx, &controlplanev1.IssueApiTokenRequest{AccountId: positional[0], Scopes: []string(scopes)})
			if err != nil {
				return err
			}
			// Text mode prints only the token, so a script can capture it: TOKEN=$(robotelos account api-token ...).
			return emit(stdout, format, token, func(w io.Writer) error {
				_, err := fmt.Fprintln(w, token.GetAccessToken())
				return err
			})
		}, nil
	}
}
