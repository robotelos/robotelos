// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import {
  type ApiPrompt,
  type ApiPromptVersion,
  conflictFromDetails,
  fieldsFromDetails,
  toPromptDetail,
  toPromptListItem,
  toPromptSpec,
  toVersionWithDetails,
} from './prompt-wire';

const prompt: ApiPrompt = {
  id: 'p1',
  name: 'scorer',
  description: 'scores',
  promptType: 'chat',
  scope: 'personal',
  ownerUserId: 'u1',
  features: { labels: { team: 'a' } },
  version: 3,
  versionId: 'v3',
  versionCount: 3,
  content: 'Score {{text}}',
  args: [{ name: 'text', description: 'the text', required: true }],
  outputMode: 'object',
  outputSchema: { type: 'object' },
  outputEnumValues: [],
  outputExamples: [{ score: 1 }],
  outputStrict: true,
  createdAt: '2026-11-01T10:00:00Z',
  updatedAt: '2026-11-02T10:00:00Z',
};

describe('prompt wire mapping', () => {
  it('maps a prompt to the detail the edit page was written for', () => {
    expect(toPromptDetail(prompt, 'acc')).toMatchObject({
      id: 'p1',
      account_id: 'acc',
      current_version_id: 'v3',
      prompt_type: 'chat',
      scope: 'personal',
      owner_user_id: 'u1',
      version: 3,
      output_mode: 'object',
      output_schema: { type: 'object' },
      output_strict: true,
      updated_at: '2026-11-02T10:00:00Z',
    });
  });

  it('fills what the API leaves out when it holds the default', () => {
    const bare = toPromptDetail({ id: 'p', name: 'n', version: 1, versionId: 'v', content: 'c' } as ApiPrompt, 'acc');
    expect(bare).toMatchObject({
      description: '',
      scope: 'team',
      owner_user_id: null,
      args: [],
      features: {},
      output_mode: 'text',
      output_schema: null,
      output_enum_values: [],
      output_examples: [],
      output_strict: false,
    });
  });

  it('maps a list row with the version as text and the number of versions', () => {
    expect(toPromptListItem(prompt, 'acc')).toMatchObject({ version: '3', version_count: 3, owner_user_id: 'u1' });
  });

  it('labels the author of a version', () => {
    const version: ApiPromptVersion = {
      id: 'v1',
      promptId: 'p1',
      version: 1,
      isCurrent: false,
      content: 'old',
      outputMode: 'enum',
      outputEnumValues: ['yes', 'no'],
      outputStrict: false,
      createdAt: '2026-11-01T10:00:00Z',
      createdBy: 'abcdef12-0000',
    };
    const mine = toVersionWithDetails(version, 'abcdef12-0000');
    const other = toVersionWithDetails(version, 'someone-else');
    expect(mine.created_by_label).toBe('You');
    expect(other.created_by_label).toBe('User abcdef12');
    expect(mine).toMatchObject({
      is_current: false,
      prompt_id: 'p1',
      output_mode: 'enum',
      output_enum_values: ['yes', 'no'],
      output_strict: false,
      environments: [],
      used_by_agents: [],
    });
    expect(toVersionWithDetails({ ...version, createdBy: '' }, 'x').created_by_label).toBe('—');
  });

  it('builds the spec the API wants from what the form saves', () => {
    const spec = toPromptSpec({
      name: 'scorer',
      description: null,
      content: 'x',
      args: [],
      promptType: 'completion',
      features: {},
      outputMode: 'text',
      outputSchema: null,
      outputEnumValues: [],
      outputExamples: [],
      outputStrict: true,
      scope: 'team',
    } as never);
    expect(spec).toEqual({
      name: 'scorer',
      description: '',
      promptType: 'completion',
      scope: 'team',
      content: 'x',
      args: [],
      features: {},
      outputMode: 'text',
      outputEnumValues: [],
      outputExamples: [],
      outputStrict: true,
    });
    expect(spec).not.toHaveProperty('outputSchema');
  });

  it('keeps the schema when there is one', () => {
    const spec = toPromptSpec({ name: 'a', content: 'x', outputMode: 'object', outputSchema: { type: 'object' } } as never);
    expect(spec.outputSchema).toEqual({ type: 'object' });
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

  it('names the schema field for output contract problems and keeps the first reason', () => {
    const fields = fieldsFromDetails([
      {
        '@type': 'type.googleapis.com/google.rpc.BadRequest',
        fieldViolations: [
          { field: 'spec.output_schema/properties/a', description: 'first' },
          { field: 'spec.output_schema/properties/b', description: 'second' },
          { field: 'spec.name', description: 'bad name' },
        ],
      },
    ]);
    expect(fields).toEqual({ outputSchemaText: 'first', name: 'bad name' });
  });

  it('has no fields without violations', () => {
    expect(fieldsFromDetails([])).toBeUndefined();
  });
});

describe('features', () => {
  const spec = (features: unknown) => toPromptSpec({ name: 'a', content: 'x', features } as never).features;

  it('states nothing for what the form fills in when nothing was set, so a save without a change stays one', () => {
    expect(spec({ hasRequestContext: false, contextDependency: undefined, labels: {} })).toEqual({});
    expect(spec({})).toEqual({});
  });

  it('keeps labels and a request context that is switched on', () => {
    expect(spec({ labels: { team: 'a' } })).toEqual({ labels: { team: 'a' } });
    expect(
      spec({ hasRequestContext: true, contextDependency: { requiredPaths: ['a.b'], optionalPaths: [] }, labels: {} }),
    ).toEqual({ hasRequestContext: true, contextDependency: { requiredPaths: ['a.b'], optionalPaths: [] } });
  });

  it('keeps what it does not know', () => {
    expect(spec({ other: 1 })).toEqual({ other: 1 });
  });
});
