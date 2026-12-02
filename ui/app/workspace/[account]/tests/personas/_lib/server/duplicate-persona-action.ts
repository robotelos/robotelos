// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { createWorkspaceAccountPath, default as pathsConfig } from '~/config/paths.config';

import { duplicateApiPersona } from './persona-api';
import { fixtureActionResult } from '../../../_lib/server/fixture-action-result';

export async function duplicatePersonaAction(account: string, id: string) {
  return fixtureActionResult(async () => {
    const duplicated = await duplicateApiPersona(account, id);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePersonas, account), 'page');
    return duplicated;
  });
}
