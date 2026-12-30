// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package apiserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"buf.build/go/protovalidate"
	"github.com/grpc-ecosystem/go-grpc-middleware/v2/interceptors/auth"
	"github.com/grpc-ecosystem/grpc-gateway/v2/runtime"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	controlplanev1 "github.com/robotelos/robotelos/api/robotelos/controlplane/v1"
)

// wantHTTPRules is the number of HTTP rules of package robotelos.controlplane.v1 (the 5 of fleet.v1 belong to the
// fleetsync gateway).
const wantHTTPRules = 152

// wantServices is the number of services the fixture registers. A service added without a stub and a handler
// registration below fails TestTheRESTRouteTableHasEveryHTTPRule.
const wantServices = 24

// maxFuzzBody is the largest body the fuzz sends. The behaviour of a large body is a separate matter: the REST
// path has no http.MaxBytesReader.
const maxFuzzBody = 64 << 10

// gatewayFixture is the real Control API gateway over stub services: the REST mux, a gRPC client on bufconn, the
// real server chain (recovery, authentication that always passes, protovalidate) and a probe after it. No database.
type gatewayFixture struct {
	mux  *runtime.ServeMux
	conn *grpc.ClientConn
	// reached counts calls that passed the chain and arrived at the probe, which stands for the service.
	reached atomic.Int64
	// missed counts calls the probe saw although protovalidate, run again by the probe, refuses them.
	missed atomic.Int64
}

// probeCode is what the probe answers for a call the real chain let through. AlreadyExists is a 409: a 4xx, so
// that it is told apart from the 501 of an unregistered service and from every 5xx.
const probeCode = codes.AlreadyExists

// newGatewayFixture builds the fixture. The probe is added to the server after the built-in chain, so that it
// runs after validation.
func newGatewayFixture(tb testing.TB) *gatewayFixture {
	tb.Helper()
	fx := &gatewayFixture{}
	validator, err := protovalidate.New()
	if err != nil {
		tb.Fatal(err)
	}
	probe := func(_ context.Context, req any, _ *grpc.UnaryServerInfo, _ grpc.UnaryHandler) (any, error) {
		fx.reached.Add(1)
		if msg, ok := req.(proto.Message); ok {
			if err := validator.Validate(msg); err != nil {
				fx.missed.Add(1)
				return nil, status.Error(codes.DataLoss, "the chain let a request through that protovalidate refuses: "+err.Error())
			}
		}
		return nil, status.Error(probeCode, "reached the service")
	}
	passes := auth.AuthFunc(func(ctx context.Context) (context.Context, error) { return ctx, nil })
	options := []grpc.ServerOption{grpc.ChainUnaryInterceptor(probe)}
	server := NewWithServices(passes, Services{}, slog.New(slog.NewTextHandler(io.Discard, nil)), options...)
	registerStubServices(server)
	listener := bufconn.Listen(1 << 20)
	go func() { _ = server.Serve(listener) }()
	tb.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///gateway-fuzz",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = conn.Close() })
	fx.conn = conn
	fx.mux = runtime.NewServeMux(GatewayOptions()...)
	registerGatewayHandlers(tb, fx.mux, conn)
	return fx
}

func registerStubServices(s grpc.ServiceRegistrar) {
	controlplanev1.RegisterAccountsServer(s, controlplanev1.UnimplementedAccountsServer{})
	controlplanev1.RegisterPlatformAdminServer(s, controlplanev1.UnimplementedPlatformAdminServer{})
	controlplanev1.RegisterChannelsServer(s, controlplanev1.UnimplementedChannelsServer{})
	controlplanev1.RegisterMcpServersServer(s, controlplanev1.UnimplementedMcpServersServer{})
	controlplanev1.RegisterModelsServer(s, controlplanev1.UnimplementedModelsServer{})
	controlplanev1.RegisterAgentsServer(s, controlplanev1.UnimplementedAgentsServer{})
	controlplanev1.RegisterDeploymentsServer(s, controlplanev1.UnimplementedDeploymentsServer{})
	controlplanev1.RegisterPermissionsServer(s, controlplanev1.UnimplementedPermissionsServer{})
	controlplanev1.RegisterAuditServer(s, controlplanev1.UnimplementedAuditServer{})
	controlplanev1.RegisterFleetEventsServer(s, controlplanev1.UnimplementedFleetEventsServer{})
	controlplanev1.RegisterAccountFleetsServer(s, controlplanev1.UnimplementedAccountFleetsServer{})
	controlplanev1.RegisterAgentRolloutsServer(s, controlplanev1.UnimplementedAgentRolloutsServer{})
	controlplanev1.RegisterPromotionsServer(s, controlplanev1.UnimplementedPromotionsServer{})
	controlplanev1.RegisterFleetsServer(s, controlplanev1.UnimplementedFleetsServer{})
	controlplanev1.RegisterPromptsServer(s, controlplanev1.UnimplementedPromptsServer{})
	controlplanev1.RegisterSkillsServer(s, controlplanev1.UnimplementedSkillsServer{})
	controlplanev1.RegisterPersonasServer(s, controlplanev1.UnimplementedPersonasServer{})
	controlplanev1.RegisterMockUsersServer(s, controlplanev1.UnimplementedMockUsersServer{})
	controlplanev1.RegisterVoiceCatalogServer(s, controlplanev1.UnimplementedVoiceCatalogServer{})
	controlplanev1.RegisterUsageServer(s, controlplanev1.UnimplementedUsageServer{})
	controlplanev1.RegisterUsageAdminServer(s, controlplanev1.UnimplementedUsageAdminServer{})
	controlplanev1.RegisterPlanAdminServer(s, controlplanev1.UnimplementedPlanAdminServer{})
	controlplanev1.RegisterBillingServer(s, controlplanev1.UnimplementedBillingServer{})
	controlplanev1.RegisterSecretsServer(s, controlplanev1.UnimplementedSecretsServer{})
}

func registerGatewayHandlers(tb testing.TB, mux *runtime.ServeMux, conn *grpc.ClientConn) {
	tb.Helper()
	ctx := context.Background()
	for name, register := range map[string]func(context.Context, *runtime.ServeMux, *grpc.ClientConn) error{
		"Accounts":      controlplanev1.RegisterAccountsHandler,
		"PlatformAdmin": controlplanev1.RegisterPlatformAdminHandler,
		"Channels":      controlplanev1.RegisterChannelsHandler,
		"McpServers":    controlplanev1.RegisterMcpServersHandler,
		"Models":        controlplanev1.RegisterModelsHandler,
		"Agents":        controlplanev1.RegisterAgentsHandler,
		"Deployments":   controlplanev1.RegisterDeploymentsHandler,
		"Permissions":   controlplanev1.RegisterPermissionsHandler,
		"Audit":         controlplanev1.RegisterAuditHandler,
		"FleetEvents":   controlplanev1.RegisterFleetEventsHandler,
		"AccountFleets": controlplanev1.RegisterAccountFleetsHandler,
		"AgentRollouts": controlplanev1.RegisterAgentRolloutsHandler,
		"Promotions":    controlplanev1.RegisterPromotionsHandler,
		"Fleets":        controlplanev1.RegisterFleetsHandler,
		"Prompts":       controlplanev1.RegisterPromptsHandler,
		"Skills":        controlplanev1.RegisterSkillsHandler,
		"Personas":      controlplanev1.RegisterPersonasHandler,
		"MockUsers":     controlplanev1.RegisterMockUsersHandler,
		"VoiceCatalog":  controlplanev1.RegisterVoiceCatalogHandler,
		"Usage":         controlplanev1.RegisterUsageHandler,
		"UsageAdmin":    controlplanev1.RegisterUsageAdminHandler,
		"PlanAdmin":     controlplanev1.RegisterPlanAdminHandler,
		"Billing":       controlplanev1.RegisterBillingHandler,
		"Secrets":       controlplanev1.RegisterSecretsHandler,
	} {
		if err := register(ctx, mux, conn); err != nil {
			tb.Fatalf("register the %s gateway handler: %v", name, err)
		}
	}
}

// newRequest builds a request without httptest.NewRequest, which panics on a bad target.
func newRequest(route restRoute, values []string, query string, body []byte) (*http.Request, bool) {
	escaped, plain, ok := route.target(values)
	if !ok {
		return nil, false
	}
	u := &url.URL{Path: plain, RawPath: escaped, RawQuery: query}
	req := &http.Request{
		Method:        route.method,
		URL:           u,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{},
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Host:          "gateway.test",
		RequestURI:    u.RequestURI(),
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	return req.WithContext(context.Background()), true
}

func (fx *gatewayFixture) serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	fx.mux.ServeHTTP(rec, req)
	return rec
}

func TestTheRESTRouteTableHasEveryHTTPRule(t *testing.T) {
	table := restRouteTable()
	if len(table) != wantHTTPRules {
		t.Fatalf("the route table has %d rows, want %d", len(table), wantHTTPRules)
	}
	// The table holds a rule for every RPC of the package, and every service has a stub and a handler.
	services, rpcs := 0, 0
	protoregistry.GlobalFiles.RangeFilesByPackage(controlPlanePackage, func(file protoreflect.FileDescriptor) bool {
		services += file.Services().Len()
		for i := range file.Services().Len() {
			rpcs += file.Services().Get(i).Methods().Len()
		}
		return true
	})
	if services != wantServices {
		t.Fatalf("the package has %d services, the fixture registers %d: add the new service to registerStubServices and registerGatewayHandlers", services, wantServices)
	}
	if rpcs != len(table) {
		t.Fatalf("the package has %d RPCs and the table %d rules: an RPC without an HTTP rule or with more than one", rpcs, len(table))
	}

	// What the mux serves: every row reaches the probe. A route the mux does not serve answers 404 or 405.
	fx := newGatewayFixture(t)
	seen := map[string]bool{}
	for _, route := range table {
		key := route.method + " " + route.path
		if seen[key] {
			t.Fatalf("the table lists %s twice", key)
		}
		seen[key] = true
		var body []byte
		if route.body != "" {
			body = []byte("{}")
		}
		req, ok := newRequest(route, []string{"a1"}, "", body)
		if !ok {
			t.Fatalf("%s: no request for the route", key)
		}
		before := fx.reached.Load()
		rec := fx.serve(req)
		switch rec.Code {
		case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
			t.Errorf("%s answers %d: the mux does not serve the route (%s)", key, rec.Code, route.rpc)
		case http.StatusConflict:
			if fx.reached.Load() != before+1 {
				t.Errorf("%s answers 409 without reaching the service", key)
			}
		}
	}
	// A path that is in no rule is not served.
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://gateway.test/api/v1/no-such-route", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	if rec := fx.serve(req); rec.Code != http.StatusNotFound {
		t.Errorf("an unknown path answers %d, want 404", rec.Code)
	}
}

func FuzzGatewayREST(f *testing.F) {
	table := restRouteTable()
	fx := newGatewayFixture(f)
	for i, route := range table {
		var body []byte
		if route.body != "" {
			body = []byte(`{}`)
		}
		f.Add(uint16(i), "a1", "b2", "c3", "", body)
	}
	f.Add(uint16(0), "%ff", "\xff", "", "page_size=-1&page_token=%zz&x=\xff", []byte(`{"name":`))
	f.Add(uint16(1), "a/../b", "..", "%2F", "page_size=999999999999999999999", []byte(`[1,2`))
	f.Add(uint16(2), strings.Repeat("a", 300), "é世", "\x00", "a=1&a=2&=3&%=4", []byte(`{"a":{"b":[null,1e999,"\ud800"]}}`))
	f.Fuzz(func(t *testing.T, index uint16, v1, v2, v3, query string, body []byte) {
		if len(body) > maxFuzzBody {
			t.Skip("large bodies are a separate test")
		}
		route := table[int(index)%len(table)]
		req, ok := newRequest(route, []string{v1, v2, v3}, query, body)
		if !ok {
			return
		}
		where := route.method + " " + req.URL.EscapedPath() + "?" + query
		reachedBefore, missedBefore := fx.reached.Load(), fx.missed.Load()
		rec := fx.serve(req)
		reached := fx.reached.Load() - reachedBefore

		if fx.missed.Load() != missedBefore {
			t.Fatalf("%s: protovalidate refuses the request the service received (%s): %s", where, route.rpc, rec.Body.String())
		}
		if rec.Code >= 500 {
			t.Fatalf("%s answered %d: %s", where, rec.Code, rec.Body.String())
		}
		if rec.Code < 400 {
			t.Fatalf("%s answered %d, which no stub gives", where, rec.Code)
		}
		var answer struct {
			Code *int `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || answer.Code == nil {
			t.Fatalf("%s answered %d without a JSON error body with a code: %q", where, rec.Code, rec.Body.String())
		}
		// A body that is not exactly one JSON value ("{}0", a value followed by more text) must not reach the service.
		if route.body != "" && len(bytes.TrimSpace(body)) > 0 && !json.Valid(body) && reached != 0 {
			t.Fatalf("%s: a body that is not JSON (%q) reached the service", where, body)
		}
		if rec.Code == http.StatusConflict && reached != 1 {
			t.Fatalf("%s: answered the probe's 409 with %d calls to the service", where, reached)
		}
		if rec.Code != http.StatusConflict && reached != 0 {
			t.Fatalf("%s: reached the service and answered %d, not the probe's 409", where, rec.Code)
		}
	})
}

// TestAWrongMethodOnAKnownPathAnswers405 pins the routing error handler of GatewayOptions: PUT /api/v1/accounts
// is a known path with the wrong verb. grpc-gateway answers that with 501 by default; HTTP means 405. The body keeps
// the shape of every other gateway error (code 12, details), and no service is reached.
func TestAWrongMethodOnAKnownPathAnswers405(t *testing.T) {
	fx := newGatewayFixture(t)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPut, "http://gateway.test/api/v1/accounts", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	before := fx.reached.Load()
	rec := fx.serve(req)
	if rec.Code != http.StatusMethodNotAllowed || fx.reached.Load() != before {
		t.Fatalf("answer = %d %s (reached %d), want 405 and no call to a service", rec.Code, rec.Body.String(), fx.reached.Load()-before)
	}
	var answer struct {
		Code    *int            `json:"code"`
		Message string          `json:"message"`
		Details json.RawMessage `json:"details"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil || answer.Code == nil || *answer.Code != int(codes.Unimplemented) ||
		answer.Message != "Method Not Allowed" || answer.Details == nil {
		t.Fatalf("body = %q (%v), want code 12, message Method Not Allowed and details", rec.Body.String(), err)
	}
}

// TestAnUnknownPathStillAnswers404WithCode5 guards that the routing error handler passes every status but 405 to
// the default handler.
func TestAnUnknownPathStillAnswers404WithCode5(t *testing.T) {
	fx := newGatewayFixture(t)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://gateway.test/api/v1/no-such-route", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	rec := fx.serve(req)
	var answer struct {
		Code *int `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); rec.Code != http.StatusNotFound || err != nil || answer.Code == nil || *answer.Code != int(codes.NotFound) {
		t.Fatalf("answer = %d %s, want 404 and code 5", rec.Code, rec.Body.String())
	}
}

// bodyRoute returns a route with a whole-message body for which an empty message passes validation, so that the
// probe is reached by a body the decoder accepts.
func bodyRoute(t *testing.T, fx *gatewayFixture) restRoute {
	t.Helper()
	for _, route := range restRouteTable() {
		if route.body != "*" {
			continue
		}
		req, ok := newRequest(route, []string{"a1", "b2", "c3"}, "", []byte("{}"))
		if !ok {
			continue
		}
		before := fx.reached.Load()
		if rec := fx.serve(req); rec.Code == http.StatusConflict && fx.reached.Load() == before+1 {
			return route
		}
	}
	t.Fatal("no route with a body that an empty message reaches")
	return restRoute{}
}

func serveBody(fx *gatewayFixture, route restRoute, body string) (*httptest.ResponseRecorder, int64) {
	req, _ := newRequest(route, []string{"a1", "b2", "c3"}, "", []byte(body))
	before := fx.reached.Load()
	rec := fx.serve(req)
	return rec, fx.reached.Load() - before
}

func TestAnythingAfterTheFirstJSONValueOfABodyIsRefused(t *testing.T) {
	fx := newGatewayFixture(t)
	route := bodyRoute(t, fx)
	for _, body := range []string{"{}0", "{} {}", "{}}", "{}x", "{}\n[]", `{"a":1}"x"`} {
		t.Run(body, func(t *testing.T) {
			rec, reached := serveBody(fx, route, body)
			var answer struct {
				Code *int `json:"code"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &answer); rec.Code != http.StatusBadRequest || err != nil || answer.Code == nil ||
				*answer.Code != int(codes.InvalidArgument) || reached != 0 {
				t.Fatalf("%q answered %d %s (reached %d), want 400, code 3 and no call to a service", body, rec.Code, rec.Body.String(), reached)
			}
		})
	}
}

func TestABodyThatIsOneJSONValueStillReachesTheService(t *testing.T) {
	fx := newGatewayFixture(t)
	route := bodyRoute(t, fx)
	// Empty and blank bodies: the generated code skips the error check on io.EOF. Unknown fields are discarded.
	for _, body := range []string{"", "\n", "{} \r\n", " {}\n", `{"zzz":1}`} {
		t.Run(body, func(t *testing.T) {
			rec, reached := serveBody(fx, route, body)
			if rec.Code != http.StatusConflict || reached != 1 {
				t.Fatalf("%q answered %d %s (reached %d), want the probe's 409", body, rec.Code, rec.Body.String(), reached)
			}
		})
	}
}

// TestTheGeneratedHandlersRefuseTrailingData pins the check of the generated code itself, which GatewayOptions hides
// behind its own decoder: on a mux with the default marshaler, data after the JSON value is a 400. A generator older
// than the pinned one drops the check.
func TestTheGeneratedHandlersRefuseTrailingData(t *testing.T) {
	fx := newGatewayFixture(t)
	route := bodyRoute(t, fx)
	fx.mux = runtime.NewServeMux()
	registerGatewayHandlers(t, fx.mux, fx.conn)
	rec, reached := serveBody(fx, route, "{} {}")
	var answer struct {
		Code *int `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); rec.Code != http.StatusBadRequest || err != nil || answer.Code == nil ||
		*answer.Code != int(codes.InvalidArgument) || reached != 0 {
		t.Fatalf("answer = %d %s (reached %d), want 400, code 3 and no call to a service", rec.Code, rec.Body.String(), reached)
	}
}

// TestANullBodyKeepsItsAnswer pins what "null" answered before the decoder wrapper: 400 from protojson, no call to a service.
func TestANullBodyKeepsItsAnswer(t *testing.T) {
	fx := newGatewayFixture(t)
	route := bodyRoute(t, fx)
	rec, reached := serveBody(fx, route, "null")
	t.Logf("null: %d %s (reached %d)", rec.Code, rec.Body.String(), reached)
	if rec.Code != wantNullStatus || reached != wantNullReached {
		t.Fatalf("null answered %d %s (reached %d), want %d (reached %d)", rec.Code, rec.Body.String(), reached, wantNullStatus, wantNullReached)
	}
}

const (
	wantNullStatus  = http.StatusBadRequest
	wantNullReached = 0
)

// TestTheGatewayMarshalerKeepsTheDefaults guards that the marshaler GatewayOptions registers still emits zero fields
// and discards unknown fields, as the grpc-gateway default does, which the web app and the TypeScript SDK rely on.
func TestTheGatewayMarshalerKeepsTheDefaults(t *testing.T) {
	mux := runtime.NewServeMux(GatewayOptions()...)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://gateway.test/", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	in, out := runtime.MarshalerForRequest(mux, req)
	data, err := out.Marshal(&controlplanev1.Account{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"isPersonalAccount":false`) {
		t.Fatalf("an empty Account marshals to %s, want its zero fields emitted", data)
	}
	var account controlplanev1.Account
	if err := in.Unmarshal([]byte(`{"zzz":1,"name":"n"}`), &account); err != nil || account.GetName() != "n" {
		t.Fatalf("unmarshal with an unknown field: %v, name %q", err, account.GetName())
	}
	if got := in.ContentType(&account); got != "application/json" {
		t.Fatalf("content type = %q", got)
	}
}
