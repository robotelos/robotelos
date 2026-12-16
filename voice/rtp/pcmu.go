// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package rtp

import "math/bits"

// G.711 mu-law represents the biased magnitude with a three-bit segment and
// four-bit quantization index. RTP carries the complemented octet.
func encode(sample int16) byte {
	magnitude := int(sample)
	sign := 0
	if magnitude < 0 {
		sign, magnitude = 0x80, -magnitude
	}
	magnitude = min(magnitude, 32635) + 132
	segment := bits.Len(uint(magnitude)) - 8
	return ^byte(sign | segment<<4 | (magnitude>>(segment+3))&15)
}

func decode(value byte) int16 {
	value = ^value
	segment := (value >> 4) & 7
	magnitude := ((int(value&15)<<3)+132)<<segment - 132
	if value&0x80 != 0 {
		magnitude = -magnitude
	}
	return int16(magnitude)
}
