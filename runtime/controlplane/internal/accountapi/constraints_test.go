// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package accountapi

import (
	"fmt"
	"strings"
	"testing"

	"buf.build/go/protovalidate"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// The rules a request must meet are declared on the messages in accounts.proto (buf.validate) and checked by
// protovalidate on every transport. These tests pin the declaration.

func validate(t *testing.T, message proto.Message) error {
	t.Helper()
	v, err := protovalidate.New()
	if err != nil {
		t.Fatalf("create validator: %v", err)
	}
	if err := v.Validate(message); err != nil {
		return fmt.Errorf("validate: %w", err)
	}
	return nil
}

func TestValidAccountRequestsPass(t *testing.T) {
	for name, message := range map[string]proto.Message{
		"get current user":    &controlplanev1.GetCurrentUserRequest{},
		"list accounts":       &controlplanev1.ListAccountsRequest{},
		"set active account":  &controlplanev1.SetActiveAccountRequest{AccountId: "a"},
		"create account":      &controlplanev1.CreateAccountRequest{Name: "Design Team"},
		"members":             &controlplanev1.GetAccountMembersRequest{AccountId: "a"},
		"invite":              &controlplanev1.CreateAccountInvitationRequest{AccountId: "a", Email: "sam@example.test", AccountRole: "developer"},
		"revoke":              &controlplanev1.RevokeAccountInvitationRequest{AccountId: "a", InvitationId: "i"},
		"preview invitation":  &controlplanev1.GetInvitationRequest{Token: "t"},
		"accept invitation":   &controlplanev1.AcceptInvitationRequest{Token: "t"},
		"conversation token":  &controlplanev1.IssueConversationTokenRequest{AccountId: "a", Environment: "dev"},
		"a name with spacing": &controlplanev1.CreateAccountRequest{Name: "  Acme Inc  "},
		"update personal name": func() proto.Message {
			name := "Alex Example"
			return &controlplanev1.UpdatePersonalAccountRequest{Name: &name}
		}(),
		"update personal picture": func() proto.Message {
			picture := "https://cdn.example.test/picture.png"
			return &controlplanev1.UpdatePersonalAccountRequest{PictureUrl: &picture}
		}(),
		"delete personal account": &controlplanev1.DeletePersonalAccountRequest{ConfirmEmail: "alex@example.test"},
	} {
		if err := validate(t, message); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAccountRequestsThatBreakARuleAreRefusedNamingTheField(t *testing.T) {
	long := strings.Repeat("a", 256)
	for name, c := range map[string]struct {
		message proto.Message
		field   string
	}{
		"empty account name":         {&controlplanev1.CreateAccountRequest{}, "name"},
		"blank account name":         {&controlplanev1.CreateAccountRequest{Name: "   "}, "name"},
		"account name over 255":      {&controlplanev1.CreateAccountRequest{Name: long}, "name"},
		"set active without account": {&controlplanev1.SetActiveAccountRequest{}, "account_id"},
		"members without account":    {&controlplanev1.GetAccountMembersRequest{}, "account_id"},
		"token without account":      {&controlplanev1.IssueConversationTokenRequest{}, "account_id"},
		"token without environment":  {&controlplanev1.IssueConversationTokenRequest{AccountId: "a"}, "environment"},
		"invite without account":     {&controlplanev1.CreateAccountInvitationRequest{Email: "sam@example.test", AccountRole: "developer"}, "account_id"},
		"invite without email":       {&controlplanev1.CreateAccountInvitationRequest{AccountId: "a", AccountRole: "developer"}, "email"},
		"invite with a bad email":    {&controlplanev1.CreateAccountInvitationRequest{AccountId: "a", Email: "not an email", AccountRole: "developer"}, "email"},
		"invite without role":        {&controlplanev1.CreateAccountInvitationRequest{AccountId: "a", Email: "sam@example.test"}, "account_role"},
		"invite with a role over 50": {&controlplanev1.CreateAccountInvitationRequest{AccountId: "a", Email: "sam@example.test", AccountRole: strings.Repeat("r", 51)}, "account_role"},
		"revoke without invitation":  {&controlplanev1.RevokeAccountInvitationRequest{AccountId: "a"}, "invitation_id"},
		"revoke without account":     {&controlplanev1.RevokeAccountInvitationRequest{InvitationId: "i"}, "account_id"},
		"preview without token":      {&controlplanev1.GetInvitationRequest{}, "token"},
		"accept without token":       {&controlplanev1.AcceptInvitationRequest{}, "token"},
		"a token of absurd size":     {&controlplanev1.AcceptInvitationRequest{Token: strings.Repeat("t", 1000)}, "token"},
		"personal name too short": func() struct {
			message proto.Message
			field   string
		} {
			name := "a"
			return struct {
				message proto.Message
				field   string
			}{&controlplanev1.UpdatePersonalAccountRequest{Name: &name}, "name"}
		}(),
		"personal name blank": func() struct {
			message proto.Message
			field   string
		} {
			name := "   "
			return struct {
				message proto.Message
				field   string
			}{&controlplanev1.UpdatePersonalAccountRequest{Name: &name}, "name"}
		}(),
		"personal picture too long": func() struct {
			message proto.Message
			field   string
		} {
			picture := strings.Repeat("p", 1001)
			return struct {
				message proto.Message
				field   string
			}{&controlplanev1.UpdatePersonalAccountRequest{PictureUrl: &picture}, "picture_url"}
		}(),
		"delete personal blank email": {&controlplanev1.DeletePersonalAccountRequest{ConfirmEmail: "   "}, "confirm_email"},
		"delete personal no email":    {&controlplanev1.DeletePersonalAccountRequest{}, "confirm_email"},
		"personal picture not https": func() struct {
			message proto.Message
			field   string
		} {
			picture := "http://insecure.example.test/a.png"
			return struct {
				message proto.Message
				field   string
			}{&controlplanev1.UpdatePersonalAccountRequest{PictureUrl: &picture}, "picture_url"}
		}(),
	} {
		err := validate(t, c.message)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if !strings.Contains(err.Error(), c.field) {
			t.Errorf("%s: the error does not name %q: %v", name, c.field, err)
		}
	}
}
