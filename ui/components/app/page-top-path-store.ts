// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ReactNode } from 'react';

/**
 * A small registry of the paths pages want to show in the top bar. Each page puts its path in under its own key and takes
 * it out again; the bar reads the newest one. It is plain data with a subscribe function, so it has no React in it and
 * can be tested as functions.
 */
export interface PathStore {
  /** Puts `path` in under `key`. A key already in keeps its place in the order and gets the new path. */
  put(key: string, path: ReactNode): void;
  /** Takes the path of `key` out. A key that is not in is ignored. */
  drop(key: string): void;
  /** The path of the newest key, or null when there is none. The same value is returned until something changes. */
  current(): ReactNode;
  /** Calls `listener` after every change. Returns the function that stops it. */
  subscribe(listener: () => void): () => void;
}

export function createPathStore(): PathStore {
  // Insertion order of a Map is the order of arrival, which is what "newest" means.
  const entries = new Map<string, ReactNode>();
  const listeners = new Set<() => void>();
  let newest: ReactNode = null;

  const settle = () => {
    let last: ReactNode = null;
    for (const path of entries.values()) last = path;
    if (Object.is(last, newest)) return;
    newest = last;
    for (const listener of [...listeners]) listener();
  };

  return {
    put(key, path) {
      entries.set(key, path);
      settle();
    },
    drop(key) {
      if (entries.delete(key)) settle();
    },
    current: () => newest,
    subscribe(listener) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
}
