// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { AgentVisibility } from './agent-wire';

/**
 * What the General settings say about the A2A card of an agent. The card itself is made by the gateway from the release
 * that is served; this is only what the page can know before that: whether the agent can be offered, the path its card
 * has, and whether the offer is saved yet.
 */

/** The name a card path takes: the same rule the gateway applies to the name in the path. */
const CARD_NAME = /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/;

/** The path of the card of an agent below the gateway, or null for a name the gateway would not serve. */
export function agentCardPath(name: string): string | null {
  const trimmed = name.trim();
  return CARD_NAME.test(trimmed) ? `/a2a/v1/agents/${trimmed}/.well-known/agent-card.json` : null;
}

export type AgentCardState =
  /** A personal agent is never deployed, so it cannot be offered. */
  | 'personal'
  /** Not offered. */
  | 'off'
  /** The page holds a change of the offer or of the name that is not saved yet: the path is not final. */
  | 'unsaved'
  /** Offered: the card is served from the next release that is created and served. */
  | 'public';

export interface AgentCardInput {
  scope: string | null | undefined;
  name: string;
  visibility: AgentVisibility;
  saved: { name: string; visibility: AgentVisibility } | null;
}

export interface AgentCardPreview {
  state: AgentCardState;
  /** Where the card is, for a state that offers one; null when the name is not valid in a path. */
  path: string | null;
}

export function agentCardPreview(input: AgentCardInput): AgentCardPreview {
  if (input.scope === 'personal') return { state: 'personal', path: null };
  if (input.visibility !== 'public') return { state: 'off', path: null };
  const path = agentCardPath(input.name);
  const unchanged =
    input.saved !== null &&
    input.saved.visibility === 'public' &&
    input.saved.name === input.name;
  return { state: unchanged ? 'public' : 'unsaved', path };
}
