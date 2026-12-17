// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/emptypb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/evalkit/personas"
)

// storePersonas is a Personas server that decides as the real one: a name is unique in the account, an update that
// names another scope is refused, an equal spec stores nothing, any change is a new version, and a write on another
// version than the stored one is a version conflict.
type storePersonas struct {
	controlplanev1.UnimplementedPersonasServer
	mu       sync.Mutex
	personas []*controlplanev1.Persona
	writes   []string // every create, update and delete that reached the store, refused ones included
	lists    []*controlplanev1.ListPersonasRequest
	pageSize int
}

func newStorePersonas(e *cliEnv) *storePersonas {
	s := &storePersonas{}
	e.personas.hook = s
	return s
}

func (s *storePersonas) seed(p *controlplanev1.Persona) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Id == "" {
		p.Id = fmt.Sprintf("p%d", len(s.personas)+1)
	}
	if p.Version == 0 {
		p.Version = 1
	}
	s.personas = append(s.personas, p)
}

func (s *storePersonas) named(name string) *controlplanev1.Persona {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.personas {
		if p.GetName() == name {
			return proto.Clone(p).(*controlplanev1.Persona)
		}
	}
	return nil
}

func (s *storePersonas) writeLog() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.writes...)
}

func (s *storePersonas) ListPersonas(_ context.Context, r *controlplanev1.ListPersonasRequest) (*controlplanev1.ListPersonasResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lists = append(s.lists, proto.Clone(r).(*controlplanev1.ListPersonasRequest))
	var rows []*controlplanev1.Persona
	for _, p := range s.personas {
		if strings.Contains(strings.ToLower(p.GetName()), strings.ToLower(r.GetQuery())) && (r.GetScope() == "" || r.GetScope() == p.GetScope()) &&
			(r.GetTone() == "" || r.GetTone() == p.GetTone()) {
			rows = append(rows, proto.Clone(p).(*controlplanev1.Persona))
		}
	}
	start := 0
	if r.GetPageToken() != "" {
		start, _ = strconv.Atoi(r.GetPageToken())
	}
	size := s.pageSize
	if r.GetPageSize() > 0 {
		size = int(r.GetPageSize())
	}
	end, next := len(rows), ""
	if size > 0 && start+size < len(rows) {
		end, next = start+size, strconv.Itoa(start+size)
	}
	return &controlplanev1.ListPersonasResponse{Personas: rows[start:end], NextPageToken: next, TotalSize: int32(len(rows))}, nil
}

func (s *storePersonas) GetPersona(_ context.Context, r *controlplanev1.GetPersonaRequest) (*controlplanev1.Persona, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.personas {
		if p.GetId() == r.GetPersonaId() {
			return proto.Clone(p).(*controlplanev1.Persona), nil
		}
	}
	return nil, status.Error(codes.NotFound, "persona not found")
}

// stored is the content of a persona as a spec, with the defaults the service fills in.
func personaContent(spec *controlplanev1.PersonaSpec) *controlplanev1.Persona {
	p := &controlplanev1.Persona{
		Name: spec.GetName(), Description: spec.GetDescription(), Scope: spec.GetScope(), Language: spec.GetLanguage(), Tone: spec.GetTone(),
		KnowledgeLevel: spec.GetKnowledgeLevel(), EmotionalState: spec.GetEmotionalState(), BehaviorModifiers: spec.GetBehaviorModifiers(),
		TtsVoice: spec.GetTtsVoice(), SpokenLanguage: spec.GetSpokenLanguage(), Traits: spec.GetTraits(), Speech: spec.GetSpeech(),
	}
	if p.Scope == "" {
		p.Scope = "team"
	}
	if p.Language == "" {
		p.Language = "English"
	}
	return p
}

func sameContent(a, b *controlplanev1.Persona) bool {
	strip := func(p *controlplanev1.Persona) *controlplanev1.Persona {
		c := proto.Clone(p).(*controlplanev1.Persona)
		c.Id, c.Version, c.OwnerUserId, c.CreatedAt, c.UpdatedAt = "", 0, "", nil, nil
		if c.Speech != nil && proto.Size(c.Speech) == 0 {
			c.Speech = nil
		}
		return c
	}
	return proto.Equal(strip(a), strip(b))
}

func (s *storePersonas) CreatePersona(_ context.Context, r *controlplanev1.CreatePersonaRequest) (*controlplanev1.Persona, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes = append(s.writes, "create:"+r.GetSpec().GetName())
	for _, p := range s.personas {
		if p.GetName() == r.GetSpec().GetName() {
			return nil, status.Error(codes.AlreadyExists, "a persona with that name or identity already exists")
		}
	}
	p := personaContent(r.GetSpec())
	p.Id, p.Version = fmt.Sprintf("p%d", len(s.personas)+1), 1
	s.personas = append(s.personas, p)
	return proto.Clone(p).(*controlplanev1.Persona), nil
}

func (s *storePersonas) UpdatePersona(_ context.Context, r *controlplanev1.UpdatePersonaRequest) (*controlplanev1.Persona, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes = append(s.writes, "update:"+r.GetPersonaId())
	for i, p := range s.personas {
		if p.GetId() != r.GetPersonaId() {
			continue
		}
		next := personaContent(r.GetSpec())
		if r.GetSpec().GetScope() == "" {
			next.Scope = p.GetScope()
		}
		if r.GetSpec().GetLanguage() == "" {
			next.Language = p.GetLanguage()
		}
		if next.GetScope() != p.GetScope() {
			return nil, status.Error(codes.InvalidArgument, fmt.Sprintf("the scope of a persona cannot change: %q is %s", p.GetName(), p.GetScope()))
		}
		if sameContent(next, p) {
			return proto.Clone(p).(*controlplanev1.Persona), nil
		}
		if r.ExpectedVersion != nil && r.GetExpectedVersion() != p.GetVersion() {
			return nil, versionConflict(strconv.Itoa(int(p.GetVersion())))
		}
		next.Id, next.Version = p.GetId(), p.GetVersion()+1
		s.personas[i] = next
		return proto.Clone(next).(*controlplanev1.Persona), nil
	}
	return nil, status.Error(codes.NotFound, "persona not found")
}

func (s *storePersonas) DuplicatePersona(_ context.Context, r *controlplanev1.DuplicatePersonaRequest) (*controlplanev1.Persona, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.personas {
		if p.GetId() == r.GetPersonaId() {
			c := proto.Clone(p).(*controlplanev1.Persona)
			c.Id, c.Name, c.Version = fmt.Sprintf("p%d", len(s.personas)+1), p.GetName()+"-copy", 1
			s.personas = append(s.personas, c)
			return proto.Clone(c).(*controlplanev1.Persona), nil
		}
	}
	return nil, status.Error(codes.NotFound, "persona not found")
}

func (s *storePersonas) DeletePersona(_ context.Context, r *controlplanev1.DeletePersonaRequest) (*emptypb.Empty, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.writes = append(s.writes, "delete:"+r.GetPersonaId())
	var err error
	s.personas, err = storeRemove(s.personas, r.GetPersonaId(), r.ExpectedVersion, nil)
	if err != nil {
		return nil, err
	}
	return &emptypb.Empty{}, nil
}

// examplePersonaFile is the example file of issue #676.
const examplePersonaFile = `apiVersion: robotelos.io/v1
kind: Persona
metadata:
  name: hesitant-caller
  scope: team
spec:
  description: Unsure of the words, starts again and corrects herself.
  language: English
  tone: Polite
  knowledgeLevel: Beginner
  emotionalState: Confused
  traits: [hesitant, apologetic]
  behaviorModifiers: [repeats the question]
  ttsVoice: ""
  spokenLanguage: en
  speech:
    fillers: ["um,", "uh,", "you know,"]
    selfCorrections: ["no, sorry,", "I mean,"]
    pauseMs: 250
    rate: 0.5
`

func applyPersona(t *testing.T, e *cliEnv, content string) (string, error) {
	t.Helper()
	out, _, err := e.run("apply", "-f", writeFile(t, "persona.yaml", content), "--account", "a1")
	return out, err
}

// isNested says whether a field is one message, whose own fields are checked one by one.
func isNested(f protoreflect.FieldDescriptor) bool {
	return f.Message() != nil && !f.IsList() && !f.IsMap()
}

func requireEveryField(t *testing.T, m protoreflect.Message) {
	t.Helper()
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		if !m.Has(f) {
			t.Fatalf("the fixture does not set %s", f.FullName())
		}
		if isNested(f) {
			requireEveryField(t, m.Get(f).Message())
		}
	}
}

// everyPersonaField is a stored persona with every field of PersonaSpec set; requireEveryField fails when the proto
// grows a field it lacks.
func everyPersonaField(name string) *controlplanev1.Persona {
	return &controlplanev1.Persona{
		Id: "p9", Version: 4, Name: name, Description: "calls about a late parcel", Scope: "personal", Language: "German",
		Tone: "Direct", KnowledgeLevel: "Expert", EmotionalState: "Impatient",
		BehaviorModifiers: []string{"interrupts often", "repeats the question"},
		TtsVoice:          "voice-parity", SpokenLanguage: "de-AT", Traits: []string{"curt", "in a hurry"},
		Speech: &controlplanev1.PersonaSpeech{Style: "hesitant", Fillers: []string{"um"}, SelfCorrections: []string{"no, wait"}, PauseMs: 250, Rate: 0.5},
	}
}

// specOfPersona is the PersonaSpec part of a stored persona, found by the field names, so a new field is not missed.
func specOfPersona(t *testing.T, p *controlplanev1.Persona) *controlplanev1.PersonaSpec {
	t.Helper()
	spec := &controlplanev1.PersonaSpec{}
	fields := spec.ProtoReflect().Descriptor().Fields()
	for i := range fields.Len() {
		f := fields.Get(i)
		in := p.ProtoReflect().Descriptor().Fields().ByName(f.Name())
		if in == nil {
			t.Fatalf("Persona has no field for %s", f.FullName())
		}
		spec.ProtoReflect().Set(f, p.ProtoReflect().Get(in))
	}
	return spec
}

// ---- tests ---------------------------------------------------------------------------------------------------

// #676 acceptance 1 (unit side): the example file creates the persona with every field and prints its id and version.
func TestApplyCreatesAPersonaFromTheExampleFile(t *testing.T) {
	e := newCLIEnv(t)
	s := newStorePersonas(e)
	out, err := applyPersona(t, e, examplePersonaFile)
	if err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	got := s.named("hesitant-caller")
	if got == nil {
		t.Fatal("no persona was created")
	}
	if out != "persona/hesitant-caller created version 1 (id "+got.GetId()+")\n" {
		t.Errorf("output %q", out)
	}
	if got.GetScope() != "team" || got.GetTone() != "Polite" || got.GetKnowledgeLevel() != "Beginner" || got.GetEmotionalState() != "Confused" ||
		strings.Join(got.GetTraits(), ",") != "hesitant,apologetic" || strings.Join(got.GetBehaviorModifiers(), ",") != "repeats the question" ||
		got.GetSpokenLanguage() != "en" || got.GetSpeech().GetPauseMs() != 250 || got.GetSpeech().GetRate() != 0.5 ||
		len(got.GetSpeech().GetFillers()) != 3 || len(got.GetSpeech().GetSelfCorrections()) != 2 || got.GetDescription() == "" {
		t.Errorf("stored %v", got)
	}
}

// #676 acceptance 2 (unit side) and the update path: the same file changes nothing, one changed field is version 2,
// and the update names the version it read.
func TestApplyingThePersonaAgainChangesNothingAndAChangeIsANewVersion(t *testing.T) {
	e := newCLIEnv(t)
	s := newStorePersonas(e)
	if _, err := applyPersona(t, e, examplePersonaFile); err != nil {
		t.Fatal(err)
	}
	out, err := applyPersona(t, e, examplePersonaFile)
	if err != nil || out != "persona/hesitant-caller unchanged version 1 (id p1)\n" {
		t.Fatalf("second apply = %q, %v", out, err)
	}
	out, err = applyPersona(t, e, strings.Replace(examplePersonaFile, "tone: Polite", "tone: Direct", 1))
	if err != nil || out != "persona/hesitant-caller changed: was version 1, now version 2 (id p1)\n" {
		t.Fatalf("changed apply = %q, %v", out, err)
	}
	if got := s.named("hesitant-caller"); got.GetTone() != "Direct" || got.GetVersion() != 2 {
		t.Errorf("stored %v", got)
	}
}

// #676 acceptance 3 (unit side): a file with another scope is refused before anything is written, naming the stored
// scope.
func TestApplyRefusesAPersonaFileWithAnotherScope(t *testing.T) {
	e := newCLIEnv(t)
	s := newStorePersonas(e)
	s.seed(&controlplanev1.Persona{Name: "hesitant-caller", Scope: "team", Language: "English", Version: 3})
	out, err := applyPersona(t, e, strings.Replace(examplePersonaFile, "scope: team", "scope: personal", 1))
	if err == nil || !strings.Contains(err.Error(), `persona "hesitant-caller" is team, the file says personal`) {
		t.Fatalf("apply = %q, %v; want a refusal naming the stored scope", out, err)
	}
	if w := s.writeLog(); len(w) != 0 {
		t.Errorf("the refused file wrote %v", w)
	}
	if got := s.named("hesitant-caller"); got.GetVersion() != 3 || got.GetTone() != "" {
		t.Errorf("stored after the refusal %v", got)
	}
}

// A file without metadata.scope applied over a stored personal persona keeps it personal (as an Agent file does).
func TestAPersonaFileWithoutAScopeKeepsTheStoredScope(t *testing.T) {
	e := newCLIEnv(t)
	s := newStorePersonas(e)
	s.seed(&controlplanev1.Persona{Name: "hesitant-caller", Scope: "personal", Language: "English"})
	if out, err := applyPersona(t, e, strings.Replace(examplePersonaFile, "  scope: team\n", "", 1)); err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	if got := s.named("hesitant-caller"); got.GetScope() != "personal" || got.GetVersion() != 2 || got.GetTone() != "Polite" {
		t.Errorf("stored %v; want the personal persona updated", got)
	}
	// Without a stored persona the file creates a team persona.
	if _, err := applyPersona(t, e, strings.NewReplacer("  scope: team\n", "", "hesitant-caller", "new-caller").Replace(examplePersonaFile)); err != nil {
		t.Fatal(err)
	}
	if got := s.named("new-caller"); got.GetScope() != "team" {
		t.Errorf("created %v; want team", got)
	}
}

// #676 acceptances 4, 5, 9 and 12: a file the reader refuses sends nothing, and the error names the key, the field or
// the rule.
func TestApplyRefusesABadPersonaFileBeforeSendingAnything(t *testing.T) {
	bare, err := os.ReadFile(filepath.Join("..", "..", "internal", "evalkit", "e2e", "testdata", "model-user", "personas", "hesitant.json"))
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ file, want string }{
		"an unknown key":               {strings.Replace(examplePersonaFile, "knowledgeLevel:", "knowledgeLvl:", 1), "knowledgeLvl"},
		"a rate above 1":               {strings.Replace(examplePersonaFile, "rate: 0.5", "rate: 1.5", 1), "spec.speech.rate"},
		"a pause above 10000":          {strings.Replace(examplePersonaFile, "pauseMs: 250", "pauseMs: 20000", 1), "spec.speech.pauseMs"},
		"an unknown tone":              {strings.Replace(examplePersonaFile, "tone: Polite", "tone: Rude", 1), "spec.tone"},
		"a name shaped like an id":     {strings.Replace(examplePersonaFile, "hesitant-caller", "3f2a9c1e-7b4d-4e8a-9f10-2c5d6e7f8a9b", 1), "must not have the shape of an id"},
		"another scope word":           {strings.Replace(examplePersonaFile, "scope: team", "scope: everyone", 1), "metadata.scope must be team or personal"},
		"no name":                      {strings.Replace(examplePersonaFile, "  name: hesitant-caller\n", "", 1), "metadata.name is required"},
		"the id written by -o json":    {strings.Replace(examplePersonaFile, "spec:\n", "spec:\n  id: p1\n", 1), "field id not found"},
		"a bare PersonaSpec (evalkit)": {string(bare), "kind is required"},
	} {
		e := newCLIEnv(t)
		s := newStorePersonas(e)
		out, err := applyPersona(t, e, c.file)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: apply = %q, %v; want an error naming %q", name, out, err, c.want)
		}
		if len(s.lists) != 0 || len(s.writeLog()) != 0 {
			t.Errorf("%s: the refused file reached the server: %d lists, %v", name, len(s.lists), s.writeLog())
		}
	}
}

// #676 acceptance 12: the evalkit persona file (a bare PersonaSpec in JSON) still loads for persona_ref.
func TestTheEvalkitPersonaFileStillLoads(t *testing.T) {
	spec, err := personas.Load(filepath.Join("..", "..", "internal", "evalkit", "e2e", "testdata", "model-user", "personas", "hesitant.json"))
	if err != nil || spec.GetName() == "" {
		t.Fatalf("load = %v, %v", spec, err)
	}
}

// #676 acceptance 10: every field of PersonaSpec goes through the file: get writes it and apply reads it back to the
// same spec. A field added to the proto and not to the file format fails here.
func TestEveryPersonaFieldGoesThroughTheFile(t *testing.T) {
	stored := everyPersonaField("parity")
	want := specOfPersona(t, stored)
	requireEveryField(t, want.ProtoReflect())
	e := newCLIEnv(t)
	s := newStorePersonas(e)
	s.seed(stored)
	file, _, err := e.run("get", "persona", "parity", "-o", "yaml", "--account", "a1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.Contains(file, "p9") || strings.Contains(file, "ownerUserId") {
		t.Errorf("the file carries the id or the owner:\n%s", file)
	}
	// Apply the file to an empty account: the create carries the spec as read from the file.
	e2 := newCLIEnv(t)
	s2 := newStorePersonas(e2)
	if out, err := applyPersona(t, e2, file); err != nil {
		t.Fatalf("apply the file of get: %v\n%s", err, out)
	}
	got := s2.named("parity")
	if got == nil {
		t.Fatal("nothing was created")
	}
	if spec := specOfPersona(t, got); !proto.Equal(spec, want) {
		t.Errorf("the file lost a field:\n got  %v\n want %v\nfile:\n%s", spec, want, file)
	}
	// Applied over the stored persona, the file changes nothing.
	if out, err := applyPersona(t, e, file); err != nil || !strings.Contains(out, "unchanged version 4") {
		t.Errorf("apply over the stored persona = %q, %v", out, err)
	}
}

// get persona NAME prints every field; get personas lists with the filters and the paging of the old persona list.
func TestGetPersonasKeepsTheFiltersAndPaging(t *testing.T) {
	e := newCLIEnv(t)
	s := newStorePersonas(e)
	s.seed(everyPersonaField("parity"))
	for i := range 3 {
		s.seed(&controlplanev1.Persona{Name: fmt.Sprintf("caller-%d", i), Scope: "team", Language: "English", Tone: "Polite"})
	}
	out, _, err := e.run("get", "persona", "parity", "--account", "a1")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"persona/parity", "id: p9", "scope: personal", "version: 4", "traits: curt; in a hurry", "speech rate: 0.5", "speech pauseMs: 250", "ttsVoice: voice-parity"} {
		if !strings.Contains(out, want) {
			t.Errorf("get persona lacks %q:\n%s", want, out)
		}
	}
	out, _, err = e.run("get", "personas", "--account", "a1", "--query", "caller", "--tone", "Polite", "--knowledge-level", "Beginner",
		"--emotional-state", "Confused", "--behavior-modifier", "b", "--scope", "team", "--page-size", "2")
	if err != nil {
		t.Fatalf("get personas: %v", err)
	}
	last := s.lists[len(s.lists)-1]
	if last.GetQuery() != "caller" || last.GetTone() != "Polite" || last.GetKnowledgeLevel() != "Beginner" || last.GetEmotionalState() != "Confused" ||
		last.GetBehaviorModifier() != "b" || last.GetScope() != "team" || last.GetPageSize() != 2 {
		t.Errorf("list request %v", last)
	}
	if !strings.Contains(out, "caller-0") || !strings.Contains(out, "caller-1") || strings.Contains(out, "caller-2") ||
		!strings.Contains(out, "2 of 3 shown") || !strings.Contains(out, "next page: --page-token 2") {
		t.Errorf("first page:\n%s", out)
	}
	out, _, err = e.run("get", "personas", "--account", "a1", "--tone", "Polite", "--page-size", "2", "--page-token", "2")
	if err != nil || !strings.Contains(out, "caller-2") || strings.Contains(out, "caller-0") {
		t.Errorf("second page = %v:\n%s", err, out)
	}
	if out, _, err = e.run("get", "personas", "--account", "a1", "--all", "--page-size", "1", "-o", "name"); err != nil || strings.Count(out, "persona/") != 4 {
		t.Errorf("--all -o name = %v:\n%s", err, out)
	}
	if _, _, err = e.run("get", "prompts", "--account", "a1", "--tone", "Polite"); err == nil || !strings.Contains(err.Error(), "--tone") {
		t.Errorf("get prompts --tone = %v, want refused", err)
	}
}

// #676 acceptance 6 (unit side): delete persona NAME deletes by exact name with the stored version and names the id; a
// name that does not exist fails and deletes nothing.
func TestDeletePersonaByName(t *testing.T) {
	e := newCLIEnv(t)
	s := newStorePersonas(e)
	s.seed(&controlplanev1.Persona{Name: "caller", Scope: "team", Version: 3})
	s.seed(&controlplanev1.Persona{Name: "caller-two", Scope: "team"})
	_, _, err := e.run("delete", "persona", "nobody", "--yes", "--account", "a1")
	if err == nil || !strings.Contains(err.Error(), `persona "nobody" was not found`) {
		t.Errorf("delete nobody = %v", err)
	}
	if w := s.writeLog(); len(w) != 0 {
		t.Errorf("delete of a missing name wrote %v", w)
	}
	out, _, err := e.run("delete", "persona", "caller", "--yes", "--account", "a1")
	if err != nil || out != "persona/caller deleted (id p1)\n" {
		t.Fatalf("delete caller = %q, %v", out, err)
	}
	if s.named("caller") != nil || s.named("caller-two") == nil {
		t.Error("delete removed the wrong persona")
	}
}

// #676 acceptance 11: the removed commands fail with a pointer; persona duplicate still works.
func TestTheRemovedPersonaCommandsPointToTheirReplacement(t *testing.T) {
	e := newCLIEnv(t)
	s := newStorePersonas(e)
	s.seed(&controlplanev1.Persona{Name: "caller", Scope: "team"})
	for args, want := range map[string]string{
		"persona create a1 --spec-file x.json":    "robotelos apply -f FILE",
		"persona update a1 p1 --spec-file x.json": "robotelos apply -f FILE",
		"persona delete a1 p1 --yes":              "robotelos delete persona NAME",
		"persona list a1":                         "robotelos get personas",
		"persona show a1 p1":                      "robotelos get persona NAME",
	} {
		_, _, err := e.run(strings.Fields(args)...)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v, want a pointer to %q", args, err, want)
		}
	}
	if w := s.writeLog(); len(w) != 0 {
		t.Errorf("a removed command wrote %v", w)
	}
	out, _, err := e.run("persona", "duplicate", "a1", "p1")
	if err != nil || !strings.Contains(out, "caller-copy") {
		t.Errorf("persona duplicate = %q, %v", out, err)
	}
}
