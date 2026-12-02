// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import 'server-only';

import { toChannelRow } from '../channel-wire';
import { listAllApiChannels } from './channel-api';

export interface WorkspaceChannelRow {
  id: string;
  account_id: string;
  channel_key: string;
  display_name: string;
  description: string | null;
  sort_order: number;
  enabled: boolean;
  metadata: Record<string, unknown>;
  created_at: string;
  updated_at: string;
}

/**
 * The channels a skill can be meant for: the channels the account configured on the Channels page. The skill editor
 * lists the enabled ones, and the Skills API refuses a version that names any other.
 */
export async function loadWorkspaceChannels(accountId: string): Promise<WorkspaceChannelRow[]> {
  const channels = await listAllApiChannels(accountId);
  return channels.map((channel) => {
    const row = toChannelRow(channel);
    return {
      id: row.id,
      account_id: accountId,
      channel_key: row.channel_key,
      display_name: row.display_name,
      description: row.description,
      sort_order: row.sort_order,
      enabled: row.enabled,
      metadata: {},
      created_at: row.created_at,
      updated_at: row.updated_at,
    };
  });
}
