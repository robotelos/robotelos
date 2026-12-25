// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/protoadapt"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// storeModels is a Models server that keeps models the way the real one decides about versions: an equal spec stores
// nothing, a change of the name, type or labels alone moves updated_at but not the version, and a change of the
// provider, the model id, the authentication, the limits or the capabilities is a new version. The list matches by
// substring and treats an underscore as a wildcard, as an unescaped LIKE would.
type storeModels struct {
	controlplanev1.UnimplementedModelsServer
	mu       sync.Mutex
	models   []*controlplanev1.Model
	clock    time.Time
	pageSize int // rows per page, 0 is all
	calls    []string
	updates  []*controlplanev1.UpdateModelRequest
	creates  []*controlplanev1.CreateModelRequest
	accounts []string
	fail     map[string]error
	// beforeUpdate runs when an update arrives, to let someone else change the model first.
	beforeUpdate func(s *storeModels)
}

func newStoreModels(t *testing.T, e *cliEnv) *storeModels {
	t.Helper()
	s := &storeModels{clock: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)}
	e.models.hook = s
	return s
}

func (s *storeModels) tick() *timestamppb.Timestamp {
	s.clock = s.clock.Add(time.Minute)
	return timestamppb.New(s.clock)
}

// seed stores a model as if written earlier; change adjusts it.
func (s *storeModels) seed(name string, change ...func(*controlplanev1.Model)) *controlplanev1.Model {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := &controlplanev1.Model{
		Id: fmt.Sprintf("m%d", len(s.models)+1), Name: name, ModelType: "chat", Provider: "openai", ProviderModelId: "gpt-3.5",
		AuthStrategy: "api_key", IsActive: true, Version: 1, UpdatedAt: s.tick(),
	}
	for _, c := range change {
		c(m)
	}
	s.models = append(s.models, m)
	return m
}

func (s *storeModels) named(name string) *controlplanev1.Model {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.models {
		if m.GetName() == name {
			return proto.Clone(m).(*controlplanev1.Model)
		}
	}
	return nil
}

func (s *storeModels) callLog() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

// like reports whether query occurs in name, ignoring case, with an underscore in the query standing for any character.
func like(name, query string) bool {
	name, query = strings.ToLower(name), strings.ToLower(query)
	for i := 0; i+len(query) <= len(name); i++ {
		ok := true
		for j := range len(query) {
			if query[j] != '_' && query[j] != name[i+j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

func (s *storeModels) ListModels(_ context.Context, r *controlplanev1.ListModelsRequest) (*controlplanev1.ListModelsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, fmt.Sprintf("ListModels:%s/%v/%s", r.GetQuery(), r.GetIncludeArchived(), r.GetPageToken()))
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["ListModels"]; err != nil {
		return nil, err
	}
	var rows []*controlplanev1.Model
	for _, m := range s.models {
		if like(m.GetName(), r.GetQuery()) && (r.GetIncludeArchived() || m.GetIsActive()) {
			rows = append(rows, proto.Clone(m).(*controlplanev1.Model))
		}
	}
	start := 0
	if r.GetPageToken() != "" {
		start, _ = strconv.Atoi(r.GetPageToken())
	}
	end, next := len(rows), ""
	if s.pageSize > 0 && start+s.pageSize < len(rows) {
		end, next = start+s.pageSize, strconv.Itoa(start+s.pageSize)
	}
	return &controlplanev1.ListModelsResponse{Models: rows[start:end], NextPageToken: next, TotalSize: int32(len(rows))}, nil
}

func (s *storeModels) GetModel(_ context.Context, r *controlplanev1.GetModelRequest) (*controlplanev1.Model, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "GetModel:"+r.GetModelId())
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["GetModel"]; err != nil {
		return nil, err
	}
	for _, m := range s.models {
		if m.GetId() == r.GetModelId() {
			return proto.Clone(m).(*controlplanev1.Model), nil
		}
	}
	return nil, status.Error(codes.NotFound, "no such model")
}

func modelFromSpec(id string, spec *controlplanev1.ModelSpec) *controlplanev1.Model {
	return &controlplanev1.Model{
		Id: id, Name: spec.GetName(), ModelType: spec.GetModelType(), Provider: spec.GetProvider(), ProviderModelId: spec.GetProviderModelId(),
		AuthStrategy: spec.GetAuthStrategy(), AuthConfig: spec.GetAuthConfig(), Labels: spec.GetLabels(), ContextWindow: spec.ContextWindow,
		MaxOutputTokens: spec.MaxOutputTokens, Capabilities: spec.GetCapabilities(),
	}
}

func (s *storeModels) CreateModel(_ context.Context, r *controlplanev1.CreateModelRequest) (*controlplanev1.Model, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "CreateModel:"+r.GetSpec().GetName())
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["CreateModel"]; err != nil {
		return nil, err
	}
	s.creates = append(s.creates, proto.Clone(r).(*controlplanev1.CreateModelRequest))
	m := modelFromSpec(fmt.Sprintf("m%d", len(s.models)+1), r.GetSpec())
	if m.GetModelType() == "" {
		m.ModelType = "chat"
	}
	m.IsActive, m.Version, m.UpdatedAt = true, 1, s.tick()
	s.models = append(s.models, m)
	return proto.Clone(m).(*controlplanev1.Model), nil
}

// pinned is what a version pins.
func pinned(m *controlplanev1.Model) []any {
	cfg := map[string]any{}
	if m.GetAuthConfig() != nil {
		cfg = m.GetAuthConfig().AsMap()
	}
	caps := slices.Clone(m.GetCapabilities())
	slices.Sort(caps)
	return []any{m.GetProvider(), m.GetProviderModelId(), m.GetAuthStrategy(), cfg, m.GetContextWindow(), m.GetMaxOutputTokens(), caps}
}

func (s *storeModels) UpdateModel(_ context.Context, r *controlplanev1.UpdateModelRequest) (*controlplanev1.Model, error) {
	if s.beforeUpdate != nil {
		s.beforeUpdate(s)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "UpdateModel:"+r.GetModelId())
	s.accounts = append(s.accounts, r.GetAccountId())
	if err := s.fail["UpdateModel"]; err != nil {
		return nil, err
	}
	s.updates = append(s.updates, proto.Clone(r).(*controlplanev1.UpdateModelRequest))
	for i, m := range s.models {
		if m.GetId() != r.GetModelId() {
			continue
		}
		if !r.GetForce() && r.GetExpectedVersion() != m.GetVersion() {
			st := status.New(codes.Aborted, fmt.Sprintf("conflict: the model is at version %d, not %d: reload it and apply again", m.GetVersion(), r.GetExpectedVersion()))
			with, err := st.WithDetails(protoadapt.MessageV1Of(&errdetails.ErrorInfo{
				Reason: "VERSION_CONFLICT", Domain: "robotelos.controlplane.v1",
				Metadata: map[string]string{"current_version": strconv.Itoa(int(m.GetVersion())), "attempted_version": strconv.Itoa(int(r.GetExpectedVersion()))},
			}))
			if err != nil {
				return nil, fmt.Errorf("attach the conflict details: %w", err)
			}
			return nil, with.Err()
		}
		next := modelFromSpec(m.GetId(), r.GetSpec())
		if next.GetModelType() == "" {
			next.ModelType = m.GetModelType()
		}
		next.IsActive, next.Version, next.UpdatedAt, next.HasCredential, next.SecretRef = m.GetIsActive(), m.GetVersion(), m.GetUpdatedAt(), m.GetHasCredential(), m.GetSecretRef()
		samePin := reflect.DeepEqual(pinned(next), pinned(m))
		sameRest := next.GetName() == m.GetName() && next.GetModelType() == m.GetModelType() && maps.Equal(next.GetLabels(), m.GetLabels())
		switch {
		case samePin && sameRest:
		case samePin:
			next.UpdatedAt = s.tick()
			s.models[i] = next
		default:
			next.Version, next.UpdatedAt = m.GetVersion()+1, s.tick()
			s.models[i] = next
		}
		return proto.Clone(s.models[i]).(*controlplanev1.Model), nil
	}
	return nil, status.Error(codes.NotFound, "no such model")
}

const modelFile = `apiVersion: robotelos.io/v1
kind: Model
metadata:
  name: gpt
spec:
  type: chat
  provider: openai
  providerModelId: gpt-4.1
  authStrategy: api_key
`

func applyModel(t *testing.T, e *cliEnv, content string, extra ...string) (string, error) {
	t.Helper()
	args := append([]string{"apply", "-f", writeFile(t, "model.yaml", content), "--account", "a1"}, extra...)
	out, _, err := e.run(args...)
	return out, err
}

func withGeneration(g string) string {
	return strings.Replace(modelFile, "  name: gpt\n", "  name: gpt\n  generation: "+g+"\n", 1)
}

func TestApplyCreatesAModelFromAFile(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	file := modelFile + "  authConfig:\n    baseURL: https://x.test\n  contextWindow: 1000\n  maxOutputTokens: 200\n  labels:\n    team: a\n  capabilities: [vision, streaming]\n"
	out, err := applyModel(t, e, file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "model/gpt created version 1" {
		t.Errorf("output = %q", out)
	}
	if len(store.creates) != 1 || len(store.updates) != 0 {
		t.Fatalf("creates=%d updates=%d", len(store.creates), len(store.updates))
	}
	spec := store.creates[0].GetSpec()
	if store.creates[0].GetAccountId() != "a1" || spec.GetName() != "gpt" || spec.GetModelType() != "chat" || spec.GetProvider() != "openai" ||
		spec.GetProviderModelId() != "gpt-4.1" || spec.GetAuthStrategy() != "api_key" || spec.GetAuthConfig().AsMap()["baseURL"] != "https://x.test" ||
		spec.GetContextWindow() != 1000 || spec.GetMaxOutputTokens() != 200 || spec.GetLabels()["team"] != "a" || strings.Join(spec.GetCapabilities(), ",") != "vision,streaming" {
		t.Errorf("spec sent = %v", spec)
	}
	if got := store.callLog(); got[0] != "ListModels:gpt/true/" {
		t.Errorf("first call = %v, want a list by the name that includes archived models", got)
	}
}

func TestApplyingTheSameModelAgainChangesNothing(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	if _, err := applyModel(t, e, modelFile); err != nil {
		t.Fatal(err)
	}
	before := store.named("gpt")
	out, err := applyModel(t, e, modelFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "model/gpt unchanged version 1" {
		t.Errorf("output = %q", out)
	}
	if after := store.named("gpt"); !proto.Equal(before, after) {
		t.Errorf("the model moved: %v -> %v", before, after)
	}
	if len(store.updates) != 1 || store.updates[0].ExpectedVersion == nil || *store.updates[0].ExpectedVersion != 1 || store.updates[0].GetForce() {
		t.Errorf("the second apply sent %v, want one update on version 1 without force", store.updates)
	}
}

func TestApplyUpdatesAModelOnTheVersionItRead(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	seeded := store.seed("gpt")
	out, err := applyModel(t, e, modelFile)
	if err != nil {
		t.Fatal(err)
	}
	want := "model/gpt changed: was version 1 (updated_at " + formatTime(seeded.GetUpdatedAt()) + "), now version 2"
	if strings.TrimSpace(out) != want {
		t.Errorf("output = %q, want %q", out, want)
	}
	if len(store.updates) != 1 || store.updates[0].GetModelId() != seeded.GetId() || *store.updates[0].ExpectedVersion != 1 || store.updates[0].GetForce() ||
		store.updates[0].GetSpec().GetProviderModelId() != "gpt-4.1" || store.updates[0].GetSpec().GetName() != "gpt" {
		t.Errorf("update sent = %v", store.updates)
	}

	// A label-only change moves updated_at and keeps the version; the output does not claim a new version.
	before := store.named("gpt")
	out, err = applyModel(t, e, modelFile+"  labels:\n    env: dev\n")
	if err != nil {
		t.Fatal(err)
	}
	after := store.named("gpt")
	want = "model/gpt changed: was version 2 (updated_at " + formatTime(before.GetUpdatedAt()) + "), now version 2"
	if strings.TrimSpace(out) != want || after.GetVersion() != 2 || proto.Equal(before.GetUpdatedAt(), after.GetUpdatedAt()) {
		t.Errorf("output = %q, after = %v", out, after)
	}

	// Someone else moves the model between the read and the write: refused, nothing stored, the stored version named.
	store.beforeUpdate = func(s *storeModels) {
		s.beforeUpdate = nil
		s.mu.Lock()
		s.models[0].Version, s.models[0].ProviderModelId = 5, "someone-else"
		s.mu.Unlock()
	}
	_, err = applyModel(t, e, strings.Replace(modelFile, "gpt-4.1", "gpt-5", 1))
	if err == nil || !strings.Contains(err.Error(), "version 5") || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("err = %v, want a conflict that names the stored version 5 and the read version 2", err)
	}
	if got := store.named("gpt"); got.GetProviderModelId() != "someone-else" || got.GetVersion() != 5 {
		t.Errorf("the refused write changed the model: %v", got)
	}
}

func TestApplyModelClearsOmittedOptionalFields(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	cfg, _ := structpb.NewStruct(map[string]any{"baseURL": "https://x.test"})
	window, limit := int32(1000), int32(200)
	store.seed("gpt", func(m *controlplanev1.Model) {
		m.ProviderModelId, m.AuthConfig, m.Labels, m.ContextWindow, m.MaxOutputTokens, m.Capabilities = "gpt-4.1", cfg, map[string]string{"team": "a"}, &window, &limit, []string{"vision"}
	})
	out, err := applyModel(t, e, modelFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "changed: was version 1") || !strings.Contains(out, "now version 2") {
		t.Errorf("output = %q, want a change that moves the version (limits and capabilities are versioned)", out)
	}
	spec := store.updates[0].GetSpec()
	if len(spec.GetLabels()) != 0 || len(spec.GetCapabilities()) != 0 || spec.ContextWindow != nil || spec.MaxOutputTokens != nil || len(spec.GetAuthConfig().AsMap()) != 0 {
		t.Errorf("update sent = %v, want every omitted optional field empty", spec)
	}
	if got := store.named("gpt"); len(got.GetLabels()) != 0 || len(got.GetCapabilities()) != 0 || got.ContextWindow != nil || got.MaxOutputTokens != nil {
		t.Errorf("stored = %v, want the optional fields cleared", got)
	}
}

func TestApplyModelRefusesAFileWithoutType(t *testing.T) {
	for name, c := range map[string]struct{ content, want string }{
		"no type":                {strings.Replace(modelFile, "  type: chat\n", "", 1), "spec.type is required"},
		"no name":                {strings.Replace(modelFile, "  name: gpt\n", "", 1), "metadata.name is required"},
		"no provider":            {strings.Replace(modelFile, "  provider: openai\n", "", 1), "spec.provider is required"},
		"no model id":            {strings.Replace(modelFile, "  providerModelId: gpt-4.1\n", "", 1), "spec.providerModelId is required"},
		"no auth strategy":       {strings.Replace(modelFile, "  authStrategy: api_key\n", "", 1), "spec.authStrategy is required"},
		"none with openai":       {strings.Replace(modelFile, "api_key", "none", 1), "ollama"},
		"ollama with api_key":    {strings.Replace(modelFile, "provider: openai", "provider: ollama", 1), "ollama"},
		"negative window":        {modelFile + "  contextWindow: -1\n", "contextWindow"},
		"window beyond int32":    {modelFile + "  maxOutputTokens: 4294967297\n", "maxOutputTokens"},
		"auth config not object": {modelFile + "  authConfig: [a]\n", "cannot unmarshal"},
		"label not text":         {modelFile + "  labels:\n    a: [b]\n", "cannot unmarshal"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			store := newStoreModels(t, e)
			_, err := applyModel(t, e, c.content)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if len(store.callLog()) != 0 {
				t.Errorf("a refused file reached the API: %v", store.callLog())
			}
		})
	}
	// Ollama with none is the one allowed pairing.
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	if _, err := applyModel(t, e, strings.NewReplacer("provider: openai", "provider: ollama", "api_key", "none").Replace(modelFile)); err != nil {
		t.Fatal(err)
	}
	if len(store.creates) != 1 {
		t.Errorf("creates = %v", store.creates)
	}
}

func TestApplyModelRefusesAGenerationThatIsNotTheStoredVersion(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	store.seed("gpt")
	_, err := applyModel(t, e, withGeneration("3"))
	if err == nil || !strings.Contains(err.Error(), "3") || !strings.Contains(err.Error(), "version 1") {
		t.Fatalf("err = %v, want a refusal that names generation 3 and version 1", err)
	}
	if len(store.updates)+len(store.creates) != 0 {
		t.Errorf("a write was sent: %v %v", store.updates, store.creates)
	}
	if out, err := applyModel(t, e, withGeneration("1")); err != nil || !strings.Contains(out, "changed: was version 1") {
		t.Errorf("out = %q, err = %v", out, err)
	}
	for _, g := range []string{"4294967297", "0", "-2"} {
		e2 := newCLIEnv(t)
		s2 := newStoreModels(t, e2)
		_, err = applyModel(t, e2, withGeneration(g))
		if err == nil || !strings.Contains(err.Error(), "generation") {
			t.Errorf("generation %s: err = %v, want a refusal", g, err)
		}
		if len(s2.callLog()) != 0 {
			t.Errorf("generation %s: calls = %v, want none", g, s2.callLog())
		}
	}
}

func TestApplyModelRefusesAGenerationWhenNoModelExists(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	_, err := applyModel(t, e, withGeneration("2"))
	if err == nil || !strings.Contains(err.Error(), "generation is 2") || !strings.Contains(err.Error(), `"gpt"`) {
		t.Fatalf("err = %v, want a refusal that names generation 2 and the model", err)
	}
	if len(store.updates)+len(store.creates) != 0 {
		t.Errorf("a write was sent: %v %v", store.updates, store.creates)
	}
}

func TestApplyModelUpdatesAnArchivedModelAndSaysSo(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	store.seed("gpt", func(m *controlplanev1.Model) { m.IsActive = false })
	out, err := applyModel(t, e, modelFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "model/gpt changed: was version 1") || !strings.Contains(out, "archived") {
		t.Errorf("output = %q, want a change that says the model is archived", out)
	}
	if len(store.creates) != 0 || len(store.updates) != 1 {
		t.Errorf("creates=%v updates=%v, want the archived model updated and none created", store.creates, store.updates)
	}
	if got := store.named("gpt"); got.GetIsActive() || got.GetProviderModelId() != "gpt-4.1" {
		t.Errorf("stored = %v, want it still archived and updated", got)
	}
	// Again: nothing changes, and it still says archived.
	out, err = applyModel(t, e, modelFile)
	if err != nil || !strings.Contains(out, "model/gpt unchanged version 2") || !strings.Contains(out, "archived") {
		t.Errorf("out = %q, err = %v", out, err)
	}
}

func TestApplyModelNameMatchIsExact(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	store.seed("gpt-turbo")
	store.seed("my-gpt")
	store.seed("GPT")
	out, err := applyModel(t, e, modelFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "model/gpt created version 1" || len(store.updates) != 0 || len(store.creates) != 1 {
		t.Errorf("out = %q, updates = %v, creates = %v; models that only contain the name must not be touched", out, store.updates, store.creates)
	}
	if store.named("gpt-turbo").GetProviderModelId() != "gpt-3.5" || store.named("GPT").GetVersion() != 1 {
		t.Error("a model with another name was changed")
	}

	// An underscore in the name must not match another character.
	e2 := newCLIEnv(t)
	s2 := newStoreModels(t, e2)
	s2.seed("axb")
	target := s2.seed("a_b")
	file := strings.Replace(modelFile, "name: gpt", "name: a_b", 1)
	if _, err := applyModel(t, e2, file); err != nil {
		t.Fatal(err)
	}
	if len(s2.creates) != 0 || len(s2.updates) != 1 || s2.updates[0].GetModelId() != target.GetId() {
		t.Errorf("creates=%v updates=%v, want only a_b updated", s2.creates, s2.updates)
	}
	if s2.named("axb").GetProviderModelId() != "gpt-3.5" {
		t.Error("axb was changed")
	}
}

func TestApplyModelReadsAllPagesOfTheList(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	store.pageSize = 1
	store.seed("gpt-a")
	store.seed("gpt-b")
	target := store.seed("gpt")
	if _, err := applyModel(t, e, modelFile); err != nil {
		t.Fatal(err)
	}
	if len(store.creates) != 0 || len(store.updates) != 1 || store.updates[0].GetModelId() != target.GetId() {
		t.Errorf("creates=%v updates=%v, want the model found on the last page updated", store.creates, store.updates)
	}
	pages := 0
	for _, c := range store.callLog() {
		if strings.HasPrefix(c, "ListModels:") {
			pages++
		}
	}
	if pages != 3 {
		t.Errorf("list calls = %d, want 3 pages", pages)
	}
}

func TestApplyModelRefusesACredentialKeyAndScope(t *testing.T) {
	for name, c := range map[string]struct{ content, key string }{
		"credential":  {modelFile + "  credential: sk-secret-in-file\n", "credential"},
		"apiKey":      {modelFile + "  apiKey: sk-secret-in-file\n", "apiKey"},
		"secretRef":   {modelFile + "  secretRef: secret://models/x\n", "secretRef"},
		"scope":       {strings.Replace(modelFile, "  name: gpt\n", "  name: gpt\n  scope: team\n", 1), "scope"},
		"snake case":  {modelFile + "  provider_model_id: x\n", "provider_model_id"},
		"other kind":  {strings.Replace(modelFile, "kind: Model", "kind: Modell", 1), "Modell"},
		"metadata id": {strings.Replace(modelFile, "  name: gpt\n", "  name: gpt\n  id: m1\n", 1), "id"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			store := newStoreModels(t, e)
			_, err := applyModel(t, e, c.content)
			if err == nil || !strings.Contains(err.Error(), c.key) {
				t.Fatalf("err = %v, want a refusal that names %q", err, c.key)
			}
			if strings.Contains(err.Error(), "sk-secret-in-file") {
				t.Errorf("the refusal repeats the secret: %v", err)
			}
			if len(store.callLog()) != 0 {
				t.Errorf("a refused file reached the API: %v", store.callLog())
			}
		})
	}
}

func TestApplyModelRefusesAnUnknownKey(t *testing.T) {
	for name, content := range map[string]string{
		"spec key":     strings.Replace(modelFile, "  provider: openai\n", "  provider: openai\n  provder: x\n", 1),
		"metadata key": strings.Replace(modelFile, "  name: gpt\n", "  name: gpt\n  owner: me\n", 1),
	} {
		t.Run(name, func(t *testing.T) {
			e := newCLIEnv(t)
			store := newStoreModels(t, e)
			_, err := applyModel(t, e, content)
			if err == nil || !strings.Contains(err.Error(), "not found in type") {
				t.Fatalf("err = %v, want a refusal that names the unknown key", err)
			}
			if len(store.callLog()) != 0 {
				t.Errorf("a refused file reached the API: %v", store.callLog())
			}
		})
	}
}

func TestApplyModelNeverPrintsAuthConfig(t *testing.T) {
	file := modelFile + "  authConfig:\n    baseURL: https://x.test\n    token: sk-oops-in-config\n"
	for _, extra := range [][]string{nil, {"-o", "json"}} {
		e := newCLIEnv(t)
		store := newStoreModels(t, e)
		store.seed("gpt")
		out, err := applyModel(t, e, file, extra...)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"sk-oops-in-config", "auth_config", "x.test", "baseURL"} {
			if strings.Contains(out, bad) {
				t.Errorf("output %v shows %q: %s", extra, bad, out)
			}
		}
		if len(extra) == 0 && strings.Contains(out, "authConfig") {
			t.Errorf("text output mentions the config: %s", out)
		}
		if len(extra) > 0 {
			// The JSON of a Model lists every field; the settings are null, never the stored object.
			var items []map[string]any
			if err := json.Unmarshal([]byte(out), &items); err != nil || len(items) != 1 || items[0]["name"] != "gpt" || items[0]["version"] != float64(2) || items[0]["authConfig"] != nil {
				t.Errorf("json = %s, err = %v, want the returned model without its settings", out, err)
			}
		}
		// The write itself carried the config, and the stored model keeps it.
		if got := store.named("gpt"); got.GetAuthConfig().AsMap()["baseURL"] != "https://x.test" {
			t.Errorf("stored = %v, want the config stored", got)
		}
	}
}

func TestApplyModelSendsTheAccountOnEveryCall(t *testing.T) {
	e := newCLIEnv(t)
	store := newStoreModels(t, e)
	if _, err := applyModel(t, e, modelFile); err != nil { // list, create
		t.Fatal(err)
	}
	if _, err := applyModel(t, e, modelFile); err != nil { // list, get, update
		t.Fatal(err)
	}
	if len(store.accounts) != 5 {
		t.Fatalf("calls = %v, want List, Create, List, Get, Update", store.callLog())
	}
	for i, a := range store.accounts {
		if a != "a1" {
			t.Errorf("call %d (%s) carried account %q, want a1", i, store.callLog()[i], a)
		}
	}
}

func TestApplyModelErrorsKeepTheirContextAndCause(t *testing.T) {
	aborted := status.Error(codes.Aborted, "retry the transaction")
	for _, c := range []struct {
		name  string
		seed  bool
		rpc   string
		err   error
		code  codes.Code
		wants []string
	}{
		{"list fails", false, "ListModels", status.Error(codes.Unavailable, "down"), codes.Unavailable, []string{`look up model "gpt"`, "down"}},
		{"get fails", true, "GetModel", status.Error(codes.NotFound, "gone"), codes.NotFound, []string{`read model "gpt"`, "gone"}},
		{"create fails", false, "CreateModel", status.Error(codes.InvalidArgument, "bad spec"), codes.InvalidArgument, []string{`create model "gpt"`, "bad spec"}},
		{"name taken by a concurrent create", false, "CreateModel", status.Error(codes.AlreadyExists, "a model with this name exists"), codes.AlreadyExists, []string{`create model "gpt"`, "a model with this name exists"}},
		{"update is denied", true, "UpdateModel", status.Error(codes.PermissionDenied, "no manage permission"), codes.PermissionDenied, []string{`update model "gpt"`, "no manage permission"}},
		{"aborted without details", true, "UpdateModel", aborted, codes.Aborted, []string{`update model "gpt"`, "retry the transaction"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newCLIEnv(t)
			store := newStoreModels(t, e)
			if c.seed {
				store.seed("gpt")
			}
			store.fail = map[string]error{c.rpc: c.err}
			_, err := applyModel(t, e, modelFile)
			if err == nil {
				t.Fatal("err = nil")
			}
			for _, w := range c.wants {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("err = %q, missing %q", err, w)
				}
			}
			if strings.Contains(err.Error(), "changed while it was applied") {
				t.Errorf("err = %q claims a conflict the server did not report", err)
			}
			if !strings.Contains(err.Error(), "code = "+c.code.String()) {
				t.Errorf("err = %q, want the server status %v to stay in the message", err, c.code)
			}
		})
	}
}
