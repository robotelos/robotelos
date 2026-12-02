// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { notFound } from "next/navigation";

import { ControlApiError } from "~/lib/control-api";

import { getApiPrompt } from "../../../prompts/_lib/server/prompt-api";
import { type PersonalityDetail, isPersonality, toPersonalityDetail } from "../personality-wire";

export type { PersonalityDetail };

/** Loads a personality for the edit page. A prompt of another type, or one that is not there, is a missing page. */
export async function loadPersonality(accountId: string, id: string): Promise<PersonalityDetail> {
  try {
    const prompt = await getApiPrompt(accountId, id);
    if (!isPersonality(prompt)) notFound();
    return toPersonalityDetail(prompt);
  } catch (error) {
    if (error instanceof ControlApiError && (error.status === 404 || error.status === 403)) notFound();
    throw error;
  }
}
