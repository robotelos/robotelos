// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	harnessv1 "github.com/robotelos/robotelos/api/robotelos/harness/v1"
)

// stdioRequest encodes one request frame: operation, uvarint length, protobuf payload.
func stdioRequest(t *testing.T, op byte, msg proto.Message) []byte {
	t.Helper()
	payload, err := proto.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	frame := []byte{op}
	frame = binary.AppendUvarint(frame, uint64(len(payload)))
	return append(frame, payload...)
}

type stdioResponse struct {
	code byte
	body []byte
}

// readResponses decodes every response frame in out: code, uvarint length, payload.
func readResponses(t *testing.T, out []byte) []stdioResponse {
	t.Helper()
	var frames []stdioResponse
	r := bytes.NewReader(out)
	for r.Len() > 0 {
		code, err := r.ReadByte()
		if err != nil {
			t.Fatal(err)
		}
		n, err := binary.ReadUvarint(r)
		if err != nil {
			t.Fatal(err)
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			t.Fatal(err)
		}
		frames = append(frames, stdioResponse{code: code, body: body})
	}
	return frames
}

func serveStdio(t *testing.T, runtime *Runtime, in []byte) ([]stdioResponse, error) {
	t.Helper()
	var out bytes.Buffer
	err := ServeStdio(bytes.NewReader(in), &out, runtime)
	return readResponses(t, out.Bytes()), err
}

func startRequest(t *testing.T, attempt string, epoch uint64, dispatch string) []byte {
	t.Helper()
	input, err := structpb.NewStruct(map[string]any{"query": "Rome"})
	if err != nil {
		t.Fatal(err)
	}
	return stdioRequest(t, StdioOpStart, &harnessv1.Assignment{
		ProtocolVersion: execution.ProtocolVersion,
		ExecutionId:     "run-1",
		AttemptId:       attempt,
		FencingEpoch:    epoch,
		DispatchId:      dispatch,
		PlanRef:         "plan-v1",
		OperationId:     "lookup",
		Input:           input,
	})
}

func lookupRuntime() *Runtime {
	return NewRuntime(map[string]Operation{"lookup": func(input map[string]any) (map[string]any, error) {
		return map[string]any{"value": input["query"]}, nil
	}})
}

func TestServeStdioStartThenInspect(t *testing.T) {
	in := append(startRequest(t, "attempt-1", 1, "dispatch-1"),
		stdioRequest(t, StdioOpInspect, &harnessv1.InspectRequest{ExecutionId: "run-1"})...)

	frames, err := serveStdio(t, lookupRuntime(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 {
		t.Fatalf("got %d response frames, want 2", len(frames))
	}

	var receipt harnessv1.Receipt
	if err := proto.Unmarshal(frames[0].body, &receipt); err != nil || frames[0].code != StdioCodeOK {
		t.Fatalf("start frame: code %d, err %v", frames[0].code, err)
	}
	if receipt.GetDispatchId() != "dispatch-1" || receipt.GetState() == "" {
		t.Fatalf("receipt = %v", &receipt)
	}

	var st harnessv1.Status
	if err := proto.Unmarshal(frames[1].body, &st); err != nil || frames[1].code != StdioCodeOK {
		t.Fatalf("inspect frame: code %d, err %v", frames[1].code, err)
	}
	if st.GetReceipt().GetDispatchId() != "dispatch-1" {
		t.Fatalf("status = %v", &st)
	}
}

func TestServeStdioReportsGRPCCodeForRuntimeErrors(t *testing.T) {
	// The same dispatch with a different attempt is a conflict. The stdio transport must
	// report the code the gRPC adapter would, so every host sees identical errors.
	in := append(startRequest(t, "attempt-2", 2, "dispatch-1"), startRequest(t, "attempt-3", 2, "dispatch-1")...)

	frames, err := serveStdio(t, lookupRuntime(), in)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 || frames[1].code != byte(codes.AlreadyExists) {
		t.Fatalf("frames = %+v, want the second call to fail with AlreadyExists", frames)
	}
	if !strings.Contains(string(frames[1].body), "conflict") {
		t.Fatalf("message = %q, want the domain error text", frames[1].body)
	}
}

func TestServeStdioRejectsUnknownOperation(t *testing.T) {
	frames, err := serveStdio(t, lookupRuntime(), []byte{9, 0})
	if err != nil {
		t.Fatalf("a bad request is answered in-band, not with a stream error: %v", err)
	}
	if len(frames) != 1 || frames[0].code == StdioCodeOK {
		t.Fatalf("frames = %+v, want one error frame", frames)
	}
}

func TestServeStdioAnswersUndecodablePayloadInBand(t *testing.T) {
	// 0xff is not a valid protobuf tag, so the Start payload cannot be decoded.
	frames, err := serveStdio(t, lookupRuntime(), []byte{StdioOpStart, 1, 0xff})
	if err != nil {
		t.Fatalf("a bad payload is answered in-band: %v", err)
	}
	if len(frames) != 1 || frames[0].code == StdioCodeOK {
		t.Fatalf("frames = %+v, want one error frame", frames)
	}
}

func TestServeStdioEndsCleanlyAtEOF(t *testing.T) {
	frames, err := serveStdio(t, lookupRuntime(), nil)
	if err != nil || len(frames) != 0 {
		t.Fatalf("frames = %+v, err = %v; empty input should end with no output and no error", frames, err)
	}
}

func TestServeStdioFailsOnBrokenFraming(t *testing.T) {
	oversized := []byte{StdioOpStart}
	oversized = binary.AppendUvarint(oversized, StdioMaxFrame+1)

	cases := map[string][]byte{
		"length missing":    {StdioOpStart},
		"length too large":  oversized,
		"payload truncated": {StdioOpStart, 10, 1, 2},
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := serveStdio(t, lookupRuntime(), in); err == nil {
				t.Fatal("ServeStdio returned nil for a stream it cannot frame")
			}
		})
	}
}

func TestServeStdioRunsRequestsInOrderUntilEOF(t *testing.T) {
	// Two requests whose responses must come back in the same order.
	in := append(startRequest(t, "attempt-1", 1, "dispatch-a"), startRequest(t, "attempt-2", 2, "dispatch-b")...)

	frames, err := serveStdio(t, lookupRuntime(), in)
	if err != nil {
		t.Fatal(err)
	}
	var first, second harnessv1.Receipt
	if err := proto.Unmarshal(frames[0].body, &first); err != nil {
		t.Fatal(err)
	}
	if err := proto.Unmarshal(frames[1].body, &second); err != nil {
		t.Fatal(err)
	}
	if first.GetDispatchId() != "dispatch-a" || second.GetDispatchId() != "dispatch-b" {
		t.Fatalf("responses out of order: %q then %q", first.GetDispatchId(), second.GetDispatchId())
	}
}

func TestStdioStatusErrorKeepsCodeAndMessage(t *testing.T) {
	err := StdioStatusError(byte(codes.NotFound), "missing")
	if status.Code(err) != codes.NotFound || status.Convert(err).Message() != "missing" {
		t.Fatalf("err = %v", err)
	}
}
