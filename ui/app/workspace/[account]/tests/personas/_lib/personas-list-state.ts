import { listStateFor } from '~/components/list-state';

/**
 * The URL parameters the personas list's filters write (#1860): its search,
 * its scope and its four trait filters. One object, so the filter bar and the page
 * cannot drift apart.
 */
export const PERSONAS_FILTER_PARAM = {
  query: 'query',
  scope: 'scope',
  tone: 'tone',
  knowledgeLevel: 'knowledge_level',
  emotionalState: 'emotional_state',
  behaviorModifiers: 'behavior_modifiers',
} as const;

export const PERSONAS_FILTER_PARAM_KEYS: readonly string[] = Object.values(
  PERSONAS_FILTER_PARAM,
);

/** The order is not a filter: an empty list with only an order is empty, not "no matches". */
export const PERSONAS_ORDER_PARAM = 'order_by';

/** The orders of the list in the server's order_by syntax, each with the key of its label. */
export const PERSONAS_ORDER_OPTIONS = (
  [
    ['name', 'Name'],
    ['tone', 'Tone'],
    ['scope', 'Scope'],
    ['created_at', 'Created'],
    ['updated_at', 'Updated'],
  ] as const
).flatMap(([field, key]) => [
  { value: `${field} asc`, labelKey: `sort${key}Asc` },
  { value: `${field} desc`, labelKey: `sort${key}Desc` },
]);

// The server refuses what it does not know, and a refused load breaks the page: only offered values are passed on.
export const parseOrderBy = (value: unknown): string => PERSONAS_ORDER_OPTIONS.find((option) => option.value === value)?.value ?? '';

export const parseScope = (value: unknown): '' | 'team' | 'personal' => (value === 'team' || value === 'personal' ? value : '');

/** What the personas page shows below its header (#1860). */
export const personasListState = listStateFor(PERSONAS_FILTER_PARAM_KEYS);
