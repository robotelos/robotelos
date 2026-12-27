// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest';

import {
  type AgentUpdateInput,
  type ApiAgent,
  type ApiAgentDraft,
  type ApiAgentRelease,
  classifyAgentRefusal,
  conflictFromDetails,
  draftRevision,
  parseToolPinKey,
  toAgent,
  toAgentListItem,
  toAgentRecord,
  toAgentSelections,
  toAgentToolOptions,
  toAgentReleaseRows,
  toComparisonRelease,
  toCreateAgent,
  toDraftSpec,
  toModelChoices,
  toPromptChoices,
  toServerPins,
  toSkillChoices,
  toWorkingDraftState,
  toolPinKey,
} from './agent-wire';

// The mapping between the agent pages and the Platform API (the Agents service of platform.proto): the record of an
// agent and its lock, the working draft and its revision, what the draft pins, what a save sends to which of the two,
// what the versions and their releases mean, and what a refusal is called.

const agent: ApiAgent = {
  id: 'agent-1',
  name: 'greeter',
  description: 'Greets',
  category: 'support',
  scope: 'personal',
  ownerUserId: 'user-1',
  currentReleaseId: 'v-1',
  version: 7,
  createTime: '2026-11-17T10:00:00Z',
  updateTime: '2026-11-18T10:00:00Z',
};

const draft: ApiAgentDraft = {
  agentId: 'agent-1',
  revision: '4', // an int64: the gateway writes it as a string
  changedSinceVersion: true,
  spec: {
    modelVersionId: 'mv-2',
    promptVersionId: 'pv-3',
    personalityVersionId: 'pp-1',
    temperature: 0.2,
    maxSteps: 12,
    maxOutputTokens: 900,
    executionType: 'state_machine',
    interruptOn: { echo: true },
    voiceSettings: { playJingle: true },
    runtimeBehavior: { memory: { workingMemoryEnabled: false } },
    guardrailsInput: [{ kind: 'pii' }],
    skillVersionIds: ['sv-1'],
    subAgentReleaseIds: ['av-9'],
    mcpServers: [
      { serverId: 'srv-1', serverVersionId: 'srvv-2', tools: ['echo', 'add'], serverName: 'mock', serverVersion: 2 },
      // A server a pinned skill allows tools of is pinned with no tool of the agent's own.
      { serverId: 'srv-2', serverVersionId: 'srvv-5', serverName: 'crm', serverVersion: 5 },
    ],
  },
};

const release = (number: number, extra: Partial<ApiAgentRelease> = {}): ApiAgentRelease => ({
  id: `v-${number}`,
  agentId: 'agent-1',
  number,
  status: 'published',
  digest: `sha256:${String(number).repeat(64)}`,
  publishTime: `2026-11-1${number}T10:00:00Z`,
  ...extra,
});

describe('the agent as the pages know it', () => {
  it('maps the record and the draft to the page fields, with both locks', () => {
    const mapped = toAgent(agent, draft, 'acc-1', { latestReleaseNumber: 3, model: { name: 'gpt', provider: 'openai', identifier: 'gpt-4.1' } });

    expect(mapped).toEqual({
      id: 'agent-1',
      account_id: 'acc-1',
      name: 'greeter',
      description: 'Greets',
      category: 'support',
      agent_scope: 'personal',
      agent_visibility: 'internal',
      owner_user_id: 'user-1',
      agent_record_version: 7,
      draft_revision: 4,
      ai_model_id: 'mv-2',
      ai_model_name: 'gpt',
      ai_model_provider: 'openai',
      ai_model_identifier: 'gpt-4.1',
      temperature: 0.2,
      max_steps: 12,
      max_output_tokens: 900,
      interrupt_on: { echo: true },
      voice_settings: { playJingle: true },
      runtime_behavior: { memory: { workingMemoryEnabled: false } },
      current_release_id: 'v-1',
      version: 3,
      updated_at: '2026-11-18T10:00:00Z',
    });
  });

  it('reads the visibility of the record: public only when the API says so, internal otherwise', () => {
    const draft = { agentId: 'a', spec: { modelVersionId: 'mv-1' } };

    expect(toAgent({ id: 'a', name: 'a', version: 1, visibility: 'public' }, draft, 'acc-1').agent_visibility).toBe('public');
    expect(toAgent({ id: 'a', name: 'a', version: 1, visibility: 'internal' }, draft, 'acc-1').agent_visibility).toBe('internal');
    expect(toAgent({ id: 'a', name: 'a', version: 1 }, draft, 'acc-1').agent_visibility).toBe('internal');
    expect(toAgent({ id: 'a', name: 'a', version: 1, visibility: 'something' }, draft, 'acc-1').agent_visibility).toBe('internal');
  });

  it('leaves out what the API leaves out: a new draft is at revision 0, and the defaults are those of the API', () => {
    const mapped = toAgent({ id: 'a', name: 'a', version: 1 }, { agentId: 'a', spec: { modelVersionId: 'mv-1' } }, 'acc-1');

    expect(mapped).toMatchObject({
      description: '',
      category: '',
      agent_scope: 'team',
      owner_user_id: null,
      draft_revision: 0,
      temperature: 0.7,
      max_steps: 20,
      max_output_tokens: null,
      interrupt_on: {},
      voice_settings: null,
      runtime_behavior: {},
      current_release_id: null,
      version: 0,
      ai_model_name: null,
    });
  });

  it('reads the revision of a draft whether the gateway wrote a string, a number or nothing', () => {
    expect(draftRevision({ revision: '12' })).toBe(12);
    expect(draftRevision({ revision: 3 })).toBe(3);
    expect(draftRevision({})).toBe(0);
  });

  it('holds what the draft pins: version ids, and a tool by its server and its name', () => {
    expect(toAgentSelections(draft.spec)).toEqual({
      prompt_version_id: 'pv-3',
      personality_prompt_version_id: 'pp-1',
      skill_version_ids: ['sv-1'],
      mcp_tool_version_ids: ['srv-1:echo', 'srv-1:add'],
    });
  });

  it('has no selections for a draft that pins nothing optional', () => {
    expect(toAgentSelections({ modelVersionId: 'mv-1' })).toEqual({
      prompt_version_id: null,
      personality_prompt_version_id: null,
      skill_version_ids: [],
      mcp_tool_version_ids: [],
    });
  });
});

describe('a pinned tool', () => {
  it('is the server and the name of the tool, and a name may hold a colon', () => {
    expect(toolPinKey('srv-1', 'crm:lookup')).toBe('srv-1:crm:lookup');
    expect(parseToolPinKey('srv-1:crm:lookup')).toEqual({ serverId: 'srv-1', toolName: 'crm:lookup' });
    expect(parseToolPinKey('no-colon')).toBeNull();
    expect(parseToolPinKey('srv-1:')).toBeNull();
  });

  it('becomes one pin per server with the names of its tools and no version: the API keeps the pinned one', () => {
    expect(toServerPins(['srv-1:echo', 'srv-2:find', 'srv-1:add', 'srv-1:echo', 'broken'])).toEqual([
      { serverId: 'srv-1', tools: ['echo', 'add'] },
      { serverId: 'srv-2', tools: ['find'] },
    ]);
  });
});

describe('the list', () => {
  it('shows the record, its lock, the latest version and how many there are', () => {
    expect(toAgentListItem(agent, { latestNumber: 3, count: 4 })).toEqual({
      id: 'agent-1',
      name: 'greeter',
      description: 'Greets',
      category: 'support',
      scope: 'personal',
      owner_user_id: 'user-1',
      record_version: 7,
      version: 3,
      release_count: 4,
      updated_at: '2026-11-18T10:00:00Z',
    });
  });

  it('shows an agent without a version as version 0 of none', () => {
    expect(toAgentListItem({ id: 'a', name: 'a', version: 1 })).toMatchObject({ version: 0, release_count: 0, scope: 'team', description: null, category: null });
  });
});

describe('the working draft and the versions', () => {
  it('states unreleased changes from the API and names the latest version', () => {
    expect(toWorkingDraftState(agent, draft, 2)).toEqual({
      versionId: 'agent-1:draft',
      savedAt: '2026-11-18T10:00:00Z',
      latestReleaseNumber: 2,
      hasUnreleasedChanges: true,
    });
  });

  it('says every change is released when the draft holds nothing the latest version does not', () => {
    expect(toWorkingDraftState(agent, { ...draft, changedSinceVersion: false }, 2).hasUnreleasedChanges).toBe(false);
    // The gateway leaves out a false.
    expect(toWorkingDraftState(agent, { agentId: 'agent-1' }, 2).hasUnreleasedChanges).toBe(false);
  });

  it('names no version for an agent that has none yet', () => {
    expect(toWorkingDraftState(agent, draft, null).latestReleaseNumber).toBeNull();
    expect(toWorkingDraftState(agent, draft, 0).latestReleaseNumber).toBeNull();
  });

  it('lists the versions newest first, with their status and the digest of their release', () => {
    const rows = toAgentReleaseRows([release(1), release(3, { status: 'preview' }), release(2, { status: '' })]);

    expect(rows.map((row) => row.version)).toEqual([3, 2, 1]);
    expect(rows[0]).toEqual({ id: 'v-3', version: 3, status: 'preview', created_at: '2026-11-13T10:00:00Z', digest: `sha256:${'3'.repeat(64)}` });
    expect(rows[1]?.status).toBe('published');
  });
});

describe('what a save sends', () => {
  const input: AgentUpdateInput = {
    agent_id: 'agent-1',
    agent_record_version: 7,
    draft_revision: 4,
    changes: { record: true, draft: true },
    name: ' greeter ',
    description: null,
    category: ' support ',
    scope: 'team',
    ai_model_id: 'mv-3',
    temperature: 0,
    max_steps: 9,
    max_output_tokens: null,
    interrupt_on: { echo: true },
    voice_settings: null,
    runtime_behavior: { memory: true },
    prompt_version_id: 'pv-4',
    personality_prompt_version_id: null,
    skill_version_ids: ['sv-2'],
    mcp_tool_version_ids: ['srv-1:echo'],
  };

  it('sends the record as UpdateAgent takes it: the name, the description and the category, trimmed', () => {
    expect(toAgentRecord(input)).toEqual({ name: 'greeter', description: '', category: 'support' });
  });

  it('sends the visibility only when the input names one, so a save that did not change it keeps what is stored', () => {
    expect(toAgentRecord({ ...input, visibility: 'public' })).toEqual({ name: 'greeter', description: '', category: 'support', visibility: 'public' });
    expect(toAgentRecord({ ...input, visibility: 'internal' })).toEqual({ name: 'greeter', description: '', category: 'support', visibility: 'internal' });
    expect(toAgentRecord({ ...input, visibility: null })).toEqual({ name: 'greeter', description: '', category: 'support' });
  });

  it('sends the draft as UpdateAgentDraft takes it, and keeps what the pages do not edit', () => {
    expect(toDraftSpec(input, draft.spec)).toEqual({
      modelVersionId: 'mv-3',
      promptVersionId: 'pv-4',
      personalityVersionId: '',
      temperature: 0,
      maxSteps: 9,
      executionType: 'state_machine',
      interruptOn: { echo: true },
      runtimeBehavior: { memory: true },
      voiceSettings: {},
      guardrailsInput: [{ kind: 'pii' }],
      guardrailsOutput: [],
      skillVersionIds: ['sv-2'],
      subAgentReleaseIds: ['av-9'],
      mcpServers: [{ serverId: 'srv-1', tools: ['echo'] }],
    });
  });

  it('keeps the stored strategy of the draft, which the pages do not edit', () => {
    const stored = { modelVersionId: 'mv-2', executionType: 'standard', strategy: 'AGENT_STRATEGY_REACT' };

    expect(toDraftSpec(input, stored)).toHaveProperty('strategy', 'AGENT_STRATEGY_REACT');
  });

  it('keeps the capabilities of the draft, which the pages do not edit', () => {
    const capabilities = [
      { capability: 'calendar.busy', serverId: 's1', tool: 'freebusy', access: 'read', input: { from: 'start', to: 'end' }, output: { busy: 'events' } },
    ];

    expect(toDraftSpec(input, { modelVersionId: 'mv-2', capabilities })).toHaveProperty('capabilities', capabilities);
    expect(toDraftSpec(input, { modelVersionId: 'mv-2' })).not.toHaveProperty('capabilities');
  });

  it('sends no strategy when none is stored, and none with a state_machine agent', () => {
    expect(toDraftSpec(input, { modelVersionId: 'mv-2', executionType: 'standard' })).not.toHaveProperty('strategy');
    expect(toDraftSpec(input, undefined)).not.toHaveProperty('strategy');
    const stateMachine = { modelVersionId: 'mv-2', executionType: 'state_machine', strategy: 'AGENT_STRATEGY_REACT' };
    expect(toDraftSpec(input, stateMachine)).not.toHaveProperty('strategy');
  });

  it('keeps the pinned model when the editor names none, and sends an output token limit only when there is one', () => {
    expect(toDraftSpec({ ...input, ai_model_id: null }, draft.spec).modelVersionId).toBe('mv-2');
    expect(toDraftSpec(input, draft.spec)).not.toHaveProperty('maxOutputTokens');
    expect(toDraftSpec({ ...input, max_output_tokens: 500 }, draft.spec).maxOutputTokens).toBe(500);
  });

  it('creates from the wizard: the record beside the spec, which holds the pins', () => {
    expect(
      toCreateAgent({ name: ' helper ', description: 'Helps', category: ' sales ', scope: 'personal', ai_model_version_id: 'mv-1', prompt_version_id: 'pv-1', skill_version_ids: ['sv-1'] }),
    ).toEqual({
      name: 'helper',
      description: 'Helps',
      category: 'sales',
      scope: 'personal',
      spec: { modelVersionId: 'mv-1', promptVersionId: 'pv-1', skillVersionIds: ['sv-1'] },
    });
    expect(toCreateAgent({ name: 'x', description: '', category: null, scope: 'anything', prompt_version_id: 'pv-1', skill_version_ids: [] })).toMatchObject({
      category: '',
      scope: 'team',
      spec: { modelVersionId: '' },
    });
  });
});

describe('the comparison of two versions', () => {
  const frozen = (number: number, artifact: unknown): ApiAgentRelease => release(number, { artifact: JSON.stringify(artifact) });
  const artifact = {
    apiVersion: 'robotelos.io/v1',
    kind: 'AgentRelease',
    model: { versionId: 'mv-2', provider: 'openai', model: 'gpt-4.1' },
    instructions: { prompt: { versionId: 'pv-3', content: 'Be kind' }, personality: { versionId: 'pp-1', content: 'Be brief' } },
    skills: [{ versionId: 'sv-1', content: 'Refund with care', metadata: { name: 'refunds' } }],
    tools: [{ versionId: 'tv-1', definition: { name: 'echo' }, server: { id: 'srv-1', versionId: 'srvv-2', name: 'mock' } }],
    subAgents: [{ agentId: 'agent-9', agentName: 'billing', versionId: 'av-9' }],
    settings: {
      executionType: 'standard',
      temperature: 1.6,
      maxSteps: 7,
      maxOutputTokens: 900,
      interruptOn: { echo: true },
      runtimeBehavior: { memory: { workingMemoryEnabled: false } },
      voiceSettings: { playJingle: true },
    },
  };

  it('reads a version from its release, keyed by what stays when a version of a resource moves on', () => {
    const mapped = toComparisonRelease('agent-1', frozen(2, artifact), new Map([['pv-3', { name: 'support', version: 3 }]]));

    expect(mapped).toMatchObject({
      id: 'v-2',
      agentId: 'agent-1',
      version: 2,
      status: 'published',
      createdAt: '2026-11-12T10:00:00Z',
      aiModelVersionId: 'mv-2',
      aiModelName: 'gpt-4.1',
      temperature: 1.6,
      maxSteps: 7,
      maxOutputTokens: 900,
      interruptOn: { echo: true },
    });
    expect(mapped.prompts).toEqual([
      { id: 'pv-3', comparisonKey: 'prompt', name: 'support', type: 'prompt', version: 3, content: 'Be kind' },
      { id: 'pp-1', comparisonKey: 'personality', name: 'Personality', type: 'prompt', version: undefined, content: 'Be brief' },
    ]);
    expect(mapped.skills).toEqual([{ id: 'sv-1', comparisonKey: 'skill:refunds', name: 'refunds', type: 'skill', version: undefined, content: 'Refund with care' }]);
    expect(mapped.tools).toEqual([{ id: 'tv-1', comparisonKey: 'mock/echo', name: 'echo', type: 'mcp_tool' }]);
    expect(mapped.subagents).toEqual([{ id: 'av-9', comparisonKey: 'agent:agent-9', name: 'billing', type: 'subagent' }]);
    expect(mapped.configuration).toEqual({ voice_settings: { playJingle: true }, runtime_behavior: { memory: { workingMemoryEnabled: false } } });
  });

  it('shows a version whose release pins nothing optional, and one whose artifact cannot be read', () => {
    const bare = toComparisonRelease('agent-1', frozen(1, { model: { versionId: 'mv-1', model: 'gpt' }, instructions: { prompt: null, personality: null }, settings: { executionType: 'state_machine' } }));
    expect(bare).toMatchObject({ temperature: null, maxSteps: null, prompts: [], skills: [], tools: [], subagents: [], configuration: { execution_type: 'state_machine' } });

    const unreadable = toComparisonRelease('agent-1', release(1, { artifact: 'not json' }));
    expect(unreadable).toMatchObject({ id: 'v-1', version: 1, aiModelVersionId: null, prompts: [] });
  });
});

describe('the tools the picker offers', () => {
  const servers = [
    { id: 'srv-1', name: 'mock', title: 'Mock server' },
    { id: 'srv-2', name: 'old', archivedAt: '2026-11-01T00:00:00Z' },
    { id: 'srv-3', name: 'empty' },
  ];
  const tools = [
    { serverId: 'srv-1', name: 'echo', title: 'Echo', description: 'Says it back' },
    { serverId: 'srv-1', name: 'gone', removedAt: '2026-11-02T00:00:00Z' },
    { serverId: 'srv-2', name: 'kept' },
    { serverId: 'srv-2', name: 'other' },
    { serverId: 'srv-9', name: 'orphan' },
  ];

  it('offers the tools of the servers that are not archived, by server and name, and shows the name an agent pins', () => {
    const offered = toAgentToolOptions(servers, tools, []);

    expect(offered.tools).toEqual([{ id: 'srv-1:echo', name: 'echo', title: null, description: 'Says it back', serverId: 'srv-1', archived: false }]);
    expect(offered.servers).toEqual([{ id: 'srv-1', name: 'mock', title: 'Mock server', description: null }]);
  });

  it('keeps a pinned tool although its server was archived, the catalog dropped it, or the server is not listed', () => {
    const offered = toAgentToolOptions(servers, tools, [
      { serverId: 'srv-2', tools: ['kept'] },
      { serverId: 'srv-1', tools: ['gone'] },
      { serverId: 'srv-7', serverName: 'vanished', tools: ['ghost'] },
    ]);

    expect(offered.tools.map((tool) => tool.id)).toEqual(['srv-1:echo', 'srv-1:gone', 'srv-2:kept', 'srv-7:ghost']);
    expect(offered.tools.find((tool) => tool.id === 'srv-2:kept')?.archived).toBe(true);
    expect(offered.servers.map((server) => server.name)).toEqual(['mock', 'old', 'vanished']);
  });
});

describe('the choices of the pickers', () => {
  it('offers the current version of a prompt: that is the version an agent pins', () => {
    expect(
      toPromptChoices([
        { id: 'p-1', name: 'support', description: 'Help', version: 3, versionId: 'pv-3', content: 'Be kind', scope: 'team' },
      ]),
    ).toEqual([
      { id: 'p-1', name: 'support', description: 'Help', scope: 'team', versions: [{ id: 'pv-3', version: 3, status: 'active', content: 'Be kind' }] },
    ]);
  });

  it('offers the current version of a skill with the count of its tools', () => {
    expect(
      toSkillChoices([
        { id: 's-1', name: 'refunds', description: 'Refunds', version: 2, versionId: 'sv-2', instructions: 'Do it', toolIds: ['t-1', 't-2'], scope: 'personal' },
        { id: 's-2', name: 'plain', version: 1, versionId: 'sv-3', instructions: '' },
      ]),
    ).toEqual([
      { id: 's-1', name: 'refunds', description: 'Refunds', scope: 'personal', versions: [{ id: 'sv-2', version: 2, status: 'active', instructions: 'Do it', mcpToolCount: 2, mcpAvailability: 'ready' }] },
      { id: 's-2', name: 'plain', description: null, scope: 'team', versions: [{ id: 'sv-3', version: 1, status: 'active', instructions: '', mcpToolCount: 0, mcpAvailability: 'none' }] },
    ]);
  });

  it('offers active models by the id of their current version, and none without one', () => {
    const choices = toModelChoices([
      { id: 'm-1', name: 'gpt', provider: 'openai', providerModelId: 'gpt-4.1', isActive: true, versionId: 'mv-1' },
      { id: 'm-2', name: 'old', provider: 'openai', providerModelId: 'gpt-3', isActive: false, versionId: 'mv-9' },
      { id: 'm-3', name: 'fresh', provider: 'anthropic', providerModelId: 'claude', isActive: true },
    ]);

    expect(choices).toEqual([
      { id: 'm-1', current_version_id: 'mv-1', name: 'gpt', provider: 'openai', model_id: 'gpt-4.1', is_active: true },
      { id: 'm-3', current_version_id: null, name: 'fresh', provider: 'anthropic', model_id: 'claude', is_active: true },
    ]);
  });
});

describe('what a refusal is called', () => {
  const refused = (status: number, message: string, grpcCode?: number, details: Record<string, unknown>[] = []) =>
    classifyAgentRefusal({ status, grpcCode, message, details });
  const moved = [{ '@type': 'type.googleapis.com/google.rpc.ErrorInfo', reason: 'VERSION_CONFLICT', metadata: { current_version: '5', attempted_version: '3' } }];

  it('tells an agent whose version a deployment or a rollout uses apart from other refusals, by the gRPC code and not by HTTP 412', () => {
    const sentence = 'a rollout, a deployment or a promotion of this agent, or a sub-agent link of another agent, still uses one of its releases: remove it first';
    expect(refused(400, sentence, 9)).toEqual({ code: 'in_use', message: sentence });
  });

  it('calls any other precondition by its sentence, and never in_use for a plain invalid request', () => {
    expect(refused(400, 'the model is not active', 9)?.code).toBe('precondition');
    expect(refused(400, 'invalid agent: the temperature is between 0 and 2', 3)?.code).toBe('agent_invalid');
  });

  it('puts a violated field on its form field', () => {
    const details = [{ fieldViolations: [{ field: 'name', description: 'must not contain two hyphens in a row' }, { field: 'spec.max_steps', description: 'must be 1 to 50' }] }];
    expect(refused(400, 'invalid', 3, details)).toEqual({
      code: 'agent_invalid',
      message: 'invalid',
      fields: { name: 'must not contain two hyphens in a row', maxSteps: 'must be 1 to 50' },
    });
  });

  it('names a taken name, a role without the right and a missing agent', () => {
    expect(refused(409, 'agent already exists', 6)).toEqual({ code: 'name_taken', message: 'agent already exists', fields: { name: 'agent already exists' } });
    expect(refused(403, 'x')?.code).toBe('forbidden');
    expect(refused(404, 'x')?.code).toBe('not_found');
  });

  it('tells an agent that has moved on (ABORTED with VERSION_CONFLICT) from a taken name, though both are a 409', () => {
    expect(refused(409, 'the draft is at revision 5, not 3: reload it and create the release again', 10, moved)?.code).toBe('version_conflict');
    expect(conflictFromDetails(moved)).toEqual({ currentVersion: 5, attemptedVersion: 3 });
    expect(conflictFromDetails([{ reason: 'SOMETHING_ELSE' }])).toBeNull();
    expect(conflictFromDetails([{ reason: 'VERSION_CONFLICT', metadata: { current_version: '5' } }])).toEqual({ currentVersion: 5, attemptedVersion: 0 });
  });

  it('is not a refusal when the call failed for another reason', () => {
    expect(refused(500, 'the operation could not be completed')).toBeNull();
    expect(refused(502, 'The Control API is not reachable.')).toBeNull();
  });
});
