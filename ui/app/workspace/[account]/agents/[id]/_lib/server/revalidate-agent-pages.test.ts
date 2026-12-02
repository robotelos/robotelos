import { beforeEach, describe, expect, it, vi } from 'vitest';

const revalidatePath = vi.fn();
vi.mock('next/cache', () => ({ revalidatePath }));
vi.mock('server-only', () => ({}));

const { revalidateAgentPages } = await import('./revalidate-agent-pages');

// #1282 — every page of an agent sits below its layout. Next tags a layout by
// its route pattern, not by a concrete path: `revalidatePath('/workspace/acme/
// agents/<id>', 'layout')` invalidates nothing.
describe('revalidateAgentPages', () => {
  beforeEach(() => revalidatePath.mockClear());

  it('revalidates the agent layout by its route pattern', () => {
    revalidateAgentPages();

    expect(revalidatePath).toHaveBeenCalledWith(
      '/workspace/[account]/agents/[id]',
      'layout',
    );
  });

  // The list of agents shows each one's name, status and labels: a change
  // to an agent changes its row there too.
  it('revalidates the list of agents', () => {
    revalidateAgentPages();

    expect(revalidatePath).toHaveBeenCalledWith(
      '/workspace/[account]/agents',
      'page',
    );
  });
});
