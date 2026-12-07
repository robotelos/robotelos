// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import * as z from 'zod';

// A team is created from a name and an audience: the Go side derives the slug. Names may use any script, but not punctuation that would be awkward in a URL,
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

export const AUDIENCES = ['members', 'customers'] as const;

/** Who uses the project's agents. It is chosen when the project is created and cannot change (ADR 0038, point 8). */
export const AudienceSchema = z.enum(AUDIENCES).describe('Who uses the agents of the project');

export const CreateTeamSchema = z.object({ name: TeamNameSchema, audience: AudienceSchema.default('members') });

export type CreateTeamInput = z.input<typeof CreateTeamSchema>;
