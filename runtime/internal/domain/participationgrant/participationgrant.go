// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package participationgrant is the signed, short-lived grant that lets one person of a call ask the assistant in, or take it
// out (docs/architecture/design-participation-controller.md, sections 4 and 5; robotelos/robotelos#532). The package is
// neutral: it imports neither plane nor the database, so the issuer in the control plane and the participation controller
// share it.
//
// It writes no cryptography: verification is go-jose with ES256 only, and the key is chosen by key ID from the published key
// set (package jwks). The type header [TokenType] and the audience of one installation keep a grant apart from an intake
// grant and from a login token.
//
// [Verifier.Verify] does not look at the clock for the end of a grant, because a repeated invite is answered from the record
// also after the grant expired, and taking the assistant out is the safe direction. Who starts an assistant has to ask
// [Claims.InviteUsableAt] too.
package participationgrant

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/google/uuid"

	"github.com/robotelos/robotelos/runtime/internal/domain/jwks"
)

const (
	// TokenType is the typ header of every grant.
	TokenType = "robotelos-participation+jwt"
	// AudiencePrefix starts the audience of every grant; the ID of the installation follows it.
	AudiencePrefix = "robotelos-participation:"
	// MaxLifetime is the longest time between iat and exp, whatever a signer wrote.
	MaxLifetime = 5 * time.Minute

	leeway = 5 * time.Second
	// maxText is the most characters of a text claim, which is what the columns of the participation store take.
	maxText = 255
	// maxDate is far beyond every real date and keeps a time of the grant inside what time.Time can hold.
	maxDate = 1 << 40
)

var (
	// ErrInvalid means the token is not a valid grant for this use. The message never holds a claim or the token.
	ErrInvalid = errors.New("participationgrant: not a valid grant")
	// ErrKeysUnavailable means the keys could not be read, so nothing can be said about the token. It is not ErrInvalid: the
	// caller refuses the request (fail closed) and may retry later.
	ErrKeysUnavailable = errors.New("participationgrant: the keys are unavailable")
)

// The same rules as the participation store and voice/participation.ResourcePrefix, which this package cannot import. The
// tests of runtime/participation hold the two rules of the installation ID together.
var (
	installationID = regexp.MustCompile(`^[a-z0-9]{1,32}$`)
	callID         = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
	digitsOnly     = regexp.MustCompile(`^\d+$`)
)

// Purpose says what a grant allows.
type Purpose string

const (
	// Invite lets the inviting person ask the assistant in.
	Invite Purpose = "invite"
	// Dismiss lets either person of the call take the assistant out and see its state.
	Dismiss Purpose = "dismiss"
)

// Audience is the audience of a grant for the installation.
func Audience(installation string) string { return AudiencePrefix + installation }

// Claims is a grant as the verifier read it. Agent, Audience, ConsentRevision and StayUntil are set for an invite only.
type Claims struct {
	// ID is the ID of the grant (jti).
	ID string
	// Holder is the person the grant was given to (sub).
	Holder  string
	Purpose Purpose
	Account string
	// Principal is the inviting person and Other is the other one.
	Principal  string
	Other      string
	Call       string
	Generation int64
	Activation string

	Agent string
	// Audience is who hears the assistant in the call, not the audience of the token.
	Audience        string
	ConsentRevision int64
	StayUntil       time.Time

	IssuedAt  time.Time
	NotBefore time.Time // zero when the grant has none
	ExpiresAt time.Time
}

// ForCall is nil when the grant is for this account, call and generation.
func (c Claims) ForCall(account, call string, generation int64) error {
	if c.Account != account || c.Call != call || c.Generation != generation {
		return invalid("not a grant for this call")
	}
	return nil
}

// InviteUsableAt is nil when the grant is an invite that may start an assistant at now.
func (c Claims) InviteUsableAt(now time.Time) error {
	switch {
	case c.Purpose != Invite:
		return invalid("not an invite")
	case now.Add(-leeway).After(c.ExpiresAt):
		return invalid("expired")
	case !c.NotBefore.IsZero() && now.Add(leeway).Before(c.NotBefore):
		return invalid("not valid yet")
	case !c.StayUntil.After(now):
		return invalid("the stay is over")
	}
	return nil
}

// Config configures a Verifier. Keys, Installation, Issuer and MaxStay are required.
type Config struct {
	// Keys is asked on every verification, so give it the cache of a jwks.Fetcher.
	Keys jwks.KeySource
	// Refresh, if set, is asked once when a token names a key ID that Keys does not hold, so a rotation needs no restart.
	Refresh      jwks.KeySource
	Installation string
	Issuer       string
	// MaxStay is the longest time from iat to stay_until of an invite.
	MaxStay time.Duration
	// Now replaces the wall clock, for tests.
	Now func() time.Time
}

// Verifier checks the grants of one installation. It is safe for concurrent use.
type Verifier struct{ config Config }

// NewVerifier returns a verifier, or an error that says what the configuration lacks.
func NewVerifier(c Config) (*Verifier, error) {
	switch {
	case c.Keys == nil:
		return nil, errors.New("participationgrant: a key source is required")
	case !installationID.MatchString(c.Installation):
		return nil, errors.New("participationgrant: the ID of an installation has 1 to 32 characters a-z and 0-9")
	case strings.TrimSpace(c.Issuer) == "":
		return nil, errors.New("participationgrant: an issuer is required")
	case c.MaxStay <= 0:
		return nil, errors.New("participationgrant: the longest stay must be above zero")
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return &Verifier{config: c}, nil
}

func invalid(reason string) error { return fmt.Errorf("%w: %s", ErrInvalid, reason) }

// wire holds the claims of a grant beside the registered ones. A number is a pointer, so that a missing one is not zero.
type wire struct {
	Purpose         Purpose          `json:"purpose"`
	Account         string           `json:"account"`
	Principal       string           `json:"principal"`
	Other           string           `json:"other"`
	Call            string           `json:"call"`
	Generation      *int64           `json:"generation"`
	Activation      string           `json:"activation"`
	Agent           string           `json:"agent"`
	Audience        string           `json:"audience"`
	ConsentRevision *int64           `json:"consent_revision"`
	StayUntil       *jwt.NumericDate `json:"stay_until"`
}

// Verify returns the claims of a grant that the issuer signed for this installation, of either purpose. It checks every rule
// that does not depend on the clock, and that iat is not in the future. A token that is not valid is ErrInvalid; keys that
// cannot be read are ErrKeysUnavailable. Neither message holds the token or a claim.
func (v *Verifier) Verify(ctx context.Context, raw string) (Claims, error) {
	parsed, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.ES256}) // the compact form only
	if err != nil || len(parsed.Headers) != 1 {
		return Claims{}, invalid("not a signed token")
	}
	header := parsed.Headers[0]
	if typ, _ := header.ExtraHeaders[jose.HeaderType].(string); typ != TokenType {
		return Claims{}, invalid("not a participation grant")
	}
	if header.KeyID == "" {
		return Claims{}, invalid("no key id")
	}
	key, found, err := jwks.KeyFor(ctx, v.config.Keys, v.config.Refresh, header.KeyID)
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %w", ErrKeysUnavailable, err)
	}
	if !found {
		return Claims{}, invalid("unknown key")
	}
	var std jwt.Claims
	var w wire
	if err := parsed.Claims(key, &std, &w); err != nil { // the error of the library can hold a claim
		return Claims{}, invalid("bad signature or claims")
	}
	return v.check(std, w)
}

// check applies the rules to the claims of a token whose signature is good.
func (v *Verifier) check(std jwt.Claims, w wire) (Claims, error) {
	if std.Issuer != v.config.Issuer || len(std.Audience) != 1 || std.Audience[0] != Audience(v.config.Installation) {
		return Claims{}, invalid("not a grant of this issuer for this installation")
	}
	if !isDate(std.IssuedAt) || !isDate(std.Expiry) || (std.NotBefore != nil && !isDate(std.NotBefore)) {
		return Claims{}, invalid("a time is missing or malformed")
	}
	c := Claims{
		ID: std.ID, Holder: std.Subject, Purpose: w.Purpose, Account: w.Account, Principal: w.Principal, Other: w.Other, Call: w.Call,
		Activation: w.Activation, IssuedAt: std.IssuedAt.Time().UTC(), ExpiresAt: std.Expiry.Time().UTC(),
	}
	if std.NotBefore != nil {
		c.NotBefore = std.NotBefore.Time().UTC()
	}
	if life := c.ExpiresAt.Sub(c.IssuedAt); life <= 0 || life > MaxLifetime {
		return Claims{}, invalid("lives too long")
	}
	if c.IssuedAt.After(v.config.Now().Add(leeway)) {
		return Claims{}, invalid("issued in the future")
	}
	if !isText(c.ID) || !isUUID(c.Account) || !isUUID(c.Activation) || !isText(c.Principal) || !isText(c.Other) ||
		!callID.MatchString(c.Call) || digitsOnly.MatchString(c.Call) || w.Generation == nil || *w.Generation <= 0 {
		return Claims{}, invalid("a claim is missing or malformed")
	}
	c.Generation = *w.Generation
	if c.Principal == c.Other {
		return Claims{}, invalid("a call has two people")
	}
	switch c.Purpose {
	case Invite:
		return v.checkInvite(c, w)
	case Dismiss:
		if c.Holder != c.Principal && c.Holder != c.Other {
			return Claims{}, invalid("the holder is not in the call")
		}
		return c, nil
	default:
		return Claims{}, invalid("unknown purpose")
	}
}

func (v *Verifier) checkInvite(c Claims, w wire) (Claims, error) {
	if c.Holder != c.Principal {
		return Claims{}, invalid("only the inviting person holds an invite")
	}
	if !isText(w.Agent) || !isText(w.Audience) || w.ConsentRevision == nil || *w.ConsentRevision < 0 || !isDate(w.StayUntil) {
		return Claims{}, invalid("a claim of an invite is missing or malformed")
	}
	c.Agent, c.Audience, c.ConsentRevision, c.StayUntil = w.Agent, w.Audience, *w.ConsentRevision, w.StayUntil.Time().UTC()
	if stay := c.StayUntil.Sub(c.IssuedAt); stay <= 0 || stay > v.config.MaxStay {
		return Claims{}, invalid("the stay is out of range")
	}
	return c, nil
}

func isDate(d *jwt.NumericDate) bool { return d != nil && *d > 0 && *d < maxDate }

// isUUID accepts only the canonical lowercase form, so that one ID has one spelling.
func isUUID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id.String() == s
}

func isText(s string) bool {
	return s != "" && utf8.RuneCountInString(s) <= maxText && utf8.ValidString(s) &&
		!strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}
