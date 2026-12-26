// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package plan

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

const (
	jsonPayloadFence       = "```json\n"
	compressedPayloadFence = "```text\ngzip+base64\n"
	maxUncompressedPlan    = 256 << 10
)

func compressPlanJSON(data []byte) ([]byte, error) {
	if len(data) > maxUncompressedPlan {
		return nil, errors.New("plan JSON exceeds the uncompressed size limit")
	}
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	if _, err := writer.Write(data); err != nil {
		_ = writer.Close()
		return nil, fmt.Errorf("compress plan JSON: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("finish compressed plan JSON: %w", err)
	}
	return base64.StdEncoding.AppendEncode(nil, compressed.Bytes()), nil
}

func decompressPlanJSON(value string) ([]byte, error) {
	raw, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil || base64.StdEncoding.EncodeToString(raw) != value {
		return nil, errors.New("compressed plan payload is not canonical base64")
	}
	// Require a metadata-free gzip header. Compression level and OS bytes may
	// vary between writers, but flags and modification time must be zero.
	if len(raw) < 10 || raw[3] != 0 || !bytes.Equal(raw[4:8], []byte{0, 0, 0, 0}) {
		return nil, errors.New("compressed plan payload has an invalid or noncanonical gzip header")
	}
	source := bytes.NewReader(raw)
	reader, err := gzip.NewReader(source)
	if err != nil {
		return nil, fmt.Errorf("open compressed plan payload: %w", err)
	}
	defer func() { _ = reader.Close() }()
	reader.Multistream(false)
	data, err := io.ReadAll(io.LimitReader(reader, maxUncompressedPlan+1))
	if err != nil {
		return nil, fmt.Errorf("decompress plan payload: %w", err)
	}
	if len(data) > maxUncompressedPlan {
		return nil, errors.New("plan JSON exceeds the uncompressed size limit")
	}
	if source.Len() != 0 {
		return nil, errors.New("compressed plan payload contains trailing bytes")
	}
	return data, nil
}
