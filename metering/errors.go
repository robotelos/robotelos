// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package metering

import (
	"errors"
	"fmt"
)

// The kinds of failure every port reports. An error wraps exactly one of them; test with errors.Is.
var (
	// ErrNotFound means the service has no such customer, entitlement, subscription or plan.
	ErrNotFound = errors.New("not found")
	// ErrInvalid means the request is not valid: a key, a decimal or a value the service or the SDK refuses before sending.
	ErrInvalid = errors.New("invalid argument")
	// ErrConflict means the state moved: a version or a subscription is no longer the one the caller read, or the thing exists.
	ErrConflict = errors.New("conflict")
	// ErrFailedPrecondition means the service refused the request in the state things are in, for example publishing a plan that
	// is not a draft or cancelling a subscription that is being replaced. The error text carries the service's reason.
	ErrFailedPrecondition = errors.New("failed precondition")
	// ErrUnavailable means the service could not be reached or answered with a server error. The caller shows an error and does
	// not guess a figure; repeating the request is safe where the port says it is idempotent.
	ErrUnavailable = errors.New("the metering service is unavailable")
	// ErrRejected means the service refused the request as invalid and sending it again unchanged will not help.
	ErrRejected = errors.New("the metering service refused the request")
	// ErrManagedByPlan means a subscription's plan manages the entitlement, so its grants cannot be created or voided by hand.
	ErrManagedByPlan = errors.New("the entitlement is managed by a plan")
)

// Errorf returns an error that wraps kind and says what happened.
func Errorf(kind error, format string, args ...any) error {
	return fmt.Errorf("%w: %s", kind, fmt.Sprintf(format, args...))
}
