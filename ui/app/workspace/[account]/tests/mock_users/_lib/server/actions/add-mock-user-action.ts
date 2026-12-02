// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { createWorkspaceAccountPath, default as pathsConfig } from '~/config/paths.config';

import { WriteMockUserSchema } from '../../schema/write-mock-user.schema';
import { createApiMockUser, type MockUserSpec } from '../mock-user-api';
import { fixtureActionResult } from '../../../../_lib/server/fixture-action-result';

export async function addMockUserAction(account: string, input: unknown) {
  return fixtureActionResult(async () => {
    const data = WriteMockUserSchema.parse(input);
    const spec: MockUserSpec = {
      name: data.name,
      description: data.description ?? '',
      userId: data.user_id,
      actorKind: data.actor_kind,
      scope: data.scope,
      linkedAuthUserId: data.linked_auth_user_id ?? '',
    };
    const created = await createApiMockUser(account, spec);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceMockUsers, account), 'page');
    return created;
  });
}
