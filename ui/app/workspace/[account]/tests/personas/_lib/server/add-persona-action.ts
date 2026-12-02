// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { createWorkspaceAccountPath, default as pathsConfig } from '~/config/paths.config';

import { toPersonaSpec } from '../persona-wire';
import { PersonaSchema } from '../schema/write-persona.schema';
import { createApiPersona } from './persona-api';
import { fixtureActionResult } from '../../../_lib/server/fixture-action-result';

export async function addPersonaAction(account: string, input: unknown) {
  return fixtureActionResult(async () => {
    const data = PersonaSchema.parse(input);
    const persona = await createApiPersona(account, toPersonaSpec(data));
    revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspacePersonas, account), 'page');
    return persona;
  });
}
