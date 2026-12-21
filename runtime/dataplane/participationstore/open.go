// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package participationstore

import "time"

// Open counts the activations that have not ended, in all accounts and on every media server.
type Open struct {
	Reserved, Active, Closing, WrittenOff int64
	// OldestClosing is how long the oldest closing activation has been closing, on the clock of the database. It is zero when none is.
	OldestClosing time.Duration
}
