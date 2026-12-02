// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import "server-only";

import { computeDiffSummary, computeObjectDiff, computeTextDiff } from "~/lib/diff";
import type { DiffSummary, ObjectDiff, TextDiff } from "~/lib/diff/types";

import { type PromptVersionRecord, toVersionRecord } from "../../prompt-wire";
import { listApiPromptVersions } from "../prompt-api";

export interface PromptVersionComparison {
  version1: PromptVersionRecord;
  version2: PromptVersionRecord;
  diff: {
    content: TextDiff[];
    args: ObjectDiff;
    visibility: { old: string; new: string } | null;
    summary: DiffSummary;
  };
}

export async function comparePromptVersionsAction(params: {
  account: string;
  promptId: string;
  versionId1: string;
  versionId2: string;
}): Promise<PromptVersionComparison> {
  // Both versions come from the list of the prompt's versions, so they belong to the prompt by construction.
  const versions = (await listApiPromptVersions(params.account, params.promptId)).map(toVersionRecord);
  const first = versions.find((version) => version.id === params.versionId1);
  const second = versions.find((version) => version.id === params.versionId2);
  if (!first || !second) {
    throw new Error("One or both prompt versions not found");
  }

  // Ensure higher version is always on the right (version2)
  const [oldVersion, newVersion] = first.version > second.version ? [second, first] : [first, second];

  const contentDiff = computeTextDiff(oldVersion.content, newVersion.content);
  const argsDiff = computeObjectDiff((oldVersion.args as Record<string, unknown>) || {}, (newVersion.args as Record<string, unknown>) || {});
  const visibilityChanged = oldVersion.visibility !== newVersion.visibility ? { old: oldVersion.visibility, new: newVersion.visibility } : null;
  const summary = computeDiffSummary({ text: contentDiff, objects: [argsDiff] });

  return {
    version1: oldVersion,
    version2: newVersion,
    diff: { content: contentDiff, args: argsDiff, visibility: visibilityChanged, summary },
  };
}
