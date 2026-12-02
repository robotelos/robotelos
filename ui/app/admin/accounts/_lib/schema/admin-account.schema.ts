// SPDX-FileCopyrightText: 2026 Robotelos contributors
// SPDX-License-Identifier: Apache-2.0

import { z } from "zod";

// Schemas for the admin account forms: creating a team, inviting members, changing a role and deleting an account.

const RESERVED = new Set(["settings", "billing"]);

const FORBIDDEN_NAME_CHARS = /[!@#$%^&*()+=[\]{};':"\\|,.<>/?]/;

const SLUG_PATTERN = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;

export const SlugSchema = z
  .string()
  .min(2)
  .max(50)
  .regex(SLUG_PATTERN, { message: "teams:invalidSlugError" })
  .refine((value) => !RESERVED.has(value.toLowerCase()), {
    message: "teams:reservedNameError",
  })
  .describe("URL-friendly identifier for the team");

export const TeamNameSchema = z
  .string()
  .min(2)
  .max(50)
  .refine((value) => !FORBIDDEN_NAME_CHARS.test(value), {
    message: "teams:specialCharactersError",
  })
  .refine((value) => !RESERVED.has(value.toLowerCase()), {
    message: "teams:reservedNameError",
  })
  .describe("The name of the team account");

export const CreateAdminTeamAccountSchema = z.object({
  name: TeamNameSchema,
  slug: z
    .union([SlugSchema, z.literal("")])
    .optional()
    .transform((value) => value || undefined),
  ownerEmail: z.string().email({ message: "Please enter a valid owner email address" }),
});

export type CreateAdminTeamAccountSchemaType = z.infer<typeof CreateAdminTeamAccountSchema>;

const invitationEntry = z.object({
  email: z.string().email(),
  role: z.string().min(1).max(100),
});

const invitationList = z
  .object({ invitations: invitationEntry.array().min(1).max(5) })
  .refine(
    ({ invitations }) => {
      const seen = new Set<string>();
      for (const { email } of invitations) {
        const key = email.toLowerCase();
        if (seen.has(key)) return false;
        seen.add(key);
      }
      return true;
    },
    { message: "Duplicate emails are not allowed", path: ["invitations"] },
  );

// The account is addressed by id; the Control API has no slug lookup.
export const AdminTeamInvitationsSchema = invitationList.and(
  z.object({ accountId: z.string().min(1) }),
);

export type AdminTeamInvitationsSchemaType = z.infer<typeof AdminTeamInvitationsSchema>;

export const UpdateMemberRoleSchema = z.object({
  accountId: z.string().guid(),
  userId: z.string().guid(),
  role: z.string().min(1),
});

// The administrator types CONFIRM. The account is addressed by id; the slug is not typed, since the page that opens
// the dialog already knows it and passes it on.
export const DeleteAccountSchema = z.object({
  accountId: z.string().guid(),
  slug: z.string().min(1),
  confirmation: z.string().refine((typed) => typed === "CONFIRM"),
});
