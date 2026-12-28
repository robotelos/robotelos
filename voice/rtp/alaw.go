// SPDX-FileCopyrightText: 2026 x-phone
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: MIT
//
// Adapted from internal/media/pcma.go of github.com/x-phone/xphone-go v0.7.0. The notice of that project:
//
// MIT License
//
// Copyright (c) 2026 x-phone
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in all
// copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

package rtp

import "math/bits"

// EncodePCMA encodes one 16-bit sample as G.711 A-law, the 8 kHz codec of RTP payload type 8.
//
// The sample is cut to the 13-bit domain of G.711. The magnitude is stored as a
// three-bit segment and a four-bit step, and the octet is sent with the even bits
// inverted (XOR 0x55). Silence encodes as 0xD5.
func EncodePCMA(sample int16) byte {
	value := int(sample) >> 3
	mask := byte(0xD5)
	if value < 0 {
		mask, value = 0x55, -value-1
	}
	// value is 0..4095: segment 0 holds 0..31, segment n the values below 32<<n.
	segment := max(bits.Len(uint(value))-5, 0)
	step := value >> max(segment, 1) & 15
	return (byte(segment<<4) | byte(step)) ^ mask
}

// DecodePCMA decodes one octet of G.711 A-law to the middle of its quantization interval.
func DecodePCMA(value byte) int16 {
	value ^= 0x55
	segment := value >> 4 & 7
	magnitude := int(value&15)<<4 + 8
	if segment > 0 {
		magnitude = (magnitude + 0x100) << (segment - 1)
	}
	if value&0x80 == 0 {
		magnitude = -magnitude
	}
	return int16(magnitude)
}
