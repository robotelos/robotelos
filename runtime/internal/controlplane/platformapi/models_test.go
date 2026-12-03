//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platformapi_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/structpb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/authoring"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/releases"
)

func modelSpec(name string) *controlplanev1.ModelSpec {
	cfg, _ := structpb.NewStruct(map[string]any{"baseURL": "https://api.example.test"})
	w := int32(128000)
	return &controlplanev1.ModelSpec{
		Name: name, Provider: "openai", ProviderModelId: "gpt-4.1", AuthStrategy: "api_key", AuthConfig: cfg,
		Labels: map[string]string{"team": "a"}, ContextWindow: &w, Capabilities: []string{"streaming", "vision"},
	}
}

func (a *api) createModel(t *testing.T, user, name string) *controlplanev1.Model {
	t.Helper()
	m, err := a.models.CreateModel(as(user), &controlplanev1.CreateModelRequest{AccountId: a.tn.Account.ID, Spec: modelSpec(name)})
	if err != nil {
		t.Fatalf("CreateModel %s: %v", name, err)
	}
	return m
}

func TestModelsOverTheAPIFromCreateToDelete(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	m := a.createModel(t, owner, "gpt")
	if m.GetVersion() != 1 || m.GetSecretRef() != "secret://models/"+m.GetId() || m.GetHasCredential() || !m.GetIsActive() || m.GetVersionId() == "" {
		t.Fatalf("created = %v", m)
	}
	got, err := a.models.GetModel(as(reporter), &controlplanev1.GetModelRequest{AccountId: acct, ModelId: m.GetId()})
	if err != nil || got.GetName() != "gpt" {
		t.Fatalf("a reporter reads: %v, %v", got, err)
	}
	list, err := a.models.ListModels(as(reporter), &controlplanev1.ListModelsRequest{AccountId: acct})
	// The test's tenant has a model of its own for its agents; the new one is the other.
	if err != nil || len(list.GetModels()) != 2 {
		t.Fatalf("list = %v, %v", list, err)
	}

	// A change names the version it was built on.
	next := modelSpec("gpt")
	next.ProviderModelId = "gpt-5"
	u, err := a.models.UpdateModel(as(owner), &controlplanev1.UpdateModelRequest{AccountId: acct, ModelId: m.GetId(), Spec: next, ExpectedVersion: new(int32(1))})
	if err != nil || u.GetVersion() != 2 || u.GetProviderModelId() != "gpt-5" {
		t.Fatalf("update = %v, %v", u, err)
	}
	ar, err := a.models.ArchiveModel(as(owner), &controlplanev1.ArchiveModelRequest{AccountId: acct, ModelId: m.GetId(), ExpectedVersion: new(int32(2))})
	if err != nil || ar.GetIsActive() {
		t.Fatalf("archive = %v, %v", ar, err)
	}
	un, err := a.models.UnarchiveModel(as(owner), &controlplanev1.UnarchiveModelRequest{AccountId: acct, ModelId: m.GetId(), Force: true})
	if err != nil || !un.GetIsActive() {
		t.Fatalf("unarchive = %v, %v", un, err)
	}
	if _, err := a.models.DeleteModel(as(owner), &controlplanev1.DeleteModelRequest{AccountId: acct, ModelId: m.GetId(), ExpectedVersion: new(int32(2))}); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := a.models.GetModel(as(owner), &controlplanev1.GetModelRequest{AccountId: acct, ModelId: m.GetId()}); code(err) != codes.NotFound {
		t.Fatalf("get after delete = %v, want NotFound", err)
	}
}

func TestModelErrorsMapToTheirStatusCodes(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	m := a.createModel(t, owner, "gpt")
	other := a.s.NewTenant()

	for name, c := range map[string]struct {
		err  error
		want codes.Code
	}{
		"a reporter writes": {func() error {
			_, err := a.models.CreateModel(as(reporter), &controlplanev1.CreateModelRequest{AccountId: acct, Spec: modelSpec("x")})
			return err
		}(), codes.PermissionDenied},
		"a stranger reads": {func() error {
			_, err := a.models.ListModels(as(other.Owner.UserID), &controlplanev1.ListModelsRequest{AccountId: acct})
			return err
		}(), codes.PermissionDenied},
		"no such model": {func() error {
			_, err := a.models.GetModel(as(owner), &controlplanev1.GetModelRequest{AccountId: acct, ModelId: "00000000-0000-0000-0000-000000000000"})
			return err
		}(), codes.NotFound},
		"a name that is taken": {func() error {
			_, err := a.models.CreateModel(as(owner), &controlplanev1.CreateModelRequest{AccountId: acct, Spec: modelSpec("gpt")})
			return err
		}(), codes.Aborted},
		"azure without its settings": {func() error {
			s := modelSpec("az")
			s.Provider, s.AuthConfig = "azure", nil
			_, err := a.models.CreateModel(as(owner), &controlplanev1.CreateModelRequest{AccountId: acct, Spec: s})
			return err
		}(), codes.InvalidArgument},
		"a provider that does not exist": {func() error {
			s := modelSpec("x")
			s.Provider = "acme"
			_, err := a.models.CreateModel(as(owner), &controlplanev1.CreateModelRequest{AccountId: acct, Spec: s})
			return err
		}(), codes.InvalidArgument},
		"an update that names no version and does not force": {func() error {
			_, err := a.models.UpdateModel(as(owner), &controlplanev1.UpdateModelRequest{AccountId: acct, ModelId: m.GetId(), Spec: modelSpec("gpt")})
			return err
		}(), codes.InvalidArgument},
		"an archive that names no version and does not force": {func() error {
			_, err := a.models.ArchiveModel(as(owner), &controlplanev1.ArchiveModelRequest{AccountId: acct, ModelId: m.GetId()})
			return err
		}(), codes.InvalidArgument},
		"a delete that names no version and does not force": {func() error {
			_, err := a.models.DeleteModel(as(owner), &controlplanev1.DeleteModelRequest{AccountId: acct, ModelId: m.GetId()})
			return err
		}(), codes.InvalidArgument},
	} {
		if got := code(c.err); got != c.want {
			t.Errorf("%s: code = %v (%v), want %v", name, got, c.err, c.want)
		}
	}
}

func TestAStaleModelUpdateIsAbortedWithTheCurrentVersionInTheErrorInfo(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	m := a.createModel(t, owner, "gpt")
	theirs := modelSpec("gpt")
	theirs.ProviderModelId = "gpt-theirs"
	if _, err := a.models.UpdateModel(as(owner), &controlplanev1.UpdateModelRequest{AccountId: acct, ModelId: m.GetId(), Spec: theirs, ExpectedVersion: new(int32(1))}); err != nil {
		t.Fatal(err)
	}
	mine := modelSpec("gpt")
	mine.ProviderModelId = "gpt-mine"
	_, err := a.models.UpdateModel(as(a.tn.Maintainer.UserID), &controlplanev1.UpdateModelRequest{AccountId: acct, ModelId: m.GetId(), Spec: mine, ExpectedVersion: new(int32(1))})
	st := status.Convert(err)
	if st.Code() != codes.Aborted {
		t.Fatalf("code = %v, want Aborted", st.Code())
	}
	var found bool
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			found = true
			if info.GetReason() != "VERSION_CONFLICT" || info.GetMetadata()["current_version"] != "2" || info.GetMetadata()["attempted_version"] != "1" || info.GetMetadata()["resource"] != "model" {
				t.Fatalf("details = %v", info)
			}
		}
	}
	if !found {
		t.Fatal("no ErrorInfo VERSION_CONFLICT in the details")
	}
	// Forced, the change goes on top.
	forced, err := a.models.UpdateModel(as(a.tn.Maintainer.UserID), &controlplanev1.UpdateModelRequest{AccountId: acct, ModelId: m.GetId(), Spec: mine, Force: true})
	if err != nil || forced.GetVersion() != 3 {
		t.Fatalf("forced update = %v, %v", forced, err)
	}
	// A name that is merely taken is ABORTED too, and says nothing of versions.
	_, err = a.models.CreateModel(as(owner), &controlplanev1.CreateModelRequest{AccountId: acct, Spec: modelSpec("gpt")})
	for _, d := range status.Convert(err).Details() {
		if _, ok := d.(*errdetails.ErrorInfo); ok {
			t.Fatalf("a taken name carries a VERSION_CONFLICT: %v", d)
		}
	}
}

func TestDeletingAModelAnAgentReleasePinsIsAFailedPrecondition(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	m := a.createModel(t, owner, "gpt")
	prompt := a.tn.Account.NewPromptVersion("p-"+m.GetId()[:6], "Hello")
	created, err := a.agents.CreateAgent(as(owner), &controlplanev1.CreateAgentRequest{
		AccountId: acct, Name: "pins-a-model",
		Spec: &controlplanev1.AgentSpec{ModelVersionId: m.GetVersionId(), PromptVersionId: prompt},
	})
	if err != nil {
		t.Fatalf("an agent that pins the model: %v", err)
	}
	_ = created // the agent exists; that is all this test needs of it
	_, err = a.models.DeleteModel(as(owner), &controlplanev1.DeleteModelRequest{AccountId: acct, ModelId: m.GetId(), Force: true})
	if code(err) != codes.FailedPrecondition || !strings.Contains(status.Convert(err).Message(), "archive") {
		t.Fatalf("delete of a pinned model = %v, want FailedPrecondition that suggests archiving", err)
	}
}

// What a reader of the REST gateway sees: the paths the pages were written against, the spec and the lock in the body (every request of the Control API has the one shape), no value.
func TestTheModelsRESTGatewayKeepsItsPathsAndTakesTheSpecAndTheLockInTheBody(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	base := "/api/v1/accounts/" + acct + "/models"
	spec := map[string]any{"name": "gpt", "provider": "openai", "providerModelId": "gpt-4.1", "authStrategy": "api_key", "capabilities": []string{"vision"}}
	status, created := a.rest(t, "POST", base, owner, map[string]any{"spec": spec})
	if status != 200 || created["secretRef"] == nil || created["hasCredential"] == true || created["version"] != float64(1) {
		t.Fatalf("POST = %d %v", status, created)
	}
	id := created["id"].(string)
	if status, got := a.rest(t, "GET", base+"/"+id, owner, nil); status != 200 || got["name"] != "gpt" {
		t.Fatalf("GET = %d %v", status, got)
	}
	spec["providerModelId"] = "gpt-5"
	if status, body := a.rest(t, "PUT", base+"/"+id, owner, map[string]any{"spec": spec}); status != 400 {
		t.Fatalf("PUT with no version = %d %v, want 400", status, body)
	}
	if status, body := a.rest(t, "PUT", base+"/"+id, owner, map[string]any{"spec": spec, "expectedVersion": 1}); status != 200 || body["version"] != float64(2) {
		t.Fatalf("PUT with the version in the body = %d %v", status, body)
	}
	if status, body := a.rest(t, "PUT", base+"/"+id, owner, map[string]any{"spec": spec, "expectedVersion": 1}); status != 409 {
		t.Fatalf("a stale PUT = %d %v, want 409", status, body)
	} else if details, _ := body["details"].([]any); len(details) == 0 {
		t.Fatalf("the 409 carries no details: %v", body)
	} else if first, _ := details[0].(map[string]any); first["reason"] != "VERSION_CONFLICT" {
		t.Fatalf("details = %v", details)
	}
	if status, got := a.rest(t, "POST", base+"/"+id+":archive?force=true", owner, nil); status != 200 || got["isActive"] == true {
		t.Fatalf("archive = %d %v", status, got)
	}
	if status, _ := a.rest(t, "POST", base+"/"+id+":unarchive?expectedVersion=2", owner, nil); status != 200 {
		t.Fatalf("unarchive = %d", status)
	}
	if status, _ := a.rest(t, "DELETE", base+"/"+id+"?expectedVersion=2", owner, nil); status != 200 {
		t.Fatalf("delete = %d", status)
	}
}

func TestACredentialIsReportedNotReturnedAndALinkNeverCarriesIt(t *testing.T) {
	a := newAPI(t)
	acct, owner, reporter := a.tn.Account.ID, a.tn.Owner.UserID, a.tn.Reporter.UserID
	m := a.createModel(t, owner, "gpt")
	if err := a.s.Secrets.Put(a.s.Env.Ctx(), acct, m.GetSecretRef(), []byte("sk-the-value")); err != nil {
		t.Fatal(err)
	}
	status, body := a.rest(t, "GET", "/api/v1/accounts/"+acct+"/models/"+m.GetId(), reporter, nil)
	if status != 200 || body["hasCredential"] != true {
		t.Fatalf("GET = %d %v; want hasCredential", status, body)
	}
	got, err := a.models.GetModel(as(reporter), &controlplanev1.GetModelRequest{AccountId: acct, ModelId: m.GetId()})
	if err != nil || !got.GetHasCredential() || strings.Contains(got.String(), "sk-the-value") {
		t.Fatalf("GetModel = %v, %v", got, err)
	}

	link, err := a.models.CreateModelCredentialLink(as(owner), &controlplanev1.CreateModelCredentialLinkRequest{AccountId: acct, ModelId: m.GetId()})
	if err != nil || link.GetSecretRef() != m.GetSecretRef() || !strings.HasPrefix(link.GetUrl(), "https://robotelos.test/api/v1/credential-links/") || link.GetExpiresAt() == nil {
		t.Fatalf("link = %v, %v", link, err)
	}
	if strings.Contains(link.String(), "sk-the-value") {
		t.Fatal("the link carries the value")
	}
	if _, err := a.models.CreateModelCredentialLink(as(reporter), &controlplanev1.CreateModelCredentialLinkRequest{AccountId: acct, ModelId: m.GetId()}); code(err) != codes.PermissionDenied {
		t.Fatalf("a reporter's link = %v, want PermissionDenied", err)
	}
	if _, err := a.models.CreateModelCredentialLink(as(owner), &controlplanev1.CreateModelCredentialLinkRequest{AccountId: acct, ModelId: "00000000-0000-0000-0000-000000000000"}); code(err) != codes.NotFound {
		t.Fatalf("a link for no model = %v, want NotFound", err)
	}
}

// No message of the Models service has a place where a credential value could travel; the one-time link carries a
// reference and an address, which is a secret only until it is used.
func TestNoMessageOfTheModelsServiceCanCarryACredentialValue(t *testing.T) {
	file := controlplanev1.File_robotelos_controlplane_v1_models_proto
	for i := range file.Messages().Len() {
		msg := file.Messages().Get(i)
		for j := range msg.Fields().Len() {
			f := msg.Fields().Get(j)
			name := string(f.Name())
			// A page token names a position in a list and holds no value (package page).
			if name == "secret_ref" || name == "has_credential" || name == "page_token" || name == "next_page_token" {
				continue
			}
			for _, bad := range []string{"credential", "secret", "password", "token", "api_key", "apikey", "value", "key"} {
				if (name == bad || strings.HasSuffix(name, "_"+bad)) && f.Kind() != protoreflect.MessageKind {
					t.Errorf("%s.%s could carry a credential value", msg.Name(), name)
				}
			}
		}
	}
}

// A service that the server registers must be one of the lifecycle services that predate the authoring list, or be on
// it. Otherwise it has no MCP tool and no command, and nothing would say so.
func TestEveryRegisteredServiceIsEitherALifecycleServiceOrAnAuthoringService(t *testing.T) {
	a := newAPI(t)
	lifecycle := []string{"Agents", "Deployments", "Permissions", "AgentRollouts", "Promotions", "Audit", "FleetEvents", "AccountFleets", "Fleets", "Accounts", "PlatformAdmin"}
	authoringNames := authoring.Names()
	for name := range a.server.GetServiceInfo() {
		short := name[strings.LastIndex(name, ".")+1:]
		if slices.Contains(lifecycle, short) || slices.Contains(authoringNames, name) {
			continue
		}
		t.Errorf("the server registers %s, which is neither a lifecycle service nor on the authoring list (internal/controlplane/authoring): it has no MCP tool and no CLI command", name)
	}
	for _, name := range authoringNames {
		if _, ok := a.server.GetServiceInfo()[name]; !ok {
			t.Errorf("%s is on the authoring list and the server does not register it", name)
		}
	}
}

// A release is built from the model version an agent release pins. It carries the reference of the model's credential,
// the same for every version of the model, and never the value; rotating the value changes no release.
func TestAReleaseCarriesTheReferenceOfTheModelsCredentialAndNeverTheValue(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	m := a.createModel(t, owner, "gpt")
	const value = "sk-the-value-that-must-not-leak"
	if err := a.s.Secrets.Put(a.s.Env.Ctx(), acct, m.GetSecretRef(), []byte(value)); err != nil {
		t.Fatal(err)
	}
	prompt := a.tn.Account.NewPromptVersion("p-"+m.GetId()[:6], "You are helpful.")
	created, err := a.agents.CreateAgent(as(owner), &controlplanev1.CreateAgentRequest{
		AccountId: acct, Name: "uses-the-model",
		Spec: &controlplanev1.AgentSpec{ModelVersionId: m.GetVersionId(), PromptVersionId: prompt},
	})
	if err != nil {
		t.Fatal(err)
	}
	v, err := a.agents.CreateAgentRelease(as(owner), &controlplanev1.CreateAgentReleaseRequest{AccountId: acct, AgentId: created.GetAgent().GetId(), ExpectedRevision: created.GetDraft().GetRevision()})
	if err != nil {
		t.Fatal(err)
	}
	rel, err := a.agents.GetAgentRelease(as(owner), &controlplanev1.GetAgentReleaseRequest{AccountId: acct, AgentId: created.GetAgent().GetId(), Version: v.GetNumber()})
	if err != nil {
		t.Fatal(err)
	}
	artifact := string(rel.GetArtifact())
	for _, want := range []string{`"secretRef":"` + m.GetSecretRef() + `"`, `"authStrategy":"api_key"`, `"contextWindow":128000`, `"capabilities":["streaming","vision"]`, fmt.Sprintf(`"schemaVersion":%d`, releases.SchemaVersion)} {
		if !strings.Contains(artifact, want) {
			t.Errorf("the release lacks %s:\n%s", want, artifact)
		}
	}
	if strings.Contains(artifact, value) {
		t.Fatal("the release holds the credential value")
	}
	// A rotation is a new value at the same reference: the release, a frozen document, is what it was.
	if err := a.s.Secrets.Put(a.s.Env.Ctx(), acct, m.GetSecretRef(), []byte("sk-rotated")); err != nil {
		t.Fatal(err)
	}
	again, err := a.agents.GetAgentRelease(as(owner), &controlplanev1.GetAgentReleaseRequest{AccountId: acct, AgentId: created.GetAgent().GetId(), Version: v.GetNumber()})
	if err != nil || again.GetDigest() != rel.GetDigest() {
		t.Fatalf("after a rotation: %v, %v", again, err)
	}
}

func TestAModelWithNoCredentialIsStoredAndHasNoCredentialLink(t *testing.T) {
	a := newAPI(t)
	acct, owner := a.tn.Account.ID, a.tn.Owner.UserID
	m, err := a.models.CreateModel(as(owner), &controlplanev1.CreateModelRequest{
		AccountId: acct,
		Spec:      &controlplanev1.ModelSpec{Name: "local", Provider: "ollama", ProviderModelId: "llama3", AuthStrategy: "none"},
	})
	if err != nil {
		t.Fatalf("CreateModel ollama/none: %v", err)
	}
	if m.GetProvider() != "ollama" || m.GetAuthStrategy() != "none" || m.GetSecretRef() != "" || m.GetHasCredential() {
		t.Fatalf("model = %v, want ollama/none with no reference and no credential", m)
	}
	_, err = a.models.CreateModelCredentialLink(as(owner), &controlplanev1.CreateModelCredentialLinkRequest{AccountId: acct, ModelId: m.GetId()})
	if code(err) != codes.FailedPrecondition || !strings.Contains(err.Error(), "no credential") {
		t.Fatalf("a link for a none model = %v, want FailedPrecondition saying it takes no credential", err)
	}
	_, err = a.models.CreateModel(as(owner), &controlplanev1.CreateModelRequest{
		AccountId: acct,
		Spec:      &controlplanev1.ModelSpec{Name: "wrong", Provider: "ollama", ProviderModelId: "llama3", AuthStrategy: "api_key"},
	})
	if code(err) != codes.InvalidArgument {
		t.Fatalf("ollama with api_key = %v, want InvalidArgument", err)
	}
	_, err = a.models.CreateModel(as(owner), &controlplanev1.CreateModelRequest{
		AccountId: acct,
		Spec:      &controlplanev1.ModelSpec{Name: "wrong2", Provider: "openai", ProviderModelId: "gpt", AuthStrategy: "none"},
	})
	if code(err) != codes.InvalidArgument {
		t.Fatalf("openai with none = %v, want InvalidArgument", err)
	}
}
