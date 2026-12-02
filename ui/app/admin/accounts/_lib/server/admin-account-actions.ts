// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';
import { redirect } from 'next/navigation';

import { ControlApiError, controlApi } from '~/lib/control-api';

import { AdminTeamInvitationsSchema, CreateAdminTeamAccountSchema, DeleteAccountSchema, UpdateMemberRoleSchema } from '../schema/admin-account.schema';
import { slugOf } from '../slug';

// The Control API refuses what a caller may not do, and says why; an expected refusal comes back as data, because
// Next.js redacts an error thrown across a server action boundary.
async function answer<T extends object>(work: () => Promise<T>): Promise<({ success: true } & T) | { success: false; error: string }> {
  try {
    return { success: true, ...(await work()) };
  } catch (error) {
    if (error instanceof ControlApiError) return { success: false, error: error.message };
    throw error;
  }
}

export async function createAdminTeamAccountAction(input: unknown) {
  return answer(async () => {
    const data = CreateAdminTeamAccountSchema.parse(input);
    const slug = data.slug ?? slugOf(data.name);
    if (slug.length < 2) throw new ControlApiError(400, 'A slug is required for a name without Latin letters.');
    const account = await controlApi<{ id: string }>('/api/v1/admin/accounts', {
      method: 'POST',
      body: { name: data.name, slug, ownerEmail: data.ownerEmail },
    });
    revalidatePath('/admin/accounts');
    return { account };
  });
}

/** One invitation per email; the response carries each link's token, shown once, since nothing is sent by email. */
export async function createAdminTeamInvitationsAction(input: unknown) {
  return answer(async () => {
    const data = AdminTeamInvitationsSchema.parse(input);
    const invitations: { email: string; token: string }[] = [];
    for (const invitation of data.invitations) {
      const response = await controlApi<{ invitation: { email: string; token: string } }>(
        `/api/v1/admin/accounts/${encodeURIComponent(data.accountId)}/invitations`,
        { method: 'POST', body: { email: invitation.email, role: invitation.role } },
      );
      invitations.push({ email: response.invitation.email, token: response.invitation.token });
    }
    revalidatePath(`/admin/accounts/${data.accountId}`);
    return { invitations };
  });
}

export async function updateMemberRoleAction(input: unknown) {
  return answer(async () => {
    const data = UpdateMemberRoleSchema.parse(input);
    await controlApi<void>(`/api/v1/admin/accounts/${encodeURIComponent(data.accountId)}/members/${encodeURIComponent(data.userId)}`, {
      method: 'PUT',
      body: { role: data.role },
    });
    revalidatePath(`/admin/accounts/${data.accountId}`);
    return {};
  });
}

/** An account that owns nothing is deleted; the API says what blocks any other, and that is shown as it comes. */
export async function deleteAccountAction(input: unknown) {
  const result = await answer(async () => {
    const data = DeleteAccountSchema.parse(input);
    await controlApi<void>(`/api/v1/admin/accounts/${encodeURIComponent(data.accountId)}?${new URLSearchParams({ confirmSlug: data.slug })}`, { method: 'DELETE' });
    revalidatePath('/admin/accounts');
    return {};
  });
  if (result.success) redirect('/admin/accounts');
  return result;
}
