// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { controlApi } from "~/lib/control-api";
import type { VoiceCatalogEntry } from "~/lib/voice/voice-catalog";

export async function loadSelectableVoices(accountId: string): Promise<VoiceCatalogEntry[]> {
  const response = await controlApi<{ voices?: VoiceCatalogEntry[] }>(`/api/v1/accounts/${encodeURIComponent(accountId)}/voice-catalog/selectable`);
  return response.voices ?? [];
}
