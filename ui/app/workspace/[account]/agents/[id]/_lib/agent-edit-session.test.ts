import { describe, expect, it } from 'vitest';

import {
  type AgentEditSnapshot,
  afterSave,
  agentEditStorageKey,
  changedFields,
  pagesWithChanges,
  parseStoredAgentEdits,
  rebaseEdits,
  serializeAgentEdits,
} from './agent-edit-session';

// #1880: an agent's unsaved changes are kept across its pages and saved
// together. The pure part: what changed, on which page, and how it survives
// a reload or the saved state moving on.

const saved: AgentEditSnapshot = {
  config: {
    name: 'greeter',
    description: 'Says hello',
    ai_model_id: 'm1',
    temperature: 0.7,
    voice_settings: null,
    // Bookkeeping the server owns: never a change of the person's.
    agent_record_version: 3,
    updated_at: '2026-10-23T08:00:00Z',
  },
  selections: {
    prompt: 'p1',
    personality: '',
    skills: ['s1'],
    subagents: [],
    resources: [],
    mcpTools: ['t1'],
  },
  labelsInput: 'team=platform',
};

function edit(
  change: (snapshot: AgentEditSnapshot) => AgentEditSnapshot,
): AgentEditSnapshot {
  return change(structuredClone(saved));
}

describe('what changed', () => {
  it('is nothing when the values are the saved ones', () => {
    expect(changedFields(saved, structuredClone(saved))).toEqual([]);
  });

  it('names each changed field, config, selections and labels alike', () => {
    const current = edit((s) => ({
      ...s,
      config: { ...s.config, name: 'hello' },
      selections: { ...s.selections, skills: ['s1', 's2'] },
      labelsInput: 'team=support',
    }));

    expect(changedFields(saved, current).sort()).toEqual(
      ['config.name', 'labelsInput', 'selections.skills'].sort(),
    );
  });

  it('is nothing again once a value is set back to the saved one', () => {
    const changed = edit((s) => ({ ...s, config: { ...s.config, name: 'x' } }));
    const back = { ...changed, config: { ...changed.config, name: 'greeter' } };

    expect(changedFields(saved, back)).toEqual([]);
  });

  it('ignores what the server keeps track of', () => {
    const current = edit((s) => ({
      ...s,
      config: { ...s.config, agent_record_version: 4, updated_at: 'later' },
    }));

    expect(changedFields(saved, current)).toEqual([]);
  });
});

describe('which pages have changes', () => {
  const pageOf = (field: string) =>
    field.startsWith('selections.') ? 'skills' : 'configure';

  it('lists each page once, in the order of the fields', () => {
    expect(
      pagesWithChanges(
        ['config.name', 'selections.skills', 'config.temperature'],
        pageOf,
      ),
    ).toEqual(['configure', 'skills']);
  });

  it('is empty without changes', () => {
    expect(pagesWithChanges([], pageOf)).toEqual([]);
  });
});

describe('rebasing changes onto a newer saved state', () => {
  const newer = {
    ...structuredClone(saved),
    config: {
      ...saved.config,
      description: 'theirs',
      agent_record_version: 4,
      updated_at: '2026-10-23T09:00:00Z',
    },
  };

  it('keeps the person’s changes and takes everything else from the newer state', () => {
    const current = edit((s) => ({
      ...s,
      config: { ...s.config, name: 'mine' },
    }));

    const rebased = rebaseEdits(saved, current, newer);

    expect(rebased.config.name).toBe('mine');
    expect(rebased.config.description).toBe('theirs');
  });

  // Review H2: changes made on version 3 still say so, so the server can
  // tell someone else saved in between, instead of the save overwriting it.
  it('keeps the version the changes were made on', () => {
    const current = edit((s) => ({
      ...s,
      config: { ...s.config, name: 'mine' },
    }));

    const rebased = rebaseEdits(saved, current, newer);

    expect(rebased.config.agent_record_version).toBe(3);
    expect(rebased.config.updated_at).toBe('2026-10-23T08:00:00Z');
  });

  it('takes the newer version when there is nothing to keep', () => {
    const rebased = rebaseEdits(saved, structuredClone(saved), newer);

    expect(rebased.config.agent_record_version).toBe(4);
  });
});

// Review H3/M1: after a save, what was sent is the saved state, with the
// version the server returned; what was typed meanwhile is still a change.
describe('after a save', () => {
  const result = {
    version: 4,
    updated_at: '2026-10-23T09:00:00Z',
    agent_release_number: 9,
    current_release_id: 'v9',
  };

  it('counts what was sent as saved, at the version the server returned', () => {
    const submitted = edit((s) => ({
      ...s,
      config: { ...s.config, name: 'sent' },
    }));

    const next = afterSave({ submitted, current: submitted, result });

    expect(changedFields(next.saved, next.current)).toEqual([]);
    expect(next.saved.config.agent_record_version).toBe(4);
    expect(next.current.config.agent_record_version).toBe(4);
    expect(next.current.config.current_release_id).toBe('v9');
  });

  it('keeps what was typed while the save was on its way as a change', () => {
    const submitted = edit((s) => ({
      ...s,
      config: { ...s.config, name: 'sent' },
    }));
    const typedSince = {
      ...submitted,
      config: { ...submitted.config, description: 'typed since' },
    };

    const next = afterSave({ submitted, current: typedSince, result });

    expect(changedFields(next.saved, next.current)).toEqual([
      'config.description',
    ]);
  });
});

// Review M3: fields the save does not send are no change of the person's —
// a dot for them would promise a save that drops them.
describe('fields the save does not send', () => {
  it('are no change', () => {
    const current = edit((s) => ({
      ...s,
      config: { ...s.config, greeting_enabled: true, consent_enabled: true },
    }));

    expect(changedFields(saved, current)).toEqual([]);
  });
});

describe('the stored changes', () => {
  it('are kept per workspace, agent and person', () => {
    const key = agentEditStorageKey({
      account: 'acme',
      agentId: 'a1',
      userId: 'u1',
    });

    expect(key).toContain('acme');
    expect(key).toContain('a1');
    expect(key).toContain('u1');
    expect(key).not.toBe(
      agentEditStorageKey({ account: 'acme', agentId: 'a1', userId: 'u2' }),
    );
  });

  it('come back as they were stored', () => {
    const current = edit((s) => ({ ...s, config: { ...s.config, name: 'x' } }));
    const raw = serializeAgentEdits({ saved, current });

    expect(parseStoredAgentEdits(raw)).toEqual({ saved, current });
  });

  it('are dropped when unreadable, instead of breaking the page', () => {
    expect(parseStoredAgentEdits('not json')).toBeNull();
    expect(parseStoredAgentEdits('{"saved":1}')).toBeNull();
    expect(parseStoredAgentEdits(null)).toBeNull();
  });
});
