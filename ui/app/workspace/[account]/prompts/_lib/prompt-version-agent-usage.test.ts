import { describe, expect, it } from 'vitest';

import { buildPromptVersionAgentUsageMap } from './prompt-version-agent-usage';

describe('buildPromptVersionAgentUsageMap', () => {
  it('maps current primary, personality, and linked prompt usage', () => {
    const usage = buildPromptVersionAgentUsageMap({
      directRows: [
        {
          id: 'agent-release-2',
          version: 2,
          prompt_version_id: 'prompt-version-primary',
          personality_prompt_version_id: 'prompt-version-personality',
          agents: {
            id: 'agent-1',
            name: 'robotelos-agent',
            current_release_id: 'agent-release-2',
          },
        },
      ],
      linkedRows: [
        {
          prompt_version_id: 'prompt-version-linked',
          agent_releases: {
            id: 'agent-release-2',
            version: 2,
            agents: {
              id: 'agent-1',
              name: 'robotelos-agent',
              current_release_id: 'agent-release-2',
            },
          },
        },
      ],
    });

    expect(usage.get('prompt-version-primary')).toEqual([
      {
        agent_id: 'agent-1',
        agent_name: 'robotelos-agent',
        agent_release_id: 'agent-release-2',
        agent_release: 2,
        slot: 'primary',
      },
    ]);
    expect(usage.get('prompt-version-personality')).toEqual([
      {
        agent_id: 'agent-1',
        agent_name: 'robotelos-agent',
        agent_release_id: 'agent-release-2',
        agent_release: 2,
        slot: 'personality',
      },
    ]);
    expect(usage.get('prompt-version-linked')).toEqual([
      {
        agent_id: 'agent-1',
        agent_name: 'robotelos-agent',
        agent_release_id: 'agent-release-2',
        agent_release: 2,
        slot: 'linked',
      },
    ]);
  });

  it('skips historical agent releases so current usage is not overstated', () => {
    const usage = buildPromptVersionAgentUsageMap({
      directRows: [
        {
          id: 'agent-release-1',
          version: 1,
          prompt_version_id: 'prompt-version-old',
          personality_prompt_version_id: null,
          agents: {
            id: 'agent-1',
            name: 'robotelos-agent',
            current_release_id: 'agent-release-2',
          },
        },
      ],
      linkedRows: [
        {
          prompt_version_id: 'prompt-version-old-linked',
          agent_releases: {
            id: 'agent-release-1',
            version: 1,
            agents: {
              id: 'agent-1',
              name: 'robotelos-agent',
              current_release_id: 'agent-release-2',
            },
          },
        },
      ],
    });

    expect([...usage.entries()]).toEqual([]);
  });

  it('deduplicates duplicate joined rows for the same slot', () => {
    const currentVersionRow = {
      id: 'agent-release-2',
      version: 2,
      prompt_version_id: 'prompt-version-primary',
      personality_prompt_version_id: null,
      agents: {
        id: 'agent-1',
        name: 'robotelos-agent',
        current_release_id: 'agent-release-2',
      },
    };

    const usage = buildPromptVersionAgentUsageMap({
      directRows: [currentVersionRow, currentVersionRow],
      linkedRows: [],
    });

    expect(usage.get('prompt-version-primary')).toHaveLength(1);
  });
});
