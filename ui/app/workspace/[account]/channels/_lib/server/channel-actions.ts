// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

'use server';

import { revalidatePath } from 'next/cache';

import { createWorkspaceAccountPath, default as pathsConfig } from '~/config/paths.config';
import { fixtureActionResult } from '~/workspace/[account]/tests/_lib/server/fixture-action-result';

import { toChannelChange, toChannelSpec } from '../channel-wire';
import { CreateWorkspaceChannelSchema, UpdateWorkspaceChannelSchema } from '../schema/workspace-channel.schema';
import { createApiChannel, deleteApiChannel, updateApiChannel } from './channel-api';

const refresh = (account: string) =>
  revalidatePath(createWorkspaceAccountPath(pathsConfig.app.workspaceChannels, account), 'page');

export async function createChannelAction(account: string, input: unknown) {
  return fixtureActionResult(async () => {
    const channel = await createApiChannel(account, toChannelSpec(CreateWorkspaceChannelSchema.parse(input)));
    refresh(account);
    return channel;
  });
}

export async function updateChannelAction(account: string, input: unknown) {
  return fixtureActionResult(async () => {
    const data = UpdateWorkspaceChannelSchema.parse(input);
    const channel = await updateApiChannel(account, data.id, toChannelChange(data), data.version);
    refresh(account);
    return channel;
  });
}

export async function deleteChannelAction(account: string, id: string, expectedVersion: number, force = false) {
  return fixtureActionResult(async () => {
    await deleteApiChannel(account, id, expectedVersion, force);
    refresh(account);
  });
}
