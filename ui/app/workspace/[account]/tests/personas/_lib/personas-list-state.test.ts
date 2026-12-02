import { describe, expect, it } from 'vitest';

import {
  PERSONAS_FILTER_PARAM_KEYS,
  PERSONAS_ORDER_OPTIONS,
  parseOrderBy,
  parseScope,
  personasListState,
} from './personas-list-state';

// #1860: the personas list tells "nothing yet" from "nothing matches", by
// the search and the four trait filters its filter bar writes.

describe('the personas list state', () => {
  it('filters by its search, its scope and its four traits, not by its order', () => {
    expect([...PERSONAS_FILTER_PARAM_KEYS].sort()).toEqual(
      [
        'behavior_modifiers',
        'emotional_state',
        'knowledge_level',
        'query',
        'scope',
        'tone',
      ].sort(),
    );
  });

  it('says nothing exists yet when there are none and no filter', () => {
    expect(personasListState({ rowCount: 0, page: 1, searchParams: {} })).toBe(
      'empty',
    );
  });

  it.each(PERSONAS_FILTER_PARAM_KEYS)(
    'offers to clear the filters when %s matches none',
    (key) => {
      expect(
        personasListState({
          rowCount: 0,
          page: 1,
          searchParams: { [key]: 'x' },
        }),
      ).toBe('no-matches');
    },
  );

  it('shows the table when there are rows', () => {
    expect(
      personasListState({
        rowCount: 2,
        page: 1,
        searchParams: { tone: 'calm' },
      }),
    ).toBe('rows');
  });
});

describe('the order and scope taken from the URL', () => {
  it('offers both directions of the five server fields', () => {
    expect(PERSONAS_ORDER_OPTIONS.map((option) => option.value)).toEqual(
      ['name', 'tone', 'scope', 'created_at', 'updated_at'].flatMap((field) => [`${field} asc`, `${field} desc`]),
    );
  });

  it('passes an offered value on', () => {
    expect(parseOrderBy('created_at desc')).toBe('created_at desc');
    expect(parseScope('personal')).toBe('personal');
  });

  it.each(['id', 'name; drop', 'name sideways', 'Name asc', '', undefined, ['name asc', 'tone asc']])(
    'takes %j as no order and no scope',
    (value) => {
      expect(parseOrderBy(value)).toBe('');
      expect(parseScope(value)).toBe('');
    },
  );

  it('says nothing exists yet when only the order is set', () => {
    expect(personasListState({ rowCount: 0, page: 1, searchParams: { order_by: 'name desc' } })).toBe('empty');
  });
});
