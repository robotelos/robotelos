import { describe, expect, it } from 'vitest';

import {
  PERSONALITIES_FILTER_PARAM_KEYS,
  personalitiesListState,
} from './personalities-list-state';

// #1860: the personalities list tells "nothing yet" from "nothing matches",
// by the one filter its search writes.

describe('the personalities list state', () => {
  it('filters by its search only', () => {
    expect(PERSONALITIES_FILTER_PARAM_KEYS).toEqual(['query']);
  });

  it('says nothing exists yet when there are none and no search', () => {
    expect(
      personalitiesListState({ rowCount: 0, page: 1, searchParams: {} }),
    ).toBe('empty');
  });

  it('offers to clear the search when it matches none', () => {
    expect(
      personalitiesListState({
        rowCount: 0,
        page: 1,
        searchParams: { query: 'calm' },
      }),
    ).toBe('no-matches');
  });

  it('ignores a parameter that is not one of its filters', () => {
    expect(
      personalitiesListState({
        rowCount: 0,
        page: 1,
        searchParams: { tab: 'all' },
      }),
    ).toBe('empty');
  });

  it('shows the table when there are rows', () => {
    expect(
      personalitiesListState({
        rowCount: 3,
        page: 1,
        searchParams: { query: 'calm' },
      }),
    ).toBe('rows');
  });
});
