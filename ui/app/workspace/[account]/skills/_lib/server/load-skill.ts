// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { notFound } from "next/navigation";

import { ControlApiError } from "~/lib/control-api";

import { type SkillDetail, toSkillDetail } from "../skill-wire";
import { getApiSkill } from "./skill-api";

export type { SkillDetail };

export async function loadSkill(accountId: string, id: string): Promise<SkillDetail> {
  try {
    return toSkillDetail(await getApiSkill(accountId, id));
  } catch (error) {
    // A skill that is not there, or that is a personal skill of another member, is a missing page.
    if (error instanceof ControlApiError && (error.status === 404 || error.status === 403)) notFound();
    throw error;
  }
}
