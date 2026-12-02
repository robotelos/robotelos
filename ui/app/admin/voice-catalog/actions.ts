// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { ControlApiError, controlApi } from '~/lib/control-api';

export async function setVoiceCuratedAction(input: { voiceIds: string[]; isCurated: boolean }) {
  const response = await controlApi<{ updated: number }>("/api/v1/admin/voice-catalog:curate", {
    method: 'POST',
    body: { voiceIds: input.voiceIds, isCurated: input.isCurated },
  });
  revalidatePath('/admin/voice-catalog');
  return response;
}

export type SyncVoiceCatalogResult =
  | { success: true; provider: string; seen: number; upserted: number; withdrawn: number; listingCoverage: string }
  | { success: false; message: string };

/**
 * A refused sync is returned, not thrown: Next.js replaces the message of a thrown server action error with an opaque
 * digest in production, and the message (the URL called, the provider's code) is what an administrator acts on.
 */
export async function syncVoiceCatalogAction(): Promise<SyncVoiceCatalogResult> {
  try {
    const response = await controlApi<{
      provider: string;
      seen: number;
      upserted: number;
      withdrawn: number;
      listingCoverage: string;
    }>("/api/v1/admin/voice-catalog:sync", { method: 'POST', body: {} });
    revalidatePath('/admin/voice-catalog');
    return { success: true, ...response };
  } catch (error) {
    if (error instanceof ControlApiError && error.grpcCode === 9) {
      return { success: false, message: error.message };
    }
    throw error;
  }
}
