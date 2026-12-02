// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { type ActionRefusal, actionRefusal } from "~/lib/action-refusal";

import { ControlApiError } from "~/lib/control-api";
import { inUseByAgentMessage, isFailedPrecondition } from "~/lib/refusal-code";

import { fieldsFromDetails } from "../prompt-wire";

/**
 * A refusal the user can act on, as data: a thrown message is replaced by an opaque digest in production
 * builds. Anything that is not the API refusing the request is a fault and is rethrown by the caller.
 */
export function refusalOf(error: unknown): ActionRefusal | null {
  if (!(error instanceof ControlApiError)) return null;
  // FAILED_PRECONDITION (the prompt is in use by an agent) arrives as HTTP 400, like an invalid argument.
  if (isFailedPrecondition(error)) return actionRefusal({ code: "in_use", message: inUseByAgentMessage("prompt", error.message) });
  switch (error.status) {
    case 400:
      return actionRefusal({ code: "prompt_invalid", message: error.message, fields: fieldsFromDetails(error.details) });
    case 403:
      return actionRefusal({ code: "forbidden", message: "Your role may not change prompts." });
    case 404:
      return actionRefusal({ code: "not_found", message: "The prompt no longer exists." });
    case 409:
      return actionRefusal({ code: "name_taken", message: error.message, fields: { name: error.message } });
    default:
      return null;
  }
}
