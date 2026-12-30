// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import * as z from 'zod';

// A team is created from a name and a kind: the Go side derives the slug. Names may use any script, but not punctuation that would be awkward in a URL,
// and not the names of fixed pages.

const PUNCTUATION = /[!@#$%^&*()+=[\]{};':"\\|,.<>/?]/;

const FIXED_PAGE_NAMES = new Set(['settings', 'billing']);

export const TeamNameSchema = z
  .string()
  .min(2)
  .max(50)
  .refine((value) => !PUNCTUATION.test(value), { message: 'teams:specialCharactersError' })
  .refine((value) => !FIXED_PAGE_NAMES.has(value.toLowerCase()), { message: 'teams:reservedNameError' })
  .describe('The name of the team account');

export const KINDS = ['members', 'customers'] as const;

/** Who uses the project's agents. It is chosen when the project is created and cannot change (ADR 0041, point 8). */
export const KindSchema = z.enum(KINDS).describe('Who uses the agents of the project');

export const CreateTeamSchema = z.object({ name: TeamNameSchema, kind: KindSchema.default('members') });

export type CreateTeamInput = z.input<typeof CreateTeamSchema>;
