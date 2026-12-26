# Native RTP lab transport

Use this adapter with a bound UDP socket and a configured external media peer. It sends fixed 20 ms G.711 PCMU frames on a paced RTP stream. Inbound audio is converted to 16 kHz PCM and outbound audio comes from the voice gateway's 24 kHz playout. The adapter checks the remote address, RTP format and stream SSRC. A new SSRC or a sequence jump from the peer re-syncs the stream after two consecutive packets, as in RFC 3550 A.1. Socket errors other than a close are skipped until 50 occur in a row. It drops late packets and inserts bounded silence for small gaps in a continuous stream. Interrupt discards queued local frames.

This profile is for isolated labs. The call controller handles participant authorization and owns the transport lifetime. The profile uses plain RTP with a single peer and fixed G.711 parameters. SDP negotiation, SRTP, RTCP and a jitter buffer are not there: the adapter neither sends nor reads RTCP, and it drops a late packet instead of putting it in order. Asterisk or IMS conformance requires separate evidence.

## Parts beside the Transport

Three parts sit beside the Transport as separate packages with their own unit tests. The Transport uses none of them and keeps its own late-packet drop. All three are wired into `voice/softphone`: received audio comes out of a buffer of 3 packets, and the phone sends RTCP reports and keeps receive statistics. The Transport stays unwired.

- `alaw.go`: `EncodePCMA` and `DecodePCMA`, G.711 A-law for payload type 8. The tests compare all 256 codes with the G.711 table and bound the round-trip error of every 16-bit sample by half a quantization step. `voice/softphone` uses it when the SIP answer chooses PCMA.
- `jitter`: a buffer for the packets of one SSRC that releases them in sequence order. It counts packets, not time: it holds Depth packets before the first release and never more than Capacity. `Push` reports whether the packet was inserted. It drops late and duplicate packets, and restarts after two packets far outside the window whose sequence numbers follow each other directly (RFC 3550 A.1 windows).
- `rtcp`: building and parsing SR, RR, SDES (CNAME), BYE, PLI and FIR, including compound packets; other types are kept raw. `Stats` keeps the receiver statistics of RFC 3550 A.1, A.3 and A.8 (loss, fraction lost, jitter) and the sender counts of an SR; `Snapshot` reads them without starting a new report interval, and `SkipProbation` counts a source from its first packet. Every time is passed in. `voice/softphone` uses it for its reports and for `Call.MediaStats`.

The three are adapted from xphone-go (MIT); see `THIRD_PARTY_NOTICES.md`.

`wire_test.go` reads and writes the bytes on UDP loopback without Pion, so an error in the packet library cannot hide on both sides. It covers only the RTP data packets of this fixed PCMU profile:

- Outbound: each packet has 172 bytes, version 2, payload type 0, no padding, extension or CSRC, one SSRC, and the next sequence number. The marker is on the first packet and on the first one after a pause; the test makes pauses of about five ticks. The timestamp counts 160 for each 20 ms tick and goes on during a pause, also after several pauses. No packet comes before its tick, also not after a pause. Interrupt and Close stop the queued audio.
- Inbound: a CSRC list, a header extension and padding are taken off, and the packet is played when 160 bytes of audio remain. A packet with less or more than 160 bytes of audio, from another address or with another payload type is dropped, and so is a late or repeated one. Sequence number and timestamp may wrap.

The test has no upper bound for jitter or delay, because that depends on the machine.

Run `go test ./voice/rtp/...` for the PCMU and A-law vectors, the UDP loopback tests and the tests of the jitter buffer and RTCP. See [Epic #449](https://github.com/robotelos/robotelos/issues/449) for the conference and IMS acceptance gates.
