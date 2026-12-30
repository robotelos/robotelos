//go:build integration

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"

	ws "github.com/coder/websocket"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	grpcstatus "google.golang.org/grpc/status"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/grpcbind"
	"github.com/robotelos/robotelos/protocol/transport/httpsse"
	"github.com/robotelos/robotelos/runtime/internal/testsupport/pgtest"
)

const shopToken = "shop-gateway-token" // a gateway credential of acct_1

func startWithGateway(t *testing.T, sd pgtest.Schema) (*Gateway, controlPlaneKeys) {
	t.Helper()
	k := newControlPlaneKeys(t)
	cfg := config(t, sd)
	addGatewayToken(t, cfg.TokensFile, shopToken, "par_gw-shop", "acct_1")
	k.configure(&cfg)
	cfg.JWTLabelClaims = []string{"tier"}
	cfg.Inspect = true
	g, err := Start(ctx(t), cfg, logger())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = g.Close() })
	return g, k
}

func addGatewayToken(t *testing.T, path, token, id, account string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Tokens map[string]map[string]any `json:"tokens"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	doc.Tokens[token] = map[string]any{"id": id, "account": account, "gateway": true}
	if body, err = json.Marshal(doc); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

// startConversation opens a socket with the credential and the given end-user token and creates a
// conversation on it.
func startConversation(t *testing.T, g *Gateway, credential, identity string) error {
	t.Helper()
	cctx := ctx(t)
	h := http.Header{"Authorization": {"Bearer " + credential}}
	if identity != "" {
		h.Set("X-Auth-Identity", "Bearer "+identity)
	}
	c, _, err := ws.Dial(cctx, g.WebSocketURL, &ws.DialOptions{HTTPHeader: h})
	if err != nil {
		return err
	}
	defer func() { _ = c.CloseNow() }()
	send := func(id, op string, body any) {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, _ := json.Marshal(protocol.Request{ID: id, Op: op, Body: b})
		if err := c.Write(cctx, ws.MessageText, req); err != nil {
			t.Fatal(err)
		}
		for {
			_, m, err := c.Read(cctx)
			if err != nil {
				t.Fatal(err)
			}
			var env protocol.Envelope
			if json.Unmarshal(m, &env) == nil && env.Kind() == "response" && env.ID == id {
				return
			}
		}
	}
	send("init", protocol.OpInitialize, protocol.InitializeRequest{ProtocolVersions: []string{"1"}})
	send("create", protocol.OpCommand, protocol.Command{
		CommandID: protocol.NewID("c"), Type: protocol.CmdCreateConversation,
		Content: json.RawMessage(`{"kind":"direct","participants":[{"agent_id":"mock"}]}`),
	})
	return nil
}

// The end user's token in X-Auth-Identity is verified, and its configured claims are written onto the
// conversation it starts, in PostgreSQL, by the server. A direct login carries no labels and is a direct caller.
func TestTheEndUsersClaimsAreRecordedOnTheConversationItStarts(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, k := startWithGateway(t, sd)
	admin := pgtest.OpenDB(t, sd.Admin, 2)
	count := func(like string) int {
		var n int
		if err := admin.QueryRowContext(t.Context(),
			`SELECT count(*) FROM robotelos_conversation_events WHERE event_type = 'robotelos.conversation' AND event::text LIKE $1`, like).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := startConversation(t, g, shopToken, k.endUser(t, "acct_1", "par_gw-shop", map[string]any{"tier": "beta"})); err != nil {
		t.Fatalf("a verified identity was refused: %v", err)
	}
	if err := startConversation(t, g, "alice-secret-token", ""); err != nil {
		t.Fatalf("a direct login was refused: %v", err)
	}
	for like, want := range map[string]int{
		`%"labels":{"tier":"beta"}%`: 1, `%"labels"%`: 1, `%"channel":"ws"%`: 2, `%"caller_class":"gateway"%`: 1, `%"caller_class":"direct"%`: 1,
	} {
		if n := count(like); n != want {
			t.Errorf("conversations recorded with %s: %d, want %d", like, n, want)
		}
	}
}

// Every way into the gateway applies the same rules, and a refused request leaves nothing behind.
func TestEveryRouteRefusesAGatewayWithoutItsEndUserAndAnEndUserWithoutAGateway(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, k := startWithGateway(t, sd)
	user := k.endUser(t, "acct_1", "par_gw-shop", nil)
	const alice = "alice-secret-token"

	type route struct{ method, path string }
	routes := []route{
		{http.MethodGet, "/v1/ws"},
		{http.MethodGet, "/v1/stream"},
		{http.MethodPost, "/v1/rpc"},
		{http.MethodGet, "/v1/inspect/conversations/conv_nowhere"},
	}
	unauthorized := func(r route, credential, identity string) bool {
		t.Helper()
		return httpStatus(t, r.method, g.SSEURL+r.path, credential, identity) == http.StatusUnauthorized
	}
	for name, c := range map[string]struct {
		credential, identity string
		refused              bool
	}{
		"a gateway with its end user":        {shopToken, user, false},
		"a direct login":                     {alice, "", false},
		"a gateway alone":                    {shopToken, "", true},
		"a gateway with garbage":             {shopToken, "garbage", true},
		"a gateway with its own token":       {shopToken, shopToken, true},
		"an end user of another account":     {shopToken, k.endUser(t, "acct_2", "par_gw-shop", nil), true},
		"an end user of another gateway":     {shopToken, k.endUser(t, "acct_1", "par_gw-bank", nil), true},
		"a credential not marked, with user": {alice, user, true},
		"an end user alone":                  {user, "", true},
	} {
		for _, r := range routes {
			if got := unauthorized(r, c.credential, c.identity); got != c.refused {
				t.Errorf("%s on %s: refused = %v, want %v", name, r.path, got, c.refused)
			}
		}
		if got := refusedOverGRPC(t, g.GRPCAddr, c.credential, c.identity); got != c.refused {
			t.Errorf("%s on gRPC: refused = %v, want %v", name, got, c.refused)
		}
	}
	var n int
	if err := pgtest.OpenDB(t, sd.Admin, 2).QueryRowContext(t.Context(), `SELECT count(*) FROM robotelos_conversation_events`).Scan(&n); err != nil || n != 0 {
		t.Errorf("events after requests that start nothing: %d, %v", n, err)
	}
}

func httpStatus(t *testing.T, method, url, credential, identity string) int {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx(t), method, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+credential)
	if identity != "" {
		req.Header.Set("X-Auth-Identity", "Bearer "+identity)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close() // an accepted stream stays open: only its status is of interest
	return resp.StatusCode
}

type identityMetadata string

func (m identityMetadata) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"x-auth-identity": "Bearer " + string(m)}, nil
}

func (identityMetadata) RequireTransportSecurity() bool { return false }

func refusedOverGRPC(t *testing.T, addr, credential, identity string) bool {
	t.Helper()
	opts := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}
	if identity != "" {
		opts = append(opts, grpc.WithPerRPCCredentials(identityMetadata(identity)))
	}
	conn, err := grpcbind.Dial(ctx(t), addr, credential, opts...)
	if err == nil {
		defer func() { _ = conn.Close() }()
		req, _ := json.Marshal(protocol.Request{ID: "init", Op: protocol.OpInitialize, Body: json.RawMessage(`{"protocol_versions":["1"]}`)})
		if err = conn.Send(ctx(t), req); err == nil || errors.Is(err, transport.ErrClosed) {
			_, err = conn.Recv(ctx(t))
		}
	}
	if err != nil && grpcstatus.Code(err) != codes.Unauthenticated {
		t.Fatalf("grpc: %v", err)
	}
	return err != nil
}

func TestTheA2ARouteAppliesTheSameRules(t *testing.T) {
	account := uuid.NewString()
	alice := releaseUser{token: "alice-a2a-token", id: "par_alice", account: account}
	k := newControlPlaneKeys(t)
	r := newReleaseRigWith(t, func(c *Config) {
		c.A2A, c.PublicURL = true, "https://gw.example.test"
		addGatewayToken(t, c.TokensFile, "a2a-gateway-token", "par_gw-shop", account)
		k.configure(c)
	}, false, alice)
	r.activate(t, account, uuid.NewString(), 1, compileNamed(t, uuid.NewString(), "summarizer", "public"))
	user := k.endUser(t, account, "par_gw-shop", nil)
	card := r.g.SSEURL + "/a2a/v1/agents/summarizer/.well-known/agent-card.json"
	for name, c := range map[string]struct {
		credential, identity string
		want                 int
	}{
		"a gateway with its end user":        {"a2a-gateway-token", user, http.StatusOK},
		"a direct login":                     {alice.token, "", http.StatusOK},
		"a gateway alone":                    {"a2a-gateway-token", "", http.StatusUnauthorized},
		"a credential not marked, with user": {alice.token, user, http.StatusUnauthorized},
	} {
		if got := httpStatus(t, http.MethodGet, card, c.credential, c.identity); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

type identityTransport string

func (id identityTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Auth-Identity", "Bearer "+string(id))
	return http.DefaultTransport.RoundTrip(r) //nolint:wrapcheck // a pass-through
}

func connectVia(t *testing.T, g *Gateway, credential, identity string) *robotelos.Client {
	t.Helper()
	hc := http.DefaultClient
	if identity != "" {
		hc = &http.Client{Transport: identityTransport(identity)}
	}
	conn, err := httpsse.Dial(ctx(t), g.SSEURL, credential, hc)
	if err != nil {
		t.Fatal(err)
	}
	c, err := robotelos.FromConn(ctx(t), conn, "identity-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// Two people behind one gateway are two people: each owns what they start, and neither can open, read, write to or
// inspect what belongs to the other.
func TestTwoEndUsersBehindOneGatewayAreKeptApart(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, k := startWithGateway(t, sd)
	unaToken := k.endUser(t, "acct_1", "par_gw-shop", nil)
	benToken := k.endUser(t, "acct_1", "par_gw-shop", map[string]any{"sub": "par_xben"})
	una, ben := connectVia(t, g, shopToken, unaToken), connectVia(t, g, shopToken, benToken)

	conv, err := una.Start(ctx(t), "mock", "una's")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conv.Ask(ctx(t), "hello"); err != nil {
		t.Fatal(err)
	}
	if _, err := ben.Open(ctx(t), conv.ID()); err == nil {
		t.Error("the other end user opened the conversation")
	}
	if _, err := ben.Join(ctx(t), conv.ID()); err == nil {
		t.Error("the other end user joined the conversation")
	}
	path := g.SSEURL + "/v1/inspect/conversations/" + conv.ID()
	if got := httpStatus(t, http.MethodGet, path, shopToken, unaToken); got != http.StatusOK {
		t.Errorf("una inspects her conversation: %d", got)
	}
	if got := httpStatus(t, http.MethodGet, path, shopToken, benToken); got != http.StatusNotFound {
		t.Errorf("ben inspects una's conversation: %d, want %d", got, http.StatusNotFound)
	}

	db := pgtest.OpenDB(t, sd.Admin, 2)
	count := func(where string, args ...any) int {
		t.Helper()
		var n int
		if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM robotelos_conversation_events WHERE conversation_id = $1 AND `+where, append([]any{conv.ID()}, args...)...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	const via = "gateway:par_gw-shop"
	for what, c := range map[string]struct{ got, want int }{
		"una as owner":                  {count(`event->>'state_key' = 'par_xuna' AND event->'content'->>'role' = 'owner'`), 1},
		"messages of una by her path":   {count(`event->>'type' = 'robotelos.message' AND event->>'sender' = 'par_xuna' AND event->>'via' = $2`, via), 1},
		"agents with the path of una":   {count(`event->'content'->>'owner' = 'par_xuna' AND event->'content'->>'owner_via' = $2`, via), 1},
		"events of una by another path": {count(`event->>'sender' = 'par_xuna' AND event->>'via' IS DISTINCT FROM $2`, via), 0},
		"events of ben":                 {count(`event->>'sender' = 'par_xben'`), 0},
		"events of the credential":      {count(`event->>'sender' = 'par_gw-shop'`), 0},
	} {
		if c.got != c.want {
			t.Errorf("%s: %d, want %d", what, c.got, c.want)
		}
	}
}

// The id of a command belongs to the person who sent it, so two end users may use the same one.
func TestReceiptsAreKeptPerEndUser(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, k := startWithGateway(t, sd)
	ids := map[string]bool{}
	for _, sub := range []string{"par_xuna", "par_xben", "par_xuna"} {
		conn, err := httpsse.Dial(ctx(t), g.SSEURL, shopToken, &http.Client{Transport: identityTransport(k.endUser(t, "acct_1", "par_gw-shop", map[string]any{"sub": sub}))})
		if err != nil {
			t.Fatal(err)
		}
		c := client.New(conn)
		if _, err := c.Initialize(ctx(t), protocol.InitializeRequest{ProtocolVersions: []string{"1"}}); err != nil {
			t.Fatal(err)
		}
		rcp, err := c.CreateGroup(ctx(t), "same-command", "group")
		if err != nil {
			t.Fatal(err)
		}
		ids[rcp.ConversationID] = true
		_ = c.Close()
	}
	if len(ids) != 2 {
		t.Fatalf("two people who sent the same command id, one of them twice, got %d conversations, want 2", len(ids))
	}
}

func TestADirectLoginIsStoredAsDirect(t *testing.T) {
	sd := pgtest.NewSchema(t, pgtest.BaseURL(t), pgtest.MigrationsDir(t))
	g, _ := startWithGateway(t, sd)
	conv, err := connectVia(t, g, "alice-secret-token", "").Start(ctx(t), "mock", "alice's")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conv.Ask(ctx(t), "hello"); err != nil {
		t.Fatal(err)
	}
	var other, agents int
	if err := pgtest.OpenDB(t, sd.Admin, 2).QueryRowContext(t.Context(), `SELECT
		count(*) FILTER (WHERE event->>'sender' = 'par_alice' AND event->>'via' IS DISTINCT FROM 'direct'),
		count(*) FILTER (WHERE event->'content'->>'owner_via' = 'direct')
		FROM robotelos_conversation_events WHERE conversation_id = $1`, conv.ID()).Scan(&other, &agents); err != nil {
		t.Fatal(err)
	}
	if other != 0 || agents != 1 {
		t.Fatalf("%d events not stored as direct, %d agents added by direct login; want 0 and 1", other, agents)
	}
}
