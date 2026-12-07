// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package engine

import "github.com/robotelos/robotelos/runtime/internal/obs"

// CreateInstruments creates the instruments of the engine and records nothing: the check of the
// dashboards reads their names from it.
func CreateInstruments(p obs.Providers) { newTelemetry(p) }
