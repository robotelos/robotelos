// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"buf.build/go/protovalidate"
	"github.com/spf13/pflag"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// A Persona file (#676) is the declarative form of a persona: apply creates or updates it by its name, which is unique
// in the account, get writes it back, and delete removes it by name. The evalkit persona JSON of persona_ref is another
// format and stays as it is.

// personaMeta is the metadata block of a Persona file. The scope is read on create; a stored persona keeps its scope.
type personaMeta struct {
	Name  string `yaml:"name"`
	Scope string `yaml:"scope"`
}

// personaDocSpec holds the keys of a Persona file, camelCase as the other files. Get writes the same struct.
type personaDocSpec struct {
	Description       string            `yaml:"description,omitempty"`
	Language          string            `yaml:"language,omitempty"`
	Tone              string            `yaml:"tone,omitempty"`
	KnowledgeLevel    string            `yaml:"knowledgeLevel,omitempty"`
	EmotionalState    string            `yaml:"emotionalState,omitempty"`
	Traits            []string          `yaml:"traits,omitempty"`
	BehaviorModifiers []string          `yaml:"behaviorModifiers,omitempty"`
	TTSVoice          string            `yaml:"ttsVoice,omitempty"`
	SpokenLanguage    string            `yaml:"spokenLanguage,omitempty"`
	Speech            *personaDocSpeech `yaml:"speech,omitempty"`
}

type personaDocSpeech struct {
	Style           string   `yaml:"style,omitempty"`
	Fillers         []string `yaml:"fillers,omitempty"`
	SelfCorrections []string `yaml:"selfCorrections,omitempty"`
	PauseMs         int32    `yaml:"pauseMs,omitempty"`
	Rate            float64  `yaml:"rate,omitempty"`
}

// proto is the PersonaSpec the file states. An empty speech block is no speech.
func (s personaDocSpec) proto(meta personaMeta) *controlplanev1.PersonaSpec {
	spec := &controlplanev1.PersonaSpec{
		Name: meta.Name, Scope: meta.Scope, Description: s.Description, Language: s.Language, Tone: s.Tone, KnowledgeLevel: s.KnowledgeLevel,
		EmotionalState: s.EmotionalState, BehaviorModifiers: s.BehaviorModifiers, TtsVoice: s.TTSVoice, SpokenLanguage: s.SpokenLanguage, Traits: s.Traits,
	}
	if sp := s.Speech; sp != nil {
		speech := &controlplanev1.PersonaSpeech{Style: sp.Style, Fillers: sp.Fillers, SelfCorrections: sp.SelfCorrections, PauseMs: sp.PauseMs, Rate: sp.Rate}
		if proto.Size(speech) > 0 {
			spec.Speech = speech
		}
	}
	return spec
}

// personaDocOf is the spec block of the file of a stored persona: no id, owner or version.
func personaDocOf(p *controlplanev1.Persona) personaDocSpec {
	doc := personaDocSpec{
		Description: p.GetDescription(), Language: p.GetLanguage(), Tone: p.GetTone(), KnowledgeLevel: p.GetKnowledgeLevel(), EmotionalState: p.GetEmotionalState(),
		Traits: p.GetTraits(), BehaviorModifiers: p.GetBehaviorModifiers(), TTSVoice: p.GetTtsVoice(), SpokenLanguage: p.GetSpokenLanguage(),
	}
	if sp := p.GetSpeech(); sp != nil && proto.Size(sp) > 0 {
		doc.Speech = &personaDocSpeech{Style: sp.GetStyle(), Fillers: sp.GetFillers(), SelfCorrections: sp.GetSelfCorrections(), PauseMs: sp.GetPauseMs(), Rate: sp.GetRate()}
	}
	return doc
}

// ---- Persona -------------------------------------------------------------------------------------------

func buildApplyPersona(label string, raw []byte) (applier, error) {
	var doc struct {
		APIVersion string         `yaml:"apiVersion"`
		Kind       string         `yaml:"kind"`
		Metadata   personaMeta    `yaml:"metadata"`
		Status     any            `yaml:"status"` // written by get, ignored by apply
		Spec       personaDocSpec `yaml:"spec"`
	}
	if err := decodeStrict(label, raw, &doc); err != nil {
		return nil, err
	}
	meta := doc.Metadata
	if meta.Name == "" {
		return nil, fmt.Errorf("%s: metadata.name is required", label)
	}
	if uuidPattern.MatchString(meta.Name) {
		return nil, fmt.Errorf("%s: metadata.name %q must not have the shape of an id: a persona is found by its name", label, meta.Name)
	}
	if meta.Scope != "" && meta.Scope != "team" && meta.Scope != "personal" {
		return nil, fmt.Errorf("%s: metadata.scope must be team or personal, got %q", label, meta.Scope)
	}
	spec := doc.Spec.proto(meta)
	if err := protovalidate.Validate(spec); err != nil {
		return nil, fmt.Errorf("%s: %w", label, personaFileViolations(err))
	}
	return func(ctx context.Context, c platformClients, acct string) (applyResult, error) {
		return applyStoredPersona(ctx, c, acct, meta, proto.Clone(spec).(*controlplanev1.PersonaSpec)) //nolint:forcetypeassert // Clone of a PersonaSpec
	}, nil
}

// personaFileViolations names the keys of the file for what protovalidate refuses: spec.speech.rate, not speech.rate.
func personaFileViolations(err error) error {
	var invalid *protovalidate.ValidationError
	if !errors.As(err, &invalid) {
		return fmt.Errorf("check the persona: %w", err)
	}
	lines := make([]string, 0, len(invalid.Violations))
	for _, v := range invalid.Violations {
		lines = append(lines, personaFileKey(protovalidate.FieldPathString(v.Proto.GetField()))+": "+v.Proto.GetMessage())
	}
	return errors.New(strings.Join(lines, "; "))
}

// personaFileKey turns a field path of PersonaSpec into the key of the file.
func personaFileKey(path string) string {
	switch path {
	case "name", "scope":
		return "metadata." + path
	}
	parts := strings.Split(path, ".")
	for i, part := range parts {
		words := strings.Split(part, "_")
		for j := 1; j < len(words); j++ {
			if words[j] != "" {
				words[j] = strings.ToUpper(words[j][:1]) + words[j][1:]
			}
		}
		parts[i] = strings.Join(words, "")
	}
	return "spec." + strings.Join(parts, ".")
}

func applyStoredPersona(ctx context.Context, c platformClients, acct string, meta personaMeta, spec *controlplanev1.PersonaSpec) (applyResult, error) {
	stored, err := findPersona(ctx, c, acct, meta.Name)
	if err != nil {
		return applyResult{}, err
	}
	if stored == nil {
		if spec.Scope == "" {
			spec.Scope = "team"
		}
		saved, err := c.Personas.CreatePersona(ctx, &controlplanev1.CreatePersonaRequest{AccountId: acct, Spec: spec})
		if err != nil {
			return applyResult{}, fmt.Errorf("create persona %q: %w", meta.Name, err)
		}
		return applyResult{line: fmt.Sprintf("persona/%s created version %d (id %s)", meta.Name, saved.GetVersion(), saved.GetId()), message: saved}, nil
	}

	// The version is read once; the update is built on it, and the server decides whether anything changed.
	current, err := c.Personas.GetPersona(ctx, &controlplanev1.GetPersonaRequest{AccountId: acct, PersonaId: stored.GetId()})
	if err != nil {
		return applyResult{}, fmt.Errorf("read persona %q: %w", meta.Name, err)
	}
	// The scope is set when the persona is created and no update changes it: a file that states another one is refused
	// before the first write. A file without a scope keeps the stored one.
	if meta.Scope != "" && meta.Scope != current.GetScope() {
		return applyResult{}, fmt.Errorf("persona %q is %s, the file says %s: the scope of a persona cannot change; nothing was written. To move it, run \"robotelos delete persona %s\" and apply the file again (it gets a new id)",
			meta.Name, current.GetScope(), meta.Scope, meta.Name)
	}
	spec.Scope = current.GetScope()
	version := current.GetVersion()
	saved, err := c.Personas.UpdatePersona(ctx, &controlplanev1.UpdatePersonaRequest{AccountId: acct, PersonaId: current.GetId(), Spec: spec, ExpectedVersion: &version})
	if err != nil {
		return applyResult{}, personaConflict(err, meta.Name, version)
	}
	line := fmt.Sprintf("persona/%s unchanged version %d (id %s)", meta.Name, saved.GetVersion(), saved.GetId())
	if saved.GetVersion() != version {
		line = fmt.Sprintf("persona/%s changed: was version %d, now version %d (id %s)", meta.Name, version, saved.GetVersion(), saved.GetId())
	}
	return applyResult{line: line, message: saved}, nil
}

// findPersona looks the persona up by its exact name. A name is unique in the account, team and personal alike (#675);
// the list matches by substring and ignores case, so the match is made here.
func findPersona(ctx context.Context, c platformClients, acct, name string) (*controlplanev1.Persona, error) {
	rows, err := allPages(ctx, func(ctx context.Context, token string) (pageResult[*controlplanev1.Persona], error) {
		page, err := c.Personas.ListPersonas(ctx, &controlplanev1.ListPersonasRequest{AccountId: acct, Query: name, PageSize: 100, PageToken: token})
		return pageResult[*controlplanev1.Persona]{page.GetPersonas(), page.GetNextPageToken(), page.GetTotalSize()}, err
	})
	if err != nil {
		return nil, fmt.Errorf("look up persona %q: %w", name, err)
	}
	var found *controlplanev1.Persona
	for _, p := range rows {
		if p.GetName() != name {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("more than one persona is named %q in this account; names are unique, so this is a fault of the server", name)
		}
		found = p
	}
	return found, nil
}

// personaConflict names the stored version when the persona moved on between the read and the write.
func personaConflict(err error, name string, read int32) error {
	if status.Code(err) == codes.Aborted {
		for _, d := range status.Convert(err).Details() {
			if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetReason() == "VERSION_CONFLICT" {
				if current := info.GetMetadata()["current_version"]; current != "" {
					return fmt.Errorf("persona %q changed while it was applied (read version %d, stored version %s); nothing was written, apply again: %w", name, read, current, err)
				}
			}
		}
	}
	return fmt.Errorf("update persona %q: %w", name, err)
}

// ---- get -------------------------------------------------------------------------------------------------

var personaKind = &resourceKind{
	noun: "persona", scoped: true, header: "NAME\tSCOPE\tVERSION\tTONE\tKNOWLEDGE\tSTATE\tUPDATED",
	find: func(ctx context.Context, c platformClients, acct, name, scope string) (string, error) {
		p, err := findPersona(ctx, c, acct, name)
		if err != nil {
			return "", err
		}
		if p == nil || (scope != "" && p.GetScope() != scope) {
			return "", notFound("persona", name, scope)
		}
		return p.GetId(), nil
	},
	// No list: get personas reads through getPersonaList, with the filters and the paging of the old persona list.
	load: func(ctx context.Context, c platformClients, acct, id string) (resourceItem, error) {
		p, err := c.Personas.GetPersona(ctx, &controlplanev1.GetPersonaRequest{AccountId: acct, PersonaId: id})
		if err != nil {
			return resourceItem{}, fmt.Errorf("read persona %s: %w", id, err)
		}
		return personaItem(p), nil
	},
}

func personaItems(rows []*controlplanev1.Persona) []resourceItem {
	items := make([]resourceItem, len(rows))
	for i, p := range rows {
		items[i] = personaItem(p)
	}
	return items
}

// personaItem is a persona ready to print. A listed persona is complete, so its file needs no second read.
func personaItem(p *controlplanev1.Persona) resourceItem {
	updated := formatTime(p.GetUpdatedAt())
	speech := p.GetSpeech()
	var pause, rate string
	if speech.GetPauseMs() != 0 {
		pause = strconv.Itoa(int(speech.GetPauseMs()))
	}
	if speech.GetRate() != 0 {
		rate = strconv.FormatFloat(speech.GetRate(), 'g', -1, 64)
	}
	fields := []string{"id: " + p.GetId(), "scope: " + p.GetScope(), fmt.Sprintf("version: %d", p.GetVersion()), "updated: " + updated, "language: " + p.GetLanguage()}
	// The names are the keys of the file; an unset field prints no line.
	for _, f := range [][2]string{
		{"description", p.GetDescription()},
		{"tone", p.GetTone()},
		{"knowledgeLevel", p.GetKnowledgeLevel()},
		{"emotionalState", p.GetEmotionalState()},
		{"traits", strings.Join(p.GetTraits(), "; ")},
		{"behaviorModifiers", strings.Join(p.GetBehaviorModifiers(), "; ")},
		{"ttsVoice", p.GetTtsVoice()},
		{"spokenLanguage", p.GetSpokenLanguage()},
		{"speech style", speech.GetStyle()},
		{"speech fillers", strings.Join(speech.GetFillers(), "; ")},
		{"speech selfCorrections", strings.Join(speech.GetSelfCorrections(), "; ")},
		{"speech pauseMs", pause},
		{"speech rate", rate},
	} {
		if f[1] != "" {
			fields = append(fields, f[0]+": "+f[1])
		}
	}
	return resourceItem{
		id: p.GetId(), name: p.GetName(), message: p,
		row:    fmt.Sprintf("%s\t%s\t%d\t%s\t%s\t%s\t%s", p.GetName(), p.GetScope(), p.GetVersion(), orDash(p.GetTone()), orDash(p.GetKnowledgeLevel()), orDash(p.GetEmotionalState()), updated),
		fields: fields,
		document: func(context.Context) (resourceDoc, error) {
			return resourceDoc{
				APIVersion: apiVersion, Kind: "Persona", Metadata: resourceDocMeta{Name: p.GetName(), Scope: p.GetScope()}, Spec: personaDocOf(p),
				Status: resourceDocStatus{Version: p.GetVersion(), UpdatedAt: updatedAtOf(p)},
			}, nil
		},
	}
}

// personaFilters are the filters of get personas, those of the old persona list.
type personaFilters struct {
	query, tone, knowledge, emotion, behavior stringFlag
}

func (f *personaFilters) register(flags *pflag.FlagSet) {
	flags.Var(&f.query, "query", "get personas: match the persona name or description")
	flags.Var(&f.tone, "tone", "get personas: the tone")
	flags.Var(&f.knowledge, "knowledge-level", "get personas: the knowledge level")
	flags.Var(&f.emotion, "emotional-state", "get personas: the emotional state")
	flags.Var(&f.behavior, "behavior-modifier", "get personas: a behavior modifier")
}

// personaFilterNames are the flags of personaFilters, for the refusal of the other kinds.
var personaFilterNames = []string{"query", "tone", "knowledge-level", "emotional-state", "behavior-modifier"}

// getPersonaList lists the personas of the account a page at a time, with the filters, as persona list did: one page and
// a footer with the next token, or every page with --all.
func getPersonaList(f *personaFilters, scope string, page *listFlags) reader {
	return func(ctx context.Context, c platformClients, acct string, stdout io.Writer, format string) error {
		size, err := page.pageSize()
		if err != nil {
			return err
		}
		got, err := readPages(page.all, page.token.value, func(token string) (pageResult[*controlplanev1.Persona], error) {
			r, err := c.Personas.ListPersonas(ctx, &controlplanev1.ListPersonasRequest{
				AccountId: acct, Query: f.query.value, Tone: f.tone.value, KnowledgeLevel: f.knowledge.value, EmotionalState: f.emotion.value,
				BehaviorModifier: f.behavior.value, Scope: scope, PageSize: size, PageToken: token,
			})
			return pageResult[*controlplanev1.Persona]{r.GetPersonas(), r.GetNextPageToken(), r.GetTotalSize()}, err
		})
		if err != nil {
			return fmt.Errorf("list personas: %w", err)
		}
		items := personaItems(got.rows)
		return writeResources(ctx, personaKind, stdout, format, items, false, func(w io.Writer) error {
			return pageFooter(w, len(items), got.total, got.next)
		})
	}
}
