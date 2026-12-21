// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package compat tests the program robotelos-ims-as from outside, over UDP on loopback, against cases of the catalog
// in ims/compat/catalog. It has no product code. Its tests write and read SIP with code of their own: an error in the
// SIP library or in the server must not hide itself.
//
// Three peers stand around the server. All have the address 127.0.0.1, because the server trusts and addresses its
// core by IP address, and each has its own port:
//
//   - sender sends the message under test in the profile sip-stateless-proxy
//   - core is the only configured core server; in the profile ims-isc-as-proxy it is also the sender, as in a phone
//     network
//   - other is an address that only a message names
//
// The server answers 500 to a request unless its first Route entry is the server and the second is the core. So every
// case that tests something else has these two entries.
//
// A forwarded message must be the same message: its start line, From, To, Call-ID and CSeq are the ones that were sent.
// An answer must be the answer to the message that was sent, and it must have a tag in To, except a 100. Every case
// checks this, also one with a listed deviation.
//
// A case gives nothing for a pass, the observed behavior for a failure, and an error for a broken test. A failure is
// accepted only if the catalog lists a deviation with the same observation.
//
// "Nothing arrives" is never read from a timeout. After each message the test sends a status request as a marker from
// the same socket. The server reads its socket one message after the other (section 4 of
// docs/architecture/design-ims-application-server.md), so when the answer to the marker is there, the server has
// handled the message before it. After a short grace time for a late message the test puts an end message into the socket
// of each peer and reads up to it. A server that handles messages at the same time would need another method.
//
// A message that comes even later is read in the next exchange, where it is an error, because it does not belong there.
// One closing exchange after the last case does this for the last message. A copy of the last message that arrives after
// the closing exchange is not seen.
//
// The suite has two limits for other servers. It reports two things as wrong that SIP allows:
//
//   - an answer with ;received= added to the Via entry is reported as an answer with a changed Via
//   - a message without Content-Length is reported as an error of the test
//
// It also passes two wrong servers: one that accepts an answer with its own Via entry in second place, and one that takes
// its own host without a port for its own entry. The tests of ims/internal/isc cover both for this product.
//
// The rules for the Via entry that a server adds to a request are other cases of the catalog. They are not judged here.
//
// Wrong servers show that a case can fail: server_test.go has a small proxy that passes all cases, and faults_test.go
// lists which cases each of its faults must fail.
package compat
