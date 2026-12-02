// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { controlApi } from "~/lib/control-api";

/** The id of the signed-in user (GET /api/v1/users/me). */
export async function currentUserId(): Promise<string> {
  const user = await controlApi<{ userId?: string }>("/api/v1/users/me");
  return user.userId ?? "";
}
