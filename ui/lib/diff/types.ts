export interface TextDiff {
  type: 'added' | 'removed' | 'unchanged';
  value: string;
  lineNumber?: number;
}

export interface ArrayDiff<T> {
  added: T[];
  removed: T[];
  unchanged: T[];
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
