// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package fleetlink

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	fleetv1 "github.com/robotelos/robotelos/api/robotelos/fleet/v1"
)

// GatewayClient speaks to the coordinator's grpc-gateway endpoint: JSON over HTTP/1.1, one request per call
// and a stream of JSON lines for Watch. It implements both fleet clients, so the agent uses it as it uses a
// gRPC connection (fleet.NewClientControl), and what it returns is mapped exactly as a gRPC answer is.
type GatewayClient struct {
	base       *url.URL
	credential string
	http       *http.Client
}

var (
	_ fleetv1.FleetSyncClient  = (*GatewayClient)(nil)
	_ fleetv1.FleetWatchClient = (*GatewayClient)(nil)
)

// NewGatewayClient connects to the coordinator's base URL (the gateway is served at /v1/fleet/...).
func NewGatewayClient(o ClientOptions) (*GatewayClient, error) {
	u, err := o.base()
	if err != nil {
		return nil, err
	}
	return &GatewayClient{base: u, credential: o.Credential, http: o.httpClient()}, nil
}

// Close closes idle connections.
func (c *GatewayClient) Close() error { c.http.CloseIdleConnections(); return nil }

var jsonOptions = protojson.UnmarshalOptions{DiscardUnknown: true}

func (c *GatewayClient) do(ctx context.Context, method, path string, query url.Values, in proto.Message) (*http.Response, error) {
	u := *c.base
	u.Path += path
	u.RawQuery = query.Encode()
	var body io.Reader
	if in != nil {
		b, err := protojson.Marshal(in)
		if err != nil {
			return nil, status.Error(codes.Internal, err.Error())
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, status.Error(codes.Internal, err.Error())
	}
	req.Header.Set("Authorization", "Bearer "+c.credential)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, unavailableErr(method+" "+path, err)
	}
	if resp.StatusCode != http.StatusOK {
		defer func() { _ = resp.Body.Close() }()
		return nil, statusFromBody(resp)
	}
	return resp, nil
}

// statusFromBody gives back the gRPC status the coordinator answered with: its body is {"code","message"}. A
// body that is not one means something between the client and the coordinator answered, and the path does not
// carry this transport.
func statusFromBody(resp *http.Response) error {
	var e struct {
		Code    int32  `json:"code"`
		Message string `json:"message"`
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if json.Unmarshal(raw, &e) != nil || e.Code == 0 {
		return statusFromHTTP(resp.StatusCode)
	}
	return status.Error(codes.Code(e.Code), e.Message)
}

func (c *GatewayClient) post(ctx context.Context, path string, in, out proto.Message) error {
	return c.callQuery(ctx, http.MethodPost, path, nil, in, out)
}

func (c *GatewayClient) callQuery(ctx context.Context, method, path string, query url.Values, in, out proto.Message) error {
	resp, err := c.do(ctx, method, path, query, in)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return unavailableErr(path, err)
	}
	if err := jsonOptions.Unmarshal(raw, out); err != nil {
		return status.Error(codes.Internal, fmt.Sprintf("the answer to %s is not understood: %v", path, err))
	}
	return nil
}

// WaitRevision implements fleetv1.FleetSyncClient.
func (c *GatewayClient) WaitRevision(ctx context.Context, in *fleetv1.WaitRevisionRequest, _ ...grpc.CallOption) (*fleetv1.WaitRevisionResponse, error) {
	out := &fleetv1.WaitRevisionResponse{}
	return out, c.post(ctx, "/v1/fleet/revision:wait", in, out)
}

// GetSnapshot implements fleetv1.FleetSyncClient. The capability to handle secret revocations travels as the query
// parameter supports_secret_revocations=true, which the coordinator's gateway maps to the request field; a request
// without it sends no parameter, as a client of before the field did. The capability to verify effective revisions
// travels the same way, as supports_effective_revisions=true.
func (c *GatewayClient) GetSnapshot(ctx context.Context, in *fleetv1.GetSnapshotRequest, _ ...grpc.CallOption) (*fleetv1.Snapshot, error) {
	var query url.Values
	if in.GetSupportsSecretRevocations() {
		query = url.Values{"supports_secret_revocations": {"true"}}
	}
	if in.GetSupportsEffectiveRevisions() {
		if query == nil {
			query = url.Values{}
		}
		query.Set("supports_effective_revisions", "true")
	}
	out := &fleetv1.Snapshot{}
	return out, c.callQuery(ctx, http.MethodGet, "/v1/fleet/snapshot", query, nil, out)
}

// ReportStatus implements fleetv1.FleetSyncClient.
func (c *GatewayClient) ReportStatus(ctx context.Context, in *fleetv1.ReportStatusRequest, _ ...grpc.CallOption) (*fleetv1.ReportStatusResponse, error) {
	out := &fleetv1.ReportStatusResponse{}
	return out, c.post(ctx, "/v1/fleet/status", in, out)
}

// ReportPools implements fleetv1.FleetSyncClient.
func (c *GatewayClient) ReportPools(ctx context.Context, in *fleetv1.ReportPoolsRequest, _ ...grpc.CallOption) (*fleetv1.ReportPoolsResponse, error) {
	out := &fleetv1.ReportPoolsResponse{}
	return out, c.post(ctx, "/v1/fleet/pools", in, out)
}

// ReportSecrets implements fleetv1.FleetSyncClient.
func (c *GatewayClient) ReportSecrets(ctx context.Context, in *fleetv1.ReportSecretsRequest, _ ...grpc.CallOption) (*fleetv1.ReportSecretsResponse, error) {
	out := &fleetv1.ReportSecretsResponse{}
	return out, c.post(ctx, "/v1/fleet/secrets", in, out)
}

// GetUsageLimits implements fleetv1.FleetSyncClient.
func (c *GatewayClient) GetUsageLimits(ctx context.Context, _ *fleetv1.GetUsageLimitsRequest, _ ...grpc.CallOption) (*fleetv1.UsageLimits, error) {
	out := &fleetv1.UsageLimits{}
	return out, c.callQuery(ctx, http.MethodGet, "/v1/fleet/usage-limits", nil, nil, out)
}

// ReportUsage implements fleetv1.FleetSyncClient.
func (c *GatewayClient) ReportUsage(ctx context.Context, in *fleetv1.ReportUsageRequest, _ ...grpc.CallOption) (*fleetv1.ReportUsageResponse, error) {
	out := &fleetv1.ReportUsageResponse{}
	return out, c.callQuery(ctx, http.MethodPost, "/v1/fleet/usage", nil, in, out)
}

// Watch implements fleetv1.FleetWatchClient: a long response of JSON lines, each {"result":{...}}.
func (c *GatewayClient) Watch(ctx context.Context, in *fleetv1.WatchRequest, _ ...grpc.CallOption) (grpc.ServerStreamingClient[fleetv1.WatchEvent], error) {
	ctx, cancel := context.WithCancel(ctx)
	resp, err := c.do(ctx, http.MethodGet, "/v1/fleet/watch", url.Values{"after": {strconv.FormatInt(in.GetAfter(), 10)}}, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	return &gatewayWatch{ctx: ctx, cancel: cancel, body: resp.Body, lines: bufio.NewReader(resp.Body)}, nil
}

type gatewayWatch struct {
	ctx    context.Context
	cancel context.CancelFunc
	body   io.Closer
	lines  *bufio.Reader
	once   sync.Once
}

func (w *gatewayWatch) Recv() (*fleetv1.WatchEvent, error) {
	line, err := w.lines.ReadBytes('\n')
	if err != nil {
		if w.ctx.Err() != nil {
			return nil, status.FromContextError(w.ctx.Err()).Err()
		}
		if err == io.EOF {
			return nil, io.EOF
		}
		return nil, unavailableErr("watch", err)
	}
	var env struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int32  `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &env); err != nil {
		return nil, status.Error(codes.Internal, "a watch line is not understood")
	}
	if env.Error != nil {
		return nil, status.Error(codes.Code(env.Error.Code), env.Error.Message)
	}
	ev := &fleetv1.WatchEvent{}
	if err := jsonOptions.Unmarshal(env.Result, ev); err != nil {
		return nil, status.Error(codes.Internal, "a watch event is not understood")
	}
	return ev, nil
}

func (w *gatewayWatch) CloseSend() error             { return nil }
func (w *gatewayWatch) Header() (metadata.MD, error) { return nil, nil }
func (w *gatewayWatch) Trailer() metadata.MD         { return nil }
func (w *gatewayWatch) Context() context.Context     { return w.ctx }
func (w *gatewayWatch) SendMsg(any) error            { return nil }
func (w *gatewayWatch) RecvMsg(m any) error {
	ev, err := w.Recv()
	if err != nil {
		return err
	}
	if dst, ok := m.(*fleetv1.WatchEvent); ok {
		proto.Merge(dst, ev)
	}
	return nil
}

func (w *gatewayWatch) Close() { w.once.Do(func() { w.cancel(); _ = w.body.Close() }) }
