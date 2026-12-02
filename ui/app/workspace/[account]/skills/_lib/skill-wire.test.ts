// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import {
  type ApiSkill,
  type ApiSkillVersion,
  conflictFromDetails,
  fieldsFromDetails,
  toSkillDetail,
  toSkillListItem,
  toSkillSpec,
  toVersionWithEnvironments,
} from './skill-wire';

const skill: ApiSkill = {
  id: 's1',
  name: 'refund-policy',
  description: 'explains refunds',
  scope: 'personal',
  ownerUserId: 'u1',
  version: 3,
  versionId: 'v3',
  versionCount: 3,
  instructions: 'Explain refunds',
  modality: 'both',
  channels: ['web', 'phone'],
  examples: ['a', 'b'],
  features: { labels: { team: 'a' }, contextDependency: { requiredPaths: ['x.y'] } },
  toolIds: ['t1', 't2'],
  createdAt: '2026-11-01T10:00:00Z',
  updatedAt: '2026-11-02T10:00:00Z',
};

describe('skill wire mapping', () => {
  it('maps a skill to the detail the edit page was written for', () => {
    expect(toSkillDetail(skill)).toMatchObject({
      id: 's1',
      name: 'refund-policy',
      description: 'explains refunds',
      current_version_id: 'v3',
      version: 3,
      instructions: 'Explain refunds',
      modality: 'both',
      channels: ['web', 'phone'],
      examples: ['a', 'b'],
      workspaceScope: 'personal',
      tool_ids: ['t1', 't2'],
      updated_at: '2026-11-02T10:00:00Z',
      features: { labels: { team: 'a' }, contextDependency: { requiredPaths: ['x.y'], optionalPaths: [] } },
    });
  });

  it('fills what the API leaves out when it holds the default', () => {
    const bare = toSkillDetail({ id: 's', name: 'n', version: 1, versionId: 'v', instructions: 'i' } as ApiSkill);
    expect(bare).toMatchObject({
      description: '',
      modality: 'text',
      channels: [],
      examples: [],
      workspaceScope: 'team',
      tool_ids: [],
      features: {},
    });
  });

  it('maps a list row with the version as text, the counts and the fixed status the model has none of', () => {
    expect(toSkillListItem(skill)).toMatchObject({
      id: 's1',
      version: '3',
      version_count: 3,
      examples_count: 2,
      enabled_tools_count: 2,
      current_version_id: 'v3',
      updated_at: '2026-11-02T10:00:00Z',
    });
    expect(toSkillListItem({ ...skill, description: '' }).description).toBeNull();
  });

  it('maps a version, with no environment and no tools yet', () => {
    const version: ApiSkillVersion = {
      id: 'v1',
      skillId: 's1',
      version: 1,
      isCurrent: false,
      instructions: 'old',
      modality: 'voice',
      channels: ['phone'],
      examples: ['x'],
      features: { labels: { a: 'b' } },
      toolIds: ['t9'],
      createdAt: '2026-11-01T10:00:00Z',
      createdBy: 'u1',
    };
    expect(toVersionWithEnvironments(version)).toMatchObject({
      id: 'v1',
      skill_id: 's1',
      version: 1,
      instructions: 'old',
      modality: 'voice',
      channels: ['phone'],
      examples: ['x'],
      created_by: 'u1',
      tools_count: 1,
      tool_ids: ['t9'],
      environments: [],
    });
    expect(toVersionWithEnvironments({ ...version, createdBy: '' }).created_by).toBeNull();
  });

  it('builds the spec the API wants from what the form saves', () => {
    const spec = toSkillSpec({
      name: 'refund-policy',
      description: null,
      instructions: 'Explain',
      modality: 'text',
      channels: ['web'],
      examples: ['a'],
      features: {},
    });
    expect(spec).toEqual({
      name: 'refund-policy',
      description: '',
      scope: '',
      instructions: 'Explain',
      modality: 'text',
      channels: ['web'],
      examples: ['a'],
      features: {},
      toolIds: [],
    });
  });

  it('states the tools of the skill, all of them on every save', () => {
    const base = { name: 'a', instructions: 'i', modality: 'text', channels: ['web'], examples: [] };
    expect(toSkillSpec({ ...base, toolIds: ['t2', 't1'] }).toolIds).toEqual(['t2', 't1']);
    expect(toSkillSpec({ ...base }).toolIds).toEqual([]);
  });

  it('leaves out from the features what the form fills in when nothing was set', () => {
    const features = (value: unknown) => toSkillSpec({ name: 'a', instructions: 'i', modality: 'text', channels: ['web'], examples: [], features: value } as never).features;
    expect(features({ labels: {}, contextDependency: { requiredPaths: [], optionalPaths: [] } })).toEqual({});
    expect(features({ labels: { team: 'a' } })).toEqual({ labels: { team: 'a' } });
    expect(features({ contextDependency: { requiredPaths: ['a.b'], optionalPaths: [] } })).toEqual({
      contextDependency: { requiredPaths: ['a.b'], optionalPaths: [] },
    });
    expect(features(undefined)).toEqual({});
  });
});

describe('error details', () => {
  const info = {
    '@type': 'type.googleapis.com/google.rpc.ErrorInfo',
    reason: 'VERSION_CONFLICT',
    metadata: { current_version: '4', attempted_version: '2' },
  };

  it('reads the current version out of a version conflict', () => {
    expect(conflictFromDetails([info])).toEqual({ currentVersion: 4, attemptedVersion: 2 });
  });

  it('is not a conflict without that reason', () => {
    expect(conflictFromDetails([])).toBeNull();
    expect(conflictFromDetails([{ ...info, reason: 'OTHER' }])).toBeNull();
    expect(conflictFromDetails([{ ...info, metadata: {} }])).toBeNull();
  });

  it('names the form field of a violation and keeps the first reason', () => {
    expect(
      fieldsFromDetails([
        {
          '@type': 'type.googleapis.com/google.rpc.BadRequest',
          fieldViolations: [
            { field: 'spec.name', description: 'bad name' },
            { field: 'spec.name', description: 'second' },
            { field: 'spec.instructions', description: 'empty' },
          ],
        },
      ]),
    ).toEqual({ name: 'bad name', instructions: 'empty' });
    expect(fieldsFromDetails([])).toBeUndefined();
  });
});
