// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package wasmhost runs a harness compiled to WASI inside a wazero runtime and
// exposes it as a generated HarnessClient. Requests use the same harness.v1
// messages as gRPC, carried over the module's stdin and stdout.
package wasmhost

import (
	"bufio"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"

	harnessv1 "github.com/robotelos/robotelos/api/robotelos/harness/v1"
	harness "github.com/robotelos/robotelos/harness/internal"
)

var _ harnessv1.HarnessClient = (*Transport)(nil)

// Transport is a long-lived WASI harness instance. The module keeps its state
// between calls, as a gRPC server process would. Calls are serialized.
type Transport struct {
	mu      sync.Mutex
	runtime wazero.Runtime
	stdin   *io.PipeWriter
	stdout  *bufio.Reader
	exited  chan struct{}
}

// New compiles and starts the WASI module given as bytes.
func New(ctx context.Context, module []byte) (*Transport, error) {
	rt := wazero.NewRuntimeWithConfig(ctx, newRuntimeConfig())
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, rt); err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("instantiate WASI: %w", err)
	}
	compiled, err := rt.CompileModule(ctx, module)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("compile harness module: %w", err)
	}

	stdinR, stdinW := io.Pipe()
	stdoutR, stdoutW := io.Pipe()
	t := &Transport{
		runtime: rt,
		stdin:   stdinW,
		stdout:  bufio.NewReader(stdoutR),
		exited:  make(chan struct{}),
	}
	config := wazero.NewModuleConfig().
		WithStdin(stdinR).
		WithStdout(stdoutW).
		WithStderr(os.Stderr).
		WithName("")
	go func() {
		defer close(t.exited)
		_, runErr := rt.InstantiateModule(ctx, compiled, config)
		if runErr == nil {
			runErr = io.EOF
		}
		_ = stdoutW.CloseWithError(runErr)
	}()
	return t, nil
}

// Close stops the module and releases the wazero runtime.
func (t *Transport) Close(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	_ = t.stdin.Close()
	<-t.exited
	return t.runtime.Close(ctx)
}

// Start implements harnessv1.HarnessClient.
func (t *Transport) Start(_ context.Context, in *harnessv1.Assignment, _ ...grpc.CallOption) (*harnessv1.Receipt, error) {
	out := &harnessv1.Receipt{}
	if err := t.call(harness.StdioOpStart, in, out); err != nil {
		return nil, err
	}
	return out, nil
}

// Inspect implements harnessv1.HarnessClient.
func (t *Transport) Inspect(_ context.Context, in *harnessv1.InspectRequest, _ ...grpc.CallOption) (*harnessv1.Status, error) {
	out := &harnessv1.Status{}
	if err := t.call(harness.StdioOpInspect, in, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (t *Transport) call(op byte, req proto.Message, resp proto.Message) error {
	payload, err := proto.Marshal(req)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	// The module refuses a frame above the limit; saying so here also bounds the size computed for the frame below.
	if len(payload) > harness.StdioMaxFrame {
		return fmt.Errorf("request of %d bytes exceeds limit", len(payload))
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	frame := make([]byte, 0, 1+binary.MaxVarintLen64+len(payload))
	frame = append(frame, op)
	frame = binary.AppendUvarint(frame, uint64(len(payload)))
	frame = append(frame, payload...)
	if _, err := t.stdin.Write(frame); err != nil {
		return fmt.Errorf("send to harness module: %w", err)
	}

	code, err := t.stdout.ReadByte()
	if err != nil {
		return fmt.Errorf("read from harness module: %w", err)
	}
	length, err := binary.ReadUvarint(t.stdout)
	if err != nil {
		return fmt.Errorf("read response length: %w", err)
	}
	if length > harness.StdioMaxFrame {
		return fmt.Errorf("response of %d bytes exceeds limit", length)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(t.stdout, body); err != nil {
		return fmt.Errorf("read response payload: %w", err)
	}

	if code != harness.StdioCodeOK {
		return harness.StdioStatusError(code, string(body))
	}
	if err := proto.Unmarshal(body, resp); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}
