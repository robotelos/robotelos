// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package voicecatalog

import (
	"context"
	"fmt"
)

// ProviderVoice is a voice as a provider reports it, in the shape of the catalog.
type ProviderVoice struct {
	ID, Name, PreviewURL string
	Languages            []string
	Labels               map[string]any
}

// Provider is the discovery side of a text-to-speech provider, one implementation per provider. Nothing talks to a
// provider while a call runs; only the listing is provider specific. A further provider is one more implementation.
type Provider interface {
	// Name is the provider key of its model strings: the "elevenlabs" of "elevenlabs/eleven_turbo_v2_5".
	Name() string
	// Endpoint is the URL ListVoices calls, shown to an administrator, never with a credential.
	Endpoint() string
	// Coverage is "complete" when a listing covers every row the provider can have in the catalog. Withdrawal is inferred
	// from absence, so only a complete listing may withdraw.
	Coverage() string
	ListVoices(ctx context.Context) ([]ProviderVoice, error)
}

// FailureKind classifies why a provider listing failed.
type FailureKind string

const (
	// FailureAuth is a credential the provider does not recognise. A key issued in the other data residency region reads
	// exactly like this.
	FailureAuth FailureKind = "auth"
	// FailurePermissions is a credential that is recognised but not entitled to the call: host and key are right, the
	// scopes are not.
	FailurePermissions FailureKind = "permissions"
	FailureRateLimit   FailureKind = "rate-limit"
	// FailureUnreachable never reached the provider: DNS, TLS, a timeout.
	FailureUnreachable FailureKind = "unreachable"
	FailureProvider    FailureKind = "provider-error"
)

// ProviderError is a failed provider listing. It carries what an administrator needs to act: the URL that was called, the
// status and the provider's own short error code. It never carries the response body.
type ProviderError struct {
	Kind     FailureKind
	Endpoint string
	Status   int
	Code     string
}

func (e *ProviderError) Error() string {
	return fmt.Sprintf("voice provider listing failed (%s) at %s", e.Kind, e.Endpoint)
}

// Describe is one sentence an administrator can act on. Each names the endpoint and quotes the provider's code when there
// is one, so the reader is not left to choose between two remedies the response already told apart.
func (e *ProviderError) Describe() string {
	at := fmt.Sprintf("Called %s.", e.Endpoint)
	code := ""
	if e.Code != "" {
		code = fmt.Sprintf(" Provider code: %s.", e.Code)
	}
	switch e.Kind {
	case FailureAuth:
		return fmt.Sprintf("The provider did not recognise the credential (%d).%s %s A provider key is bound to the data residency "+
			"region it was issued in, and the other region rejects it as unknown: check that the configured base URL matches the "+
			"region of the key before assuming the key itself is wrong.", e.Status, code, at)
	case FailurePermissions:
		return fmt.Sprintf("The credential was recognised but is not permitted to make this call (%d).%s %s The host and key are "+
			"therefore right and the scopes of the key are not: grant it voice-read permission in the provider console. The public "+
			"voice list needs no credential at all, so removing the key is also a way forward.", e.Status, code, at)
	case FailureRateLimit:
		return fmt.Sprintf("The provider rate-limited the request (%d).%s %s Retry shortly.", e.Status, code, at)
	case FailureUnreachable:
		return fmt.Sprintf("The provider could not be reached. %s Check egress and the host name.", at)
	default:
		return fmt.Sprintf("The provider returned %d.%s %s", e.Status, code, at)
	}
}
