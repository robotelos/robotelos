// SPDX-FileCopyrightText: 2026 x-phone
// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: MIT
//
// Adapted from dtmf.go of github.com/x-phone/xphone-go v0.7.0. The notice of that project:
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

package softphone

import "encoding/binary"

// offeredEvents is the payload type that the offer gives telephone-event. The far end may answer with another one; that one is used.
const offeredEvents = 101

const (
	// keyUpdates is how many packets a key press has before its end: 100 ms held.
	keyUpdates = 5
	// endRepeats is how often the end of a key press is sent (RFC 4733, 2.5.1.4).
	endRepeats = 3
	// keyVolume is the power level of a sent key, in -dBm0.
	keyVolume = 10
)

// dtmfCodes are the RFC 4733 event codes of the keys.
var dtmfCodes = map[rune]byte{
	'0': 0, '1': 1, '2': 2, '3': 3, '4': 4, '5': 5, '6': 6, '7': 7, '8': 8, '9': 9,
	'*': 10, '#': 11, 'A': 12, 'B': 13, 'C': 14, 'D': 15,
}

// dtmfDigits are the keys of the RFC 4733 event codes.
var dtmfDigits = [...]string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "*", "#", "A", "B", "C", "D"}

// encodeDTMF writes the payload of one telephone-event packet.
func encodeDTMF(code byte, end bool, duration uint16) []byte {
	payload := []byte{code, keyVolume, 0, 0}
	if end {
		payload[1] |= 0x80
	}
	binary.BigEndian.PutUint16(payload[2:4], duration)
	return payload
}

// decodeDTMF reads the key of a telephone-event payload. ok is false for a short payload and for an event that is not a key.
func decodeDTMF(payload []byte) (digit string, ok bool) {
	if len(payload) < 4 || int(payload[0]) >= len(dtmfDigits) {
		return "", false
	}
	return dtmfDigits[payload[0]], true
}

// keyPress is one key being sent: keyUpdates packets while it is held, then its end endRepeats times. All have the timestamp of the
// start.
type keyPress struct {
	code  byte
	start uint32
	sent  int
	done  chan struct{} // closed after the last packet, when this is the last key of a SendDTMF
}

// next returns the payload of the next packet; last is true for the final one.
func (k *keyPress) next() (payload []byte, first, last bool) {
	k.sent++
	held := min(k.sent, keyUpdates)
	return encodeDTMF(k.code, k.sent > keyUpdates, uint16(held*FrameSamples)), k.sent == 1, k.sent == keyUpdates+endRepeats
}
