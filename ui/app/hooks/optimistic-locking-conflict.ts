export interface ConflictData {
  currentData: {
    version: number;
    updated_at: string;
    updated_by: string;
    updatedByName: string;
  };
  attemptedVersion: number;
  message: string;
}

function isConflictData(value: unknown): value is ConflictData {
  return (
    !!value &&
    typeof value === 'object' &&
    'currentData' in value &&
    'attemptedVersion' in value &&
    'message' in value
  );
}

/**
 * The conflict a save result reports, or null. Two shapes are in use: the
 * conflict as an object (`{ conflict: {...} }`), and a flag with the data
 * beside it (`{ conflict: true, currentData, ... }`), which the agent's save
 * action returns. Missing the second showed a lost race as "saved" (#1880).
 */
export function conflictOf(value: unknown): ConflictData | null {
  if (!value || typeof value !== 'object' || !('conflict' in value)) {
    return null;
  }

  const conflict = (value as { conflict?: unknown }).conflict;
  if (isConflictData(conflict)) {
    return {
      currentData: conflict.currentData,
      attemptedVersion: conflict.attemptedVersion,
      message: conflict.message,
    };
  }

  if (conflict === true && isConflictData(value)) {
    return {
      currentData: value.currentData,
      attemptedVersion: value.attemptedVersion,
      message: value.message,
    };
  }

  return null;
}
