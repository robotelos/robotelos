import { describe, expect, it, vi } from 'vitest';

vi.mock('../../../../../hooks/use-optimistic-locking', () => ({
  useOptimisticLocking: () => ({}),
}));
vi.mock('../../../agent/_lib/server/actions/update-agent', () => ({
  updateAgentAction: vi.fn(),
}));

const { leavesAgent } = await import('./agent-edit-session');

// #1880: leaving the agent with unsaved changes asks first; moving between
// its own pages does not, because the changes go along.

const ORIGIN = 'https://app.example';
const BASE = '/workspace/acme/agents/a1';

describe('whether a link leaves the agent', () => {
  it('stays for the agent’s own pages, with or without a query', () => {
    expect(leavesAgent(`${BASE}/configure`, ORIGIN, BASE)).toBe(false);
    expect(leavesAgent(`${BASE}/tests?version=2`, ORIGIN, BASE)).toBe(false);
    expect(leavesAgent(BASE, ORIGIN, BASE)).toBe(false);
  });

  it('leaves for another agent, even one whose id starts the same', () => {
    expect(leavesAgent('/workspace/acme/agents/a2', ORIGIN, BASE)).toBe(true);
    expect(leavesAgent(`${BASE}0/configure`, ORIGIN, BASE)).toBe(true);
  });

  it('leaves for another area or another site', () => {
    expect(leavesAgent('/workspace/acme/prompts', ORIGIN, BASE)).toBe(true);
    expect(leavesAgent('https://docs.example/x', ORIGIN, BASE)).toBe(true);
  });
});
