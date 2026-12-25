// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package rtp

import "testing"

// alawTable is the decoded value of every A-law octet, written out from the definition in ITU-T G.711,
// not computed by the code under test. For an octet c, let a = c XOR 0x55, the sign bit P = a&0x80
// (set means positive), the segment S = (a>>4)&7 and the step Q = a&15. In the 13-bit domain of G.711
// the decoded magnitude is the middle of the interval of (S, Q):
//
//	S = 0:  2Q + 1
//	S > 0:  (2Q + 33) << (S-1)
//
// and the 16-bit value is that times 8. Worked entries, checked by hand:
//
//	0xD5: a = 0x80, P set, S = 0, Q = 0:   (0+1)*8           = 8       (silence)
//	0x55: a = 0x00, P clear, S = 0, Q = 0:                    -8
//	0x80: a = 0xD5, P set, S = 5, Q = 5:   (10+33)<<4 = 688;  688*8  = 5504
//	0xAA: a = 0xFF, P set, S = 7, Q = 15:  (30+33)<<6 = 4032; 4032*8 = 32256 (largest)
//	0xE5: a = 0xB0, P set, S = 3, Q = 0:   33<<2 = 132;       132*8  = 1056
//	0x45: a = 0x10, P clear, S = 1, Q = 0: 33<<0 = 33;        33*8   = 264, negative
var alawTable = [256]int16{
	-5504, -5248, -6016, -5760, -4480, -4224, -4992, -4736, // 0x00-0x07
	-7552, -7296, -8064, -7808, -6528, -6272, -7040, -6784, // 0x08-0x0F
	-2752, -2624, -3008, -2880, -2240, -2112, -2496, -2368, // 0x10-0x17
	-3776, -3648, -4032, -3904, -3264, -3136, -3520, -3392, // 0x18-0x1F
	-22016, -20992, -24064, -23040, -17920, -16896, -19968, -18944, // 0x20-0x27
	-30208, -29184, -32256, -31232, -26112, -25088, -28160, -27136, // 0x28-0x2F
	-11008, -10496, -12032, -11520, -8960, -8448, -9984, -9472, // 0x30-0x37
	-15104, -14592, -16128, -15616, -13056, -12544, -14080, -13568, // 0x38-0x3F
	-344, -328, -376, -360, -280, -264, -312, -296, // 0x40-0x47
	-472, -456, -504, -488, -408, -392, -440, -424, // 0x48-0x4F
	-88, -72, -120, -104, -24, -8, -56, -40, // 0x50-0x57
	-216, -200, -248, -232, -152, -136, -184, -168, // 0x58-0x5F
	-1376, -1312, -1504, -1440, -1120, -1056, -1248, -1184, // 0x60-0x67
	-1888, -1824, -2016, -1952, -1632, -1568, -1760, -1696, // 0x68-0x6F
	-688, -656, -752, -720, -560, -528, -624, -592, // 0x70-0x77
	-944, -912, -1008, -976, -816, -784, -880, -848, // 0x78-0x7F
	5504, 5248, 6016, 5760, 4480, 4224, 4992, 4736, // 0x80-0x87
	7552, 7296, 8064, 7808, 6528, 6272, 7040, 6784, // 0x88-0x8F
	2752, 2624, 3008, 2880, 2240, 2112, 2496, 2368, // 0x90-0x97
	3776, 3648, 4032, 3904, 3264, 3136, 3520, 3392, // 0x98-0x9F
	22016, 20992, 24064, 23040, 17920, 16896, 19968, 18944, // 0xA0-0xA7
	30208, 29184, 32256, 31232, 26112, 25088, 28160, 27136, // 0xA8-0xAF
	11008, 10496, 12032, 11520, 8960, 8448, 9984, 9472, // 0xB0-0xB7
	15104, 14592, 16128, 15616, 13056, 12544, 14080, 13568, // 0xB8-0xBF
	344, 328, 376, 360, 280, 264, 312, 296, // 0xC0-0xC7
	472, 456, 504, 488, 408, 392, 440, 424, // 0xC8-0xCF
	88, 72, 120, 104, 24, 8, 56, 40, // 0xD0-0xD7
	216, 200, 248, 232, 152, 136, 184, 168, // 0xD8-0xDF
	1376, 1312, 1504, 1440, 1120, 1056, 1248, 1184, // 0xE0-0xE7
	1888, 1824, 2016, 1952, 1632, 1568, 1760, 1696, // 0xE8-0xEF
	688, 656, 752, 720, 560, 528, 624, 592, // 0xF0-0xF7
	944, 912, 1008, 976, 816, 784, 880, 848, // 0xF8-0xFF
}

func TestDecodePCMAMatchesTheG711Table(t *testing.T) {
	for code := range 256 {
		if got := DecodePCMA(byte(code)); got != alawTable[code] {
			t.Errorf("DecodePCMA(%#02x) = %d, want %d", code, got, alawTable[code])
		}
	}
}

func TestEncodePCMAReturnsEveryCodeOfItsOwnValue(t *testing.T) {
	for code := range 256 {
		if got := EncodePCMA(alawTable[code]); got != byte(code) {
			t.Errorf("EncodePCMA(%d) = %#02x, want %#02x", alawTable[code], got, code)
		}
		if got := EncodePCMA(DecodePCMA(byte(code))); got != byte(code) {
			t.Errorf("EncodePCMA(DecodePCMA(%#02x)) = %#02x", code, got)
		}
	}
}

func TestEncodePCMASilence(t *testing.T) {
	if got := EncodePCMA(0); got != 0xD5 {
		t.Fatalf("EncodePCMA(0) = %#02x, want 0xd5", got)
	}
}

// halfStep is half the quantization step of the G.711 segment of a 16-bit sample, in 16-bit units.
// The 13-bit magnitude m is s>>3 for s >= 0 and -(s>>3)-1 below, as in the encoder of G.711.
// Segment 0 holds m < 32 and segment n >= 1 holds 16<<n <= m < 32<<n. Segments 0 and 1 step by 2
// in 13 bits, segment n by 2<<(n-1); times 8 for 16 bits and halved, that is 8 for segment 0 and
// 8<<(n-1) for segment n: from 8 up to 512.
func halfStep(s int16) int {
	m := int(s) >> 3
	if m < 0 {
		m = -m - 1
	}
	if m < 32 {
		return 8
	}
	n := 1
	for m >= 32<<n {
		n++
	}
	return 8 << (n - 1)
}

func TestHalfStepCoversTheSegments(t *testing.T) {
	for _, c := range []struct {
		s    int16
		want int
	}{{0, 8}, {255, 8}, {256, 8}, {511, 8}, {512, 16}, {1024, 32}, {32767, 512}, {-1, 8}, {-256, 8}, {-264, 8}, {-32768, 512}} {
		if got := halfStep(c.s); got != c.want {
			t.Errorf("halfStep(%d) = %d, want %d", c.s, got, c.want)
		}
	}
}

func TestPCMARoundTripErrorIsWithinHalfAStep(t *testing.T) {
	for v := -32768; v <= 32767; v++ {
		s := int16(v)
		got := int(DecodePCMA(EncodePCMA(s)))
		if diff := got - v; diff > halfStep(s) || -diff > halfStep(s) {
			t.Fatalf("sample %d decodes to %d: error %d is more than %d", v, got, diff, halfStep(s))
		}
	}
}
