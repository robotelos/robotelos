// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it, vi } from 'vitest';

import { createPathStore } from './page-top-path-store';

describe('createPathStore', () => {
  it('has no path to begin with', () => {
    expect(createPathStore().current()).toBeNull();
  });

  it('shows the path a page put in and nothing once it takes it out', () => {
    const store = createPathStore();
    store.put('agents', 'Agents');
    expect(store.current()).toBe('Agents');
    store.drop('agents');
    expect(store.current()).toBeNull();
  });

  it('shows the newest of two paths and falls back to the other when it goes', () => {
    const store = createPathStore();
    store.put('outer', 'Outer');
    store.put('inner', 'Inner');
    expect(store.current()).toBe('Inner');
    store.drop('inner');
    expect(store.current()).toBe('Outer');
  });

  it('keeps the place of a key whose path changes', () => {
    const store = createPathStore();
    store.put('a', 'A1');
    store.put('b', 'B');
    store.put('a', 'A2');
    expect(store.current()).toBe('B');
    store.drop('b');
    expect(store.current()).toBe('A2');
  });

  it('leaves nothing behind after every page has gone', () => {
    const store = createPathStore();
    store.put('a', 'A');
    store.put('b', 'B');
    store.drop('a');
    store.drop('b');
    expect(store.current()).toBeNull();
  });

  it('ignores a key that was never put in', () => {
    const store = createPathStore();
    const listener = vi.fn();
    store.subscribe(listener);
    store.drop('ghost');
    expect(listener).not.toHaveBeenCalled();
  });

  it('tells listeners only when the shown path changes', () => {
    const store = createPathStore();
    const listener = vi.fn();
    store.subscribe(listener);
    store.put('a', 'A');
    expect(listener).toHaveBeenCalledTimes(1);
    store.put('a', 'A');
    expect(listener).toHaveBeenCalledTimes(1);
    store.put('b', 'B');
    expect(listener).toHaveBeenCalledTimes(2);
    store.drop('a');
    expect(listener).toHaveBeenCalledTimes(2);
    store.drop('b');
    expect(listener).toHaveBeenCalledTimes(3);
  });

  it('stops telling a listener that unsubscribed, and keeps telling the others', () => {
    const store = createPathStore();
    const gone = vi.fn();
    const kept = vi.fn();
    const stop = store.subscribe(gone);
    store.subscribe(kept);
    stop();
    store.put('a', 'A');
    expect(gone).not.toHaveBeenCalled();
    expect(kept).toHaveBeenCalledTimes(1);
  });

  it('keeps two stores apart', () => {
    const one = createPathStore();
    const two = createPathStore();
    one.put('a', 'A');
    expect(two.current()).toBeNull();
  });
});
