// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package harness

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"github.com/robotelos/robotelos/api/robotelos/execution"
	harnessv1 "github.com/robotelos/robotelos/api/robotelos/harness/v1"
)

// Stdio framing carries the same harness.v1 messages as gRPC over a byte
// stream, for hosts that have no sockets, such as a WASI module.
//
// Request:  op (1 byte) | uvarint length | protobuf message
// Response: code (1 byte) | uvarint length | payload
//
// code 0 means the payload is the protobuf response. Any other code is a gRPC
// status code and the payload is the error message.
const (
	stdioOpStart   byte = 1
	stdioOpInspect byte = 2
	stdioCodeOK    byte = 0

	maxStdioFrame = 1 << 20
)

// ServeStdio serves harness requests read from r and writes responses to w
// until r reaches EOF. Calls are handled one at a time, in order.
func ServeStdio(r io.Reader, w io.Writer, runtime *Runtime) error {
	in := bufio.NewReader(r)
	out := bufio.NewWriter(w)
	for {
		op, err := in.ReadByte()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		length, err := binary.ReadUvarint(in)
		if err != nil {
			return fmt.Errorf("read frame length: %w", err)
		}
		if length > maxStdioFrame {
			return fmt.Errorf("frame of %d bytes exceeds limit", length)
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(in, payload); err != nil {
			return fmt.Errorf("read frame payload: %w", err)
		}

		code, body := handleStdio(runtime, op, payload)
		if err := writeStdioFrame(out, code, body); err != nil {
			return err
		}
		if err := out.Flush(); err != nil {
			return err
		}
	}
}

func handleStdio(runtime *Runtime, op byte, payload []byte) (byte, []byte) {
	switch op {
	case stdioOpStart:
		var in harnessv1.Assignment
		if err := proto.Unmarshal(payload, &in); err != nil {
			return errorFrame(fmt.Errorf("%w: %w", errBadFrame, err))
		}
		assignment, err := assignmentFromProto(&in)
		if err != nil {
			return errorFrame(err)
		}
		receipt, err := runtime.Start(context.Background(), assignment)
		if err != nil {
			return errorFrame(err)
		}
		msg, err := receiptToProto(receipt)
		if err != nil {
			return errorFrame(err)
		}
		return marshalFrame(msg)
	case stdioOpInspect:
		var in harnessv1.InspectRequest
		if err := proto.Unmarshal(payload, &in); err != nil {
			return errorFrame(fmt.Errorf("%w: %w", errBadFrame, err))
		}
		s, err := runtime.Inspect(context.Background(), execution.ExecutionID(in.GetExecutionId()))
		if err != nil {
			return errorFrame(err)
		}
		msg, err := statusToProto(s)
		if err != nil {
			return errorFrame(err)
		}
		return marshalFrame(msg)
	default:
		return errorFrame(fmt.Errorf("%w: unknown operation %d", errBadFrame, op))
	}
}

var errBadFrame = errors.New("malformed harness frame")

func marshalFrame(msg proto.Message) (byte, []byte) {
	body, err := proto.Marshal(msg)
	if err != nil {
		return errorFrame(err)
	}
	return stdioCodeOK, body
}

// errorFrame turns an error into a gRPC code and message, using the same
// mapping as the gRPC adapter so every transport reports errors identically.
func errorFrame(err error) (byte, []byte) {
	st, _ := status.FromError(toStatus(err))
	return byte(st.Code()), []byte(st.Message())
}

func writeStdioFrame(w *bufio.Writer, code byte, body []byte) error {
	if err := w.WriteByte(code); err != nil {
		return err
	}
	var lenBuf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(lenBuf[:], uint64(len(body)))
	if _, err := w.Write(lenBuf[:n]); err != nil {
		return err
	}
	_, err := w.Write(body)
	return err
}

// StdioStatusError rebuilds the gRPC status error for a non-OK frame, so the
// client can apply the same sentinel mapping it uses for gRPC.
func StdioStatusError(code byte, message string) error {
	return status.Error(codes.Code(code), message)
}

// Exported so the WASI host can encode requests with the same framing.
const (
	StdioOpStart   = stdioOpStart
	StdioOpInspect = stdioOpInspect
	StdioCodeOK    = stdioCodeOK
	StdioMaxFrame  = maxStdioFrame
)
