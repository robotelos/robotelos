// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package isc

// Result says what the Application Server did with one packet. It is a closed set, so it can label a counter.
type Result string

// The results. An "answered" message got an answer of our own; a "dropped" one got none.
const (
	ForwardedRequest  Result = "forwarded_request"
	ForwardedResponse Result = "forwarded_response"
	Answered200       Result = "answered_200"
	Answered483       Result = "answered_483"
	Answered500       Result = "answered_500"
	Answered503       Result = "answered_503"
	// DroppedUntrusted is a packet from an address that is no configured core server. It was not parsed.
	DroppedUntrusted Result = "dropped_untrusted"
	// DroppedMalformed is a packet that is no SIP message we can handle.
	DroppedMalformed Result = "dropped_malformed"
	// DroppedVia is a request without a usable Via entry, or a response whose first Via entry is not ours.
	DroppedVia Result = "dropped_via"
	// DroppedRoute is an ACK with wrong routes.
	DroppedRoute Result = "dropped_route"
	// DroppedLoop is an ACK whose Max-Forwards is 0.
	DroppedLoop Result = "dropped_loop"
	// DroppedOwnACK is the ACK for an answer of our own. It ends here.
	DroppedOwnACK Result = "dropped_own_ack"
	// SendFailed is a message we could not send to the core.
	SendFailed Result = "send_failed"
)

// Direction says for which side of the call the core asked us, from sescase in P-Served-User.
type Direction string

// The directions. A response and a request without a known sescase are DirectionUnknown.
const (
	Originating      Direction = "originating"
	Terminating      Direction = "terminating"
	DirectionUnknown Direction = "unknown"
)

// methodUnknown labels a packet whose SIP method was not read, methodOther a method outside the known set. The set is
// closed, because the method comes from the network and would otherwise create any number of counters.
const (
	methodUnknown = "unknown"
	methodOther   = "other"
)

// Event describes one handled packet. It carries no data that identifies a person or a call.
type Event struct {
	Result    Result
	Direction Direction
	Method    string
}

// Observer is told about every packet and every read error. Both calls come from the read loop.
type Observer interface {
	Message(Event)
	ReadError()
}
