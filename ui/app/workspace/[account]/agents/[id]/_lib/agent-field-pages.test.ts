import { describe, expect, it } from 'vitest';

import { agentPageOfField } from './agent-field-pages';

// #1881: each page of an agent holds its own fields, so the dot in the menu
// lands on the page where the change was made, and nowhere else.

describe('the page a changed field belongs to', () => {
  it.each([
    ['config.name', 'general'],
    ['config.description', 'general'],
    ['config.agent_visibility', 'general'],
    ['config.category', 'general'],
    ['labelsInput', 'general'],
  ])('%s is on General', (field, page) => {
    expect(agentPageOfField(field)).toBe(page);
  });

  it.each([
    ['config.ai_model_id', 'model'],
    ['config.ai_model_name', 'model'],
    ['config.ai_model_provider', 'model'],
    ['config.ai_model_identifier', 'model'],
    ['config.temperature', 'model'],
    ['config.max_steps', 'model'],
    ['config.max_output_tokens', 'model'],
  ])('%s is on Model', (field, page) => {
    expect(agentPageOfField(field)).toBe(page);
  });

  it.each([
    ['config.voice_settings', 'runtime'],
    ['config.runtime_behavior', 'runtime'],
    ['config.enable_subagents', 'runtime'],
    ['config.enable_prompt_caching', 'runtime'],
    ['config.interrupt_on', 'runtime'],
    ['config.guardrails_config', 'runtime'],
  ])('%s is on Runtime', (field, page) => {
    expect(agentPageOfField(field)).toBe(page);
  });

  it.each([
    ['selections.prompt', 'configuration'],
    ['selections.personality', 'configuration'],
    ['selections.resources', 'configuration'],
    ['config.custom_system_prompt', 'configuration'],
  ])('%s stays on Instructions', (field, page) => {
    expect(agentPageOfField(field)).toBe(page);
  });

  // #1345: what the agent uses is chosen on a page for each kind.
  it.each([
    ['selections.skills', 'skills'],
    ['selections.mcpTools', 'tools'],
    ['selections.subagents', 'linkedAgents'],
  ])('%s is on its own page', (field, page) => {
    expect(agentPageOfField(field)).toBe(page);
  });

  it('puts a field it does not know on Configuration, where nothing is lost', () => {
    expect(agentPageOfField('config.something_new')).toBe('configuration');
  });

  // SB on !1489: a name an object inherits is no field of the agent.
  it.each(['constructor', 'toString', '__proto__', 'hasOwnProperty'])(
    'does not mistake the inherited name %s for a mapped field',
    (name) => {
      expect(agentPageOfField(`config.${name}`)).toBe('configuration');
    },
  );
});
