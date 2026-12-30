<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->

# The softphone SDK (`voice/softphone`)

> Status: IMPLEMENTED | 2026-12-18 | robotelos/robotelos#716. Verified against `voice/softphone` on `main`: the package, its tests and its `Example`.

`voice/softphone` is a SIP phone in pure Go for tests and tools. It places outgoing calls over UDP, one at a time, speaks G.711 at 8 kHz (PCMU or PCMA, whichever the answer names first) and can send and receive DTMF (RFC 4733). With `Config.Subscriber` it registers itself with IMS AKA (`Register`, `Unregister`) and keeps that registration up; without one, the address it binds and the Service-Route it uses come from a registration made elsewhere, for example by SIPp in the IMS lab.

It is test tooling. It does not run in the production runtime. The evaluation that led to it is [evaluation-xphone-go.md](evaluation-xphone-go.md).

## Who uses it

- `voice/phonelab` wraps it as the two phones of an end-to-end call (two people and the assistant over the IMS core). At its first `Hangup` a phone writes one Info line, `phone call media statistics`, with the Call-ID, the packets received, sent and lost, the fraction lost, the jitter, the codec, whether the answer had `rtcp-mux` and the count of RTCP packets heard from the far end (`complete=false` when `Hangup` gave up before the call was torn down); `Phone.MediaStats` returns the same figures.
- `voice/cmd/phone-caller` runs the lab.
- A person writing a new scenario uses the package directly; `Example` in `voice/softphone/example_test.go` is the shortest path.

The package imports only the standard library, `pion/rtp`, `voice/rtp`, `voice/rtp/jitter`, `voice/rtp/rtcp`, the message package of sipgo and `wmnsk/milenage`. `internal/architecture` enforces that.

## A call

```go
phone, err := softphone.New(softphone.Config{
    Bind:         netip.MustParseAddrPort("192.0.2.10:5060"),   // the registered contact
    Proxy:        netip.MustParseAddrPort("192.0.2.1:5060"),    // the P-CSCF
    Identity:     "sip:alice@ims.example",
    Route:        []string{"<sip:orig@pcscf.ims.example;lr>"},  // the Service-Route of the registration
    MediaTimeout: 5 * time.Second,                              // 0: never
    Listener:     ears{},                                       // nil: NopListener
})
call, err := phone.Dial(ctx, "sip:room@ims.example") // returns once the far end has answered
err = call.Write(frame)                               // live audio: one 20 ms frame, never waits
err = call.Play(ctx, utterance)                       // a whole utterance: returns when it was sent
err = call.SendDTMF(ctx, "1#")
err = call.Hangup(ctx)
```

| Part | What it does |
|---|---|
| `New(Config)` | Validates the configuration. An identity or route that holds characters that could add SIP headers is refused. |
| `Phone.Dial(ctx, target, opts...)` | Refuses a target with such characters. Returns the `*Call` after the answer. A phone holds one call at a time (`ErrBusy`). `WithMediaSections` offers further media sections, see below. |
| `Call.Write(pcm)` | One frame of 20 ms. Never waits; `ErrBufferFull` when the frames before have not gone out. |
| `Call.Play(ctx, pcm)` | A whole utterance. Returns when the last frame was sent. |
| `Call.SendDTMF(ctx, digits)` | Key presses. `ErrNoTelephoneEvent` when the answer of the far end has no telephone-event. |
| `Call.End()` | Ends an answered call and returns at once; BYE and teardown follow in the background. Safe to call from a Listener, and more than once. A call that still rings is cancelled with the ctx of `Dial`, not with `End`. |
| `Call.Hangup(ctx)` | Like `End`, then waits until the call is torn down. Returns nil when the call ended by a hang-up of either side and a BYE that was owed was answered; otherwise it returns `Err`. When ctx ends first, it returns the error of ctx joined with the reason so far, and the teardown finishes in the background. |
| `Call.Done()` / `Call.Err()` | `Done` closes when the call is torn down (sockets and goroutines); `Err` says why. |
| `Call.ID()` | The SIP Call-ID. |
| `Call.MediaSections()` | The answer to the offered media sections, a copy. Empty without `WithMediaSections`. |
| `Call.MediaStats()` | Loss, jitter and packet counts so far, see below. Also after `Done`. |

## What the far end sends

A `Listener` receives it: `Ringing`, `Answered`, `Audio` (one frame of 20 ms), `Sent` (what went out, silence included), `Digit` (once per key press, never also as audio) and `Ended(err)`. Embed `NopListener` to implement only some of them. `Audio` and `Digit` run on goroutines of the call, so hand the frame on quickly. A Listener may call `End` and `Write`; it must not call `Hangup`, `Play` or `SendDTMF`, which wait for the call. `Sent` does not get key presses.

Received audio comes out of a jitter buffer of 3 packets (`voice/rtp/jitter`). Packets that arrive out of order play in order, and a talk spurt starts about 60 ms later than the packets arrived. `at` of `Audio` is the time the frame was released, not the time the packet arrived. Late and duplicate packets are dropped, and they do not keep the media watchdog alive. Key presses do not go through the buffer and are not delayed. `Audio` and `Digit` never run at the same time.

## Reports and statistics

`Call.MediaStats()` returns what the phone has measured so far. It may be called at any time, also after `Done`.

| Field | Meaning |
|---|---|
| `PacketsReceived` | RTP packets of the far end, key presses and duplicates included. |
| `PacketsLost` | Expected less received; negative when duplicates exceed the loss. |
| `FractionLost` | 0 to 1 over the whole stream. |
| `Jitter` | The interarrival jitter of RFC 3550 A.8. The packets of a held key share one timestamp, so a key press of the far end raises it for a while. |
| `PacketsSent` | RTP packets of the phone, key presses included. |
| `Codec` | `PCMU` or `PCMA`, the audio format of the answer. |
| `RTCPMux` | The audio section of the answer carried `a=rtcp-mux`. Without it, RTCP that the far end sends to the port above the audio is not heard. |
| `RTCPReceived` | RTCP packets (not datagrams) that parsed, from the audio address and the RTCP address of the far end, over the whole call and for any SSRC. A datagram with a malformed part counts none, and RTP does not count. |

Loss is counted at the socket, before the jitter buffer: a packet that comes too late to be played is not lost here. Every RTP packet from the audio address counts, whatever its payload type, so a key press is not loss. The receive figures belong to the current SSRC of the far end. A new SSRC starts them again, and so does a jump of the sequence number of 3000 or more (or 100 or more back) that the next packet confirms.

The phone sends an RTCP report about every 5 seconds: a sender report with the loss and jitter of the far end's stream (a receiver report as long as it has sent nothing) and a random CNAME. When the call ends it sends one last report with a BYE, before the SIP BYE, and no RTCP after it. Audio that was already due may still follow. RTCP of the far end is counted (`RTCPReceived`) and read for the time of its sender reports, and nothing else of it is used; it does not feed the media watchdog, and its BYE does not end the call.

When the far end has answered, the phone writes one Info line, `phone: answer media`, to `Config.Log`: `call_id`, `codec` (`PCMU` or `PCMA`), `rtcp_mux` and `audio` (the address and port that the answer names for the audio). It is written before further media sections are read, so also for a call that fails on them, but not for an answer without usable audio.

The offer has `a=rtcp-mux` (RFC 5761). Where the reports go depends on the audio section of the answer:

| Answer | Reports go to |
|---|---|
| `a=rtcp-mux` | the audio address |
| `a=rtcp:<port>`, with or without `IN IP4 <address>` | that port, at the address of the line or else of the audio |
| neither, or an `a=rtcp` that is malformed, names port 0, IPv6 or an unusable address | the port above the audio port |

Limits: the phone always sends RTCP from its audio socket and has no second one. Without rtcp-mux, reports that the far end sends to the port above the phone's audio port are not received. When the answer has neither line and its audio port is 65535, there is no port above it, and the phone sends no RTCP.

## A feature tag in the registration

`Config.FeatureTag` adds one feature tag (RFC 3840) to the Contact of every REGISTER of a phone with a `Subscriber`, the refresh and the de-REGISTER included: `;name="value"`, or `;name` when `Value` is empty. No other request carries it. The phone writes the quotes. `New` refuses a `Value` without a `Name`, a tag without a `Subscriber`, a `Name` that is not `+`, a letter and then letters, digits and `! ' . % -`, and a `Value` with characters other than letters, digits and ``- . % * _ + ` ' ~``. So comma lists, `<...>` strings, `!` and `:` are refused in a value; give `:` percent-encoded. The tag counts towards the 1300-byte limit of a REGISTER: a long one can make the authenticated REGISTER too large only after the challenge.

## Further media sections

A caller that runs a stream of its own next to the audio, for example a data channel, negotiates it in the same call:

```go
call, err := phone.Dial(ctx, "sip:room@ims.example", softphone.WithMediaSections(softphone.MediaSection{
    Media: "application", Port: 40000, Protocol: "UDP/DTLS/SCTP",
    Formats:    []string{"webrtc-datachannel"},
    Attributes: []string{"setup:actpass", "sctp-port:5000"},          // without "a="
}))
answered := call.MediaSections() // one per offered section, in order
```

The phone only writes and reads the SDP. The caller binds its own socket for `Port` on the IP of `Config.Bind` and runs the protocol, its security included. The sections follow the audio in the offer and have no `c=` line of their own; the INVITE limit of 1300 bytes applies to the whole offer.

- Refused before anything is sent: `audio` as the media, port 0, no format, a media or format that is not an SDP token, a protocol that is not tokens and `/`, an empty attribute, and any control character.
- Each `AnsweredSection` has the media, protocol, formats, address, `Rejected`, the attributes of the section and, apart from them, those of the session (`SessionAttributes`, for example `fingerprint` and `setup`). A section answered with port 0 or left out is `Rejected`.
- The call fails like an answer without audio (before `Answered`, then ACK and BYE) when the audio is not the first section, there are more sections than offered, a section differs in media or protocol, its `m=` line is malformed, or an accepted section has no usable IPv4 address. A section with `c=` lines of its own never falls back to the address of the session.

Without `WithMediaSections` the offer is the audio part alone (PCMU, PCMA, telephone-event, rtcp-mux) and only the audio of the answer is read. One difference in that reading: a section answered with port 0 no longer passes its `c=` line and telephone-event on to a later audio section.

## How a call ends

Whatever the reason, the call tears itself down, closes `Done`, and `Err` is one of:

| `Err` | Reason |
|---|---|
| `ErrHungUp` | This side ended it. |
| `ErrRemoteHangup` | The far end sent BYE. |
| `ErrMediaInactive` (wrapped) | No audio from the far end for `MediaTimeout`. |
| a failed BYE, joined to the reason | The BYE that follows a hang-up or a media timeout was not answered in time or could not be sent. |

`Dial` returns `ErrBusy` or an error for an invalid target as they are. Once a call has started and then fails, it returns `*DialError{CallID, Err}`; `Err` can be the error of `ctx`, a transport error, a `*RefusedError{Status, Reason}` (a final answer of 300 or above), `ErrRemoteHangup`, a malformed answer or the timeout for no answer. Use `errors.As`. Nothing is left to clean up after a failed `Dial`.

## Security

The phone takes SIP only from the IP of the proxy and audio only from the address in the answer of the far end. RTCP is taken from that address and from the RTCP address of the answer. It has no TLS, no SRTP and no IPsec security association, so a P-CSCF that requires one refuses it; the IMS lab runs on a private network.

## Limits

G.711 at 8 kHz only: PCMU and PCMA. The offer lists both, and the first of them in the format list of the answer is used for sending and receiving; an answer with neither fails the call. Packets of the other one are dropped and do not feed the media watchdog. UDP only, IPv4 only, one call at a time. Registration is IMS AKA only, over UDP. Wider audio and a mobile facade are not built.
