// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { createWorkspaceAccountPath, default as pathsConfig } from '~/config/paths.config';
import { ControlApiError } from '~/lib/control-api';

import { WriteMockUserUpdateSchema } from '../../schema/write-mock-user.schema';
import { getApiMockUser, updateApiMockUser } from '../mock-user-api';

export async function updateMockUserAction(account: string, id: string, input: unknown, expectedVersion: number) {
  try {
    const data = WriteMockUserUpdateSchema.parse(input);
    const existing = await getApiMockUser(account, id);
    const updated = await updateApiMockUser(account, id, {
      name: data.name,
      description: data.description ?? '',
      userId: data.user_id,
      actorKind: existing.actorKind,
      scope: data.scope,
      linkedAuthUserId: data.linked_auth_user_id ?? '',
    }, expectedVersion);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceMockUsers, account), 'page');
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceMockUser.replace(':id', id), account), 'page');
    return { success: true as const, mockUser: updated };
  } catch (error) {
    if (error instanceof ControlApiError) return { success: false as const, error: error.message };
    throw error;
  }
}
