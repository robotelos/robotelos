// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package e2ecli

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net"
	neturl "net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
	"github.com/robotelos/robotelos/evalkit/evals"
	"github.com/robotelos/robotelos/evalkit/internal/simuser"
	"github.com/robotelos/robotelos/evalkit/trials"
	"github.com/robotelos/robotelos/runtime/dataplane/models"
)

// The flags of the model user and the variables that stand in for the first two on a new run.
const (
	flagUserModel  = "user-model"
	flagUserURL    = "user-model-url"
	flagUserSeed   = "user-seed"
	flagUserBudget = "user-budget"
	flagUserPrompt = "user-prompt-file"

	flagUserTemperature = "user-temperature"

	envUserModel    = "ROBOTELOS_E2E_USER_MODEL"
	envUserModelURL = "ROBOTELOS_E2E_USER_MODEL_URL"
	envUserPrompt   = "ROBOTELOS_E2E_USER_PROMPT_FILE"
)

// The sources of the rules text, as the job records them.
const (
	promptBuiltin = "builtin"
	promptOfFile  = "file"
)

// maxPromptFile is the most bytes of a prompt file: the rules go with every request to the model.
const maxPromptFile = 16 << 10

// userSettings reads and checks the model user of the arguments and the rules it plays by; the zero value: none. A program that does not
// verify its target takes none, because it cannot tell a sandbox. A resume does not read the environment: the job says who plays.
func userSettings(given func(string) bool, c Config, name, address, promptPath string, seed int64, budget int, temperature float64) (trials.UserModel, string, error) {
	var none trials.UserModel
	flagged := given(flagUserModel) || given(flagUserURL) || given(flagUserSeed) || given(flagUserBudget) || given(flagUserPrompt) || given(flagUserTemperature)
	if !c.VerifyTarget {
		if flagged {
			return none, "", errors.New("--user-model and its flags are for robotelos test run")
		}
		return none, "", nil
	}
	if !c.resume {
		name = cmp.Or(name, os.Getenv(envUserModel))
		address = cmp.Or(address, os.Getenv(envUserModelURL))
	}
	if given(flagUserPrompt) && promptPath == "" {
		return none, "", errors.New("--user-prompt-file needs a path")
	}
	switch {
	case name == "" && flagged:
		return none, "", errors.New("--user-model-url, --user-seed, --user-budget, --user-temperature and --user-prompt-file need --user-model")
	case name == "":
		return none, "", nil
	case address == "":
		return none, "", errors.New("--user-model needs --user-model-url (or " + envUserModelURL + "), the address of an Ollama server")
	case budget < 0:
		return none, "", errors.New("--user-budget is 0 or more")
	case !(temperature >= 0 && temperature <= 2): // also refuses NaN
		return none, "", errors.New("--user-temperature is 0 to 2")
	}
	if err := checkModelURL(flagUserURL, address); err != nil {
		return none, "", err
	}
	if !given(flagUserSeed) {
		n, err := rand.Int(rand.Reader, big.NewInt(math.MaxInt64))
		if err != nil {
			return none, "", fmt.Errorf("make a seed: %w", err)
		}
		seed = n.Int64()
	}
	if temperature == 0 {
		temperature = 0 // not -0, which the job would record as another value
	}
	out := trials.UserModel{Model: name, URL: address, PromptVersion: simuser.PromptVersion, Seed: &seed, Budget: budget, Temperature: &temperature}
	rules, err := userRules(c, &out, promptPath, given(flagUserPrompt))
	if err != nil {
		return none, "", err
	}
	return out, rules, nil
}

// checkModelURL checks the address of a model server given by the flag. The address is stored in job.json and may hold a secret by
// mistake, so no message repeats it.
func checkModelURL(flagName, address string) error {
	u, err := neturl.Parse(address)
	switch {
	case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
		return fmt.Errorf("--%s must be an http or https address with a host", flagName)
	case u.User != nil:
		return fmt.Errorf("--%s must not hold a user name or password: it is stored in the job", flagName)
	case u.RawQuery != "" || u.Fragment != "":
		return fmt.Errorf("--%s must not hold a query or fragment: it is stored in the job", flagName)
	}
	return nil
}

// userRules returns the rules text of a run and records its source in u. On a resume the file is the one the job names; another one given
// with the flag is refused, and the digest of what it holds now is compared with the job's.
func userRules(c Config, u *trials.UserModel, path string, flagged bool) (string, error) {
	if path == "" && !c.resume {
		path = os.Getenv(envUserPrompt)
	}
	if path != "" {
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", fmt.Errorf("the user prompt file: %w", err)
		}
		path = abs
	}
	if c.resume {
		if flagged && path != c.jobPromptFile {
			return "", fmt.Errorf("the job has the user prompt file %q, not %q", c.jobPromptFile, path)
		}
		path = c.jobPromptFile
	}
	u.PromptSource, u.PromptDigest = promptBuiltin, simuser.RulesDigest(simuser.BuiltinRules)
	if path == "" {
		return simuser.BuiltinRules, nil
	}
	rules, err := readRules(path)
	if err != nil {
		return "", err
	}
	u.PromptSource, u.PromptDigest, u.PromptFile = promptOfFile, simuser.RulesDigest(rules), path
	return rules, nil
}

// readRules reads a prompt file and returns it as it is used.
func readRules(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("read the user prompt file: %w", err)
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxPromptFile+1))
	if err != nil {
		return "", fmt.Errorf("read the user prompt file: %w", err)
	}
	switch {
	case len(raw) > maxPromptFile:
		return "", fmt.Errorf("the user prompt file is larger than %d bytes", maxPromptFile)
	case !utf8.Valid(raw):
		return "", errors.New("the user prompt file is not UTF-8")
	}
	rules := simuser.NormalizeRules(string(raw))
	if strings.TrimSpace(rules) == "" {
		return "", errors.New("the user prompt file is empty")
	}
	return rules, nil
}

// sameEndpoint says whether the two addresses name the same host and port. The target may be a URL or a gRPC host:port.
func sameEndpoint(target, model string) bool {
	a, b := hostPort(target), hostPort(model)
	return a != "" && a == b
}

func hostPort(address string) string {
	if !strings.Contains(address, "://") {
		return strings.ToLower(address)
	}
	u, err := neturl.Parse(address)
	if err != nil || u.Host == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if s := strings.ToLower(u.Scheme); s == "https" || s == "wss" {
			port = "443"
		}
	}
	return strings.ToLower(net.JoinHostPort(u.Hostname(), port))
}

// sandboxForModelUser refuses a job in which a model would improvise against real effects. A target that does not say counts as real.
// There is no override.
func sandboxForModelUser(s stated, specs []evals.Spec) error {
	if s.real() && slices.ContainsFunc(specs, func(sp evals.Spec) bool { return sp.User != nil }) {
		return &refusal{fmt.Sprintf("a model plays a user only against a sandbox: the target's effects are %s and the job holds a spec with a user block", effectsText(s))}
	}
	return nil
}

// userFactory makes the factory of the users of one repeat.
type userFactory = func(repeat int) func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser

// seededModel is a user model that can send a seed with its requests.
type seededModel interface{ Seeded(seed int) simuser.Model }

// modelUsers opens the model once and returns the factory of the users: a new one for every run of a spec with a user block, none for a
// script, which keeps the runner's own user. At a temperature above 0 the seed of the repeat (repeatSeed) goes to the model and drives
// the speech effects; at 0 the job's seed drives those and the model gets none. An Ollama server has no rate limit to wait for.
func modelUsers(ctx context.Context, c Config, u trials.UserModel, rules string) (userFactory, error) {
	open := c.openUserModel
	if open == nil {
		open = openOllama
	}
	numCtx, err := models.NumCtx(os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("open the user model: %w", err)
	}
	model, err := open(ctx, models.Config{
		Provider: models.ProviderOllama, OllamaURL: u.URL, NumCtx: numCtx, Planner: models.Spec{Name: u.Model, Temperature: *u.Temperature},
	})
	if err != nil {
		return nil, fmt.Errorf("open the user model: %w", err)
	}
	return func(repeat int) func(evals.Spec, *controlplanev1.PersonaSpec) evals.SimulatedUser {
		return func(s evals.Spec, persona *controlplanev1.PersonaSpec) evals.SimulatedUser {
			if s.User == nil {
				return nil
			}
			if persona == nil {
				persona = personaOf(s.Persona)
			}
			playing, seed := model, *u.Seed
			if *u.Temperature > 0 {
				seeded, ok := model.(seededModel)
				if !ok {
					return brokenUser{errors.New("the user model cannot send a seed")}
				}
				n := repeatSeed(*u.Seed, repeat)
				playing, seed = seeded.Seeded(n), int64(n)
			}
			user, err := simuser.New(simuser.Config{Model: playing, Rules: rules, Block: *s.User, Persona: persona, Seed: seed, Budget: u.Budget})
			if err != nil {
				return brokenUser{err}
			}
			return user
		}
	}, nil
}

// personaOf is the inline persona of a spec in the control plane's shape.
func personaOf(p evals.Persona) *controlplanev1.PersonaSpec {
	return &controlplanev1.PersonaSpec{
		Name: p.Name, Description: p.Description, Tone: p.Tone, KnowledgeLevel: p.KnowledgeLevel, EmotionalState: p.EmotionalState,
		BehaviorModifiers: p.BehaviorModifiers, Traits: p.Traits, TtsVoice: p.TTSVoice, SpokenLanguage: p.SpokenLanguage,
	}
}

// brokenUser ends the run with the reason no user could be made.
type brokenUser struct{ err error }

func (b brokenUser) Next(context.Context, evals.View) (evals.Utterance, string, bool, error) {
	return evals.Utterance{}, "", false, b.err
}

type ollamaUser struct{ m *models.Models }

func openOllama(ctx context.Context, c models.Config) (simuser.Model, error) {
	m, err := models.Open(ctx, c)
	if err != nil {
		return nil, err
	}
	return ollamaUser{m}, nil
}

// Seeded implements seededModel.
func (o ollamaUser) Seeded(seed int) simuser.Model { return ollamaUser{o.m.WithPlannerSeed(seed)} }

// Propose implements simuser.Model.
func (o ollamaUser) Propose(ctx context.Context, system, user string, schema json.RawMessage) (json.RawMessage, error) {
	return o.m.Propose(ctx, models.ProposeRequest{System: system, User: user, Schema: schema})
}
