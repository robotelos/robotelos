// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi

import (
	"context"
	"log/slog"

	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/core/page"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/testfixtures"
)

type testFixturesServer struct {
	controlplanev1.UnimplementedPersonasServer
	controlplanev1.UnimplementedMockUsersServer
	svc   *testfixtures.Service
	pages *page.Codec
	log   *slog.Logger
}

func (s *testFixturesServer) ListPersonas(ctx context.Context, r *controlplanev1.ListPersonasRequest) (*controlplanev1.ListPersonasResponse, error) {
	a, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	q, err := page.Begin(s.pages, testfixtures.PersonaPageSpec, pageRequest("personas", a, []string{"query=" + r.GetQuery(), "tone=" + r.GetTone(), "knowledge=" + r.GetKnowledgeLevel(), "emotion=" + r.GetEmotionalState(), "behavior=" + r.GetBehaviorModifier(), "scope=" + r.GetScope()}, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListPersonas", err)
	}
	got, err := s.svc.ListPersonas(ctx, a, testfixtures.PersonaListParams{Query: r.GetQuery(), Tone: r.GetTone(), KnowledgeLevel: r.GetKnowledgeLevel(), EmotionalState: r.GetEmotionalState(), BehaviorModifier: r.GetBehaviorModifier(), Scope: r.GetScope(), Page: q})
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListPersonas", err)
	}
	out := &controlplanev1.ListPersonasResponse{Personas: make([]*controlplanev1.Persona, 0, len(got.Personas)), NextPageToken: got.NextPageToken, TotalSize: int32(got.Total)}
	for _, p := range got.Personas {
		out.Personas = append(out.Personas, personaProto(p))
	}
	return out, nil
}

func (s *testFixturesServer) GetPersona(ctx context.Context, r *controlplanev1.GetPersonaRequest) (*controlplanev1.Persona, error) {
	a, e := actorFrom(ctx, r.GetAccountId())
	if e != nil {
		return nil, e
	}
	p, e := s.svc.GetPersona(ctx, a, r.GetPersonaId())
	if e != nil {
		return nil, toStatus(ctx, s.log, "GetPersona", e)
	}
	return personaProto(p), nil
}

func (s *testFixturesServer) CreatePersona(ctx context.Context, r *controlplanev1.CreatePersonaRequest) (*controlplanev1.Persona, error) {
	a, e := actorFrom(ctx, r.GetAccountId())
	if e != nil {
		return nil, e
	}
	p, e := s.svc.CreatePersona(ctx, a, personaSpec(r.GetSpec()))
	if e != nil {
		return nil, toStatus(ctx, s.log, "CreatePersona", e)
	}
	return personaProto(p), nil
}

func (s *testFixturesServer) UpdatePersona(ctx context.Context, r *controlplanev1.UpdatePersonaRequest) (*controlplanev1.Persona, error) {
	a, e := actorFrom(ctx, r.GetAccountId())
	if e != nil {
		return nil, e
	}
	opts := fixtureOptions(r.ExpectedVersion, r.GetForce())
	p, e := s.svc.UpdatePersona(ctx, a, r.GetPersonaId(), personaSpec(r.GetSpec()), opts...)
	if e != nil {
		return nil, toStatus(ctx, s.log, "UpdatePersona", e)
	}
	return personaProto(p), nil
}

func (s *testFixturesServer) DuplicatePersona(ctx context.Context, r *controlplanev1.DuplicatePersonaRequest) (*controlplanev1.Persona, error) {
	a, e := actorFrom(ctx, r.GetAccountId())
	if e != nil {
		return nil, e
	}
	p, e := s.svc.DuplicatePersona(ctx, a, r.GetPersonaId())
	if e != nil {
		return nil, toStatus(ctx, s.log, "DuplicatePersona", e)
	}
	return personaProto(p), nil
}

func (s *testFixturesServer) DeletePersona(ctx context.Context, r *controlplanev1.DeletePersonaRequest) (*emptypb.Empty, error) {
	a, e := actorFrom(ctx, r.GetAccountId())
	if e != nil {
		return nil, e
	}
	if e = s.svc.DeletePersona(ctx, a, r.GetPersonaId(), fixtureOptions(r.ExpectedVersion, r.GetForce())...); e != nil {
		return nil, toStatus(ctx, s.log, "DeletePersona", e)
	}
	return &emptypb.Empty{}, nil
}

func (s *testFixturesServer) ListMockUsers(ctx context.Context, r *controlplanev1.ListMockUsersRequest) (*controlplanev1.ListMockUsersResponse, error) {
	a, err := actorFrom(ctx, r.GetAccountId())
	if err != nil {
		return nil, err
	}
	q, err := page.Begin(s.pages, testfixtures.MockUserPageSpec, pageRequest("mock-users", a, []string{"query=" + r.GetQuery(), "scope=" + r.GetScope()}, r.GetOrderBy(), r.GetPageSize(), r.GetPageToken()))
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListMockUsers", err)
	}
	got, err := s.svc.ListMockUsers(ctx, a, testfixtures.MockUserListParams{Query: r.GetQuery(), Scope: r.GetScope(), Page: q})
	if err != nil {
		return nil, toStatus(ctx, s.log, "ListMockUsers", err)
	}
	out := &controlplanev1.ListMockUsersResponse{MockUsers: make([]*controlplanev1.MockUser, 0, len(got.MockUsers)), NextPageToken: got.NextPageToken, TotalSize: int32(got.Total)}
	for _, u := range got.MockUsers {
		out.MockUsers = append(out.MockUsers, mockUserProto(u))
	}
	return out, nil
}

func (s *testFixturesServer) GetMockUser(ctx context.Context, r *controlplanev1.GetMockUserRequest) (*controlplanev1.MockUser, error) {
	a, e := actorFrom(ctx, r.GetAccountId())
	if e != nil {
		return nil, e
	}
	u, e := s.svc.GetMockUser(ctx, a, r.GetMockUserId())
	if e != nil {
		return nil, toStatus(ctx, s.log, "GetMockUser", e)
	}
	return mockUserProto(u), nil
}

func (s *testFixturesServer) CreateMockUser(ctx context.Context, r *controlplanev1.CreateMockUserRequest) (*controlplanev1.MockUser, error) {
	a, e := actorFrom(ctx, r.GetAccountId())
	if e != nil {
		return nil, e
	}
	u, e := s.svc.CreateMockUser(ctx, a, mockUserSpec(r.GetSpec()))
	if e != nil {
		return nil, toStatus(ctx, s.log, "CreateMockUser", e)
	}
	return mockUserProto(u), nil
}

func (s *testFixturesServer) UpdateMockUser(ctx context.Context, r *controlplanev1.UpdateMockUserRequest) (*controlplanev1.MockUser, error) {
	a, e := actorFrom(ctx, r.GetAccountId())
	if e != nil {
		return nil, e
	}
	u, e := s.svc.UpdateMockUser(ctx, a, r.GetMockUserId(), mockUserSpec(r.GetSpec()), fixtureOptions(r.ExpectedVersion, r.GetForce())...)
	if e != nil {
		return nil, toStatus(ctx, s.log, "UpdateMockUser", e)
	}
	return mockUserProto(u), nil
}

func (s *testFixturesServer) DuplicateMockUser(ctx context.Context, r *controlplanev1.DuplicateMockUserRequest) (*controlplanev1.MockUser, error) {
	a, e := actorFrom(ctx, r.GetAccountId())
	if e != nil {
		return nil, e
	}
	u, e := s.svc.DuplicateMockUser(ctx, a, r.GetMockUserId())
	if e != nil {
		return nil, toStatus(ctx, s.log, "DuplicateMockUser", e)
	}
	return mockUserProto(u), nil
}

func (s *testFixturesServer) DeleteMockUser(ctx context.Context, r *controlplanev1.DeleteMockUserRequest) (*emptypb.Empty, error) {
	a, e := actorFrom(ctx, r.GetAccountId())
	if e != nil {
		return nil, e
	}
	if e = s.svc.DeleteMockUser(ctx, a, r.GetMockUserId(), fixtureOptions(r.ExpectedVersion, r.GetForce())...); e != nil {
		return nil, toStatus(ctx, s.log, "DeleteMockUser", e)
	}
	return &emptypb.Empty{}, nil
}

func fixtureOptions(expected *int32, force bool) []testfixtures.Option {
	var out []testfixtures.Option
	if expected != nil {
		out = append(out, testfixtures.ExpectVersion(*expected))
	}
	if force {
		out = append(out, testfixtures.Force())
	}
	return out
}

func personaSpec(p *controlplanev1.PersonaSpec) testfixtures.PersonaSpec {
	if p == nil {
		return testfixtures.PersonaSpec{}
	}
	return testfixtures.PersonaSpec{Name: p.GetName(), Description: p.GetDescription(), Scope: p.GetScope(), Language: p.GetLanguage(), Tone: p.GetTone(), KnowledgeLevel: p.GetKnowledgeLevel(), EmotionalState: p.GetEmotionalState(), BehaviorModifiers: p.GetBehaviorModifiers(), TTSVoice: p.GetTtsVoice(), SpokenLanguage: p.GetSpokenLanguage(), Traits: p.GetTraits(), Speech: personaSpeech(p.GetSpeech())}
}

func mockUserSpec(u *controlplanev1.MockUserSpec) testfixtures.MockUserSpec {
	if u == nil {
		return testfixtures.MockUserSpec{}
	}
	return testfixtures.MockUserSpec{Name: u.GetName(), Description: u.GetDescription(), UserID: u.GetUserId(), ActorKind: u.GetActorKind(), Scope: u.GetScope(), LinkedAuthUserID: u.GetLinkedAuthUserId()}
}

func personaProto(p testfixtures.Persona) *controlplanev1.Persona {
	return &controlplanev1.Persona{Id: p.ID, Name: p.Name, Description: p.Description, Scope: p.Scope, OwnerUserId: p.OwnerUserID, Language: p.Language, Tone: p.Tone, KnowledgeLevel: p.KnowledgeLevel, EmotionalState: p.EmotionalState, BehaviorModifiers: p.BehaviorModifiers, TtsVoice: p.TTSVoice, SpokenLanguage: p.SpokenLanguage, Traits: p.Traits, Speech: personaSpeechProto(p.Speech), Version: p.Version, CreatedAt: timestamppb.New(p.CreatedAt), UpdatedAt: timestamppb.New(p.UpdatedAt)}
}

func personaSpeech(s *controlplanev1.PersonaSpeech) testfixtures.PersonaSpeech {
	return testfixtures.PersonaSpeech{Style: s.GetStyle(), Fillers: s.GetFillers(), SelfCorrections: s.GetSelfCorrections(), PauseMS: s.GetPauseMs(), Rate: s.GetRate()}
}

// personaSpeechProto leaves the message out when nothing is set.
func personaSpeechProto(s testfixtures.PersonaSpeech) *controlplanev1.PersonaSpeech {
	if s.Style == "" && len(s.Fillers) == 0 && len(s.SelfCorrections) == 0 && s.PauseMS == 0 && s.Rate == 0 {
		return nil
	}
	return &controlplanev1.PersonaSpeech{Style: s.Style, Fillers: s.Fillers, SelfCorrections: s.SelfCorrections, PauseMs: s.PauseMS, Rate: s.Rate}
}

func mockUserProto(u testfixtures.MockUser) *controlplanev1.MockUser {
	return &controlplanev1.MockUser{Id: u.ID, Name: u.Name, Description: u.Description, UserId: u.UserID, ActorKind: u.ActorKind, Scope: u.Scope, OwnerUserId: u.OwnerUserID, LinkedAuthUserId: u.LinkedAuthUserID, Version: u.Version, CreatedAt: timestamppb.New(u.CreatedAt), UpdatedAt: timestamppb.New(u.UpdatedAt)}
}

var (
	_ controlplanev1.PersonasServer  = (*testFixturesServer)(nil)
	_ controlplanev1.MockUsersServer = (*testFixturesServer)(nil)
)
