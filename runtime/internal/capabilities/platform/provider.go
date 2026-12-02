// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package platform

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/robotelos/robotelos/runtime/internal/capabilities/agentauthoring"
	"github.com/robotelos/robotelos/runtime/internal/controlplane/delegation"
	"github.com/robotelos/robotelos/runtime/internal/engine"
	"github.com/robotelos/robotelos/runtime/internal/platform/netaddr"
)

// Provider runs the capabilities of the catalog. It calls the Control API method of the operation through a client connection, for the
// account of the run, with the credentials the caller of New chose, and returns the outputs the operation lists.
type Provider struct {
	conn grpc.ClientConnInterface
	ops  map[string]compiled
	opts func(engine.Call, string) ([]grpc.CallOption, error)
}

type compiled struct {
	op  Operation
	in  protoreflect.MessageDescriptor
	out protoreflect.MessageDescriptor
}

// Option configures a Provider.
type Option func(*Provider)

// WithCallOptions gives every call to the Control API its own call options (the credentials), from the call of the engine and the scope the
// operation needs. An error stops the attempt before it reaches the API.
func WithCallOptions(f func(call engine.Call, scope string) ([]grpc.CallOption, error)) Option {
	return func(p *Provider) { p.opts = f }
}

var _ engine.Provider = (*Provider)(nil)

// New creates the provider over a Control API connection.
func New(conn grpc.ClientConnInterface, options ...Option) (*Provider, error) {
	if conn == nil {
		return nil, errors.New("platform provider: a Control API connection is required")
	}
	p := &Provider{conn: conn, ops: make(map[string]compiled, len(operations))}
	for _, op := range operations {
		md, err := op.descriptor()
		if err != nil {
			return nil, err
		}
		p.ops[op.ID] = compiled{op: op, in: md.Input(), out: md.Output()}
	}
	for _, o := range options {
		o(p)
	}
	return p, nil
}

// Invoke runs one read. The input is checked against the request of the method (a field the method does not have is a refusal), the account is
// the account of the run whatever the input says, and only the listed outputs come back.
func (p *Provider) Invoke(ctx context.Context, call engine.Call) (json.RawMessage, error) {
	c, ok := p.ops[call.Capability]
	if !ok {
		return nil, fmt.Errorf("platform provider: %q is not a capability of this provider: %w", call.Capability, engine.ErrRefused)
	}
	req, err := c.request(call)
	if err != nil {
		return nil, err
	}
	var opts []grpc.CallOption
	if p.opts != nil {
		if opts, err = p.opts(call, c.op.Scope); err != nil {
			return nil, err
		}
	}
	resp := dynamicpb.NewMessage(c.out)
	if err := p.conn.Invoke(ctx, c.op.method(), req, resp, opts...); err != nil {
		return nil, fail(c.op, err)
	}
	return c.result(resp)
}

// Lookup says nothing: a read has no effect to find again, and the engine asks again.
func (p *Provider) Lookup(context.Context, engine.Call) (json.RawMessage, bool, error) {
	return nil, false, nil
}

func (c compiled) request(call engine.Call) (*dynamicpb.Message, error) {
	var fields map[string]json.RawMessage
	if len(call.Input) > 0 {
		if err := json.Unmarshal(call.Input, &fields); err != nil {
			return nil, fmt.Errorf("platform provider: %s: the input is not an object: %w", c.op.ID, engine.ErrRefused)
		}
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	account, err := json.Marshal(call.AccountID)
	if err != nil {
		return nil, fmt.Errorf("platform provider: %w", err)
	}
	for name := range notOffered {
		delete(fields, name) // the way around the fence is never the model to take
	}
	fields[accountField] = account // the account of the run, whatever the model wrote
	body, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("platform provider: %w", err)
	}
	req := dynamicpb.NewMessage(c.in)
	if err := protojson.Unmarshal(body, req); err != nil {
		return nil, fmt.Errorf("platform provider: %s: %w: %w", c.op.ID, err, engine.ErrRefused)
	}
	return req, nil
}

func (c compiled) result(resp *dynamicpb.Message) (json.RawMessage, error) {
	raw, err := protojson.MarshalOptions{EmitUnpopulated: true}.Marshal(resp)
	if err != nil {
		return nil, fmt.Errorf("platform provider: %s: the response: %w", c.op.ID, err)
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, fmt.Errorf("platform provider: %s: the response: %w", c.op.ID, err)
	}
	out := make(map[string]json.RawMessage, len(c.op.Outputs))
	for _, name := range c.op.Outputs {
		if v, has := all[name]; has {
			out[name] = v
		}
	}
	body, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("platform provider: %w", err)
	}
	return redact(body)
}

// secretName matches the names of the API's own fields that hold a configuration of authentication, a secret, a credential, a password or a
// token. They are names of the schema of the API, not words of a person. The flags that only say that a credential exists, and the token of
// the next page, are not secrets.
var secretName = regexp.MustCompile("(?i)(secret|credential|password|token|apikey|authconfig)")

var notSecret = map[string]bool{"hasCredential": true, "forwardUserToken": true, "nextPageToken": true, "pageToken": true}

// redact removes, at every depth, the fields whose names say they hold a secret. A list returns whole messages, so the list of outputs alone
// does not keep them from the model.
func redact(raw []byte) (json.RawMessage, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("platform provider: %w", err)
	}
	out, err := json.Marshal(strip(v))
	if err != nil {
		return nil, fmt.Errorf("platform provider: %w", err)
	}
	return out, nil
}

func strip(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if secretName.MatchString(k) && !notSecret[k] {
				delete(t, k)
				continue
			}
			t[k] = strip(x)
		}
		return t
	case []any:
		for i, x := range t {
			t[i] = strip(x)
		}
		return t
	}
	return v
}

// fail turns an answer of the API into the error of the engine: a call the API refuses will be refused again; an API that is unreachable is
// an error to try again.
func fail(op Operation, err error) error {
	switch status.Code(err) {
	case codes.InvalidArgument, codes.NotFound, codes.PermissionDenied, codes.Unauthenticated, codes.FailedPrecondition, codes.Aborted, codes.AlreadyExists:
		return fmt.Errorf("platform provider: %s: %w: %w", op.ID, err, engine.ErrRefused)
	}
	return fmt.Errorf("platform provider: %s: %w", op.ID, err)
}

// WithDelegation makes every call act for the person of the run (ADR-MA-009): each attempt signs an assertion naming the user, the account, the
// run and the operation, and only the one scope the operation needs. A run without a control-plane user is refused before any call.
func WithDelegation(signer *delegation.Signer, options ...delegation.CredentialsOption) Option {
	return WithCallOptions(func(call engine.Call, scope string) ([]grpc.CallOption, error) {
		user, err := agentauthoring.UserIDOf(call.Subject)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", engine.ErrRefused, err)
		}
		creds, err := delegation.NewCredentials(signer, delegation.Claims{
			Subject: user, AccountID: call.AccountID, RunID: call.RunID, OpKey: call.OpKey, Scopes: []string{scope},
		}, options...)
		if err != nil {
			return nil, fmt.Errorf("platform provider: %w", err)
		}
		return []grpc.CallOption{grpc.PerRPCCredentials(creds)}, nil
	})
}

// Connect builds the provider the engine role uses: it dials the Control API at addr and signs a delegation with key for the person of every
// run. A plain connection is accepted only on a loopback address; anything else uses TLS. Nothing is sent until the first call. The returned
// function closes the connection.
func Connect(addr string, key ed25519.PrivateKey, signerOptions ...delegation.Option) (*Provider, func(), error) {
	loopback, err := netaddr.IsLoopback(addr)
	if err != nil {
		return nil, nil, fmt.Errorf("platform provider: Control API address: %w", err)
	}
	var transport grpc.DialOption
	var delegationOptions []delegation.CredentialsOption
	if loopback {
		transport = grpc.WithTransportCredentials(insecure.NewCredentials())
		delegationOptions = append(delegationOptions, delegation.WithInsecureTransport())
	} else {
		transport = grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12}))
	}
	signer, err := delegation.NewSigner(key, signerOptions...)
	if err != nil {
		return nil, nil, fmt.Errorf("platform provider: %w", err)
	}
	conn, err := grpc.NewClient(addr, transport)
	if err != nil {
		return nil, nil, fmt.Errorf("platform provider: Control API client: %w", err)
	}
	provider, err := New(conn, WithDelegation(signer, delegationOptions...))
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	return provider, func() { _ = conn.Close() }, nil
}
