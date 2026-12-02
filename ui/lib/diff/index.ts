import { diffLines, diffWords } from 'diff';
import type { Change } from 'diff';

import type { ArrayDiff, DiffSummary, ObjectDiff, TextDiff } from './types';

export function computeTextDiff(text1: string, text2: string): TextDiff[] {
  const changes: Change[] = diffLines(text1, text2);
  const result: TextDiff[] = [];
  let lineNumber = 1;

  for (const change of changes) {
    const lines = change.value.split('\n').filter((line, idx, arr) => {
      return idx < arr.length - 1 || line !== '';
    });

    for (const line of lines) {
      if (change.added) {
        result.push({ type: 'added', value: line, lineNumber: lineNumber++ });
      } else if (change.removed) {
        result.push({ type: 'removed', value: line, lineNumber: lineNumber++ });
      } else {
        result.push({
          type: 'unchanged',
          value: line,
          lineNumber: lineNumber++,
        });
      }
    }
  }

  return result;
}

export function computeWordDiff(text1: string, text2: string): TextDiff[] {
  const changes: Change[] = diffWords(text1, text2);
  const result: TextDiff[] = [];

  for (const change of changes) {
    if (change.added) {
      result.push({ type: 'added', value: change.value });
    } else if (change.removed) {
      result.push({ type: 'removed', value: change.value });
    } else {
      result.push({ type: 'unchanged', value: change.value });
    }
  }

  return result;
}

export function computeArrayDiff<T>(
  array1: T[],
  array2: T[],
  keyExtractor?: (item: T) => string,
): ArrayDiff<T> {
  const getKey = keyExtractor ?? ((item: T) => JSON.stringify(item));

  const set1 = new Map(array1.map((item) => [getKey(item), item]));
  const set2 = new Map(array2.map((item) => [getKey(item), item]));

  const added: T[] = [];
  const removed: T[] = [];
  const unchanged: T[] = [];

  for (const [key, item] of set1) {
    if (!set2.has(key)) {
      removed.push(item);
    } else {
      unchanged.push(item);
    }
  }

  for (const [key, item] of set2) {
    if (!set1.has(key)) {
      added.push(item);
    }
  }

  return { added, removed, unchanged };
}

export function computeObjectDiff(
  obj1: Record<string, unknown>,
  obj2: Record<string, unknown>,
): ObjectDiff {
  const added: Record<string, unknown> = {};
  const removed: Record<string, unknown> = {};
  const modified: Record<string, { old: unknown; new: unknown }> = {};
  const unchanged: Record<string, unknown> = {};
  const allKeys = new Set([...Object.keys(obj1), ...Object.keys(obj2)]);

  for (const key of allKeys) {
    const hasInObj1 = key in obj1;
    const hasInObj2 = key in obj2;

    if (hasInObj1 && !hasInObj2) {
      removed[key] = obj1[key];
    } else if (!hasInObj1 && hasInObj2) {
      added[key] = obj2[key];
    } else if (hasInObj1 && hasInObj2) {
      if (JSON.stringify(obj1[key]) !== JSON.stringify(obj2[key])) {
        modified[key] = { old: obj1[key], new: obj2[key] };
      } else {
        unchanged[key] = obj1[key];
      }
    }
  }

  return { added, removed, modified, unchanged };
}

export function computeDiffSummary(diff: {
  text?: TextDiff[];
  arrays?: ArrayDiff<unknown>[];
  objects?: ObjectDiff[];
}): DiffSummary {
  let linesAdded = 0;
  let linesRemoved = 0;
  let linesModified = 0;
  let itemsAdded = 0;
  let itemsRemoved = 0;

  if (diff.text) {
    for (const line of diff.text) {
      if (line.type === 'added') linesAdded++;
      if (line.type === 'removed') linesRemoved++;
    }
  }

  if (diff.arrays) {
    for (const arrayDiff of diff.arrays) {
      itemsAdded += arrayDiff.added.length;
      itemsRemoved += arrayDiff.removed.length;
    }
  }

  if (diff.objects) {
    for (const objectDiff of diff.objects) {
      itemsAdded += Object.keys(objectDiff.added).length;
      itemsRemoved += Object.keys(objectDiff.removed).length;
      linesModified += Object.keys(objectDiff.modified).length;
    }
  }

  const hasChanges =
    linesAdded > 0 ||
    linesRemoved > 0 ||
    linesModified > 0 ||
    itemsAdded > 0 ||
    itemsRemoved > 0;

  return {
    linesAdded,
    linesRemoved,
    linesModified,
    itemsAdded,
    itemsRemoved,
    hasChanges,
  };
}

export type { ArrayDiff, DiffSummary, ObjectDiff, TextDiff };
