// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import type { ZodError, ZodIssue } from 'zod';

/**
 * A server action's "no", returned as data. A thrown message is replaced by a digest in production
 * builds, so anything the person should read is returned in this shape instead.
 */
export interface ActionRefusal {
  readonly ok: false;
  readonly code: string;
  readonly message: string;
  readonly fields?: Readonly<Record<string, string>>;
  readonly data?: unknown;
}

export interface RefusalInput {
  code: string;
  message: string;
  fields?: Record<string, string>;
  data?: unknown;
}

/** Build a refusal. Only the parts the caller gave are present. */
export function actionRefusal(input: RefusalInput): ActionRefusal {
  const refusal: { -readonly [K in keyof ActionRefusal]: ActionRefusal[K] } = {
    ok: false,
    code: input.code,
    message: input.message,
  };
  if (input.fields !== undefined) refusal.fields = input.fields;
  if (input.data !== undefined) refusal.data = input.data;
  return refusal;
}

/** True for a refusal, also after it was serialised from the server to the browser. */
export function isActionRefusal(value: unknown): value is ActionRefusal {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return false;
  const candidate = value as Record<string, unknown>;
  return candidate.ok === false && typeof candidate.code === 'string' && typeof candidate.message === 'string';
}

const FORM_MESSAGE = 'Some required fields are missing or invalid.';

// Zod's own wording for an absent value or an empty string; a message the schema wrote is kept as it is.
function isAbsentValue(issue: ZodIssue): boolean {
  if (issue.code === 'invalid_type') return /received (undefined|null)$/.test(issue.message);
  if (issue.code === 'too_small') {
    return Number(issue.minimum) === 1 && issue.message.startsWith('Too small:');
  }
  return false;
}

/** One refusal for a whole form: a sentence, plus a reason for each field that failed. */
export function refusalFromZodError(error: ZodError): ActionRefusal {
  const fields: Record<string, string> = {};
  let formReason: string | undefined;

  for (const issue of error.issues) {
    if (issue.path.length === 0) {
      formReason ??= issue.message;
      continue;
    }
    const field = issue.path.map(String).join('.');
    if (field in fields) continue;
    fields[field] = isAbsentValue(issue) ? 'Required.' : issue.message;
  }


  return actionRefusal({
    code: 'input_invalid',
    message: Object.keys(fields).length === 0 ? (formReason ?? FORM_MESSAGE) : FORM_MESSAGE,
    fields,
  });
}
