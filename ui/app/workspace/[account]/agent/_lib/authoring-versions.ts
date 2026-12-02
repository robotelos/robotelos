/**
 * An agent keeps ONE mutable working draft beside its numbered releases
 * (ADR-0067). A save writes the draft; "Create Version" snapshots it into the
 * next release. The draft is stored as version 0 — no release is numbered 0 —
 * so it never shares a number with one.
 *
 * Two lists follow from that. The pages that EDIT (configuration, behavior,
 * flow, the Agent Card) start from the draft when there is one: the
 * authoring versions. The pages that release, deploy, route and compare read
 * releases only.
 */

export const WORKING_DRAFT_VERSION_NUMBER = 0;

export function isWorkingDraftVersion(version: { version: number }): boolean {
  return version.version === WORKING_DRAFT_VERSION_NUMBER;
}

/**
 * The draft first, then the releases newest first: `[0]` is what a save edits.
 * Without a draft it is the releases themselves.
 */
export function authoringVersions<V extends { id: string; version: number }>(
  workingDraft: V | null,
  releases: readonly V[],
): V[] {
  const onlyReleases = releases.filter(
    (version) => !isWorkingDraftVersion(version),
  );

  return workingDraft ? [workingDraft, ...onlyReleases] : [...onlyReleases];
}

/** "Working draft" for the draft, `v3` for a release — never `v0`. */
export function versionLabel(version: { version: number }): string {
  return isWorkingDraftVersion(version)
    ? 'Working draft'
    : `v${version.version}`;
}

/** "v3 · active" for a release, "Working draft" for the draft: no number, no status. */
export function versionDescription(version: {
  version: number;
  status: string;
}): string {
  return isWorkingDraftVersion(version)
    ? versionLabel(version)
    : `${versionLabel(version)} · ${version.status}`;
}
