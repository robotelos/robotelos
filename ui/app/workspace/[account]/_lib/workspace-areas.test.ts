// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import { buildWorkspaceAreas, USAGE_READ } from './workspace-areas';

const settingsIds = (permissions?: readonly string[]) =>
  buildWorkspaceAreas('acct', permissions).settings.sections.flatMap((s) => s.items.map((i) => i.id));

describe('the usage entry of the settings area', () => {
  it('is hidden without usage.read, and also when the permissions are unknown', () => {
    expect(settingsIds()).not.toContain('usage');
    expect(settingsIds([])).not.toContain('usage');
    expect(settingsIds(['invites.manage'])).not.toContain('usage');
  });

  it('is shown with usage.read, and leaves the other entries as they were', () => {
    expect(settingsIds([USAGE_READ])).toEqual(['members', 'settings', 'secrets', 'channels', 'usage']);
    expect(settingsIds()).toEqual(['members', 'settings', 'secrets', 'channels']);
  });

  it('points at the usage page of the account', () => {
    const item = buildWorkspaceAreas('acct', [USAGE_READ]).settings.sections[0].items.find((i) => i.id === 'usage');
    expect(item?.href).toBe('/workspace/acct/usage');
  });
});
