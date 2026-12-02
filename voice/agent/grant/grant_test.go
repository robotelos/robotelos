// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package grant_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/livekit/protocol/livekit"

	"github.com/robotelos/robotelos/voice/agent"
	"github.com/robotelos/robotelos/voice/agent/agenttest"
	"github.com/robotelos/robotelos/voice/agent/grant"
)

var secret = []byte("a-secret-of-at-least-thirty-two-bytes!!")

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func setup(t *testing.T) (grant.Issuer, *grant.Verifier, *clock) {
	t.Helper()
	clk := &clock{now: time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)}
	iss := grant.Issuer{Secret: secret, TTL: time.Minute, Now: clk.Now}
	ver := &grant.Verifier{Secret: secret, Now: clk.Now, Replay: grant.NewMemoryReplayStore()}
	return iss, ver, clk
}

var claims = grant.Claims{Account: "acct_1", Conversation: "conv_9", Participant: "par_alice", Language: "de"}

func TestAGrantCarriesWhoAndWhatTheAgentMayServe(t *testing.T) {
	iss, ver, _ := setup(t)
	tok, err := iss.Issue(claims)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ver.Verify(tok)
	if err != nil {
		t.Fatal(err)
	}
	if got != claims {
		t.Errorf("claims = %+v, want %+v", got, claims)
	}
}

func TestAGrantIsRefusedWhenForgedExpiredForAnotherAudienceOrUsedTwice(t *testing.T) {
	iss, ver, clk := setup(t)
	tok, _ := iss.Issue(claims)

	other := grant.Issuer{Secret: []byte("another-secret-of-thirty-two-bytes!!!!"), TTL: time.Minute, Now: clk.Now}
	forged, _ := other.Issue(claims)
	if _, err := ver.Verify(forged); !errors.Is(err, grant.ErrInvalid) {
		t.Errorf("a grant signed with another secret: %v", err)
	}
	none := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"sub": "par_alice", "exp": clk.now.Add(time.Minute).Unix()})
	unsigned, _ := none.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := ver.Verify(unsigned); !errors.Is(err, grant.ErrInvalid) {
		t.Errorf("an unsigned grant: %v", err)
	}
	if _, err := ver.Verify("not a token"); !errors.Is(err, grant.ErrInvalid) {
		t.Errorf("garbage: %v", err)
	}
	wrongAud := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"aud": "somebody-else", "sub": "par_alice", "acct": "acct_1", "conv": "conv_9", "exp": clk.now.Add(time.Minute).Unix(), "jti": "x"})
	signed, _ := wrongAud.SignedString(secret)
	if _, err := ver.Verify(signed); !errors.Is(err, grant.ErrInvalid) {
		t.Errorf("a grant for another audience: %v", err)
	}

	if _, err := ver.Verify(tok); err != nil {
		t.Fatalf("the first use: %v", err)
	}
	if _, err := ver.Verify(tok); !errors.Is(err, grant.ErrReplayed) {
		t.Errorf("the second use: %v, want a replay", err)
	}

	late, _ := iss.Issue(claims)
	clk.now = clk.now.Add(2 * time.Minute)
	if _, err := ver.Verify(late); !errors.Is(err, grant.ErrExpired) {
		t.Errorf("an expired grant: %v", err)
	}
}

func TestAReplayRecordIsKeptOnlyAsLongAsTheGrantCouldBeUsed(t *testing.T) {
	store := grant.NewMemoryReplayStore()
	now := time.Now()
	if !store.Use("a", now.Add(time.Minute), now) || store.Use("a", now.Add(time.Minute), now) {
		t.Fatal("the first use must win and the second must lose")
	}
	if got := store.Len(); got != 1 {
		t.Errorf("records = %d", got)
	}
	// Once the grant has expired its record is dropped by the next use of the store.
	store.Use("b", now.Add(2*time.Minute), now.Add(90*time.Second))
	if got := store.Len(); got != 1 {
		t.Errorf("records after expiry = %d, want only b", got)
	}
}

func TestAnIssuerRefusesWhatItCannotSignSafely(t *testing.T) {
	if _, err := (grant.Issuer{Secret: []byte("short")}).Issue(claims); err == nil {
		t.Error("a short secret was accepted")
	}
	if _, err := (grant.Issuer{Secret: secret}).Issue(grant.Claims{Account: "a"}); err == nil {
		t.Error("a grant without conversation and participant was issued")
	}
}

// What LiveKit carries as the dispatch metadata is JSON with the grant in it.
func metadataOf(tok string) string {
	b, _ := json.Marshal(map[string]string{"grant": tok})
	return string(b)
}

// offer runs a worker with the gate against the fake server, offers one job with the metadata and
// reports whether the worker accepted it, and the identity and attributes it accepted with.
func offer(t *testing.T, g *grant.Gate, jobID, metadata string) (accepted bool, attrs map[string]string, identity string) {
	t.Helper()
	srv := agenttest.New(t)
	w, err := agent.New(agent.Options{
		URL: srv.URL, APIKey: agenttest.Key, APISecret: agenttest.Secret, AgentName: "robotelos", Request: g.Request,
		Run: func(ctx context.Context, _ *agent.Job) error { <-ctx.Done(); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("the worker ended with %v", err)
		}
	}()
	c := srv.Accept(5 * time.Second)
	c.Register("w")
	c.Offer(&livekit.Job{Id: jobID, Type: livekit.JobType_JT_ROOM, Room: &livekit.Room{Name: "r"}, Metadata: metadata}, false)
	a := c.Wait(5*time.Second, agenttest.Availability(jobID)).GetAvailability()
	return a.Available, a.ParticipantAttributes, a.ParticipantIdentity
}

func TestTheGateAcceptsAJobWithAValidGrantAndRejectsEverythingElse(t *testing.T) {
	iss, ver, _ := setup(t)
	g := grant.NewGate(ver)
	tok, _ := iss.Issue(claims)

	ok, attrs, identity := offer(t, g, "j1", metadataOf(tok))
	if !ok || attrs["robotelos_role"] != "agent" || identity != "robotelos-conv_9" {
		t.Fatalf("accepted=%v attrs=%v identity=%q", ok, attrs, identity)
	}
	if _, leaks := attrs["acct_1"]; leaks || strings.Contains(strings.Join(mapValues(attrs), " "), "acct_1") {
		t.Errorf("the account is visible in the room's attributes: %v", attrs)
	}
	got, found := g.ClaimsFor("j1")
	if !found || got != claims {
		t.Errorf("claims for the job = %+v, %v", got, found)
	}
	if _, again := g.ClaimsFor("j1"); again {
		t.Error("the claims of a job can be taken twice")
	}

	for name, md := range map[string]string{
		"no metadata":  "",
		"not json":     "{{{",
		"no grant":     `{"other":"x"}`,
		"forged grant": metadataOf("a.b.c"),
		"replayed":     metadataOf(tok),
		"empty grant":  metadataOf(""),
	} {
		if ok, _, _ := offer(t, g, "j-"+strings.ReplaceAll(name, " ", "-"), md); ok {
			t.Errorf("%s: the job was accepted", name)
		}
	}
}

func mapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
