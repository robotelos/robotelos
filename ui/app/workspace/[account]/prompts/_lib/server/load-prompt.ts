// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { notFound } from "next/navigation";

import { ControlApiError } from "~/lib/control-api";

import { type PromptDetail, toPromptDetail } from "../prompt-wire";
import { getApiPrompt } from "./prompt-api";

export type { PromptDetail };

export async function loadPrompt(accountId: string, id: string): Promise<PromptDetail> {
  try {
    return toPromptDetail(await getApiPrompt(accountId, id), accountId);
  } catch (error) {
    // A prompt that is not there, or that is another member's personal one, is a missing page.
    if (error instanceof ControlApiError && (error.status === 404 || error.status === 403)) notFound();
    throw error;
  }
}
