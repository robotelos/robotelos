// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it } from 'vitest';

import { agentCardPath, agentCardPreview } from './agent-card';

describe('the path of the card of an agent', () => {
  it('is below the gateway, by the name of the agent', () => {
    expect(agentCardPath('invoice-extractor')).toBe('/a2a/v1/agents/invoice-extractor/.well-known/agent-card.json');
    expect(agentCardPath('  a1  ')).toBe('/a2a/v1/agents/a1/.well-known/agent-card.json');
  });

  it('is none for a name the gateway would not serve', () => {
    for (const name of ['', ' ', '-x', '../x', 'a/b', 'a b', 'x'.repeat(65), 'ä']) {
      expect(agentCardPath(name), name).toBeNull();
    }
    expect(agentCardPath('x'.repeat(64))).not.toBeNull();
  });
});

describe('what the page says about the card', () => {
  const saved = { name: 'extractor', visibility: 'public' as const };

  it('is never offered for a personal agent, whatever the page holds', () => {
    expect(agentCardPreview({ scope: 'personal', name: 'x', visibility: 'public', saved })).toEqual({ state: 'personal', path: null });
  });

  it('is off for an internal agent and shows no path', () => {
    expect(agentCardPreview({ scope: 'team', name: 'extractor', visibility: 'internal', saved })).toEqual({ state: 'off', path: null });
  });

  it('is public with its path once the offer is saved', () => {
    expect(agentCardPreview({ scope: 'team', name: 'extractor', visibility: 'public', saved })).toEqual({
      state: 'public',
      path: '/a2a/v1/agents/extractor/.well-known/agent-card.json',
    });
  });

  it('is unsaved while the offer or the name differs from what is stored, or nothing is stored', () => {
    const base = { scope: 'team', visibility: 'public' as const };
    expect(agentCardPreview({ ...base, name: 'extractor', saved: { name: 'extractor', visibility: 'internal' } }).state).toBe('unsaved');
    expect(agentCardPreview({ ...base, name: 'renamed', saved }).state).toBe('unsaved');
    expect(agentCardPreview({ ...base, name: 'extractor', saved: null }).state).toBe('unsaved');
  });

  it('names no path for a name that is not valid, even when offered', () => {
    expect(agentCardPreview({ scope: 'team', name: 'a b', visibility: 'public', saved: null })).toEqual({ state: 'unsaved', path: null });
  });
});
