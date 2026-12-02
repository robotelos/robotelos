// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { ControlApiError } from "~/lib/control-api";

export type FixtureActionResult<T = undefined> =
  | { success: true; data: T }
  | { success: false; error: string };

// Expected Control API refusals are returned as plain data because Next.js
// redacts errors thrown across a production server-action boundary.
export async function fixtureActionResult<T>(work: () => Promise<T>): Promise<FixtureActionResult<T>> {
  try {
    return { success: true, data: await work() };
  } catch (error) {
    if (error instanceof ControlApiError) return { success: false, error: error.message };
    throw error;
  }
}
