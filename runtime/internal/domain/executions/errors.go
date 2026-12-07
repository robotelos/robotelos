// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

package executions

import (
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func invalidArgument(message string, cause ...error) error {
	if len(cause) > 0 && cause[0] != nil {
		return status.Errorf(codes.InvalidArgument, "%s: %v", message, cause[0]) //nolint:wrapcheck // the gRPC status is the response; the cause is folded into its message
	}
	return status.Error(codes.InvalidArgument, message)
}

func notFound(resource string, cause error) error {
	return status.Errorf(codes.NotFound, "%s not found: %v", resource, cause) //nolint:wrapcheck // the gRPC status is the response; the cause is folded into its message
}

func internal(operation string, cause error) error {
	return status.Error(codes.Internal, fmt.Sprintf("%s: %v", operation, cause))
}
