# Asterisk ARI lab control

The controller creates a fixed `ulaw` RTP channel independently of the already established human bridge. Bind a media socket before requesting the channel. The lab supplies the reachable advertised socket address, a registered Stasis app and a dedicated ARI account. See [Asterisk External Media](https://docs.asterisk.org/Development/Reference-Information/Asterisk-Framework-and-API-Examples/External-Media-and-ARI/).

1. Reserve a stable, unique channel ID in the calling controller before `Create`. On an unclear result use `Exists` to investigate that ID. Do not retry allocation with a different ID.
2. Use `Peer` to obtain the Asterisk RTP address. Prepare the native media leg and validate admission and announcement via the caller's policy.
3. Call `Attach` on the existing human bridge. Use `Attached` for ambiguous membership outcomes.
4. Close the local media gate before calling `Remove`. Reconcile unclear deletion with `Exists`. The client only deletes the provided assistant channel and leaves human bridge ownership with the lab.

`go test ./voice/asterisk` verifies the control request and error contract against an HTTP fixture. Exercise the same sequence against a provisioned Asterisk lab and verify two-way decoded RTP and continuing human audio for [Epic #449](https://github.com/robotelos/robotelos/issues/449).

## Real mixer exercise

Provision a dedicated Asterisk lab host with its HTTP server, ARI user, Stasis WebSocket, mixing bridge and External Media modules enabled. Record the Asterisk version with the run. Supply the ARI URL (including `/ari`) in `ROBOTELOS_TEST_ASTERISK_ARI`; the client accepts plain `http` only for a loopback host (`localhost`, 127.0.0.0/8, `::1`) and requires `https` otherwise, credentials through `ROBOTELOS_TEST_ASTERISK_ARI_USER` and `ROBOTELOS_TEST_ASTERISK_ARI_PASSWORD`, and the reachable test runner address in `ROBOTELOS_TEST_ASTERISK_RTP_HOST`. Keep the test instance and RTP path isolated.

Run `go test -tags integration ./voice/asterisk -run '^TestExternalMediaMixer$' -v -count=1`. The test runs the common media cases of `voice/mediatest`. Each case opens its own Stasis application, creates one temporary mixing bridge and uses two controlled RTP endpoints as the humans. The cases check decoded audio between the humans before activation, bidirectional assistant audio and mix-minus after attach, a repeated attach and a repeated removal, human audio plus channel inventory after assistant removal, and the number of human audio frames lost over the whole sequence. After a repeated attach, every frame between the humans counts for about one second; the assistant may take up to 4 seconds to hear and to be heard again, and only frames after that count for it. Each tone must then be as loud as before at everybody who hears it, and audio of which every packet arrives twice all the time fails every case. The comment of the package `voice/mediatest` lists what the cases do not find. After a removal the assistant must be silent for both humans and must no longer hear them. This is mixer evidence using synthetic RTP participants. Real SIP and ISC calls remain separate acceptance tests.

The CI workflow also runs `TestSIPCallMixer` with two loopback PJSIP endpoints. To run it against the isolated lab, set `ROBOTELOS_TEST_ASTERISK_SIP` to its loopback UDP listener and use the workflow's PJSIP and dialplan configuration. Verify that both human SIP dialogs are established before the assistant RTP leg is added.

The native gateway composition test records independently observed audio and cleanup checks when `ROBOTELOS_TEST_TELEPHONY_EVIDENCE` names a writable file. Run `robotelos-e2e telephony EVIDENCE.json` or `robotelos test telephony EVIDENCE.json` to grade that file. CI saves the SIP-lab observations and their grade in its `telephony-sip-lab` artifact. The evidence contains check outcomes with no captured media, transcripts or signaling payloads.
