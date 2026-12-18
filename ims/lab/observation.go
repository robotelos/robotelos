// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

// Package lab places calls over the IMS core of deploy/ims-lab and checks their way through the Application Server.
//
// The calls need the lab, so they are tests with the build tag imslab: "ims-lab-test isc" runs them in the container
// "runner". The files without the tag hold the rules of the checks, and their tests run anywhere.
package lab

import (
	"errors"
	"fmt"
	"slices"
)

// observation says what was seen instead of the right behavior. The result file holds only these words.
type observation string

const (
	phoneNotReached       observation = "phone-not-reached"
	phoneRangAgain        observation = "phone-rang-again"
	phoneRingsOn          observation = "phone-rings-on"
	phoneNotReady         observation = "phone-not-ready"
	callNotCompleted      observation = "call-not-completed"
	wrongPath             observation = "wrong-path"
	wrongCounters         observation = "wrong-counters"
	nextServiceNotReached observation = "next-service-not-reached"
	serverNotAsked        observation = "server-not-asked"
	serverFailed          observation = "server-failed"
	proofMissing          observation = "proof-missing"
	controlFailed         observation = "control-failed"
	unexpectedError       observation = "unexpected-error"
)

var observations = []observation{
	phoneNotReached, phoneRangAgain, phoneRingsOn, phoneNotReady, callNotCompleted, wrongPath, wrongCounters,
	nextServiceNotReached, serverNotAsked, serverFailed, proofMissing, controlFailed, unexpectedError,
}

// labError is an error with its observation. The text is only for the person who reads the output of the test.
type labError struct {
	seen observation
	text string
}

func (e *labError) Error() string { return e.text }

func problem(seen observation, format string, args ...any) error {
	return &labError{seen: seen, text: fmt.Sprintf(format, args...)}
}

// observationOf returns a word of the list for every error.
func observationOf(err error) observation {
	if known, ok := errors.AsType[*labError](err); ok && slices.Contains(observations, known.seen) {
		return known.seen
	}
	return unexpectedError
}
