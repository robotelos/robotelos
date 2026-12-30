// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The environment variables of the model configuration.
const (
	EnvOllamaURL   = "ROBOTELOS_MODELS_OLLAMA_URL"
	EnvInterpreter = "ROBOTELOS_MODELS_INTERPRETER"
	EnvNarrator    = "ROBOTELOS_MODELS_NARRATOR"
	EnvPlanner     = "ROBOTELOS_MODELS_PLANNER"
	EnvReAct       = "ROBOTELOS_MODELS_REACT"
	EnvTimeout     = "ROBOTELOS_MODELS_TIMEOUT"
	EnvNumCtx      = "ROBOTELOS_MODELS_NUM_CTX"    // optional; Ollama only
	EnvDigestKey   = "ROBOTELOS_MODELS_DIGEST_KEY" // optional secret; without it requests have no digest

	EnvProvider        = "ROBOTELOS_MODELS_PROVIDER"
	EnvAzureEndpoint   = "ROBOTELOS_MODELS_AZURE_ENDPOINT"
	EnvAzureAPIKey     = "ROBOTELOS_MODELS_AZURE_API_KEY"
	EnvAzureAPIVersion = "ROBOTELOS_MODELS_AZURE_API_VERSION"
)

// The providers of the models.
const (
	ProviderOllama = "ollama" // the default: a model server that the operator runs
	ProviderAzure  = "azure"  // Azure OpenAI, through its v1 API; a model name is a deployment name
)

// DefaultNumCtx is the context window an Ollama server is asked for, in tokens. It holds the planner's and the narrator's prompt with
// room to grow. Without it the server chooses, often 4096, and cuts a longer prompt without an error.
const DefaultNumCtx = 16384

// minNumCtx is the smallest window that is accepted. It is a bound against a slip of the pen, not a good value: the narrator's
// instructions alone take about 8000 tokens.
const minNumCtx = 4096

// NumCtx reads the context window to ask Ollama for: EnvNumCtx, or DefaultNumCtx without it.
func NumCtx(getenv func(string) string) (int, error) {
	v := strings.TrimSpace(getenv(EnvNumCtx))
	if v == "" {
		return DefaultNumCtx, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < minNumCtx {
		return 0, fmt.Errorf("%s must be a whole number of tokens, at least %d", EnvNumCtx, minNumCtx)
	}
	return n, nil
}

// AzureConfig addresses an Azure OpenAI resource. The key is a secret: it comes from the
// environment only and never appears when a configuration is printed.
type AzureConfig struct {
	Endpoint   string // https://<resource>.openai.azure.com, without a path
	APIKey     string
	APIVersion string // optional; the v1 API needs none
}

// String implements fmt.Stringer and hides the key.
func (a AzureConfig) String() string {
	key := ""
	if a.APIKey != "" {
		key = "<redacted>"
	}
	return "{Endpoint:" + a.Endpoint + " APIKey:" + key + " APIVersion:" + a.APIVersion + "}"
}

// GoString implements fmt.GoStringer and hides the key.
func (a AzureConfig) GoString() string { return "models.AzureConfig" + a.String() }

// DigestKey keys the digest of a model request that is put on its span. It is a secret: with it,
// anyone who reads the telemetry could confirm a guess of a request's text. It comes from the
// environment only and never appears when a configuration is printed or logged.
type DigestKey string

// minDigestKey is the shortest key that is accepted, in bytes.
const minDigestKey = 32

// String implements fmt.Stringer and hides the key.
func (k DigestKey) String() string {
	if k == "" {
		return ""
	}
	return "<redacted>"
}

// GoString implements fmt.GoStringer and hides the key.
func (k DigestKey) GoString() string { return `models.DigestKey("` + k.String() + `")` }

// MarshalText implements encoding.TextMarshaler, which a JSON log handler uses, and hides the key.
func (k DigestKey) MarshalText() ([]byte, error) { return []byte(k.String()), nil }

// Need names a model that a role cannot work without.
type Need int

// The models a role may need.
const (
	NeedInterpreter Need = iota
	NeedNarrator
	NeedPlanner
	NeedReAct
)

// LoadConfig reads the model configuration from the environment and checks what the role needs.
// Every problem is named at once, and a role without its models does not start: it never falls
// back to an agent that only pretends.
func LoadConfig(getenv func(string) string, needs ...Need) (Config, error) {
	var problems []string
	cfg := Config{
		Provider:    strings.ToLower(strings.TrimSpace(getenv(EnvProvider))),
		OllamaURL:   strings.TrimSpace(getenv(EnvOllamaURL)),
		Interpreter: Spec{Name: strings.TrimSpace(getenv(EnvInterpreter))},
		Narrator:    Spec{Name: strings.TrimSpace(getenv(EnvNarrator))},
		Planner:     Spec{Name: strings.TrimSpace(getenv(EnvPlanner))},
		ReAct:       Spec{Name: strings.TrimSpace(getenv(EnvReAct))},
	}
	if cfg.Provider == "" {
		cfg.Provider = ProviderOllama
	}
	switch cfg.Provider {
	case ProviderOllama:
		switch u, err := url.Parse(cfg.OllamaURL); {
		case cfg.OllamaURL == "":
			problems = append(problems, EnvOllamaURL+" is required (the address of the model server, for example http://127.0.0.1:11434)")
		case err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
			problems = append(problems, EnvOllamaURL+" must be an http or https address with a host")
		}
	case ProviderAzure:
		cfg.OllamaURL = ""
		cfg.Azure = AzureConfig{
			Endpoint:   strings.TrimRight(strings.TrimSpace(getenv(EnvAzureEndpoint)), "/"),
			APIKey:     strings.TrimSpace(getenv(EnvAzureAPIKey)),
			APIVersion: strings.TrimSpace(getenv(EnvAzureAPIVersion)),
		}
		problems = append(problems, checkAzure(cfg.Azure)...)
	default:
		problems = append(problems, EnvProvider+" must be "+ProviderOllama+" or "+ProviderAzure)
	}
	for _, n := range needs {
		switch {
		case n == NeedInterpreter && cfg.Interpreter.Name == "":
			problems = append(problems, EnvInterpreter+" is required")
		case n == NeedNarrator && cfg.Narrator.Name == "":
			problems = append(problems, EnvNarrator+" is required")
		case n == NeedPlanner && cfg.Planner.Name == "":
			problems = append(problems, EnvPlanner+" is required")
		case n == NeedReAct && cfg.ReAct.Name == "":
			problems = append(problems, EnvReAct+" is required")
		}
	}
	if v := strings.TrimSpace(getenv(EnvTimeout)); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			problems = append(problems, EnvTimeout+" must be a positive duration such as 45s")
		}
		cfg.Timeout = d
	}
	if cfg.Provider == ProviderOllama {
		n, err := NumCtx(getenv)
		if err != nil {
			problems = append(problems, err.Error())
		}
		cfg.NumCtx = n
	}
	cfg.DigestKey = DigestKey(strings.TrimSpace(getenv(EnvDigestKey)))
	if cfg.DigestKey != "" && len(cfg.DigestKey) < minDigestKey {
		problems = append(problems, fmt.Sprintf("%s must be at least %d characters", EnvDigestKey, minDigestKey))
	}
	if len(problems) > 0 {
		return Config{}, errors.New("models: " + strings.Join(problems, "; "))
	}
	return cfg, nil
}

// checkAzure names what is wrong with an Azure configuration. It never repeats a value that
// may be a secret.
func checkAzure(a AzureConfig) []string {
	var problems []string
	if a.APIKey == "" {
		problems = append(problems, EnvAzureAPIKey+" is required")
	}
	switch u, err := url.Parse(a.Endpoint); {
	case a.Endpoint == "":
		problems = append(problems, EnvAzureEndpoint+" is required (for example https://<resource>.openai.azure.com)")
	case err != nil || u.Host == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "":
		problems = append(problems, EnvAzureEndpoint+" must be an address with a host and no path")
	case u.Scheme == "https":
	case u.Scheme == "http" && isLoopback(u.Hostname()):
	default:
		problems = append(problems, EnvAzureEndpoint+" must be https (http only for this machine): the key would travel in the clear")
	}
	return problems
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func configured(spec Spec, role string) error {
	if spec.Name == "" {
		return fmt.Errorf("models: no %s model is configured", role)
	}
	return nil
}
