// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

/** A workspace channel as the Control API renders it (proto3 JSON leaves out fields that hold their default). */
export interface ApiChannel {
  id: string;
  channelKey: string;
  displayName: string;
  description?: string;
  sortOrder?: number;
  enabled?: boolean;
  version: number;
  createdAt?: string;
  updatedAt?: string;
}

/** What the channels table and the dialog work with. */
export interface ChannelRow {
  id: string;
  channel_key: string;
  display_name: string;
  description: string | null;
  sort_order: number;
  enabled: boolean;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface ChannelSpec {
  channelKey: string;
  displayName: string;
  description: string;
  sortOrder: number;
  enabled: boolean;
}

/** An update replaces everything but the key. */
export interface ChannelChange {
  displayName: string;
  description: string;
  sortOrder: number;
  enabled: boolean;
}

export function toChannelRow(channel: ApiChannel): ChannelRow {
  return {
    id: channel.id,
    channel_key: channel.channelKey,
    display_name: channel.displayName,
    description: channel.description ? channel.description : null,
    sort_order: channel.sortOrder ?? 0,
    enabled: channel.enabled ?? false,
    version: channel.version,
    created_at: channel.createdAt ?? '',
    updated_at: channel.updatedAt ?? '',
  };
}

export function toChannelSpec(input: {
  channel_key: string;
  display_name: string;
  description?: string | null;
  sort_order: number;
  enabled: boolean;
}): ChannelSpec {
  return {
    channelKey: input.channel_key,
    displayName: input.display_name,
    description: input.description ?? '',
    sortOrder: input.sort_order,
    enabled: input.enabled,
  };
}

export function toChannelChange(input: {
  display_name: string;
  description?: string | null;
  sort_order: number;
  enabled: boolean;
}): ChannelChange {
  return {
    displayName: input.display_name,
    description: input.description ?? '',
    sortOrder: input.sort_order,
    enabled: input.enabled,
  };
}
