// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type {
  AgentDependencyComparisonItem,
  AgentReleaseComparisonResult,
  AgentReleaseForComparison,
  ArrayDiff,
  DiffSummary,
  ObjectDiff,
} from './types';

function computeArrayDiff<T>(
  array1: T[],
  array2: T[],
  keyExtractor?: (item: T) => string,
): ArrayDiff<T> {
  const getKey = keyExtractor || ((item: T) => JSON.stringify(item));
  const set1 = new Map(array1.map((item) => [getKey(item), item]));
  const set2 = new Map(array2.map((item) => [getKey(item), item]));
  const added: T[] = [];
  const removed: T[] = [];
  const unchanged: T[] = [];
  const modified: ArrayDiff<T>['modified'] = [];

  for (const [key, item] of set1) {
    if (!set2.has(key)) {
      removed.push(item);
    } else {
      const nextItem = set2.get(key) as T;
      if (JSON.stringify(item) !== JSON.stringify(nextItem)) {
        modified.push({ old: item, new: nextItem });
      } else {
        unchanged.push(item);
      }
    }
  }
  for (const [key, item] of set2) {
    if (!set1.has(key)) {
      added.push(item);
    }
  }

  return { added, removed, unchanged, modified };
}

function computeObjectDiff(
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

function computeDiffSummary(diff: {
  arrays?: ArrayDiff<unknown>[];
  objects?: ObjectDiff[];
}): DiffSummary {
  const linesAdded = 0;
  const linesRemoved = 0;
  let linesModified = 0;
  let itemsAdded = 0;
  let itemsRemoved = 0;

  if (diff.arrays) {
    for (const arrayDiff of diff.arrays) {
      itemsAdded += arrayDiff.added.length;
      itemsRemoved += arrayDiff.removed.length;
      linesModified += arrayDiff.modified.length;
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

/**
 * Compares two versions of one agent, the older on the left. The caller holds both
 * (the Control API returns whole versions), so the comparison is a plain function.
 */
export function compareAgentReleases(
  fetched1: AgentReleaseForComparison,
  fetched2: AgentReleaseForComparison,
): AgentReleaseComparisonResult {
  // Older (lower version number) on the left for consistent diffs and headers.
  let version1 = fetched1;
  let version2 = fetched2;
  if (version1.version > version2.version) {
    const tmp = version1;
    version1 = version2;
    version2 = tmp;
  }

  const aiModelChanged =
    version1.aiModelName !== version2.aiModelName
      ? {
          old: version1.aiModelName || 'N/A',
          new: version2.aiModelName || 'N/A',
        }
      : null;
  const temperatureChanged =
    version1.temperature !== version2.temperature
      ? {
          old: Number(version1.temperature),
          new: Number(version2.temperature),
        }
      : null;
  const maxStepsChanged =
    version1.maxSteps !== version2.maxSteps
      ? { old: version1.maxSteps || 0, new: version2.maxSteps || 0 }
      : null;
  const maxOutputTokensChanged =
    version1.maxOutputTokens !== version2.maxOutputTokens
      ? { old: version1.maxOutputTokens, new: version2.maxOutputTokens }
      : null;

  const interruptOnDiff = computeObjectDiff(
    version1.interruptOn || {},
    version2.interruptOn || {},
  );
  const configurationDiff = computeObjectDiff(
    version1.configuration || {},
    version2.configuration || {},
  );
  const promptsDiff = computeArrayDiff(
    version1.prompts,
    version2.prompts,
    (p: AgentDependencyComparisonItem) => p.comparisonKey ?? p.id,
  );
  const skillsDiff = computeArrayDiff(
    version1.skills,
    version2.skills,
    (s: AgentDependencyComparisonItem) => s.id,
  );
  const resourcesDiff = computeArrayDiff(
    version1.resources,
    version2.resources,
    (r: AgentDependencyComparisonItem) => r.id,
  );
  const toolsDiff = computeArrayDiff(
    version1.tools,
    version2.tools,
    (t: AgentDependencyComparisonItem) => t.comparisonKey ?? t.id,
  );
  const subagentsDiff = computeArrayDiff(
    version1.subagents,
    version2.subagents,
    (s: AgentDependencyComparisonItem) => s.id,
  );

  const summary = computeDiffSummary({
    arrays: [
      promptsDiff,
      skillsDiff,
      resourcesDiff,
      toolsDiff,
      subagentsDiff,
    ],
    objects: [configurationDiff, interruptOnDiff],
  });

  return {
    version1,
    version2,
    diff: {
      aiModel: aiModelChanged,
      temperature: temperatureChanged,
      maxSteps: maxStepsChanged,
      maxOutputTokens: maxOutputTokensChanged,
      configuration: configurationDiff,
      interruptOn: interruptOnDiff,
      prompts: promptsDiff,
      skills: skillsDiff,
      resources: resourcesDiff,
      tools: toolsDiff,
      subagents: subagentsDiff,
      summary,
    },
  };

}
