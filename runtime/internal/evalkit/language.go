// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package evalkit

import "github.com/robotelos/robotelos/runtime/internal/evalkit/evals"

// DetectLanguage says "de" or "en", or "" when it cannot tell. See evals.DetectLanguage.
func DetectLanguage(text string) string { return evals.DetectLanguage(text) }
