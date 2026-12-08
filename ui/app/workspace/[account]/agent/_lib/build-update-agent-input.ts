import {
  type AgentEditSnapshot,
  changedFields,
} from '../../agents/[id]/_lib/agent-edit-session';
import type { AgentUpdateInput, AgentVisibility } from './agent-wire';

export type UpdateAgentInput = AgentUpdateInput;

/** The fields of the agent record (UpdateAgent); every other edited field is content of the working draft. */
const RECORD_FIELDS = new Set([
  'config.name',
  'config.description',
  'config.category',
  'config.agent_visibility',
]);

/**
 * Which of the two resources of an agent the changes touch: its record (name, description, category) or its working
 * draft. Without the saved state to compare with, both are written.
 */
export function agentChanges(
  saved: AgentEditSnapshot | null | undefined,
  current: AgentEditSnapshot,
): { record: boolean; draft: boolean } {
  if (!saved) return { record: true, draft: true };
  const changed = changedFields(saved, current);
  return {
    record: changed.some((field) => RECORD_FIELDS.has(field)),
    // The labels are not sent by this save.
    draft: changed.some((field) => !RECORD_FIELDS.has(field) && field !== 'labelsInput'),
  };
}

/**
 * The save request for an agent's edited state (#1880): one mapping, used by
 * the editor and by the save bar, which saves even when the page holding the
 * changes is not open. The defaults are the editor's. `saved` is the state the
 * changes were made on: it decides whether the record, the draft or both are
 * written.
 */
export function buildUpdateAgentInput(
  snapshot: AgentEditSnapshot,
  saved?: AgentEditSnapshot | null,
): UpdateAgentInput {
  const config = snapshot.config as Record<string, unknown> & {
    id?: string;
    agent_record_version?: number;
    draft_revision?: number;
    name?: string;
    description?: string | null;
    category?: string | null;
    agent_scope?: string;
    agent_visibility?: string;
    ai_model_id?: string | null;
    temperature?: number;
    max_steps?: number;
    max_output_tokens?: number | null;
    interrupt_on?: Record<string, unknown>;
    voice_settings?: Record<string, unknown> | null;
    runtime_behavior?: Record<string, unknown>;
  };
  const { selections } = snapshot;
  const visibility = visibilityToSend(snapshot, saved);

  return {
    agent_id: config.id ?? '',
    agent_record_version: config.agent_record_version || 1,
    // A new draft is at revision 0: 0 is a value here.
    draft_revision: config.draft_revision ?? 0,
    changes: agentChanges(saved, snapshot),
    name: config.name || '',
    description: config.description || null,
    category: config.category?.trim() ? config.category.trim() : null,
    // The scope is the stored one: the editor does not change it.
    scope: config.agent_scope === 'personal' ? 'personal' : 'team',
    visibility,
    ai_model_id:
      config.ai_model_id && config.ai_model_id !== 'undefined'
        ? config.ai_model_id
        : null,
    // 0 is a valid temperature; only an unset one takes the default.
    temperature: config.temperature ?? 0.7,
    max_steps: config.max_steps || 20,
    max_output_tokens: config.max_output_tokens || null,
    interrupt_on: config.interrupt_on || {},
    voice_settings: config.voice_settings ?? null,
    runtime_behavior: config.runtime_behavior ?? {},
    prompt_version_id: selections.prompt || null,
    personality_prompt_version_id: selections.personality || null,
    skill_version_ids: selections.skills,
    mcp_tool_version_ids: selections.mcpTools,
  };
}

/** What a personal agent holds: it is never deployed, so it is never public. */
function visibilityOf(snapshot: AgentEditSnapshot): AgentVisibility {
  const config = snapshot.config as { agent_scope?: string; agent_visibility?: string };
  return config.agent_visibility === 'public' && config.agent_scope !== 'personal' ? 'public' : 'internal';
}

/**
 * The visibility to store, or null when the save did not change it: a rename does not put back a visibility that
 * someone else changed meanwhile. Without the saved state, what the page holds is sent.
 */
function visibilityToSend(
  snapshot: AgentEditSnapshot,
  saved?: AgentEditSnapshot | null,
): AgentVisibility | null {
  const now = visibilityOf(snapshot);
  if (!saved) return now;
  return visibilityOf(saved) === now ? null : now;
}
