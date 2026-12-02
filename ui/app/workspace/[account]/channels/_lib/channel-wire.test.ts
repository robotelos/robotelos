// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { toChannelChange, toChannelRow, toChannelSpec } from './channel-wire';

describe('channel wire', () => {
  it('reads a channel whose default-valued fields the API left out', () => {
    expect(toChannelRow({ id: 'c1', channelKey: 'web', displayName: 'Web', version: 1 })).toEqual({
      id: 'c1',
      channel_key: 'web',
      display_name: 'Web',
      description: null,
      sort_order: 0,
      enabled: false,
      version: 1,
      created_at: '',
      updated_at: '',
    });
  });

  it('keeps what the API sent', () => {
    const row = toChannelRow({
      id: 'c2',
      channelKey: 'slack',
      displayName: 'Slack',
      description: 'Team chat',
      sortOrder: 40,
      enabled: true,
      version: 3,
      createdAt: '2026-11-23T10:00:00Z',
      updatedAt: '2026-11-23T11:00:00Z',
    });
    expect(row).toMatchObject({ description: 'Team chat', sort_order: 40, enabled: true, version: 3, created_at: '2026-11-23T10:00:00Z' });
  });

  it('writes the key only on create', () => {
    const form = { channel_key: 'slack', display_name: 'Slack', description: null, sort_order: 40, enabled: true };
    expect(toChannelSpec(form)).toEqual({ channelKey: 'slack', displayName: 'Slack', description: '', sortOrder: 40, enabled: true });
    expect(toChannelChange(form)).toEqual({ displayName: 'Slack', description: '', sortOrder: 40, enabled: true });
    expect(toChannelChange(form)).not.toHaveProperty('channelKey');
  });
});
