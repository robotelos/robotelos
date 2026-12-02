// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { createWorkspaceAccountPath, default as pathsConfig } from '~/config/paths.config';
import { ControlApiError } from '~/lib/control-api';

import { toPersonaSpec } from '../persona-wire';
import { UpdatePersonaSchema } from '../schema/update-persona.schema';
import { updateApiPersona } from './persona-api';
import { personaRefusal } from './persona-refusal';

export async function updatePersonaAction(account: string, input: unknown, force = false) {
  try {
    const data = UpdatePersonaSchema.parse(input);
    const updated = await updateApiPersona(account, data.id, toPersonaSpec(data), data.version, force);
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePersonas, account), 'page');
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePersona.replace(':id', data.id), account), 'page');
    return { success: true as const, version: updated.version };
  } catch (error) {
    if (error instanceof ControlApiError) return personaRefusal(error);
    throw error;
  }
}
