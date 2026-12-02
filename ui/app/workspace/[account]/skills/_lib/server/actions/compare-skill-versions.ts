// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

"use server";

import "server-only";

import { computeArrayDiff, computeDiffSummary, computeTextDiff } from "~/lib/diff";
import type { ArrayDiff, DiffSummary, TextDiff } from "~/lib/diff/types";

import { toVersionWithEnvironments } from "../../skill-wire";
import { listApiSkillVersions } from "../skill-api";

/** A tool a version may use; tools come with the MCP server slice, so none is listed yet. */
export interface SkillVersionTool {
  id: string;
  name: string;
  title: string;
  description: string;
  serverName: string;
  category: string;
}

export type SkillVersionWithTools = ReturnType<typeof toVersionWithEnvironments> & { tools: SkillVersionTool[] };

export interface SkillVersionComparison {
  version1: SkillVersionWithTools;
  version2: SkillVersionWithTools;
  diff: {
    instructions: TextDiff[];
    tools: ArrayDiff<SkillVersionTool>;
    modality: { old: string; new: string } | null;
    channels: ArrayDiff<string>;
    examples: ArrayDiff<string>;
    summary: DiffSummary;
  };
}

export async function compareSkillVersionsAction(params: {
  account: string;
  skillId: string;
  versionId1: string;
  versionId2: string;
}): Promise<SkillVersionComparison> {
  // Both versions come from the list of the versions of the skill, so they belong to it by construction.
  const versions = (await listApiSkillVersions(params.account, params.skillId)).map((v) => ({
    ...toVersionWithEnvironments(v),
    tools: [] as SkillVersionTool[],
  }));
  const first = versions.find((version) => version.id === params.versionId1);
  const second = versions.find((version) => version.id === params.versionId2);
  if (!first || !second) {
    throw new Error("One or both skill versions not found");
  }

  // Ensure higher version is always on the right (version2)
  const [oldVersion, newVersion] = first.version > second.version ? [second, first] : [first, second];

  const instructionsDiff = computeTextDiff(oldVersion.instructions, newVersion.instructions);
  const toolsDiff = computeArrayDiff(oldVersion.tools, newVersion.tools, (tool) => tool.id);
  const channelsDiff = computeArrayDiff(oldVersion.channels, newVersion.channels);
  const examplesDiff = computeArrayDiff(oldVersion.examples, newVersion.examples);
  const modalityChanged = oldVersion.modality !== newVersion.modality ? { old: oldVersion.modality, new: newVersion.modality } : null;
  const summary = computeDiffSummary({ text: instructionsDiff, arrays: [toolsDiff, channelsDiff, examplesDiff] });

  return {
    version1: oldVersion,
    version2: newVersion,
    diff: { instructions: instructionsDiff, tools: toolsDiff, modality: modalityChanged, channels: channelsDiff, examples: examplesDiff, summary },
  };
}
