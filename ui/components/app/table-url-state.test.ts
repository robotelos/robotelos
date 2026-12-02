// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { clearFiltersHref, createTextFilter, filterHref, filterValue, hasActiveFilters, pageHref, pageIndexOf } from './table-url-state';

describe('filterValue', () => {
  it('reads the value of a filter from the query string, and nothing when it is not there', () => {
    expect(filterValue('query=abc&status=healthy', 'status')).toBe('healthy');
    expect(filterValue(new URLSearchParams('query=a%20b'), 'query')).toBe('a b');
    expect(filterValue('query=abc', 'status')).toBe('');
  });
});

describe('filterHref', () => {
  it('writes the filter into the query string and keeps the other parameters', () => {
    expect(filterHref('/workspace/acme/mcp', 'tab=tools&query=echo', 'server_id', 's1')).toBe('/workspace/acme/mcp?tab=tools&query=echo&server_id=s1');
  });

  it('replaces the value the filter had', () => {
    expect(filterHref('/models', 'provider=openai&archived=1', 'provider', 'anthropic')).toBe('/models?provider=anthropic&archived=1');
  });

  it('goes back to the first page, because the filtered list has other pages', () => {
    expect(filterHref('/agents', 'page=3&scope=team', 'query', 'bot')).toBe('/agents?scope=team&query=bot');
  });

  it('removes the filter when the value is empty or only spaces, and leaves no question mark behind', () => {
    expect(filterHref('/agents', 'query=bot&scope=team', 'query', '')).toBe('/agents?scope=team');
    expect(filterHref('/agents', 'query=bot&page=2', 'query', '   ')).toBe('/agents');
  });

  it('trims the value and encodes it', () => {
    expect(filterHref('/agents', '', 'query', '  a b&c ')).toBe('/agents?query=a+b%26c');
  });

  it('does not change the parameters it was given', () => {
    const params = new URLSearchParams('page=2');
    filterHref('/agents', params, 'query', 'x');
    expect(params.toString()).toBe('page=2');
  });
});

describe('pageHref', () => {
  it('writes the page as the pages read it, counted from one, and keeps the filters', () => {
    expect(pageHref('/prompts', 'query=needle', 1)).toBe('/prompts?query=needle&page=2');
    expect(pageHref('/prompts', 'page=2&query=needle', 4)).toBe('/prompts?page=5&query=needle');
  });

  it('leaves the parameter out for the first page', () => {
    expect(pageHref('/prompts', 'page=2&query=needle', 0)).toBe('/prompts?query=needle');
    expect(pageHref('/prompts', 'page=2', 0)).toBe('/prompts');
  });

  it('never points before the first page', () => {
    expect(pageHref('/prompts', '', -3)).toBe('/prompts');
  });
});

describe('pageIndexOf', () => {
  it('reads the page of the URL, counted from one, as an index counted from zero', () => {
    expect(pageIndexOf('page=3')).toBe(2);
    expect(pageIndexOf('query=x')).toBe(0);
  });

  it('is the first page for anything that is not a page number', () => {
    expect(pageIndexOf('page=abc')).toBe(0);
    expect(pageIndexOf('page=0')).toBe(0);
    expect(pageIndexOf('page=-2')).toBe(0);
  });
});

describe('clearFiltersHref', () => {
  it('removes the named filters and the page, and keeps everything else', () => {
    expect(clearFiltersHref('/a', 'tab=servers&query=x&status=healthy&page=3', ['query', 'status'])).toBe('/a?tab=servers');
    expect(clearFiltersHref('/a', 'query=x&page=2', ['query'])).toBe('/a');
  });
});

describe('hasActiveFilters', () => {
  it('is true when one of the named filters has a value', () => {
    expect(hasActiveFilters('tab=servers&status=healthy', ['query', 'status'])).toBe(true);
    expect(hasActiveFilters('tab=servers&query=', ['query', 'status'])).toBe(false);
    expect(hasActiveFilters('page=2', ['query'])).toBe(false);
  });
});

describe('createTextFilter', () => {
  const state = { pathname: '/a', search: '' };
  const replace = vi.fn();
  const setField = vi.fn();
  const make = (initial = '') =>
    createTextFilter({ paramName: 'query', initial, pauseMs: 300, location: () => state, replace, setField });

  beforeEach(() => {
    vi.useFakeTimers();
    state.search = '';
  });
  afterEach(() => {
    vi.useRealTimers();
    replace.mockReset();
    setField.mockReset();
  });

  it('builds the URL from the query at the moment of writing, so a change made during the pause is kept', () => {
    const filter = make();
    state.search = 'tab=servers';
    filter.typed('ec');
    state.search = 'tab=servers&status=healthy';
    vi.advanceTimersByTime(300);
    expect(replace).toHaveBeenCalledExactlyOnceWith('/a?tab=servers&status=healthy&query=ec');
  });

  it('writes once after the pause, or at once on Enter', () => {
    const filter = make();
    filter.typed('a');
    vi.advanceTimersByTime(200);
    filter.typed('ab');
    vi.advanceTimersByTime(200);
    expect(replace).not.toHaveBeenCalled();
    filter.enter('ab');
    expect(replace).toHaveBeenCalledExactlyOnceWith('/a?query=ab');
    vi.advanceTimersByTime(1000);
    expect(replace).toHaveBeenCalledOnce();
  });

  it('drops the pending write when the URL changes from outside, and takes the value of the URL into the field', () => {
    const filter = make();
    filter.typed('old');
    filter.urlChanged('fresh');
    vi.advanceTimersByTime(1000);
    expect(replace).not.toHaveBeenCalled();
    expect(setField).toHaveBeenCalledExactlyOnceWith('fresh');
  });

  it('does not take the value back into the field when the URL shows what this filter wrote', () => {
    const filter = make();
    filter.enter('abc');
    filter.urlChanged('abc');
    expect(setField).not.toHaveBeenCalled();
  });

  it('does not write what the URL already has', () => {
    const filter = make('echo');
    filter.enter(' echo ');
    expect(replace).not.toHaveBeenCalled();
  });

  it('clears the field and the filter on Escape, at once', () => {
    const filter = make('echo');
    state.search = 'query=echo&page=2';
    filter.typed('echo!');
    filter.escape();
    expect(setField).toHaveBeenCalledExactlyOnceWith('');
    expect(replace).toHaveBeenCalledExactlyOnceWith('/a');
    vi.advanceTimersByTime(1000);
    expect(replace).toHaveBeenCalledOnce();
  });

  it('writes nothing after it is disposed', () => {
    const filter = make();
    filter.typed('x');
    filter.dispose();
    vi.advanceTimersByTime(1000);
    expect(replace).not.toHaveBeenCalled();
  });
});
