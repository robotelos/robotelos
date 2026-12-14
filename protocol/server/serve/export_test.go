// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package serve

import "time"

// SetGRPCGrace shortens the time Shutdown gives gRPC to stop gracefully, so a test need not wait the default.
func SetGRPCGrace(l *Listener, d time.Duration) { l.grpcGrace = d }
