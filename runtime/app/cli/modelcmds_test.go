// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/runtime/internal/cliconfig"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/authoring"
)

// fakeModels records which RPC a command reached, the spec and the lock it carried.
type fakeModels struct {
	controlplanev1.UnimplementedModelsServer
	mu     sync.Mutex
	calls  []string
	spec   *controlplanev1.ModelSpec
	expect *int32
	force  bool
}

func (f *fakeModels) record(call string, spec *controlplanev1.ModelSpec, expect *int32, force bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
	if spec != nil {
		f.spec = spec
	}
	f.expect, f.force = expect, force
}

func (f *fakeModels) snapshot() ([]string, *controlplanev1.ModelSpec) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...), f.spec
}

func (f *fakeModels) lock() (*int32, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.expect, f.force
}

func (f *fakeModels) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.spec, f.expect, f.force = nil, nil, nil, false
}

func storedModel(id string) *controlplanev1.Model {
	if id == "local-none" {
		return &controlplanev1.Model{Id: id, Name: "local", ModelType: "chat", Provider: "ollama", ProviderModelId: "llama3", AuthStrategy: "none", IsActive: true, Version: 1}
	}
	cfg, _ := structpb.NewStruct(map[string]any{"baseURL": "https://x.test"})
	window := int32(1000)
	return &controlplanev1.Model{
		Id: id, Name: "gpt", ModelType: "chat", Provider: "openai", ProviderModelId: "gpt-4.1", AuthStrategy: "api_key",
		AuthConfig: cfg, Labels: map[string]string{"team": "a"}, IsActive: true, ContextWindow: &window,
		Capabilities: []string{"vision"}, HasCredential: true, Version: 2, SecretRef: "secret://models/" + id,
	}
}

func (f *fakeModels) ListModels(_ context.Context, r *controlplanev1.ListModelsRequest) (*controlplanev1.ListModelsResponse, error) {
	f.record(fmt.Sprintf("ListModels:%s/%v", r.GetAccountId(), r.GetIncludeArchived()), nil, nil, false)
	return &controlplanev1.ListModelsResponse{Models: []*controlplanev1.Model{storedModel("model-1")}}, nil
}

func (f *fakeModels) GetModel(_ context.Context, r *controlplanev1.GetModelRequest) (*controlplanev1.Model, error) {
	f.mu.Lock()
	f.calls = append(f.calls, "GetModel:"+r.GetAccountId()+"/"+r.GetModelId())
	f.mu.Unlock()
	return storedModel(r.GetModelId()), nil
}

func (f *fakeModels) CreateModel(_ context.Context, r *controlplanev1.CreateModelRequest) (*controlplanev1.Model, error) {
	f.record("CreateModel:"+r.GetAccountId(), r.GetSpec(), nil, false)
	return storedModel("model-new"), nil
}

func (f *fakeModels) UpdateModel(_ context.Context, r *controlplanev1.UpdateModelRequest) (*controlplanev1.Model, error) {
	f.record("UpdateModel:"+r.GetAccountId()+"/"+r.GetModelId(), r.GetSpec(), r.ExpectedVersion, r.GetForce())
	return storedModel(r.GetModelId()), nil
}

func (f *fakeModels) ArchiveModel(_ context.Context, r *controlplanev1.ArchiveModelRequest) (*controlplanev1.Model, error) {
	f.record("ArchiveModel:"+r.GetAccountId()+"/"+r.GetModelId(), nil, r.ExpectedVersion, r.GetForce())
	return storedModel(r.GetModelId()), nil
}

func (f *fakeModels) UnarchiveModel(_ context.Context, r *controlplanev1.UnarchiveModelRequest) (*controlplanev1.Model, error) {
	f.record("UnarchiveModel:"+r.GetAccountId()+"/"+r.GetModelId(), nil, r.ExpectedVersion, r.GetForce())
	return storedModel(r.GetModelId()), nil
}

func (f *fakeModels) DeleteModel(_ context.Context, r *controlplanev1.DeleteModelRequest) (*emptypb.Empty, error) {
	f.record("DeleteModel:"+r.GetAccountId()+"/"+r.GetModelId(), nil, r.ExpectedVersion, r.GetForce())
	return &emptypb.Empty{}, nil
}

func (f *fakeModels) CreateModelCredentialLink(_ context.Context, r *controlplanev1.CreateModelCredentialLinkRequest) (*controlplanev1.ModelCredentialLink, error) {
	f.record("CreateModelCredentialLink:"+r.GetAccountId()+"/"+r.GetModelId(), nil, nil, false)
	return &controlplanev1.ModelCredentialLink{
		SecretRef: "secret://models/" + r.GetModelId(), Url: "https://robotelos.test/api/v1/credential-links/one-time-token", ExpiresAt: timestamppb.Now(),
	}, nil
}

// fakeIntake is the accounts server's credential intake: it records the request and checks the bearer token.
type fakeIntake struct {
	server *httptest.Server
	mu     sync.Mutex
	hits   []string
	body   string
	status int
}

func newFakeIntake(t *testing.T) *fakeIntake {
	t.Helper()
	f := &fakeIntake{status: http.StatusOK}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.hits = append(f.hits, r.Method+" "+r.URL.Path+" auth="+r.Header.Get("Authorization"))
		f.body = string(body)
		if r.Header.Get("Authorization") != "Bearer "+testToken {
			http.Error(w, `{"error":"authentication required"}`, http.StatusUnauthorized)
			return
		}
		if f.status != http.StatusOK {
			w.WriteHeader(f.status)
			_, _ = w.Write([]byte(`{"error":"the credential is empty"}`))
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte(`{"secret_ref":"x","has_credential":true}`))
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeIntake) seen() ([]string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.hits...), f.body
}

// Every RPC of every authoring service has a way in the CLI, and the CLI has no way in that names no RPC. A way is a
// command of its own (one command serves one RPC), or, for the agents, what A's kubectl style CLI offers: a kind that
// apply writes or get reads, where one kind may serve several RPCs (apply Agent creates an agent and updates its draft).
func TestEveryAuthoringRPCHasExactlyOneCLICommand(t *testing.T) {
	registered := map[string]bool{}
	for _, c := range platformCommands {
		registered[c.path] = true
	}
	seen := map[string]bool{}
	for _, rpc := range authoring.Methods() {
		path, ok := platformCommandForMethod[rpc]
		if !ok {
			t.Fatalf("RPC %s has no CLI command: add it to platformCommandForMethod and implement it", rpc)
		}
		verb, kind, _ := strings.Cut(path, " ")
		switch verb {
		case "apply":
			if !contains(applyKinds(), kind) {
				t.Errorf("RPC %s maps to %q, but apply does not know the kind %q", rpc, path, kind)
			}
			continue
		case "get":
			if !contains(getKinds(), kind) {
				t.Errorf("RPC %s maps to %q, but get does not know the kind %q", rpc, path, kind)
			}
			continue
		}
		if seen[path] {
			t.Fatalf("the command %q serves two RPCs", path)
		}
		seen[path] = true
		if !registered[path] {
			t.Errorf("command %q is mapped to %s but not registered", path, rpc)
		}
	}
	for rpc := range platformCommandForMethod {
		if strings.HasPrefix(rpc, "Models/") && !contains(authoring.Methods(), rpc) {
			t.Errorf("platformCommandForMethod names %s, which is not an RPC", rpc)
		}
	}
}

func TestEveryModelCommandCallsItsOwnRPC(t *testing.T) {
	e := newCLIEnv(t)
	create := []string{"model", "create", "a1", "--name", "gpt", "--provider", "openai", "--provider-model-id", "gpt-4.1", "--auth-strategy", "api_key"}
	tests := map[string]struct {
		args []string
		want string
	}{
		"Models/ListModels":                {[]string{"model", "list", "a1", "--archived"}, "ListModels:a1/true"},
		"Models/GetModel":                  {[]string{"model", "show", "a1", "m1"}, "GetModel:a1/m1"},
		"Models/CreateModel":               {create, "CreateModel:a1"},
		"Models/ArchiveModel":              {[]string{"model", "archive", "a1", "m1", "--expected-version", "2"}, "ArchiveModel:a1/m1"},
		"Models/UnarchiveModel":            {[]string{"model", "unarchive", "a1", "m1", "--force"}, "UnarchiveModel:a1/m1"},
		"Models/DeleteModel":               {[]string{"model", "delete", "a1", "m1", "--yes", "--force"}, "DeleteModel:a1/m1"},
		"Models/CreateModelCredentialLink": {[]string{"model", "credential-link", "a1", "m1"}, "CreateModelCredentialLink:a1/m1"},
	}
	for rpc, test := range tests {
		e.models.reset()
		if _, stderr, err := e.run(test.args...); err != nil {
			t.Fatalf("%s: %v (%s)", strings.Join(test.args, " "), err, stderr)
		}
		if got, _ := e.models.snapshot(); len(got) != 1 || got[0] != test.want {
			t.Errorf("%s (%s) reached %v, want [%s]", strings.Join(test.args, " "), rpc, got, test.want)
		}
		if want := platformCommandForMethod[rpc]; !strings.HasPrefix(strings.Join(test.args, " "), want+" ") {
			t.Errorf("platformCommandForMethod[%s] = %q, but the test runs %v", rpc, want, test.args)
		}
	}
	// UpdateModel first reads the stored model, then writes the merged spec on top of the version it read.
	e.models.reset()
	if _, stderr, err := e.run("model", "update", "a1", "m1", "--provider-model-id", "gpt-5"); err != nil {
		t.Fatalf("model update: %v (%s)", err, stderr)
	}
	if got, _ := e.models.snapshot(); len(got) != 2 || got[0] != "GetModel:a1/m1" || got[1] != "UpdateModel:a1/m1" {
		t.Errorf("model update reached %v, want a read then an update", got)
	}
	if expect, force := e.models.lock(); expect == nil || *expect != 2 || force {
		t.Errorf("model update locked on %v, force %v; want the version it read, 2", expect, force)
	}
}

func TestAChangeNamesTheVersionItReadTheOneGivenOrForces(t *testing.T) {
	e := newCLIEnv(t)
	for _, verb := range []string{"archive", "unarchive", "delete"} {
		base := []string{"model", verb, "a1", "m1"}
		if verb == "delete" {
			base = append(base, "--yes")
		}
		for name, c := range map[string]struct {
			extra  []string
			expect int32
			force  bool
			reads  bool
		}{
			"nothing named": {nil, 2, false, true},
			"a version":     {[]string{"--expected-version", "7"}, 7, false, false},
			"force":         {[]string{"--force"}, 0, true, false},
		} {
			e.models.reset()
			if _, stderr, err := e.run(append(append([]string(nil), base...), c.extra...)...); err != nil {
				t.Fatalf("%s %s: %v (%s)", verb, name, err, stderr)
			}
			calls, _ := e.models.snapshot()
			if reads := len(calls) == 2; reads != c.reads {
				t.Errorf("%s with %s: calls %v", verb, name, calls)
			}
			expect, force := e.models.lock()
			if force != c.force || (!c.force && (expect == nil || *expect != c.expect)) {
				t.Errorf("%s with %s locked on %v, force %v", verb, name, expect, force)
			}
		}
	}
	// A version and force together are allowed (force wins on the server); a version that is no number is not.
	e.models.reset()
	if _, _, err := e.run("model", "archive", "a1", "m1", "--expected-version", "two"); err == nil {
		t.Fatal("a version that is no number was accepted")
	}
	if got, _ := e.models.snapshot(); len(got) != 0 {
		t.Fatalf("a refused command reached the API: %v", got)
	}
}

func TestCreateSendsEveryFlagAndHasNoWayToTakeACredential(t *testing.T) {
	e := newCLIEnv(t)
	args := []string{
		"model", "create", "a1", "--name", "gpt", "--type", "chat", "--provider", "openai", "--provider-model-id", "gpt-4.1",
		"--auth-strategy", "api_key", "--auth-config", `{"baseURL":"https://x.test"}`, "--label", "team=a", "--label", "env=dev",
		"--context-window", "1000", "--max-output-tokens", "200", "--capability", "vision", "--capability", "streaming",
	}
	if _, stderr, err := e.run(args...); err != nil {
		t.Fatalf("create: %v (%s)", err, stderr)
	}
	_, spec := e.models.snapshot()
	if spec == nil || spec.GetName() != "gpt" || spec.GetModelType() != "chat" || spec.GetProvider() != "openai" || spec.GetProviderModelId() != "gpt-4.1" ||
		spec.GetAuthStrategy() != "api_key" || spec.GetAuthConfig().AsMap()["baseURL"] != "https://x.test" ||
		spec.GetLabels()["team"] != "a" || spec.GetLabels()["env"] != "dev" || spec.GetContextWindow() != 1000 || spec.GetMaxOutputTokens() != 200 ||
		strings.Join(spec.GetCapabilities(), ",") != "vision,streaming" {
		t.Fatalf("spec = %v", spec)
	}
	// Neither a flag with the value nor a source for it: the value goes to the intake with `model set-credential`.
	for _, flag := range []string{"--credential", "--credential-env", "--credential-file", "--api-key", "--secret"} {
		e.models.reset()
		_, _, err := e.run("model", "create", "a1", "--name", "n", "--provider", "openai", "--provider-model-id", "x", "--auth-strategy", "api_key", flag, "sk-in-history")
		if err == nil {
			t.Errorf("model create accepted %s", flag)
		}
		if got, _ := e.models.snapshot(); len(got) != 0 {
			t.Errorf("a refused command reached the API: %v", got)
		}
	}
}

func TestUpdateKeepsWhatItIsNotToldToChange(t *testing.T) {
	e := newCLIEnv(t)
	e.models.reset()
	if _, stderr, err := e.run("model", "update", "a1", "m1", "--provider-model-id", "gpt-5", "--label", "env=prod", "--context-window", "2000"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	_, spec := e.models.snapshot()
	if spec.GetName() != "gpt" || spec.GetProvider() != "openai" || spec.GetAuthStrategy() != "api_key" || spec.GetAuthConfig().AsMap()["baseURL"] != "https://x.test" ||
		spec.GetProviderModelId() != "gpt-5" || spec.GetContextWindow() != 2000 || spec.GetLabels()["env"] != "prod" || spec.GetLabels()["team"] != "" {
		t.Fatalf("merged spec = %v; unchanged fields must come from the stored model and --label must replace the labels", spec)
	}
	e.models.reset()
	if _, stderr, err := e.run("model", "update", "a1", "m1", "--name", "n", "--expected-version", "1", "--force"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	if expect, force := e.models.lock(); expect == nil || *expect != 1 || !force {
		t.Fatalf("locked on %v, force %v", expect, force)
	}
}

func TestDeleteNeedsConfirmationAndUsageErrorsReachNoRPC(t *testing.T) {
	e := newCLIEnv(t)
	e.models.reset()
	for _, args := range [][]string{
		{"model", "delete", "a1", "m1"},
		{"model", "list"},
		{"model", "show", "a1"},
		{"model", "create", "a1"},
		{"model", "create", "a1", "--name", "n", "--provider", "openai", "--provider-model-id", "x", "--auth-strategy", "api_key", "--auth-config", "{not json"},
		{"model", "create", "a1", "--name", "n", "--provider", "openai", "--provider-model-id", "x", "--auth-strategy", "api_key", "--label", "no-equals"},
		{"model", "update", "a1"},
		{"model", "archive", "a1"},
		{"model", "unarchive", "a1"},
		{"model", "credential-link", "a1"},
		{"model", "bogus", "a1"},
	} {
		if _, _, err := e.run(args...); err == nil {
			t.Errorf("%v: accepted invalid arguments", args)
		}
	}
	if got, _ := e.models.snapshot(); len(got) != 0 {
		t.Fatalf("invalid commands reached the API: %v", got)
	}
}

func TestModelOutputIsATableOrTheRESTJSONShapeAndShowsOnlyTheReferenceAndWhetherACredentialExists(t *testing.T) {
	e := newCLIEnv(t)
	list, _, err := e.run("model", "list", "a1")
	if err != nil || !strings.Contains(list, "gpt") || !strings.Contains(list, "gpt-4.1") || !strings.Contains(list, "openai") {
		t.Fatalf("list = %q, err = %v", list, err)
	}
	raw, _, err := e.run("model", "show", "a1", "m1", "-o", "json")
	var body map[string]any
	decodeErr := json.Unmarshal([]byte(raw), &body)
	hasCredential, _ := body["hasCredential"].(bool)
	if err != nil || decodeErr != nil || !hasCredential || body["providerModelId"] != "gpt-4.1" || body["secretRef"] != "secret://models/m1" {
		t.Fatalf("json = %s, err = %v; want the camelCase shape of the REST gateway", raw, err)
	}
	text, _, err := e.run("model", "show", "a1", "m1")
	if err != nil || !strings.Contains(text, "credential: stored") || !strings.Contains(text, "secret://models/m1") || !strings.Contains(text, "version: 2") {
		t.Fatalf("show = %q, err = %v", text, err)
	}
}

func TestAZeroLimitClearsItAndANegativeOneIsRefused(t *testing.T) {
	e := newCLIEnv(t)
	e.models.reset()
	if _, stderr, err := e.run("model", "update", "a1", "m1", "--context-window", "0", "--max-output-tokens", "0"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	_, spec := e.models.snapshot()
	if spec.ContextWindow != nil || spec.MaxOutputTokens != nil {
		t.Fatalf("0 must clear a limit, got %v / %v", spec.ContextWindow, spec.MaxOutputTokens)
	}
	e.models.reset()
	for _, bad := range []string{"-1", "abc", "1.5", "3000000000"} {
		if _, _, err := e.run("model", "update", "a1", "m1", "--context-window", bad); err == nil {
			t.Errorf("--context-window %q was accepted", bad)
		}
	}
	if got, _ := e.models.snapshot(); len(got) != 0 {
		t.Fatalf("refused commands reached the API: %v", got)
	}
}

func TestEmptyLabelsAndCapabilitiesCanBeClearedWithTheirOwnFlags(t *testing.T) {
	e := newCLIEnv(t)
	e.models.reset()
	if _, stderr, err := e.run("model", "update", "a1", "m1", "--clear-labels", "--clear-capabilities"); err != nil {
		t.Fatalf("update: %v (%s)", err, stderr)
	}
	_, spec := e.models.snapshot()
	if len(spec.GetLabels()) != 0 || len(spec.GetCapabilities()) != 0 {
		t.Fatalf("labels %v and capabilities %v must be cleared", spec.GetLabels(), spec.GetCapabilities())
	}
	if _, _, err := e.run("model", "update", "a1", "m1", "--clear-labels", "--label", "a=b"); err == nil {
		t.Fatal("--clear-labels together with --label was accepted")
	}
}

// The credential.

// setWeb rewrites the test context with another web address ("" for none).
func (e *cliEnv) setWeb(t *testing.T, web string) {
	t.Helper()
	file, err := cliconfig.Load(e.config)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.SetContext("local", cliconfig.Cluster{API: e.address, Web: web}, cliconfig.User{TokenEnv: "ROBOTELOS_TEST_TOKEN"}, ""); err != nil {
		t.Fatal(err)
	}
	if err := cliconfig.Save(e.config, file); err != nil {
		t.Fatal(err)
	}
}

func (e *cliEnv) with(extra map[string]string) {
	base := e.getenv
	e.getenv = func(k string) string {
		if v, ok := extra[k]; ok {
			return v
		}
		return base(k)
	}
}

func TestSetCredentialSendsTheValueFromTheEnvironmentOrAFileToTheIntakeAndNowhereElse(t *testing.T) {
	e := newCLIEnv(t)
	e.with(map[string]string{"OPENAI_KEY": "sk-from-env"})
	e.models.reset()
	stdout, stderr, err := e.run("model", "set-credential", "a1", "m1", "--credential-env", "OPENAI_KEY")
	if err != nil {
		t.Fatalf("set-credential: %v (%s)", err, stderr)
	}
	hits, body := e.intake.seen()
	if len(hits) != 1 || hits[0] != "PUT /api/v1/accounts/a1/credentials/models/m1 auth=Bearer "+testToken || body != "sk-from-env" {
		t.Fatalf("the intake saw %v with body %q", hits, body)
	}
	if got, _ := e.models.snapshot(); len(got) != 1 || got[0] != "GetModel:a1/m1" {
		t.Fatalf("the command reached %v; it reads the model for its reference and nothing else", got)
	}
	if strings.Contains(stdout+stderr, "sk-from-env") || !strings.Contains(stdout, "secret://models/m1") {
		t.Fatalf("the output repeats the value or lacks the reference: %q %q", stdout, stderr)
	}

	keyFile := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(keyFile, []byte("sk-from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := e.run("model", "set-credential", "a1", "m1", "--credential-file", keyFile); err != nil {
		t.Fatalf("set-credential: %v (%s)", err, stderr)
	}
	if _, body := e.intake.seen(); body != "sk-from-file" {
		t.Fatalf("the intake received %q, want the file without its trailing newline", body)
	}
}

func TestACredentialCanNotBeGivenAsAFlagValueAndASourceMustBeChosenAndSound(t *testing.T) {
	e := newCLIEnv(t)
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := []string{"model", "set-credential", "a1", "m1"}
	for name, extra := range map[string][]string{
		"the value as a flag": {"--credential", "sk-in-history"},
		"no source":           nil,
		"unset variable":      {"--credential-env", "NOT_SET"},
		"empty file":          {"--credential-file", empty},
		"missing file":        {"--credential-file", filepath.Join(t.TempDir(), "none")},
		"both sources":        {"--credential-env", "X", "--credential-file", empty},
	} {
		if _, stderr, err := e.run(append(append([]string(nil), base...), extra...)...); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error()+stderr, "sk-in-history") {
			t.Errorf("%s: the refusal repeats the value", name)
		}
	}
	if hits, _ := e.intake.seen(); len(hits) != 0 {
		t.Fatalf("refused commands reached the intake: %v", hits)
	}
}

func TestSetCredentialRefusesAContextWithoutAWebAddressAndACleartextOneOffTheLoopback(t *testing.T) {
	e := newCLIEnv(t)
	e.with(map[string]string{"OPENAI_KEY": "sk-x"})
	for _, web := range []string{"", "http://robotelos.example.com"} {
		e.setWeb(t, web)
		_, _, err := e.run("model", "set-credential", "a1", "m1", "--credential-env", "OPENAI_KEY")
		if err == nil || !strings.Contains(err.Error(), "--web") {
			t.Errorf("web %q: err = %v, want the way to set the web address", web, err)
		}
	}
	if hits, _ := e.intake.seen(); len(hits) != 0 {
		t.Fatalf("the intake was reached: %v", hits)
	}
}

func TestSetCredentialReportsTheIntakesRefusalWithoutTheValue(t *testing.T) {
	e := newCLIEnv(t)
	e.with(map[string]string{"OPENAI_KEY": "sk-secret-in-env"})
	e.intake.mu.Lock()
	e.intake.status = http.StatusBadRequest
	e.intake.mu.Unlock()
	_, stderr, err := e.run("model", "set-credential", "a1", "m1", "--credential-env", "OPENAI_KEY")
	if err == nil || !strings.Contains(err.Error(), "the credential is empty") || strings.Contains(err.Error()+stderr, "sk-secret-in-env") {
		t.Fatalf("err = %v, stderr = %q; want the intake's reason and not the value", err, stderr)
	}
}

func TestRemoveCredentialDeletesAtTheIntake(t *testing.T) {
	e := newCLIEnv(t)
	if _, stderr, err := e.run("model", "remove-credential", "a1", "m1", "--yes"); err != nil {
		t.Fatalf("remove-credential: %v (%s)", err, stderr)
	}
	if hits, _ := e.intake.seen(); len(hits) != 1 || hits[0] != "DELETE /api/v1/accounts/a1/credentials/models/m1 auth=Bearer "+testToken {
		t.Fatalf("the intake saw %v", hits)
	}
	if _, _, err := e.run("model", "remove-credential", "a1", "m1"); err == nil {
		t.Fatal("remove-credential did not ask for confirmation")
	}
}

func TestCredentialLinkPrintsOnlyTheAddressOnStandardOutput(t *testing.T) {
	e := newCLIEnv(t)
	stdout, stderr, err := e.run("model", "credential-link", "a1", "m1")
	if err != nil || strings.TrimSpace(stdout) != "https://robotelos.test/api/v1/credential-links/one-time-token" {
		t.Fatalf("stdout = %q, stderr = %q, err = %v; want the link alone, so a script can capture it", stdout, stderr, err)
	}
	if !strings.Contains(stderr, "expires") || !strings.Contains(stderr, "once") {
		t.Fatalf("stderr = %q; it should say that the link expires and works once", stderr)
	}
	raw, _, err := e.run("model", "credential-link", "a1", "m1", "-o", "json")
	var body map[string]any
	if err != nil || json.Unmarshal([]byte(raw), &body) != nil || body["secretRef"] != "secret://models/m1" || body["url"] == nil {
		t.Fatalf("json = %s, err = %v", raw, err)
	}
}

func TestCreateAcceptsOllamaWithNoneAndRefusesOtherPairingsBeforeAnyRPC(t *testing.T) {
	e := newCLIEnv(t)
	if _, stderr, err := e.run("model", "create", "a1", "--name", "local", "--provider", "ollama", "--provider-model-id", "llama3", "--auth-strategy", "none"); err != nil {
		t.Fatalf("create ollama/none: %v (%s)", err, stderr)
	}
	if _, spec := e.models.snapshot(); spec == nil || spec.GetProvider() != "ollama" || spec.GetAuthStrategy() != "none" || spec.GetAuthConfig() != nil {
		t.Fatalf("spec = %v, want ollama/none without an auth config", spec)
	}
	for name, pair := range map[string][2]string{"none with openai": {"openai", "none"}, "ollama with api_key": {"ollama", "api_key"}} {
		e.models.reset()
		_, _, err := e.run("model", "create", "a1", "--name", "n", "--provider", pair[0], "--provider-model-id", "x", "--auth-strategy", pair[1])
		if err == nil || !strings.Contains(err.Error(), "ollama") {
			t.Errorf("%s: err = %v, want a usage error naming ollama", name, err)
		}
		if got, _ := e.models.snapshot(); len(got) != 0 {
			t.Errorf("%s reached the API: %v", name, got)
		}
	}
}

func TestSetCredentialRefusesAModelThatTakesNoCredentialBeforeTheIntake(t *testing.T) {
	e := newCLIEnv(t)
	e.with(map[string]string{"KEY": "sk-for-nothing"})
	_, stderr, err := e.run("model", "set-credential", "a1", "local-none", "--credential-env", "KEY")
	if err == nil || !strings.Contains(err.Error(), "takes no credential") || strings.Contains(err.Error()+stderr, "sk-for-nothing") {
		t.Fatalf("set-credential for a none model = %v (%s), want a refusal that says so", err, stderr)
	}
	if hits, _ := e.intake.seen(); len(hits) != 0 {
		t.Fatalf("the intake was reached: %v", hits)
	}
}
