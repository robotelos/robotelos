# Asterisk ARI lab control

The controller creates a fixed `ulaw` RTP channel independently of the already established human bridge. Bind a media socket before requesting the channel. The lab supplies the reachable advertised socket address, a registered Stasis app and a dedicated ARI account. See [Asterisk External Media](https://docs.asterisk.org/Development/Reference-Information/Asterisk-Framework-and-API-Examples/External-Media-and-ARI/).

1. Reserve a stable, unique channel ID in the calling controller before `Create`. On an unclear result use `Exists` to investigate that ID. Do not retry allocation with a different ID.
2. Use `Peer` to obtain the Asterisk RTP address. Prepare the native media leg and validate admission and announcement via the caller's policy.
3. Call `Attach` on the existing human bridge. Use `Attached` for ambiguous membership outcomes.
4. Close the local media gate before calling `Remove`. Reconcile unclear deletion with `Exists`. The client only deletes the provided assistant channel and leaves human bridge ownership with the lab.

`go test ./voice/asterisk` verifies the control request and error contract against an HTTP fixture. Exercise the same sequence against a provisioned Asterisk lab and verify two-way decoded RTP and continuing human audio for [Epic #449](https://github.com/robotelos/robotelos/issues/449).
