//go:build imslab && linux

// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package lab

import (
	"context"
	"fmt"
)

// PrepareSpokenCall registers the two phones and the room in a fresh lab, and writes the files that the services of the
// spoken call read. The settings are those of the container "runner".
func PrepareSpokenCall(ctx context.Context) error {
	l, err := openLab(speechProfiles)
	if err != nil {
		return err
	}
	if err := l.prepare(ctx); err != nil {
		return fmt.Errorf("prepare the spoken call: %w", err)
	}
	return spokenCall{
		domain: l.domain, runnerIP: l.runnerIP, pcscfIP: l.pcscfIP, run: l.directory,
		user: l.subscribers["user"], other: l.subscribers["other"], room: l.subscribers["room"],
		serverSettings: serverSettings(serverHost, l.runnerIP, l.scscfIP, l.domain),
		password:       randomHex(32),
	}.write(speechDirectory)
}
