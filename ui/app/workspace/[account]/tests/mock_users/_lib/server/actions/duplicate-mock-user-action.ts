// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { createWorkspaceAccountPath, default as pathsConfig } from '~/config/paths.config';

import { duplicateApiMockUser } from '../mock-user-api';
import { fixtureActionResult } from '../../../../_lib/server/fixture-action-result';

export async function duplicateMockUserAction(account: string, id: string) {
  return fixtureActionResult(async () => {
    const duplicated = await duplicateApiMockUser(account, id);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceMockUsers, account), 'page');
    return duplicated;
  });
}
