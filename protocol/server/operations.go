// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"runtime/debug"
	"slices"
	"time"

	"github.com/robotelos/robotelos/protocol"
	"github.com/robotelos/robotelos/protocol/telemetry"
)

// Operation answers a request that is about the principal rather than one conversation, such as the
// schedules a person has across all of their conversations. The server knows nothing of what it does:
// it authenticates, rate-limits with the commands, traces and answers; the process that runs the server
// registers the operation (Config.Operations).
type Operation struct {
	// Handle answers the request. It gets the request's body as the client sent it and the authenticated
	// principal; it must check the principal's right to what it reads or changes. A request may arrive
	// again after a lost answer, so an operation that changes something must be idempotent, for example
	// by a request id in its body. A nil result is sent as an empty object.
	Handle func(ctx context.Context, p Principal, body json.RawMessage) (any, *protocol.Error)
	// Feature is advertised at initialize so a client can tell that the server offers the operation.
	// Several operations may share one feature. Empty advertises nothing.
	Feature string
	// Timeout limits one call of Handle. Zero selects 30 seconds.
	Timeout time.Duration
}

var operationName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// builtinOps are the operations of the protocol itself; a registered operation cannot take their names.
var builtinOps = []string{
	protocol.OpInitialize, protocol.OpCommand, protocol.OpSubscribe, protocol.OpReadAfter,
	protocol.OpGetReceipt, protocol.OpUnsubscribe, protocol.OpUpdateCapabilities, protocol.OpRefreshAuth,
}

const defaultOperationTimeout = 30 * time.Second

// setOperations checks and keeps the registered operations and the features they add.
func (s *Server) setOperations(ops map[string]Operation) error {
	s.operations = map[string]Operation{}
	for name, op := range ops {
		if !operationName.MatchString(name) {
			return fmt.Errorf("server: operation name %q must be lower case letters, digits and underscores", name)
		}
		if slices.Contains(builtinOps, name) {
			return fmt.Errorf("server: operation %q is one of the protocol's own", name)
		}
		if op.Handle == nil {
			return fmt.Errorf("server: operation %q needs a handler", name)
		}
		if op.Timeout <= 0 {
			op.Timeout = defaultOperationTimeout
		}
		s.operations[name] = op
		if op.Feature != "" && !slices.Contains(s.opFeatures, op.Feature) {
			s.opFeatures = append(s.opFeatures, op.Feature)
		}
	}
	slices.Sort(s.opFeatures)
	return nil
}

// operate answers a registered operation. It shares the principal's command budget, so an operation
// cannot be used to get around the rate limit.
func (se *session) operate(ctx context.Context, env protocol.Envelope, op Operation) error {
	if ok, wait := se.s.principals.allow(principalKey(se.p)); !ok {
		se.s.metrics.Count(ctx, se.s.metrics.LimitRejections, 1, attr(telemetry.KeyReason, "operations"))
		return se.reply(env.ID, nil, &protocol.Error{Code: protocol.CodeRateLimited, Message: "too many requests; wait and send again", Retryable: true, RetryAfterMs: retryAfterMs(wait)})
	}
	ctx, cancel := context.WithTimeout(ctx, op.Timeout)
	defer cancel()
	result, perr := se.callOperation(ctx, env, op)
	if perr != nil {
		return se.reply(env.ID, nil, perr)
	}
	if result == nil {
		result = struct{}{}
	}
	return se.reply(env.ID, result, nil)
}

// callOperation runs the handler; a panic in it is an internal error of this request, not of the connection.
func (se *session) callOperation(ctx context.Context, env protocol.Envelope, op Operation) (result any, perr *protocol.Error) {
	defer func() {
		if r := recover(); r != nil {
			se.s.log.ErrorContext(ctx, "operation panicked", "op", env.Op, "panic", r, "stack", string(debug.Stack()))
			result, perr = nil, &protocol.Error{Code: protocol.CodeInternal, Message: "the operation failed"}
		}
	}()
	body := env.Body
	if len(body) == 0 {
		body = json.RawMessage(`{}`)
	}
	result, perr = op.Handle(ctx, se.p, body)
	if perr == nil && ctx.Err() != nil {
		return nil, &protocol.Error{Code: protocol.CodeInternal, Message: "the operation took too long", Retryable: true}
	}
	return result, perr
}
