// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import "server-only";

import { redirect } from "next/navigation";

import { ControlApiError, controlApi } from "~/lib/control-api";
import type { VoiceCatalogEntry } from "~/lib/voice/voice-catalog";

export interface VoiceCatalogPageData {
  voices: VoiceCatalogEntry[];
  providers: string[];
  lastSyncedAt: string | null;
  /** The URL a sync calls. Read-only: a wrong data-residency host fails as a plain 401 that looks like a bad key. */
  syncEndpoint: string;
}

export async function loadVoiceCatalog(): Promise<VoiceCatalogPageData> {
  try {
    const response = await controlApi<{ voices?: VoiceCatalogEntry[]; lastSyncedAt?: string; syncEndpoint?: string }>("/api/v1/admin/voice-catalog");
    const voices = response.voices ?? [];
    return {
      voices,
      providers: [...new Set(voices.map((voice) => voice.provider))].sort(),
      lastSyncedAt: response.lastSyncedAt ?? null,
      syncEndpoint: response.syncEndpoint ?? "",
    };
  } catch (error) {
    if (error instanceof ControlApiError && (error.status === 401 || error.status === 403)) {
      redirect("/workspace");
    }
    throw error;
  }
}
