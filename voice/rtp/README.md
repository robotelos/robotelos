# Native RTP lab transport

Use this adapter with a bound UDP socket and a configured external media peer. It sends fixed 20 ms G.711 PCMU frames on a paced RTP stream. Inbound audio is converted to 16 kHz PCM and outbound audio comes from the voice gateway's 24 kHz playout. The adapter checks the remote address, RTP format and stream SSRC. A new SSRC or a sequence jump from the peer re-syncs the stream after two consecutive packets, as in RFC 3550 A.1. Socket errors other than a close are skipped until 50 occur in a row. It drops late packets and inserts bounded silence for small gaps in a continuous stream. Interrupt discards queued local frames.

This profile is for isolated labs. The call controller handles participant authorization and owns the transport lifetime. The profile uses plain RTP with a single peer and fixed G.711 parameters. SDP negotiation, SRTP, jitter-buffer reordering and actual Asterisk or IMS conformance require separate evidence.

Run `go test ./voice/rtp` for the PCMU vectors and UDP loopback tests. See [Epic #449](https://github.com/robotelos/robotelos/issues/449) for the conference and IMS acceptance gates.
