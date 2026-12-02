import { z } from 'zod';

import { deepEqual } from '~/lib/utils/deep-equal';

/**
 * An agent's unsaved changes, kept across its pages and saved together
 * (#1880). This is the pure part: what changed, on which page, and how the
 * changes survive a reload or the saved state moving on.
 *
 * A snapshot is what the agent's editor saves: its configuration, the
 * versions it selected, and the labels as typed.
 */
export interface AgentEditSnapshot {
  config: Record<string, unknown>;
  selections: {
    prompt: string;
    personality: string;
    skills: string[];
    subagents: string[];
    resources: string[];
    mcpTools: string[];
  };
  labelsInput: string;
}

/**
 * What the server keeps track of — or what this save does not send — is never
 * a change of the person's: it neither marks a page nor survives a rebase as
 * an edit. The model's display name is not here: the picker writes it with
 * the model, so it goes along with the person's choice.
 */
const NOT_EDITED_CONFIG_KEYS = new Set([
  'id',
  'account_id',
  'agent_record_version',
  'draft_revision',
  'updated_at',
  'created_at',
  'version',
  'current_release_id',
  // Kept in state but not sent by the agent's save request.
  'greeting_enabled',
  'consent_enabled',
  'consent_agent_release_id',
  'consent_localized_copy',
]);

/**
 * The versions a save claims to build on (optimistic locking): the version of
 * the agent record and the revision of its working draft. Changes keep
 * the one they were made on, so a save after someone else's is refused as a
 * conflict instead of overwriting it (#1880 review H2).
 */
const LOCK_CONFIG_KEYS = [
  'agent_record_version',
  'draft_revision',
  'updated_at',
] as const;

/** The fields of `current` that differ from `saved`, as `config.name` etc. */
export function changedFields(
  saved: AgentEditSnapshot,
  current: AgentEditSnapshot,
): string[] {
  const changed: string[] = [];
  const configKeys = new Set([
    ...Object.keys(saved.config),
    ...Object.keys(current.config),
  ]);

  for (const key of configKeys) {
    if (NOT_EDITED_CONFIG_KEYS.has(key)) continue;
    if (!deepEqual(saved.config[key] ?? null, current.config[key] ?? null)) {
      changed.push(`config.${key}`);
    }
  }

  for (const key of Object.keys(saved.selections) as Array<
    keyof AgentEditSnapshot['selections']
  >) {
    if (!deepEqual(saved.selections[key], current.selections[key])) {
      changed.push(`selections.${key}`);
    }
  }

  if (saved.labelsInput !== current.labelsInput) {
    changed.push('labelsInput');
  }

  return changed;
}

/** The pages that hold the changed fields, each once, in field order. */
export function pagesWithChanges(
  fields: readonly string[],
  pageOf: (field: string) => string,
): string[] {
  return [...new Set(fields.map(pageOf))];
}

/**
 * The person's changes over a newer saved state: what they changed stays,
 * everything else — including what someone else saved — comes from `newer`.
 */
export function rebaseEdits(
  saved: AgentEditSnapshot,
  current: AgentEditSnapshot,
  newer: AgentEditSnapshot,
): AgentEditSnapshot {
  const rebased: AgentEditSnapshot = structuredClone(newer);
  const changed = changedFields(saved, current);

  if (changed.length > 0) {
    for (const key of LOCK_CONFIG_KEYS) {
      rebased.config[key] = structuredClone(current.config[key]);
    }
  }

  for (const field of changed) {
    const [part, key] = field.split('.') as [string, string | undefined];
    if (part === 'config' && key) {
      rebased.config[key] = structuredClone(current.config[key]);
    } else if (part === 'selections' && key) {
      const name = key as keyof AgentEditSnapshot['selections'];
      (rebased.selections as Record<string, unknown>)[name] = structuredClone(
        current.selections[name],
      );
    } else if (part === 'labelsInput') {
      rebased.labelsInput = current.labelsInput;
    }
  }

  return rebased;
}

/** What a successful save returns about the agent (all optional). */
export interface AgentSaveResult {
  version?: number | null;
  /** The revision of the working draft after the save. */
  draft_revision?: number | null;
  updated_at?: string | null;
  agent_release_number?: number | null;
  current_release_id?: string | null;
}

function withServerFields(
  snapshot: AgentEditSnapshot,
  result: AgentSaveResult,
): AgentEditSnapshot {
  const config = { ...snapshot.config };
  if (typeof result.version === 'number') {
    config.agent_record_version = result.version;
  }
  if (typeof result.draft_revision === 'number') {
    config.draft_revision = result.draft_revision;
  }
  if (typeof result.updated_at === 'string') {
    config.updated_at = result.updated_at;
  }
  if (typeof result.agent_release_number === 'number') {
    config.version = result.agent_release_number;
  }
  if (typeof result.current_release_id === 'string') {
    config.current_release_id = result.current_release_id;
  }
  return { ...snapshot, config };
}

/**
 * The state after a save: what was sent is saved, at the version the server
 * returned; what was typed while the save was on its way is still a change
 * (#1880 review H3, M1).
 */
export function afterSave(input: {
  submitted: AgentEditSnapshot;
  current: AgentEditSnapshot;
  result: AgentSaveResult;
}): StoredAgentEdits {
  return {
    saved: withServerFields(input.submitted, input.result),
    current: withServerFields(input.current, input.result),
  };
}

/** Per workspace, agent and person: nobody else sees them. */
export function agentEditStorageKey(input: {
  account: string;
  agentId: string;
  userId: string;
}): string {
  return `robotelos:agent-edits:v1:${input.account}:${input.agentId}:${input.userId}`;
}

const snapshotSchema = z.object({
  config: z.record(z.string(), z.unknown()),
  selections: z.object({
    prompt: z.string(),
    personality: z.string(),
    skills: z.array(z.string()),
    subagents: z.array(z.string()),
    resources: z.array(z.string()),
    mcpTools: z.array(z.string()),
  }),
  labelsInput: z.string(),
});

const storedSchema = z.object({
  saved: snapshotSchema,
  current: snapshotSchema,
});

export interface StoredAgentEdits {
  saved: AgentEditSnapshot;
  current: AgentEditSnapshot;
}

export function serializeAgentEdits(edits: StoredAgentEdits): string {
  return JSON.stringify(edits);
}

/** The stored changes, or null when there are none or they are unreadable. */
export function parseStoredAgentEdits(
  raw: string | null,
): StoredAgentEdits | null {
  if (!raw) return null;
  try {
    const parsed = storedSchema.safeParse(JSON.parse(raw));
    return parsed.success ? parsed.data : null;
  } catch {
    return null;
  }
}
