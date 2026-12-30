// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package bearerauth

import (
	"context"

	"github.com/robotelos/robotelos/runtime/internal/domain/apiidentity"
)

// Caller is the verified caller the AuthFunc attaches to a request context.
// It is read-only for packages outside runtime/: they can read it with
// CallerFromContext but cannot attach one, so a caller still comes only from
// a verified token.
type Caller = apiidentity.Principal

// CallerFromContext returns the verified caller attached by the AuthFunc. It
// reports false when the context carries no caller or a caller without a user.
func CallerFromContext(ctx context.Context) (Caller, bool) {
	return apiidentity.FromContext(ctx)
}
