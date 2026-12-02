// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

// DiscoveryPath is where a server publishes the transports it offers. The
// document needs no authentication and holds no secret.
const DiscoveryPath = "/.well-known/robotelos"

// Discovery lists how to reach a server. A client with only the server's base
// URL fetches it and picks a transport, trying them in its own order of
// preference.
type Discovery struct {
	ProtocolVersions []string              `json:"protocol_versions"`
	Transports       []DiscoveredTransport `json:"transports"`
	// Environment names the environment the server runs in: one of the Environment
	// constants. EffectsMode says whether its effects are simulated (EffectsSandbox)
	// or real (EffectsReal). Both are optional: empty means the server does not say,
	// and a client then treats it as production.
	Environment string `json:"environment,omitempty"`
	EffectsMode string `json:"effects_mode,omitempty"`
}

// The environments a server may state in the discovery document.
const (
	EnvironmentLocal = "local"
	EnvironmentDev   = "dev"
	EnvironmentStg   = "stg"
	EnvironmentProd  = "prod"
)

// The effects modes a server may state in the discovery document.
const (
	EffectsSandbox = "sandbox"
	EffectsReal    = "real"
)

// ValidEnvironment reports whether s is one of the Environment constants. Empty is
// not valid: a caller treats empty as "not stated" before it asks.
func ValidEnvironment(s string) bool {
	switch s {
	case EnvironmentLocal, EnvironmentDev, EnvironmentStg, EnvironmentProd:
		return true
	}
	return false
}

// ValidEffectsMode reports whether s is EffectsSandbox or EffectsReal. Empty is not
// valid: a caller treats empty as "not stated" before it asks.
func ValidEffectsMode(s string) bool {
	return s == EffectsSandbox || s == EffectsReal
}

// DiscoveredTransport is one way in. Transport is "ws", "grpc" or "sse"; URL is
// a ws(s):// or http(s):// URL, or host:port for gRPC.
type DiscoveredTransport struct {
	Transport string `json:"transport"`
	URL       string `json:"url"`
}
