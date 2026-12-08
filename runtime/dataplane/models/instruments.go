// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package models

import "github.com/robotelos/robotelos/runtime/internal/obs"

// CreateInstruments creates the instruments of the model calls and records nothing: the check of
// the dashboards reads their names from it.
func CreateInstruments(p obs.Providers) { newCallTelemetry(p, nil, nil) }
