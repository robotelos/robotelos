// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { createWorkspaceAccountPath, default as pathsConfig } from '~/config/paths.config';
import { ControlApiError } from '~/lib/control-api';

import { deleteApiPersona } from './persona-api';
import { personaRefusal } from './persona-refusal';

export async function deletePersonaAction(account: string, id: string, expectedVersion: number, force = false) {
  try {
    await deleteApiPersona(account, id, expectedVersion, force);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePersonas, account), 'page');
    return { success: true as const };
  } catch (error) {
    if (error instanceof ControlApiError) return personaRefusal(error);
    throw error;
  }
}
