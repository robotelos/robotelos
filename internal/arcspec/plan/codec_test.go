// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestCompressedPlanRejectsOversizeAndTrailingStreams(t *testing.T) {
	var wire bytes.Buffer
	writer := gzip.NewWriter(&wire)
	if _, err := writer.Write(bytes.Repeat([]byte("x"), maxUncompressedPlan+1)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := decompressPlanJSON(base64.StdEncoding.EncodeToString(wire.Bytes())); err == nil || !strings.Contains(err.Error(), "uncompressed size limit") {
		t.Fatalf("oversized decoded payload error = %v", err)
	}
	valid, err := compressPlanJSON([]byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(string(valid))
	if err != nil {
		t.Fatal(err)
	}
	content := append(append([]byte(nil), raw...), raw...)
	if _, err := decompressPlanJSON(base64.StdEncoding.EncodeToString(content)); err == nil || !strings.Contains(err.Error(), "trailing bytes") {
		t.Fatalf("multiple gzip members error = %v", err)
	}
}

func TestParseCompressedPlanWithPortableGzipHeader(t *testing.T) {
	payload := validPayload()
	payload.SchemaVersion = compressedFormatVersion
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	build := func(t *testing.T, data []byte, extra string) string {
		t.Helper()
		var buffer bytes.Buffer
		writer, err := gzip.NewWriterLevel(&buffer, gzip.BestSpeed)
		if err != nil {
			t.Fatal(err)
		}
		writer.Name = extra
		if _, err := writer.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		return renderEnvelope(payload, compressedPayloadFence, base64.StdEncoding.AppendEncode(nil, buffer.Bytes()))
	}
	if _, err := ParseComment(build(t, data, "")); err != nil {
		t.Fatalf("metadata-free gzip from another compression level was rejected: %v", err)
	}
	if _, err := ParseComment(build(t, data, "undeclared-name")); err == nil || !strings.Contains(err.Error(), "gzip header") {
		t.Fatalf("gzip metadata error = %v", err)
	}
	if _, err := ParseComment(build(t, append(data, ' '), "")); err == nil || !strings.Contains(err.Error(), "canonical JSON") {
		t.Fatalf("noncanonical JSON error = %v", err)
	}
}
