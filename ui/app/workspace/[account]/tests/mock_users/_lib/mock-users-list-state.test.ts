import { describe, expect, it } from 'vitest';

import {
  MOCK_USERS_FILTER_PARAM_KEYS,
  mockUsersListState,
} from './mock-users-list-state';

// #1860: the mock users list tells "nothing yet" from "nothing matches",
// by the one filter its search writes.

describe('the mock users list state', () => {
  it('filters by its search only', () => {
    expect(MOCK_USERS_FILTER_PARAM_KEYS).toEqual(['query']);
  });

  it('says nothing exists yet when there are none and no search', () => {
    expect(mockUsersListState({ rowCount: 0, page: 1, searchParams: {} })).toBe(
      'empty',
    );
  });

  it('offers to clear the search when it matches none', () => {
    expect(
      mockUsersListState({
        rowCount: 0,
        page: 1,
        searchParams: { query: 'alice' },
      }),
    ).toBe('no-matches');
  });

  it('ignores a parameter that is not one of its filters', () => {
    expect(
      mockUsersListState({
        rowCount: 0,
        page: 1,
        searchParams: { tab: 'all' },
      }),
    ).toBe('empty');
  });

  it('shows the table when there are rows', () => {
    expect(
      mockUsersListState({
        rowCount: 3,
        page: 1,
        searchParams: { query: 'alice' },
      }),
    ).toBe('rows');
  });
});
