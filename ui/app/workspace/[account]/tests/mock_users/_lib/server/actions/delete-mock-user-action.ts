// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { createWorkspaceAccountPath, default as pathsConfig } from '~/config/paths.config';

import { deleteApiMockUser } from '../mock-user-api';
import { fixtureActionResult } from '../../../../_lib/server/fixture-action-result';

export async function deleteMockUserAction(account: string, id: string, expectedVersion: number, force = false) {
  return fixtureActionResult(async () => {
    await deleteApiMockUser(account, id, expectedVersion, force);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceMockUsers, account), 'page');
  });
}
