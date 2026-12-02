// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import type { ControlApiError } from '~/lib/control-api';
import { conflictFromDetails } from '~/workspace/[account]/agent/_lib/agent-wire';

export type PersonaRefusal =
  | { success: false; error: string; conflict?: undefined }
  | { success: false; error: string; conflict: 'version'; currentVersion: number };

/** A refused change as plain data. Only ErrorInfo VERSION_CONFLICT makes it a version conflict: a taken name is a 409 too. */
export function personaRefusal(error: ControlApiError): PersonaRefusal {
  const moved = conflictFromDetails(error.details);
  return moved
    ? { success: false, error: error.message, conflict: 'version', currentVersion: moved.currentVersion }
    : { success: false, error: error.message };
}
