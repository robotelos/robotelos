// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { toVersionWithEnvironments } from "../skill-wire";
import { listApiSkillVersions } from "./skill-api";

export type SkillVersionWithEnvironments = ReturnType<typeof toVersionWithEnvironments>;

export async function loadSkillVersions(accountId: string, skillId: string): Promise<SkillVersionWithEnvironments[]> {
  return (await listApiSkillVersions(accountId, skillId)).map(toVersionWithEnvironments);
}
