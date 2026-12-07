// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package caller

import (
	"encoding/binary"
	"fmt"
	"os"
)

const wavHeaderSize = 44

// encodeWAV returns a 16-bit PCM RIFF file holding the interleaved samples.
func encodeWAV(samples []int16, rate, channels int) []byte {
	dataSize := len(samples) * 2
	b := make([]byte, wavHeaderSize+dataSize)
	copy(b[0:], "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(wavHeaderSize-8+dataSize)) //nolint:gosec // bounded by the recording cap
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1) // PCM
	binary.LittleEndian.PutUint16(b[22:], uint16(channels))
	binary.LittleEndian.PutUint32(b[24:], uint32(rate))
	binary.LittleEndian.PutUint32(b[28:], uint32(rate*channels*2))
	binary.LittleEndian.PutUint16(b[32:], uint16(channels*2))
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(dataSize)) //nolint:gosec // bounded by the recording cap
	for i, s := range samples {
		binary.LittleEndian.PutUint16(b[wavHeaderSize+2*i:], uint16(s))
	}
	return b
}

// writeWAV writes the samples as one WAV file. os.WriteFile reports write and close errors.
func writeWAV(path string, samples []int16, rate, channels int) error {
	if err := os.WriteFile(path, encodeWAV(samples, rate, channels), 0o600); err != nil {
		return fmt.Errorf("caller: write %s: %w", path, err)
	}
	return nil
}
