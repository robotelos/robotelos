import { describe, expect, it } from 'vitest';

import {
  authoringVersions,
  isWorkingDraftVersion,
  versionDescription,
  versionLabel,
} from './authoring-versions';

const release = (version: number) => ({ id: `release-${version}`, version });
const draft = { id: 'draft', version: 0 };

// ADR-0067: an agent has one mutable working draft beside its numbered releases.
// The pages that edit read the draft when there is one; the pages that release,
// deploy and compare read releases only.
describe('authoring versions', () => {
  it('puts the working draft before the releases, which stay newest first', () => {
    expect(
      authoringVersions(draft, [release(3), release(2), release(1)]).map(
        (v) => v.id,
      ),
    ).toEqual(['draft', 'release-3', 'release-2', 'release-1']);
  });

  it('is the releases when the agent has no draft yet', () => {
    expect(authoringVersions(null, [release(2), release(1)])).toEqual([
      release(2),
      release(1),
    ]);
  });

  it('(negative) never lists the draft twice when the releases already carry it', () => {
    expect(
      authoringVersions(draft, [draft, release(1)]).map((v) => v.id),
    ).toEqual(['draft', 'release-1']);
  });

  it('is empty for an agent with neither', () => {
    expect(authoringVersions(null, [])).toEqual([]);
  });

  it('knows the draft by its number: no release is numbered 0', () => {
    expect(isWorkingDraftVersion(draft)).toBe(true);
    expect(isWorkingDraftVersion(release(1))).toBe(false);
  });

  it('names a draft as a draft, never as v0', () => {
    expect(versionLabel(draft)).toBe('Working draft');
    expect(versionLabel(release(4))).toBe('v4');
  });

  // The editing pages say which version they show: a release with its status, the
  // draft by name — never "v0 · draft", which reads as a release numbered zero.
  it('describes a release by number and status', () => {
    expect(versionDescription({ version: 3, status: 'active' })).toBe(
      'v3 · active',
    );
  });

  it('(negative) describes the working draft by name alone, with no number and no status', () => {
    expect(versionDescription({ version: 0, status: 'draft' })).toBe(
      'Working draft',
    );
  });
});
