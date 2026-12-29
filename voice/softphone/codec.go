// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package softphone

import "github.com/robotelos/robotelos/voice/rtp"

// codec is a G.711 audio format of the phone: the static payload type of RFC 3551 and the conversion of one sample.
type codec struct {
	name        string // "PCMU" or "PCMA"
	payloadType byte
	encode      func(int16) byte
	decode      func(byte) int16
}

var (
	pcmu = codec{name: "PCMU", payloadType: 0, encode: rtp.EncodePCMU, decode: rtp.DecodePCMU}
	pcma = codec{name: "PCMA", payloadType: 8, encode: rtp.EncodePCMA, decode: rtp.DecodePCMA}
)

// codecOfFormat returns the codec of the payload type that an m= line names, and false for any other.
func codecOfFormat(format string) (codec, bool) {
	switch format {
	case "0":
		return pcmu, true
	case "8":
		return pcma, true
	}
	return codec{}, false
}

func (k codec) encodeFrame(pcm []int16) []byte {
	out := make([]byte, len(pcm))
	for i, v := range pcm {
		out[i] = k.encode(v)
	}
	return out
}

func (k codec) decodeFrame(payload []byte) []int16 {
	pcm := make([]int16, len(payload))
	for i, v := range payload {
		pcm[i] = k.decode(v)
	}
	return pcm
}
