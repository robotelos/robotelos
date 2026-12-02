// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { cache } from "react";

import { controlApi } from "~/lib/control-api";

/**
 * Asks the Control API whether the caller is a platform administrator. Every admin API checks the same rule again;
 * this answer only decides whether the admin pages are shown at all.
 */
export const isPlatformAdmin = cache(async (): Promise<boolean> => {
  const answer = await controlApi<{ isPlatformAdmin?: boolean }>("/api/v1/admin/status");
  return Boolean(answer.isPlatformAdmin);
});
