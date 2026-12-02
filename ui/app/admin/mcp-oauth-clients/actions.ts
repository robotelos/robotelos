// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { z } from 'zod';

import { ControlApiError, controlApi } from '~/lib/control-api';

import { MAX_CLIENT_STATUS_BATCH } from './_lib/status-batch-limit';

// The Control API refuses a caller who is not a platform administrator and says why; an expected refusal comes back as
// data, because Next.js redacts an error thrown across a server action boundary.
async function answer<T extends object>(work: () => Promise<T>): Promise<({ success: true } & T) | { success: false; error: string }> {
  try {
    return { success: true, ...(await work()) };
  } catch (error) {
    if (error instanceof ControlApiError) return { success: false, error: error.message };
    throw error;
  }
}

const SetClientsStatusSchema = z.object({
  clientIds: z.array(z.string().trim().min(1)).min(1).max(MAX_CLIENT_STATUS_BATCH),
  status: z.enum(['pending', 'trusted', 'blocked']),
});

/**
 * Platform administrators only: review one or more self-registered MCP clients. Registration is open by design; this is
 * the trust gate on top of it. 'trusted' lets the client change things (its tokens get mcp:write), 'pending' lets it
 * read, 'blocked' disables it. Accepts a batch so one decision applies to a selection; a row's buttons pass one id.
 */
export async function setMcpOAuthClientsStatusAction(input: unknown) {
  return answer(async () => {
    const data = SetClientsStatusSchema.parse(input);
    const ids = Array.from(new Set(data.clientIds));
    let updated = 0;
    for (const id of ids) {
      try {
        await controlApi<void>(`/api/v1/admin/mcp-oauth-clients/${encodeURIComponent(id)}/status`, { method: 'PUT', body: { status: data.status } });
        updated += 1;
      } catch (error) {
        // A client can be deleted between listing it and acting on it.
        if (!(error instanceof ControlApiError && error.status === 404)) throw error;
      }
    }
    revalidatePath('/admin/mcp-oauth-clients');
    return { updated };
  });
}

const DeleteClientsSchema = z.object({
  clientIds: z.array(z.string().trim().min(1)).min(1).max(MAX_CLIENT_STATUS_BATCH),
});

/**
 * Platform administrators only: delete client registrations. This is not a ban: registration is open, so the same
 * software can register again under a new client id. Block a client to stop it, delete it once it is inert.
 */
export async function deleteMcpOAuthClientsAction(input: unknown) {
  return answer(async () => {
    const data = DeleteClientsSchema.parse(input);
    const ids = Array.from(new Set(data.clientIds));
    let deleted = 0;
    for (const id of ids) {
      try {
        await controlApi<void>(`/api/v1/admin/mcp-oauth-clients/${encodeURIComponent(id)}`, { method: 'DELETE' });
        deleted += 1;
      } catch (error) {
        if (!(error instanceof ControlApiError && error.status === 404)) throw error;
      }
    }
    revalidatePath('/admin/mcp-oauth-clients');
    return { deleted };
  });
}