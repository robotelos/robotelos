import { describe, expect, it } from 'vitest';

import { workingDraftCard } from './working-draft-card';

const state = (over: Record<string, unknown> = {}) => ({
  versionId: 'draft-1',
  savedAt: '2026-10-26T10:00:00.000Z',
  latestReleaseNumber: 3 as number | null,
  hasUnreleasedChanges: true,
  ...over,
});

// ADR-0067: saving writes the working draft; only "Create version" makes a
// release. The card says which of the three situations an agent is in.
describe('the working draft card', () => {
  it('shows nothing for an agent that was never edited since it had releases only', () => {
    expect(workingDraftCard({ state: null, canCreate: true })).toEqual({
      kind: 'none',
    });
  });

  it('offers Create version when saved changes are not in any release', () => {
    expect(workingDraftCard({ state: state(), canCreate: true })).toEqual({
      kind: 'unreleased',
      latestReleaseNumber: 3,
      savedAt: '2026-10-26T10:00:00.000Z',
      canCreate: true,
    });
  });

  it('names a first draft that has no release behind it', () => {
    expect(
      workingDraftCard({
        state: state({ latestReleaseNumber: null }),
        canCreate: true,
      }),
    ).toMatchObject({ kind: 'unreleased', latestReleaseNumber: null });
  });

  it('(negative) offers nothing once the latest release holds every saved change', () => {
    expect(
      workingDraftCard({
        state: state({ hasUnreleasedChanges: false }),
        canCreate: true,
      }),
    ).toEqual({ kind: 'released', latestReleaseNumber: 3 });
  });

  it('(negative) shows the draft but no button to someone who may not create versions', () => {
    expect(
      workingDraftCard({ state: state(), canCreate: false }),
    ).toMatchObject({ kind: 'unreleased', canCreate: false });
  });
});
