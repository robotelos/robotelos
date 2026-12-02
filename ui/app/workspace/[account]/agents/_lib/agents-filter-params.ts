/**
 * The URL parameters the agents list's filters write, shared by the filter components
 * (which set them) and the page (which asks whether any is active, #1287).
 * One list, so the two cannot drift apart. No `'use client'` here: a server
 * page imports it, and a constant from a client module reaches the server only
 * as a client reference.
 */
export const AGENTS_FILTER_PARAM = {
  query: 'query',
  scope: 'scope',
  category: 'category',
} as const;

export const AGENTS_FILTER_PARAM_KEYS = Object.values(AGENTS_FILTER_PARAM);
