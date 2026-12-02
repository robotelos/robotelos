/**
 * Which page of an agent holds each editable field (#1881): where the dot in
 * the menu lands when a field has changed. A page here is the id of its menu
 * entry. Fields no page of its own claims stay on Configuration (Instructions), so a field
 * added later marks a page that exists instead of none.
 */
export type AgentFieldPage =
  | 'configuration'
  | 'skills'
  | 'tools'
  | 'linkedAgents'
  | 'general'
  | 'model'
  | 'runtime';

const CONFIG_FIELD_PAGES: ReadonlyMap<string, AgentFieldPage> = new Map<
  string,
  AgentFieldPage
>(
  Object.entries({
    // General: who the agent is, as people see it.
    name: 'general',
    description: 'general',
    agent_visibility: 'general',
    category: 'general',

    // Model: what it answers with. The model's display name is written with
    // the model by the picker.
    ai_model_id: 'model',
    ai_model_name: 'model',
    ai_model_provider: 'model',
    ai_model_identifier: 'model',
    temperature: 'model',
    max_steps: 'model',
    max_output_tokens: 'model',

    // Runtime: how it runs — channels and voice, memory, operations, budget.
    voice_settings: 'runtime',
    runtime_behavior: 'runtime',
    enable_subagents: 'runtime',
    enable_prompt_caching: 'runtime',
    interrupt_on: 'runtime',
    guardrails_config: 'runtime',
  } as Record<string, AgentFieldPage>),
);

/** The page a changed field (`config.name`, `labelsInput`, …) belongs to. */
export function agentPageOfField(field: string): AgentFieldPage {
  if (field === 'labelsInput') return 'general';
  // What the agent uses is chosen on a page for each kind (#1345).
  if (field === 'selections.skills') return 'skills';
  if (field === 'selections.mcpTools') return 'tools';
  if (field === 'selections.subagents') return 'linkedAgents';
  if (field.startsWith('config.')) {
    // A Map: a name an object inherits (`constructor`) is no field.
    return (
      CONFIG_FIELD_PAGES.get(field.slice('config.'.length)) ?? 'configuration'
    );
  }
  return 'configuration';
}
