// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type ActionRefusal, actionRefusal } from "~/lib/action-refusal";

import { ControlApiError } from "~/lib/control-api";

import { classifyAgentRefusal } from "../agent-wire";

/**
 * A refusal the user can act on, as data: a thrown message is replaced by an opaque digest in production
 * builds. Anything that is not the API refusing the request is a fault and is rethrown by the caller. The
 * mapping itself (status, gRPC code, sentence) is `classifyAgentRefusal`, which is unit tested.
 */
export function refusalOf(error: unknown): ActionRefusal | null {
  if (!(error instanceof ControlApiError)) return null;
  const refusal = classifyAgentRefusal({ status: error.status, grpcCode: error.grpcCode, message: error.message, details: error.details });
  return refusal ? actionRefusal(refusal) : null;
}
