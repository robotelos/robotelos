// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

export interface AgentDependencyComparisonItem {
  id: string;
  comparisonKey?: string;
  promptId?: string;
  name: string;
  type: 'prompt' | 'skill' | 'resource' | 'subagent' | 'mcp_tool';
  version?: number;
  content?: string;
}

export interface ModifiedDependencyComparisonItem<T> {
  old: T;
  new: T;
}

export interface AgentReleaseForComparison {
  id: string;
  agentId: string;
  /** Monotonic configuration version number for this agent. */
  version: number;
  status: string;
  createdAt: string | null;
  aiModelVersionId: string | null;
  aiModelName?: string;
  temperature: number | null;
  maxSteps: number | null;
  maxOutputTokens: number | null;
  interruptOn: Record<string, unknown>;
  configuration: Record<string, unknown>;
  prompts: AgentDependencyComparisonItem[];
  skills: AgentDependencyComparisonItem[];
  resources: AgentDependencyComparisonItem[];
  tools: AgentDependencyComparisonItem[];
  subagents: AgentDependencyComparisonItem[];
}

export interface ArrayDiff<T> {
  added: T[];
  removed: T[];
  unchanged: T[];
  modified: ModifiedDependencyComparisonItem<T>[];
}

export interface ObjectDiff {
  added: Record<string, unknown>;
  removed: Record<string, unknown>;
  modified: Record<string, { old: unknown; new: unknown }>;
  unchanged: Record<string, unknown>;
}

export interface DiffSummary {
  linesAdded: number;
  linesRemoved: number;
  linesModified: number;
  itemsAdded: number;
  itemsRemoved: number;
  hasChanges: boolean;
}

export interface AgentReleaseComparisonResult {
  version1: AgentReleaseForComparison;
  version2: AgentReleaseForComparison;
  diff: {
    aiModel: { old: string; new: string } | null;
    temperature: { old: number; new: number } | null;
    maxSteps: { old: number; new: number } | null;
    maxOutputTokens: { old: number | null; new: number | null } | null;
    configuration: ObjectDiff;
    interruptOn: ObjectDiff;
    prompts: ArrayDiff<AgentDependencyComparisonItem>;
    skills: ArrayDiff<AgentDependencyComparisonItem>;
    resources: ArrayDiff<AgentDependencyComparisonItem>;
    tools: ArrayDiff<AgentDependencyComparisonItem>;
    subagents: ArrayDiff<AgentDependencyComparisonItem>;
    summary: DiffSummary;
  };
}
