// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package serve_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/client/dial"
	"github.com/robotelos/robotelos/protocol/client/robotelos"
	"github.com/robotelos/robotelos/protocol/mockagent"
	"github.com/robotelos/robotelos/protocol/server"
	"github.com/robotelos/robotelos/protocol/server/auth"
	"github.com/robotelos/robotelos/protocol/server/memstore"
	"github.com/robotelos/robotelos/protocol/server/serve"
	"github.com/robotelos/robotelos/protocol/server/store"
	"github.com/robotelos/robotelos/protocol/transport"
	"github.com/robotelos/robotelos/protocol/transport/grpcbind"
	"github.com/robotelos/robotelos/protocol/transport/httpsse"
)

// identityRoundTripper adds the end user's token to every request of an HTTP client.
type identityRoundTripper struct{ token string }

func (r identityRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set(auth.IdentityHeader, "Bearer "+r.token)
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return nil, fmt.Errorf("round trip: %w", err)
	}
	return resp, nil
}

// identityCreds adds the end user's token to every gRPC call as metadata.
type identityCreds struct{ token string }

func (c identityCreds) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"x-auth-identity": "Bearer " + c.token}, nil
}
func (identityCreds) RequireTransportSecurity() bool { return false }

// The server records how a conversation arrived: the channel is the transport the connection used, and the
// caller class says whether the end user came through a gateway (an identity token next to the credential) or
// connected directly. The client does not say either.
func TestTheServerRecordsTheChannelAndCallerClassOfEveryConversation(t *testing.T) {
	ms := memstore.New()
	srv, err := server.New(server.Config{Store: ms, Agents: []server.AgentSpec{{ID: "mock", Version: "1", Display: "Mock", Agent: mockagent.Agent{}}}})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	admission, err := auth.NewAdmission(auth.AdmissionConfig{
		Credentials: auth.Static(map[string]server.Principal{
			"gw-token":     {ID: "par_gw", Account: "acct_1", Channel: "forged", CallerClass: "forged"},
			"direct-token": {ID: "par_una", Account: "acct_1", Channel: "forged", CallerClass: "forged"},
		}),
		Gateways: []auth.CredentialID{{Account: "acct_1", ID: "par_gw"}},
		EndUsers: endUsers{"una-token": {Principal: server.Principal{ID: "par_xuna", Account: "acct_1", Claims: map[string]string{"tier": "beta"}}, Gateway: "par_gw"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	l, err := serve.Start(srv, serve.Config{
		HTTPAddr: "127.0.0.1:0", GRPCAddr: "127.0.0.1:0", Admission: admission,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	const user = "una-token"

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	connect := func(name string, withIdentity bool) (transport.Conn, error) {
		credential := "direct-token"
		if withIdentity {
			credential = "gw-token"
		}
		switch name {
		case dial.WebSocket:
			return dial.Conn(ctx, dial.Options{Transport: name, URL: l.WebSocketURL, Token: credential})
		case dial.SSE:
			hc := http.DefaultClient
			if withIdentity {
				hc = &http.Client{Transport: identityRoundTripper{user}}
			}
			return httpsse.Dial(ctx, l.SSEURL, credential, hc)
		default:
			opts := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}
			if withIdentity {
				opts = append(opts, grpc.WithPerRPCCredentials(identityCreds{user}))
			}
			return grpcbind.Dial(ctx, l.GRPCAddr, credential, opts...)
		}
	}
	conversation := func(id string) protocol.ConversationContent {
		var c protocol.ConversationContent
		if err := ms.View(store.AsSystem(ctx), id, func(r store.Reader) error {
			ev, ok := r.Latest(protocol.TypeConversation, "")
			if !ok {
				t.Fatalf("%s has no conversation event", id)
			}
			return json.Unmarshal(ev.Event.Content, &c)
		}); err != nil {
			t.Fatal(err)
		}
		return c
	}

	for _, tc := range []struct {
		transport    string
		withIdentity bool
		class        string
	}{
		{dial.WebSocket, false, "direct"},
		{dial.SSE, false, "direct"},
		{dial.GRPC, false, "direct"},
		{dial.SSE, true, "gateway"},
		{dial.GRPC, true, "gateway"},
	} {
		conn, err := connect(tc.transport, tc.withIdentity)
		if err != nil {
			t.Fatalf("%s identity=%v: %v", tc.transport, tc.withIdentity, err)
		}
		c, err := robotelos.FromConn(ctx, conn, "origin-test")
		if err != nil {
			t.Fatalf("%s: %v", tc.transport, err)
		}
		conv, err := c.Start(ctx, "mock", "origin")
		if err != nil {
			t.Fatalf("%s: start: %v", tc.transport, err)
		}
		got := conversation(conv.ID())
		if got.Channel != tc.transport || got.CallerClass != tc.class {
			t.Errorf("%s identity=%v: channel %q, caller class %q; want %q and %q", tc.transport, tc.withIdentity, got.Channel, got.CallerClass, tc.transport, tc.class)
		}
		if tc.withIdentity && got.Labels["tier"] != "beta" {
			t.Errorf("%s: labels = %v, want tier=beta from the identity token", tc.transport, got.Labels)
		}
		if !tc.withIdentity && got.Labels != nil {
			t.Errorf("%s: labels = %v without an identity token", tc.transport, got.Labels)
		}
		_ = c.Close()
	}
}
