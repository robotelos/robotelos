import { describe, expect, it } from 'vitest';

import type { AgentEditSnapshot } from '../../agents/[id]/_lib/agent-edit-session';
import { agentChanges, buildUpdateAgentInput } from './build-update-agent-input';

// #1880: one way to turn an agent's edited state into the save request, used
// by the editor and by the save bar, which saves even when the page with the
// changes is not open.

const snapshot: AgentEditSnapshot = {
  config: {
    id: 'agent-1',
    agent_record_version: 7,
    draft_revision: 3,
    name: 'greeter',
    description: '',
    agent_scope: 'personal',
    agent_visibility: 'internal',
    category: '  support ',
    ai_model_id: 'model-1',
    temperature: 0.2,
    max_steps: 12,
    voice_settings: null,
    runtime_behavior: { memory: true },
  },
  selections: {
    prompt: 'prompt-v1',
    personality: '',
    skills: ['skill-v1'],
    subagents: [],
    resources: [],
    mcpTools: ['tool-v1'],
  },
  labelsInput: 'team=platform',
};

describe('the save request from an agent’s edited state', () => {
  it('carries the agent, its record version and every edited part', () => {
    const input = buildUpdateAgentInput(snapshot);

    expect(input).toMatchObject({
      agent_id: 'agent-1',
      agent_record_version: 7,
      draft_revision: 3,
      name: 'greeter',
      scope: 'personal',
      category: 'support',
      ai_model_id: 'model-1',
      temperature: 0.2,
      max_steps: 12,
      prompt_version_id: 'prompt-v1',
      skill_version_ids: ['skill-v1'],
      mcp_tool_version_ids: ['tool-v1'],
      runtime_behavior: { memory: true },
    });
  });

  it('sends empty choices as nothing, not as empty strings', () => {
    const input = buildUpdateAgentInput(snapshot);

    expect(input.description).toBeNull();
    expect(input.personality_prompt_version_id).toBeNull();
  });

  it('keeps the stored scope and treats anything but personal as team', () => {
    expect(buildUpdateAgentInput(snapshot).scope).toBe('personal');
    expect(
      buildUpdateAgentInput({
        ...snapshot,
        config: { ...snapshot.config, agent_scope: 'something' },
      }).scope,
    ).toBe('team');
  });

  it('falls back to the editor’s defaults for an unset model setting', () => {
    const input = buildUpdateAgentInput({
      ...snapshot,
      config: {
        ...snapshot.config,
        temperature: undefined,
        max_steps: undefined,
        ai_model_id: 'undefined',
        category: '   ',
      },
    });

    expect(input.temperature).toBe(0.7);
    expect(input.max_steps).toBe(20);
    expect(input.ai_model_id).toBeNull();
    expect(input.category).toBeNull();
  });

  // SB on !1484: 0 is a valid temperature, not an unset one.
  it('keeps a temperature of 0', () => {
    const input = buildUpdateAgentInput({
      ...snapshot,
      config: { ...snapshot.config, temperature: 0 },
    });

    expect(input.temperature).toBe(0);
  });

  // The Platform API: an agent is a record and a working draft, each with its own lock.
  it('builds on revision 0 of a new draft: 0 is a value, not an unset one', () => {
    const input = buildUpdateAgentInput({
      ...snapshot,
      config: { ...snapshot.config, draft_revision: 0 },
    });

    expect(input.draft_revision).toBe(0);
  });

  it('writes the record and the draft when it is not told what changed', () => {
    expect(buildUpdateAgentInput(snapshot).changes).toEqual({
      record: true,
      draft: true,
    });
  });

  it('writes only the record for a change of the name, the description or the category', () => {
    const renamed = {
      ...snapshot,
      config: { ...snapshot.config, name: 'welcomer', category: 'sales' },
    };

    expect(buildUpdateAgentInput(renamed, snapshot).changes).toEqual({
      record: true,
      draft: false,
    });
  });

  describe('the visibility of a team agent', () => {
    const team = { ...snapshot, config: { ...snapshot.config, agent_scope: 'team' } };
    const pub = { ...team, config: { ...team.config, agent_visibility: 'public' } };

    it('is sent only when the person changed it', () => {
      expect(buildUpdateAgentInput(pub, team).visibility).toBe('public');
      expect(buildUpdateAgentInput(team, pub).visibility).toBe('internal');
      expect(buildUpdateAgentInput(team, team).visibility).toBeNull();
      // A rename of a public agent does not put back a stale visibility over what someone else set meanwhile.
      expect(buildUpdateAgentInput({ ...pub, config: { ...pub.config, name: 'welcomer' } }, pub).visibility).toBeNull();
    });

    it('is what the page holds when there is no saved state to compare with', () => {
      expect(buildUpdateAgentInput(pub).visibility).toBe('public');
      expect(buildUpdateAgentInput(team).visibility).toBe('internal');
    });

    it('is a change of the record, and not of the draft', () => {
      expect(agentChanges(team, pub)).toEqual({ record: true, draft: false });
    });
  });

  it('never makes a personal agent public', () => {
    const personalPublic = { ...snapshot, config: { ...snapshot.config, agent_scope: 'personal', agent_visibility: 'public' } };

    // Against a saved internal agent, nothing changes; without one, internal is what is sent.
    expect(buildUpdateAgentInput(personalPublic, snapshot).visibility).toBeNull();
    expect(buildUpdateAgentInput(personalPublic).visibility).toBe('internal');
  });

  it('writes only the draft for a change of a setting or of what the agent pins', () => {
    const cooler = {
      ...snapshot,
      config: { ...snapshot.config, temperature: 0.1 },
    };
    const moreTools = {
      ...snapshot,
      selections: { ...snapshot.selections, mcpTools: ['tool-v1', 'tool-v2'] },
    };

    expect(agentChanges(snapshot, cooler)).toEqual({ record: false, draft: true });
    expect(agentChanges(snapshot, moreTools)).toEqual({
      record: false,
      draft: true,
    });
  });

  it('writes nothing for the locks moving on or for the labels, which this save does not send', () => {
    const moved = {
      ...snapshot,
      config: { ...snapshot.config, agent_record_version: 9, draft_revision: 5 },
      labelsInput: 'team=other',
    };

    expect(agentChanges(snapshot, moved)).toEqual({ record: false, draft: false });
  });
});
