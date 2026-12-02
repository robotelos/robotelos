// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"

	"github.com/spf13/cobra"
)

func personaText(w io.Writer, p *controlplanev1.Persona) error {
	if _, e := fmt.Fprintf(w, "persona/%s %s scope:%s version:%d language:%s tone:%s knowledge:%s emotion:%s\n", p.GetId(), p.GetName(), p.GetScope(), p.GetVersion(), p.GetLanguage(), p.GetTone(), p.GetKnowledgeLevel(), p.GetEmotionalState()); e != nil {
		return e
	}
	var pause, rate string
	speech := p.GetSpeech()
	if speech.GetPauseMs() != 0 {
		pause = strconv.Itoa(int(speech.GetPauseMs()))
	}
	if speech.GetRate() != 0 {
		rate = strconv.FormatFloat(speech.GetRate(), 'g', -1, 64)
	}
	// The names are those of the spec file; an unset field prints no line.
	for _, field := range [][2]string{
		{"description", p.GetDescription()},
		{"behavior_modifiers", strings.Join(p.GetBehaviorModifiers(), "; ")},
		{"tts_voice", p.GetTtsVoice()},
		{"spoken_language", p.GetSpokenLanguage()},
		{"traits", strings.Join(p.GetTraits(), "; ")},
		{"speech style", speech.GetStyle()},
		{"speech fillers", strings.Join(speech.GetFillers(), "; ")},
		{"speech self_corrections", strings.Join(speech.GetSelfCorrections(), "; ")},
		{"speech pause_ms", pause},
		{"speech rate", rate},
	} {
		if field[1] == "" {
			continue
		}
		if _, e := fmt.Fprintf(w, "  %s: %s\n", field[0], field[1]); e != nil {
			return e
		}
	}
	return nil
}

func mockUserText(w io.Writer, u *controlplanev1.MockUser) error {
	_, e := fmt.Fprintf(w, "mockuser/%s %s user_id:%s scope:%s kind:%s version:%d\n", u.GetId(), u.GetName(), u.GetUserId(), u.GetScope(), u.GetActorKind(), u.GetVersion())
	return e
}

func buildPersonaList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var query, tone, knowledge, emotion, behavior, scope stringFlag
	var page listFlags
	output := commandOutput(cmd, "persona list <account-id> [--query Q] [--tone T] [--knowledge-level L] [--emotional-state S] [--behavior-modifier B] [--scope team|personal] [paging flags] [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.Var(&query, "query", "match persona name or description")
		f.Var(&tone, "tone", "persona tone")
		f.Var(&knowledge, "knowledge-level", "persona knowledge level")
		f.Var(&emotion, "emotional-state", "persona emotional state")
		f.Var(&behavior, "behavior-modifier", "behavior modifier filter")
		f.Var(&scope, "scope", "team or personal")
		page.register(f, "name, tone, scope, created_at, updated_at")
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
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			account := pos[0]
			got, err := readPages(page.all, page.token.value, func(token string) (pageResult[*controlplanev1.Persona], error) {
				r, e := c.Personas.ListPersonas(ctx, &controlplanev1.ListPersonasRequest{AccountId: account, Query: query.value, Tone: tone.value, KnowledgeLevel: knowledge.value, EmotionalState: emotion.value, BehaviorModifier: behavior.value, Scope: scope.value, PageSize: size, PageToken: token, OrderBy: page.orderBy.value})
				if e != nil {
					return pageResult[*controlplanev1.Persona]{}, e
				}
				return pageResult[*controlplanev1.Persona]{r.GetPersonas(), r.GetNextPageToken(), r.GetTotalSize()}, nil
			})
			if err != nil {
				return err
			}
			return emitList(w, format, personaMessages(got.rows), func(w io.Writer) error {
				t := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
				if _, err := fmt.Fprintln(t, "ID\tNAME\tSCOPE\tVERSION\tTONE\tKNOWLEDGE\tSTATE"); err != nil {
					return err
				}
				for _, p := range got.rows {
					if _, err := fmt.Fprintf(t, "%s\t%s\t%s\t%d\t%s\t%s\t%s\n", p.GetId(), p.GetName(), p.GetScope(), p.GetVersion(), p.GetTone(), p.GetKnowledgeLevel(), p.GetEmotionalState()); err != nil {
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

func buildPersonaShow(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "persona show <account-id> <persona-id> [-o text|json]", 2)
	return func(pos []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			p, e := c.Personas.GetPersona(ctx, &controlplanev1.GetPersonaRequest{AccountId: pos[0], PersonaId: pos[1]})
			if e != nil {
				return e
			}
			return emit(w, format, p, func(w io.Writer) error { return personaText(w, p) })
		}, nil
	}
}

func buildPersonaCreate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var file string
	output := commandOutput(cmd, "persona create <account-id> --spec-file persona.json [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.StringVar(&file, "spec-file", "", "JSON object matching PersonaSpec")
	}
	return func(pos []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if file == "" {
			return nil, errors.New("--spec-file is required")
		}
		spec, err := readPersonaSpecFile(file)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			p, e := c.Personas.CreatePersona(ctx, &controlplanev1.CreatePersonaRequest{AccountId: pos[0], Spec: spec})
			if e != nil {
				return e
			}
			return emit(w, format, p, func(w io.Writer) error { return personaText(w, p) })
		}, nil
	}
}

func buildPersonaUpdate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var file string
	var lock lockFlags
	output := commandOutput(cmd, "persona update <account-id> <persona-id> --spec-file persona.json [--expected-version N|--force] [-o text|json]", 2)
	{
		f := cmd.Flags()
		f.StringVar(&file, "spec-file", "", "complete JSON PersonaSpec")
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
		spec, err := readPersonaSpecFile(file)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			expected := lock.named()
			if expected == nil && !lock.force {
				p, e := c.Personas.GetPersona(ctx, &controlplanev1.GetPersonaRequest{AccountId: pos[0], PersonaId: pos[1]})
				if e != nil {
					return e
				}
				v := p.GetVersion()
				expected = &v
			}
			p, e := c.Personas.UpdatePersona(ctx, &controlplanev1.UpdatePersonaRequest{AccountId: pos[0], PersonaId: pos[1], Spec: spec, ExpectedVersion: expected, Force: lock.force})
			if e != nil {
				return e
			}
			return emit(w, format, p, func(w io.Writer) error { return personaText(w, p) })
		}, nil
	}
}

func buildPersonaDuplicate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "persona duplicate <account-id> <persona-id> [-o text|json]", 2)
	return func(pos []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			p, e := c.Personas.DuplicatePersona(ctx, &controlplanev1.DuplicatePersonaRequest{AccountId: pos[0], PersonaId: pos[1]})
			if e != nil {
				return e
			}
			return emit(w, format, p, func(w io.Writer) error { return personaText(w, p) })
		}, nil
	}
}

func buildPersonaDelete(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var yes bool
	var lock lockFlags
	output := commandOutput(cmd, "persona delete <account-id> <persona-id> --yes [--expected-version N|--force]", 2)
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
			return nil, errors.New("deleting a persona cannot be undone; repeat with --yes")
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			expected := lock.named()
			if expected == nil && !lock.force {
				p, e := c.Personas.GetPersona(ctx, &controlplanev1.GetPersonaRequest{AccountId: pos[0], PersonaId: pos[1]})
				if e != nil {
					return e
				}
				v := p.GetVersion()
				expected = &v
			}
			if _, e := c.Personas.DeletePersona(ctx, &controlplanev1.DeletePersonaRequest{AccountId: pos[0], PersonaId: pos[1], ExpectedVersion: expected, Force: lock.force}); e != nil {
				return e
			}
			_, e := fmt.Fprintf(w, "deleted persona %s\n", pos[1])
			return e
		}, nil
	}
}

func buildMockUserList(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var query, scope stringFlag
	var page listFlags
	output := commandOutput(cmd, "mock-user list <account-id> [--query Q] [--scope team|personal] [paging flags] [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.Var(&query, "query", "match name, user ID or description")
		f.Var(&scope, "scope", "team or personal")
		page.register(f, "name, user_id, scope, created_at, updated_at")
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
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			got, err := readPages(page.all, page.token.value, func(token string) (pageResult[*controlplanev1.MockUser], error) {
				r, e := c.MockUsers.ListMockUsers(ctx, &controlplanev1.ListMockUsersRequest{AccountId: pos[0], Query: query.value, Scope: scope.value, PageSize: size, PageToken: token, OrderBy: page.orderBy.value})
				if e != nil {
					return pageResult[*controlplanev1.MockUser]{}, e
				}
				return pageResult[*controlplanev1.MockUser]{r.GetMockUsers(), r.GetNextPageToken(), r.GetTotalSize()}, nil
			})
			if err != nil {
				return err
			}
			return emitList(w, format, mockUserMessages(got.rows), func(w io.Writer) error {
				t := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
				if _, err := fmt.Fprintln(t, "ID\tNAME\tUSER ID\tSCOPE\tKIND\tVERSION"); err != nil {
					return err
				}
				for _, u := range got.rows {
					if _, err := fmt.Fprintf(t, "%s\t%s\t%s\t%s\t%s\t%d\n", u.GetId(), u.GetName(), u.GetUserId(), u.GetScope(), u.GetActorKind(), u.GetVersion()); err != nil {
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

func buildMockUserShow(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "mock-user show <account-id> <mock-user-id> [-o text|json]", 2)
	return func(pos []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			u, e := c.MockUsers.GetMockUser(ctx, &controlplanev1.GetMockUserRequest{AccountId: pos[0], MockUserId: pos[1]})
			if e != nil {
				return e
			}
			return emit(w, format, u, func(w io.Writer) error { return mockUserText(w, u) })
		}, nil
	}
}

func buildMockUserCreate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var file string
	output := commandOutput(cmd, "mock-user create <account-id> --spec-file mock-user.json [-o text|json]", 1)
	{
		f := cmd.Flags()
		f.StringVar(&file, "spec-file", "", "JSON object matching MockUserSpec")
	}
	return func(pos []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		if file == "" {
			return nil, errors.New("--spec-file is required")
		}
		var spec controlplanev1.MockUserSpec
		if err := readJSONFile(file, &spec); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			u, e := c.MockUsers.CreateMockUser(ctx, &controlplanev1.CreateMockUserRequest{AccountId: pos[0], Spec: &spec})
			if e != nil {
				return e
			}
			return emit(w, format, u, func(w io.Writer) error { return mockUserText(w, u) })
		}, nil
	}
}

func buildMockUserUpdate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var file string
	var lock lockFlags
	output := commandOutput(cmd, "mock-user update <account-id> <mock-user-id> --spec-file mock-user.json [--expected-version N|--force] [-o text|json]", 2)
	{
		f := cmd.Flags()
		f.StringVar(&file, "spec-file", "", "complete JSON MockUserSpec")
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
		var spec controlplanev1.MockUserSpec
		if err := readJSONFile(file, &spec); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			expected := lock.named()
			if expected == nil && !lock.force {
				u, e := c.MockUsers.GetMockUser(ctx, &controlplanev1.GetMockUserRequest{AccountId: pos[0], MockUserId: pos[1]})
				if e != nil {
					return e
				}
				v := u.GetVersion()
				expected = &v
			}
			u, e := c.MockUsers.UpdateMockUser(ctx, &controlplanev1.UpdateMockUserRequest{AccountId: pos[0], MockUserId: pos[1], Spec: &spec, ExpectedVersion: expected, Force: lock.force})
			if e != nil {
				return e
			}
			return emit(w, format, u, func(w io.Writer) error { return mockUserText(w, u) })
		}, nil
	}
}

func buildMockUserDuplicate(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	output := commandOutput(cmd, "mock-user duplicate <account-id> <mock-user-id> [-o text|json]", 2)
	return func(pos []string) (platformInvocation, error) {
		format, err := output()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			u, e := c.MockUsers.DuplicateMockUser(ctx, &controlplanev1.DuplicateMockUserRequest{AccountId: pos[0], MockUserId: pos[1]})
			if e != nil {
				return e
			}
			return emit(w, format, u, func(w io.Writer) error { return mockUserText(w, u) })
		}, nil
	}
}

func buildMockUserDelete(cmd *cobra.Command) argumentBuilder[platformInvocation] {
	var yes bool
	var lock lockFlags
	output := commandOutput(cmd, "mock-user delete <account-id> <mock-user-id> --yes [--expected-version N|--force]", 2)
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
			return nil, errors.New("deleting a mock user cannot be undone; repeat with --yes")
		}
		if err := lock.validate(); err != nil {
			return nil, err
		}
		return func(ctx context.Context, c platformClients, w io.Writer) error {
			expected := lock.named()
			if expected == nil && !lock.force {
				u, e := c.MockUsers.GetMockUser(ctx, &controlplanev1.GetMockUserRequest{AccountId: pos[0], MockUserId: pos[1]})
				if e != nil {
					return e
				}
				v := u.GetVersion()
				expected = &v
			}
			if _, e := c.MockUsers.DeleteMockUser(ctx, &controlplanev1.DeleteMockUserRequest{AccountId: pos[0], MockUserId: pos[1], ExpectedVersion: expected, Force: lock.force}); e != nil {
				return e
			}
			_, e := fmt.Fprintf(w, "deleted mock user %s\n", pos[1])
			return e
		}, nil
	}
}

func personaMessages(in []*controlplanev1.Persona) []proto.Message {
	out := make([]proto.Message, 0, len(in))
	for _, p := range in {
		out = append(out, p)
	}
	return out
}

func mockUserMessages(in []*controlplanev1.MockUser) []proto.Message {
	out := make([]proto.Message, 0, len(in))
	for _, u := range in {
		out = append(out, u)
	}
	return out
}

// readPersonaSpecFile reads a PersonaSpec with the proto or the JSON names. Unlike readJSONFile it refuses a key the
// proto does not have, so a misspelled field is not silently dropped.
func readPersonaSpecFile(path string) (*controlplanev1.PersonaSpec, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	spec := &controlplanev1.PersonaSpec{}
	if err := protojson.Unmarshal(raw, spec); err != nil {
		return nil, fmt.Errorf("%s is not a PersonaSpec in JSON: %w", path, err)
	}
	return spec, nil
}
