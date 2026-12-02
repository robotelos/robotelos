export type PromptVersionAgentUsage = {
  agent_id: string;
  agent_name: string;
  agent_release_id: string;
  agent_release: number;
  slot: 'primary' | 'personality' | 'linked';
};

type AgentUsageAgent = {
  id: string;
  name: string;
  current_release_id: string | null;
};

export type PromptVersionUsageDirectRow = {
  id: string;
  version: number | null;
  prompt_version_id: string | null;
  personality_prompt_version_id: string | null;
  agents: AgentUsageAgent | AgentUsageAgent[] | null;
};

export type PromptVersionUsageLinkedRow = {
  prompt_version_id: string;
  agent_releases:
    | {
        id: string;
        version: number | null;
        agents: AgentUsageAgent | AgentUsageAgent[] | null;
      }
    | Array<{
        id: string;
        version: number | null;
        agents: AgentUsageAgent | AgentUsageAgent[] | null;
      }>
    | null;
};

export function buildPromptVersionAgentUsageMap(input: {
  directRows: PromptVersionUsageDirectRow[];
  linkedRows: PromptVersionUsageLinkedRow[];
}): Map<string, PromptVersionAgentUsage[]> {
  const usageByVersionId = new Map<string, PromptVersionAgentUsage[]>();

  for (const agentRelease of input.directRows) {
    const agent = firstJoinedRecord(agentRelease.agents);

    if (!agent || agent.current_release_id !== agentRelease.id) {
      continue;
    }

    if (agentRelease.prompt_version_id) {
      addUsage(usageByVersionId, agentRelease.prompt_version_id, {
        agent_id: agent.id,
        agent_name: agent.name,
        agent_release_id: agentRelease.id,
        agent_release: agentRelease.version ?? 1,
        slot: 'primary',
      });
    }

    if (agentRelease.personality_prompt_version_id) {
      addUsage(usageByVersionId, agentRelease.personality_prompt_version_id, {
        agent_id: agent.id,
        agent_name: agent.name,
        agent_release_id: agentRelease.id,
        agent_release: agentRelease.version ?? 1,
        slot: 'personality',
      });
    }
  }

  for (const link of input.linkedRows) {
    const agentRelease = firstJoinedRecord(link.agent_releases);
    const agent = firstJoinedRecord(agentRelease?.agents ?? null);

    if (
      !agentRelease ||
      !agent ||
      agent.current_release_id !== agentRelease.id
    ) {
      continue;
    }

    addUsage(usageByVersionId, link.prompt_version_id, {
      agent_id: agent.id,
      agent_name: agent.name,
      agent_release_id: agentRelease.id,
      agent_release: agentRelease.version ?? 1,
      slot: 'linked',
    });
  }

  return usageByVersionId;
}

function addUsage(
  usageByVersionId: Map<string, PromptVersionAgentUsage[]>,
  promptVersionId: string,
  usage: PromptVersionAgentUsage,
) {
  const existing = usageByVersionId.get(promptVersionId) ?? [];
  if (
    existing.some(
      (item) =>
        item.agent_release_id === usage.agent_release_id &&
        item.slot === usage.slot,
    )
  ) {
    return;
  }

  usageByVersionId.set(promptVersionId, [...existing, usage]);
}

function firstJoinedRecord<T>(value: T | T[] | null | undefined): T | null {
  if (Array.isArray(value)) {
    return value[0] ?? null;
  }

  return value ?? null;
}
