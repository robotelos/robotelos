/**
 * What the working-draft card on Release › Versions shows (ADR-0067): saving
 * writes the agent's working draft and only "Create version" makes a numbered
 * release. Three situations, decided here so the component only renders them.
 */

export interface WorkingDraftStateView {
  readonly versionId: string;
  readonly savedAt: string;
  readonly latestReleaseNumber: number | null;
  readonly hasUnreleasedChanges: boolean;
}

export type WorkingDraftCard =
  /** No draft: every edit so far is in a release (or the agent is new). */
  | { kind: 'none' }
  /** Saved changes that no release holds yet. */
  | {
      kind: 'unreleased';
      latestReleaseNumber: number | null;
      savedAt: string;
      canCreate: boolean;
    }
  /** A draft, but the latest release already holds everything saved. */
  | { kind: 'released'; latestReleaseNumber: number | null };

export function workingDraftCard(input: {
  state: WorkingDraftStateView | null;
  canCreate: boolean;
}): WorkingDraftCard {
  const { state } = input;
  if (!state) return { kind: 'none' };

  if (!state.hasUnreleasedChanges) {
    return { kind: 'released', latestReleaseNumber: state.latestReleaseNumber };
  }

  return {
    kind: 'unreleased',
    latestReleaseNumber: state.latestReleaseNumber,
    savedAt: state.savedAt,
    canCreate: input.canCreate,
  };
}
